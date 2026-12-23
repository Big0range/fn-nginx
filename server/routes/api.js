var express = require('express');
var fs = require('fs');
var path = require('path');
var config = require('../config');
var nginx = require('../utils/nginx');
var logUtil = require('../utils/log');
var sites = require('../utils/sites');
var history = require('../utils/history');
var auth = require('../utils/auth');

var router = express.Router();

// 接口数据都要求实时，禁用缓存避免 304 空响应
router.use(function (req, res, next) {
  res.set('Cache-Control', 'no-store');
  next();
});

/* ------------------------------ 认证 ------------------------------ */

// 从请求里解析 token：优先 Authorization Bearer，其次 query、body、cookie
function tokenOf(req) {
  var header = req.get('authorization');
  if (header && /^Bearer\s+/i.test(header)) return header.replace(/^Bearer\s+/i, '').trim();
  if (req.query && req.query.token) return String(req.query.token);
  if (req.body && req.body.token) return String(req.body.token);
  if (req.cookies && req.cookies.token) return String(req.cookies.token);
  return null;
}

function validateUsername(value) {
  var v = String(value || '').trim();
  if (!/^[A-Za-z0-9_.-]{1,32}$/.test(v)) throw fail('账号仅支持 1-32 位字母、数字、点、下划线、短横线');
  return v;
}

function validatePassword(value) {
  var v = String(value || '');
  if (v.length < 6) throw fail('密码至少 6 位');
  if (v.length > 128) throw fail('密码过长');
  return v;
}

router.get('/auth/status', function (req, res) {
  var token = tokenOf(req);
  res.json({
    setup: auth.isInitialized(),
    authenticated: auth.isValidToken(token),
    username: auth.usernameOf(token),
  });
});

router.post('/auth/setup', function (req, res, next) {
  Promise.resolve()
    .then(function () {
      var username = validateUsername(req.body && req.body.username);
      var password = validatePassword(req.body && req.body.password);
      var result = auth.setup(username, password);
      var login = auth.login(username, password);
      res.cookie('token', login.token, { httpOnly: true, sameSite: 'lax' });
      res.json({ ok: true, username: result.username, token: login.token });
    })
    .catch(next);
});

router.post('/auth/login', function (req, res, next) {
  Promise.resolve()
    .then(function () {
      var username = validateUsername(req.body && req.body.username);
      var password = String(req.body && req.body.password || '');
      var result = auth.login(username, password);
      res.cookie('token', result.token, { httpOnly: true, sameSite: 'lax' });
      res.json({ ok: true, username: result.username, token: result.token });
    })
    .catch(next);
});

router.post('/auth/logout', function (req, res) {
  auth.logout(tokenOf(req));
  res.clearCookie('token');
  res.json({ ok: true });
});

router.post('/auth/password', function (req, res, next) {
  Promise.resolve()
    .then(function () {
      var token = tokenOf(req);
      if (!auth.isValidToken(token)) throw fail('未登录或会话已过期', 401);
      var username = auth.usernameOf(token);
      var oldPassword = String(req.body && req.body.oldPassword || '');
      var newPassword = validatePassword(req.body && req.body.newPassword);
      auth.changePassword(username, oldPassword, newPassword);
      // 修改后使旧会话全部失效，需重新登录
      auth.logoutAll(username);
      res.clearCookie('token');
      res.json({ ok: true });
    })
    .catch(next);
});

/* ------------------------------ 登录校验 ------------------------------ */

// 除认证接口外的所有 /api 请求都要求有效会话
router.use(function (req, res, next) {
  if (!auth.isValidToken(tokenOf(req))) {
    return res.status(401).json({ message: '未登录或会话已过期', code: 'UNAUTHORIZED' });
  }
  next();
});

var CONF_DIR = config.NGINX_D;
var MAIN_CONF = config.NGINX_C;

var NAME_RE = /^[A-Za-z0-9_][A-Za-z0-9._-]{0,120}\.conf$/i;

function checkName(raw) {
  var name = String(raw || '');
  if (!NAME_RE.test(name) || name.indexOf('..') !== -1) {
    var err = new Error('非法的配置文件名：' + name);
    err.status = 400;
    throw err;
  }
  return name;
}

function notFound(name) {
  var err = new Error('配置文件不存在：' + name);
  err.status = 404;
  return err;
}

function checkEditableName(raw) {
  var name = checkName(raw);
  if (sites.isReservedConfig(name)) {
    var err = new Error('内置配置文件不允许查看或修改：' + name);
    err.status = 403;
    throw err;
  }
  return name;
}

function isConf(name) {
  return name.charAt(0) !== '.' && /\.conf$/i.test(name);
}

// 只接受字符串 content，避免请求体异常时把文件清空
function readContent(req) {
  if (!req.body || typeof req.body.content !== 'string') {
    var err = new Error('请求体缺少 content 字段');
    err.status = 400;
    throw err;
  }
  return req.body.content;
}

async function readTextMaybe(file) {
  try {
    return await fs.promises.readFile(file, 'utf8');
  } catch (e) {
    if (e.code === 'ENOENT') return null;
    throw e;
  }
}

async function recordHistory(run) {
  try {
    await run();
  } catch (e) {
    // 历史记录失败不影响配置保存本身
    console.error('记录配置历史失败', e && e.message ? e.message : e);
  }
}

function resolveHistoryTarget(source) {
  var kind = String((source && source.kind) || '').toLowerCase();
  if (kind === 'main') {
    return { kind: 'main', name: path.basename(MAIN_CONF) };
  }
  if (kind === 'file') {
    return { kind: 'file', name: checkEditableName(source && source.name) };
  }
  var err = new Error('非法的历史记录目标类型：' + kind);
  err.status = 400;
  throw err;
}

function wrap(fn) {
  return function (req, res, next) {
    Promise.resolve(fn(req, res, next)).catch(next);
  };
}

// 配置写入串行化，避免校验与回滚期间被并发写覆盖
var writeLock = Promise.resolve();
function serialized(fn) {
  var run = writeLock.then(fn, fn);
  writeLock = run.then(
    function () {},
    function () {}
  );
  return run;
}

function syntaxError(message, status) {
  var err = new Error(message);
  err.status = status || 422;
  return err;
}

/**
 * 保存前语法校验：
 *  1. 跨平台基础检查（引号 / 花括号配对）
 *  2. Linux 下写入候选内容后执行 nginx -t；失败则回滚原文件并抛 422
 */
async function writeConfigWithCheck(file, content) {
  var basic = nginx.basicCheck(content);
  if (!basic.ok) {
    throw syntaxError('配置语法错误：' + basic.message);
  }

  var original = null;
  try {
    original = await fs.promises.readFile(file);
  } catch (e) {
    if (e.code !== 'ENOENT') throw e;
  }

  await fs.promises.writeFile(file, content, 'utf8');

  if (!nginx.canTest()) {
    return {
      checked: false,
      output: process.platform === 'win32'
        ? 'Windows 环境无法执行 nginx -t，仅完成基础语法检查'
        : '找不到 nginx 可执行文件，已跳过 nginx -t',
    };
  }

  try {
    var result = await nginx.testConfig();
    return { checked: !!result.checked, output: result.output || '' };
  } catch (e) {
    // 校验失败：恢复原文件（新建文件则删除）
    try {
      if (original !== null) await fs.promises.writeFile(file, original);
      else await fs.promises.unlink(file);
    } catch (restoreErr) {
      console.error('回滚配置失败', restoreErr);
    }
    throw syntaxError('配置语法校验失败，未保存：' + (e && e.message ? e.message : '未知错误'));
  }
}

router.get('/version', (req, res) => {
  res.send({ version: process.env.APP_VERSION || require('../package.json').version || 'dev' })
})

/* ------------------------------ 日志（尾部读取） ------------------------------ */

// 只读文件末尾的若干行，避免大日志一次性载入内存。
// query: lines=200&source=error|access
router.get(
  '/logs',
  wrap(async function (req, res) {
    var picked = logUtil.resolveFile(req.query.source);
    var result = await logUtil.readTail(picked.file, req.query.lines);
    res.json({
      source: picked.key,
      lines: result.lines,
      totalLines: result.totalLines,
      truncated: result.truncated,
      exists: result.exists,
      size: result.size,
    });
  })
);

// 清空日志文件（截断为 0 字节，不删除文件）
router.post(
  '/logs/clear',
  wrap(async function (req, res) {
    var picked = logUtil.resolveFile(req.body && req.body.source);
    var result = await logUtil.clearFile(picked.file);
    res.json({ ok: true, source: picked.key, size: result.size });
  })
);

// 删除日志文件（移除文件后通知 Nginx 重新打开日志，避免继续写入已删除的文件）
router.post(
  '/logs/delete',
  wrap(async function (req, res) {
    var picked = logUtil.resolveFile(req.body && req.body.source);
    await logUtil.removeFile(picked.file);
    var reopened = false;
    try {
      var re = await nginx.reopenLogs();
      reopened = !!re.ok;
    } catch (e) {
      /* 重开日志失败不影响删除结果 */
    }
    res.json({ ok: true, source: picked.key, reopened: reopened });
  })
);

// 下载完整日志文件（原文件流式下载，不受读取行数限制）
router.get(
  '/logs/download',
  wrap(async function (req, res, next) {
    var picked = logUtil.resolveFile(req.query.source);
    var stat;
    try {
      stat = await fs.promises.stat(picked.file);
    } catch (e) {
      if (e.code === 'ENOENT') {
        var missing = new Error('日志文件不存在');
        missing.status = 404;
        throw missing;
      }
      throw e;
    }
    if (!stat.isFile()) {
      var bad = new Error('目标不是普通日志文件');
      bad.status = 400;
      throw bad;
    }
    var filename = path.basename(picked.file) || 'nginx.log';
    res.download(picked.file, filename, function (err) {
      if (err && !res.headersSent) next(err);
    });
  })
);

// 日志来源：全局 error/access + 配置中出现的站点级 access_log/error_log
router.get(
  '/logs/sources',
  wrap(async function (req, res) {
    res.json({ sources: logUtil.listSources() });
  })
);

// 站点 / 端口总览
router.get(
  '/overview',
  wrap(async function (req, res) {
    res.json(sites.getOverview());
  })
);

/* ------------------------------ 配置历史版本 ------------------------------ */

// 列出目标配置的历史版本（不返回正文，按时间倒序）
router.get(
  '/history',
  wrap(async function (req, res) {
    var target = resolveHistoryTarget(req.query);
    var items = await history.list(target.kind, target.name);
    res.json({
      kind: target.kind,
      name: target.name,
      items: items,
      keep: history.MAX_VERSIONS,
    });
  })
);

// 读取某个历史版本的完整内容
router.get(
  '/history/item',
  wrap(async function (req, res) {
    var target = resolveHistoryTarget(req.query);
    var record = await history.get(target.kind, target.name, req.query.id);
    res.json({
      id: record.id,
      kind: record.kind,
      name: record.name,
      action: record.action,
      createdAt: record.createdAt,
      size: record.size,
      content: record.content,
    });
  })
);

// 回滚到某个历史版本（回滚后的内容就是该历史版本，不重复记录；回滚前内容不在历史中时才补备份）
router.post(
  '/history/restore',
  wrap(async function (req, res) {
    var target = resolveHistoryTarget(req.body);
    var record = await history.get(target.kind, target.name, req.body && req.body.id);
    var content = String(record.content == null ? '' : record.content);
    var isMain = target.kind === 'main';
    var file = isMain ? MAIN_CONF : path.join(CONF_DIR, target.name);

    var result = await serialized(async function () {
      if (!isMain) await fs.promises.mkdir(CONF_DIR, { recursive: true });
      var before = await readTextMaybe(file);
      var checked = await writeConfigWithCheck(file, content);
      await recordHistory(function () {
        return history.recordRestore(target.kind, target.name, before, content);
      });
      return checked;
    });

    res.json({
      ok: true,
      kind: target.kind,
      name: target.name,
      content: content,
      restoredFrom: record.id,
      checked: result.checked,
      output: result.output,
    });
  })
);

/* ------------------------------ 配置文件 CRUD ------------------------------ */

// 列出 conf.d 下的配置文件
router.get(
  '/configs',
  wrap(async function (req, res) {
    var dir = CONF_DIR;
    await fs.promises.mkdir(dir, { recursive: true });
    var names = (await fs.promises.readdir(dir)).filter(function (name) {
      return isConf(name) && !sites.isReservedConfig(name);
    });

    var files = [];
    for (var i = 0; i < names.length; i++) {
      try {
        var st = await fs.promises.stat(path.join(dir, names[i]));
        if (st.isFile()) {
          files.push({
            name: names[i],
            size: st.size,
            mtime: st.mtime.toISOString(),
          });
        }
      } catch (e) {
        if (e.code !== 'ENOENT') throw e;
      }
    }

    files.sort(function (a, b) {
      return a.name.localeCompare(b.name);
    });

    // 主配置 nginx.conf 单独返回，供页面置顶展示
    var main = null;
    try {
      var mainStat = await fs.promises.stat(MAIN_CONF);
      if (mainStat.isFile()) {
        main = {
          name: path.basename(MAIN_CONF),
          size: mainStat.size,
          mtime: mainStat.mtime.toISOString(),
        };
      }
    } catch (e) {
      if (e.code !== 'ENOENT') throw e;
    }

    res.json({ files: files, main: main });
  })
);

/* ------------------------------ 主配置 nginx.conf ------------------------------ */

// 读取主配置（不可新建、不可删除）
router.get(
  '/main-config',
  wrap(async function (req, res) {
    var content;
    try {
      content = await fs.promises.readFile(MAIN_CONF, 'utf8');
    } catch (e) {
      if (e.code === 'ENOENT') throw notFound('nginx.conf');
      throw e;
    }
    res.json({ name: path.basename(MAIN_CONF), content: content });
  })
);

// 保存主配置（语法校验通过后才落盘）
router.put(
  '/main-config',
  wrap(async function (req, res) {
    var content = readContent(req);
    var result = await serialized(async function () {
      await fs.promises.mkdir(path.dirname(MAIN_CONF), { recursive: true });
      var before = await readTextMaybe(MAIN_CONF);
      var checked = await writeConfigWithCheck(MAIN_CONF, content);
      await recordHistory(function () {
        return history.recordWrite(
          'main',
          path.basename(MAIN_CONF),
          before,
          content,
          before === null ? 'create' : 'update'
        );
      });
      return checked;
    });
    res.json({
      ok: true,
      name: path.basename(MAIN_CONF),
      size: Buffer.byteLength(content, 'utf8'),
      checked: result.checked,
      output: result.output,
    });
  })
);

// 读取单个配置文件
router.get(
  '/configs/:name',
  wrap(async function (req, res) {
    var name = checkEditableName(req.params.name);
    var file = path.join(CONF_DIR, name);

    var content;
    try {
      content = await fs.promises.readFile(file, 'utf8');
    } catch (e) {
      if (e.code === 'ENOENT') throw notFound(name);
      throw e;
    }

    res.json({ name: name, content: content });
  })
);

// 新建或覆盖配置文件（语法校验通过后才保留）
router.put(
  '/configs/:name',
  wrap(async function (req, res) {
    var name = checkEditableName(req.params.name);
    var dir = CONF_DIR;
    var file = path.join(dir, name);
    var content = readContent(req);

    var result = await serialized(async function () {
      await fs.promises.mkdir(dir, { recursive: true });
      var before = await readTextMaybe(file);
      var checked = await writeConfigWithCheck(file, content);
      await recordHistory(function () {
        return history.recordWrite(
          'file',
          name,
          before,
          content,
          before === null ? 'create' : 'update'
        );
      });
      return checked;
    });

    res.json({
      ok: true,
      name: name,
      size: Buffer.byteLength(content, 'utf8'),
      checked: result.checked,
      output: result.output,
    });
  })
);

// 删除配置文件
router.delete(
  '/configs/:name',
  wrap(async function (req, res) {
    var name = checkEditableName(req.params.name);
    var file = path.join(CONF_DIR, name);

    await serialized(async function () {
      var content = await readTextMaybe(file);
      if (content === null) throw notFound(name);
      await fs.promises.unlink(file);
      await recordHistory(function () {
        return history.recordDelete('file', name, content);
      });
    });

    res.json({ ok: true, name: name });
  })
);

/* ------------------------------ Nginx 进程控制 ------------------------------ */
/* 以下接口的具体实现见 server/utils/nginx.js                                  */

router.get(
  '/status',
  wrap(async function (req, res) {
    res.json(await nginx.status());
  })
);

router.get(
  '/load',
  wrap(async function (req, res) {
    res.json(await nginx.load());
  })
);

router.get(
  '/performance',
  wrap(async function (req, res) {
    res.json(await nginx.performance());
  })
);

router.put(
  '/performance',
  wrap(async function (req, res) {
    var values = req.body && req.body.values;
    // 与配置保存共用写入锁，避免并发修改 nginx.conf 时相互覆盖
    var result = await serialized(function () {
      return nginx.updatePerformance(values);
    });
    res.json(result);
  })
);

router.post(
  '/start',
  wrap(async function (req, res) {
    res.json(await nginx.start());
  })
);

router.post(
  '/stop',
  wrap(async function (req, res) {
    res.json(await nginx.stop());
  })
);

router.post(
  '/reload',
  wrap(async function (req, res) {
    res.json(await nginx.reload());
  })
);

/* --------------------------------- 兜底 --------------------------------- */

router.use(function (req, res) {
  res.status(404).json({ message: '接口不存在：' + req.method + ' ' + req.originalUrl });
});

// 统一以 JSON 返回错误，前端直接展示 message
router.use(function (err, req, res, next) {
  var status = err.status || 500;
  if (status >= 500) console.error(err);
  res.status(status).json({ message: err.message || '服务器内部错误' });
});

module.exports = router;
