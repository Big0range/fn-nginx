var express = require('express');
var fs = require('fs');
var path = require('path');
var config = require('../config');
var nginx = require('../utils/nginx');
var logUtil = require('../utils/log');
var sites = require('../utils/sites');
var history = require('../utils/history');
var zipUtil = require('../utils/zip');
var auth = require('../utils/auth');

var router = express.Router();

// 接口数据都要求实时，禁用缓存避免 304 空响应
router.use(function (req, res, next) {
  res.set('Cache-Control', 'no-store');
  next();
});

/* ------------------------------ 认证 ------------------------------ */

var SESSION_COOKIE = 'nginx_sid';
var SESSION_MAX_AGE = 7 * 24 * 60 * 60 * 1000;

function authError(message, status) {
  var err = new Error(message);
  err.status = status || 400;
  return err;
}

// 从请求里解析会话 token：优先 cookie，其次 Authorization Bearer（便于脚本调用）
function tokenOf(req) {
  if (req.cookies && req.cookies[SESSION_COOKIE]) return String(req.cookies[SESSION_COOKIE]);
  var header = req.get('authorization');
  if (header && /^Bearer\s+/i.test(header)) {
    return header.replace(/^Bearer\s+/i, '').trim();
  }
  return null;
}

function setSessionCookie(res, token) {
  res.cookie(SESSION_COOKIE, token, {
    httpOnly: true,
    sameSite: 'lax',
    path: '/',
    maxAge: SESSION_MAX_AGE,
  });
}

function clearSessionCookie(res) {
  res.clearCookie(SESSION_COOKIE, { httpOnly: true, sameSite: 'lax', path: '/' });
}

// 认证状态：无论是否登录都返回会话态与是否仍在使用默认密码
router.get('/auth/status', function (req, res, next) {
  try {
    res.json(auth.getStatus(tokenOf(req)));
  } catch (e) {
    next(e);
  }
});

// 登录：成功后写入 HttpOnly 会话 Cookie
router.post('/auth/login', function (req, res, next) {
  try {
    var body = req.body || {};
    var username = String(body.username === undefined || body.username === null ? '' : body.username).trim();
    var password = String(body.password === undefined || body.password === null ? '' : body.password);
    if (!username || !password) throw authError('请输入账号和密码', 400);
    var result = auth.login(username, password, req.ip || 'local');
    setSessionCookie(res, result.token);
    res.json({
      ok: true,
      username: result.username,
      usingDefault: !!result.usingDefault,
    });
  } catch (e) {
    next(e);
  }
});

// 退出登录：销毁当前会话并清除 Cookie
router.post('/auth/logout', function (req, res) {
  auth.logout(tokenOf(req));
  clearSessionCookie(res);
  res.json({ ok: true });
});

// 除认证接口外的所有 /api 请求都要求有效会话
router.use(function (req, res, next) {
  var session = auth.getSession(tokenOf(req));
  if (!session) {
    return res.status(401).json({ message: '未登录或会话已过期', code: 'UNAUTHORIZED' });
  }
  req.authSession = session;
  next();
});

// 修改账号 / 密码：需登录并提供当前密码
router.post('/auth/account', function (req, res, next) {
  try {
    var token = req.authSession && req.authSession.token;
    var result = auth.updateAccount(token, req.body || {});
    // 凭证已变更，所有会话失效：清除当前会话 Cookie，前端回到登录页
    clearSessionCookie(res);
    res.json({
      ok: true,
      username: result.username,
      usingDefault: !!result.usingDefault,
    });
  } catch (e) {
    next(e);
  }
});

var CONF_DIR = config.NGINX_D;
var MAIN_CONF = config.NGINX_C;

var NAME_RE = /^[A-Za-z0-9_][A-Za-z0-9._-]{0,120}\.conf$/i;
var DISABLED_SUFFIX = '.disabled';

// 停用态文件名：xxx.conf.disabled，nginx 的 include conf.d/*.conf 不会加载它
function isDisabledName(name) {
  return /\.conf\.disabled$/i.test(String(name || ''));
}

function stripDisabled(raw) {
  var s = String(raw || '');
  return isDisabledName(s) ? s.slice(0, -DISABLED_SUFFIX.length) : s;
}

// 对外统一使用基础名（xxx.conf），无论当前是启用还是停用状态
function checkName(raw) {
  var name = stripDisabled(raw);
  if (!NAME_RE.test(name) || name.indexOf('..') !== -1) {
    var err = new Error('非法的配置文件名：' + String(raw || ''));
    err.status = 400;
    throw err;
  }
  return name;
}

async function fileExists(file) {
  try {
    await fs.promises.access(file);
    return true;
  } catch (e) {
    return false;
  }
}

// 解析配置文件的磁盘位置：优先启用态，其次停用态；都不存在返回 null
async function resolveConfigFile(name) {
  var enabledFile = path.join(CONF_DIR, name);
  var disabledFile = path.join(CONF_DIR, name + DISABLED_SUFFIX);
  if (await fileExists(enabledFile)) return { file: enabledFile, enabled: true };
  if (await fileExists(disabledFile)) return { file: disabledFile, enabled: false };
  return null;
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
  res.send({ version: process.env.TRIM_APPVER || 'dev' })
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

// 列出 conf.d 下的配置文件（含停用态，统一用基础名 + enabled 标识）
router.get(
  '/configs',
  wrap(async function (req, res) {
    var dir = CONF_DIR;
    await fs.promises.mkdir(dir, { recursive: true });
    var entries = await fs.promises.readdir(dir);

    var byName = {};
    for (var i = 0; i < entries.length; i++) {
      var entry = entries[i];
      var base;
      var enabled;
      if (isConf(entry)) {
        base = entry;
        enabled = true;
      } else if (isDisabledName(entry)) {
        base = stripDisabled(entry);
        if (!isConf(base)) continue;
        enabled = false;
      } else {
        continue;
      }
      if (sites.isReservedConfig(base)) continue;
      // 同名启用态优先，忽略异常的重复停用文件
      if (byName[base] && (byName[base].enabled || !enabled)) continue;
      try {
        var st = await fs.promises.stat(path.join(dir, entry));
        if (!st.isFile()) continue;
        byName[base] = {
          name: base,
          size: st.size,
          mtime: st.mtime.toISOString(),
          enabled: enabled,
        };
      } catch (e) {
        if (e.code !== 'ENOENT') throw e;
      }
    }

    var files = Object.keys(byName).map(function (key) {
      return byName[key];
    });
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

// 读取单个配置文件（停用态也可读取，返回 enabled 标识）
router.get(
  '/configs/:name',
  wrap(async function (req, res) {
    var name = checkEditableName(req.params.name);
    var resolved = await resolveConfigFile(name);
    if (!resolved) throw notFound(name);

    var content;
    try {
      content = await fs.promises.readFile(resolved.file, 'utf8');
    } catch (e) {
      if (e.code === 'ENOENT') throw notFound(name);
      throw e;
    }

    res.json({ name: name, content: content, enabled: resolved.enabled });
  })
);

// 新建或覆盖配置文件（语法校验通过后才保留）
router.put(
  '/configs/:name',
  wrap(async function (req, res) {
    var name = checkEditableName(req.params.name);
    var dir = CONF_DIR;
    var content = readContent(req);

    var result = await serialized(async function () {
      await fs.promises.mkdir(dir, { recursive: true });
      // 已存在的停用文件保持停用状态写入，新文件默认启用
      var resolved = await resolveConfigFile(name);
      var file = resolved ? resolved.file : path.join(dir, name);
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

    await serialized(async function () {
      var resolved = await resolveConfigFile(name);
      if (!resolved) throw notFound(name);
      var content = await readTextMaybe(resolved.file);
      if (content === null) throw notFound(name);
      await fs.promises.unlink(resolved.file);
      await recordHistory(function () {
        return history.recordDelete('file', name, content);
      });
    });

    res.json({ ok: true, name: name });
  })
);

// 启用 / 停用配置文件：在 xxx.conf 与 xxx.conf.disabled 之间改名
// 启用会让配置重新参与 nginx -t，失败时自动恢复原状态
router.post(
  '/configs/:name/toggle',
  wrap(async function (req, res) {
    var name = checkEditableName(req.params.name);
    var want = req.body && req.body.enabled;
    if (typeof want !== 'boolean') {
      var bad = new Error('请求体缺少 enabled 布尔字段');
      bad.status = 400;
      throw bad;
    }

    var result = await serialized(async function () {
      var resolved = await resolveConfigFile(name);
      if (!resolved) throw notFound(name);
      if (resolved.enabled === want) {
        return { enabled: want, changed: false };
      }

      var target = path.join(CONF_DIR, name + (want ? '' : DISABLED_SUFFIX));
      if (await fileExists(target)) {
        var clash = new Error('目标配置文件已存在：' + path.basename(target));
        clash.status = 409;
        throw clash;
      }

      await fs.promises.rename(resolved.file, target);

      if (nginx.canTest()) {
        try {
          await nginx.testConfig();
        } catch (e) {
          // 校验失败：恢复原状态
          try {
            await fs.promises.rename(target, resolved.file);
          } catch (restoreErr) {
            console.error('回滚配置文件状态失败', restoreErr);
          }
          throw syntaxError(
            (want ? '启用' : '停用') +
              '后配置语法校验失败，已恢复原状态：' +
              (e && e.message ? e.message : '未知错误')
          );
        }
      }

      return { enabled: want, changed: true };
    });

    res.json({
      ok: true,
      name: name,
      enabled: result.enabled,
      changed: result.changed,
    });
  })
);

// 重命名配置文件：与写入/删除共用串行锁，仅改文件名不改内容，迁移历史记录
// 停用态文件（xxx.conf.disabled）改名后保持停用状态
async function renameConfig(oldName, newName) {
  var caseInsensitive = process.platform === 'win32' || process.platform === 'darwin';

  return serialized(async function () {
    // 源文件必须存在（启用态或停用态）
    var resolved = await resolveConfigFile(oldName);
    if (!resolved) throw notFound(oldName);
    var oldFile = resolved.file;
    var oldEntry = path.basename(oldFile);
    var newFile = path.join(CONF_DIR, newName + (resolved.enabled ? '' : DISABLED_SUFFIX));

    // 目标文件不可已存在；大小写不敏感平台排除自身，以支持仅修改大小写
    await fs.promises.mkdir(CONF_DIR, { recursive: true });
    var entries = await fs.promises.readdir(CONF_DIR);
    var clash = entries.some(function (entry) {
      if (entry === oldEntry) return false;
      var entryBase = stripDisabled(entry);
      return caseInsensitive
        ? entryBase.toLowerCase() === newName.toLowerCase()
        : entryBase === newName;
    });
    if (clash) {
      var exists = new Error('目标配置文件已存在：' + newName);
      exists.status = 409;
      throw exists;
    }

    await fs.promises.rename(oldFile, newFile);
    await recordHistory(function () {
      return history.rename('file', oldName, newName);
    });
  });
}

function readNewName(req) {
  var body = req.body || {};
  var raw = body.newName != null ? body.newName : body.name;
  if (raw == null || String(raw).trim() === '') {
    var err = new Error('请求体缺少 newName 字段');
    err.status = 400;
    throw err;
  }
  return checkEditableName(String(raw).trim());
}

// 重命名配置文件：POST /api/configs/:name/rename  body: { newName }
async function renameHandler(req, res) {
  var oldName = checkEditableName(req.params.name);
  var newName = readNewName(req);
  if (oldName === newName) {
    var err = new Error('新文件名与原文件名相同：' + oldName);
    err.status = 400;
    throw err;
  }

  await renameConfig(oldName, newName);
  res.json({ ok: true, name: newName, oldName: oldName });
}

router.post(
  '/configs/:name/rename',
  wrap(renameHandler)
);

// 兼容 PATCH /api/configs/:name 的重命名写法（body: { newName } 或 { name }）
router.patch(
  '/configs/:name',
  wrap(renameHandler)
);

/* ------------------------------ Nginx 进程控制 ------------------------------ */
/* 以下接口的具体实现见 app/server/utils/nginx.js（当前为占位，待补充）       */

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

/* ------------------------------ 配置备份 / 恢复 ------------------------------ */

function backupStamp() {
  var d = new Date();
  var pad = function (n) {
    return String(n).padStart(2, '0');
  };
  return (
    d.getFullYear() +
    pad(d.getMonth() + 1) +
    pad(d.getDate()) +
    '-' +
    pad(d.getHours()) +
    pad(d.getMinutes()) +
    pad(d.getSeconds())
  );
}

// 导出 nginx.conf + conf.d 下所有配置（含停用文件）为 zip
router.get(
  '/backup/export',
  wrap(async function (req, res) {
    var mainText = await readTextMaybe(MAIN_CONF);
    if (mainText === null) {
      var missing = new Error('主配置 nginx.conf 不存在，无法导出备份');
      missing.status = 404;
      throw missing;
    }

    var entries = [{ name: 'nginx.conf', data: mainText }];
    var dir = CONF_DIR;
    await fs.promises.mkdir(dir, { recursive: true });
    var names = (await fs.promises.readdir(dir)).sort();
    var exported = [];

    for (var i = 0; i < names.length; i++) {
      var entry = names[i];
      var base;
      if (isConf(entry)) base = entry;
      else if (isDisabledName(entry) && isConf(stripDisabled(entry))) base = stripDisabled(entry);
      else continue;
      if (sites.isReservedConfig(base)) continue;
      try {
        var st = await fs.promises.stat(path.join(dir, entry));
        if (!st.isFile()) continue;
        var content = await fs.promises.readFile(path.join(dir, entry), 'utf8');
        entries.push({ name: 'conf.d/' + entry, data: content });
        exported.push(entry);
      } catch (e) {
        if (e.code !== 'ENOENT') throw e;
      }
    }

    entries.push({
      name: 'manifest.json',
      data: JSON.stringify(
        {
          app: 'fn-nginx',
          exportedAt: new Date().toISOString(),
          main: path.basename(MAIN_CONF),
          files: exported,
        },
        null,
        2
      ),
    });

    var zip = zipUtil.createZip(entries);
    res.setHeader('Content-Type', 'application/zip');
    res.setHeader(
      'Content-Disposition',
      'attachment; filename="nginx-backup-' + backupStamp() + '.zip"'
    );
    res.setHeader('Content-Length', zip.length);
    res.end(zip);
  })
);

// 读取原始请求体（用于上传 zip，限制大小）
function readRawBody(req, limit) {
  return new Promise(function (resolve, reject) {
    var chunks = [];
    var total = 0;
    var done = false;
    req.on('data', function (chunk) {
      if (done) return;
      total += chunk.length;
      if (total > limit) {
        done = true;
        var err = new Error('备份文件过大（上限 10MB）');
        err.status = 413;
        reject(err);
        req.resume();
        return;
      }
      chunks.push(chunk);
    });
    req.on('end', function () {
      if (!done) resolve(Buffer.concat(chunks));
    });
    req.on('error', function (e) {
      if (!done) {
        done = true;
        reject(e);
      }
    });
  });
}

// 把 zip 内路径归类为 nginx.conf 或 conf.d 下的配置文件（允许带一层顶层目录）
function classifyImportPath(rawPath) {
  var p = String(rawPath || '')
    .replace(/\\/g, '/')
    .replace(/^\.?\//, '');
  var lower = p.toLowerCase();
  var idx = lower.lastIndexOf('conf.d/');
  if (idx > -1) {
    var rest = p.slice(idx + 7);
    if (!rest || rest.indexOf('/') !== -1) return null;
    if (rest.indexOf('..') !== -1) return null;
    var base = stripDisabled(rest);
    if (!isConf(base)) return null;
    if (sites.isReservedConfig(base)) return null;
    return { target: 'file', name: base, disabled: isDisabledName(rest) };
  }
  var fileName = p.split('/').pop();
  if (fileName.toLowerCase() === path.basename(MAIN_CONF).toLowerCase()) {
    return { target: 'main' };
  }
  return null;
}

// 导入配置备份：query mode=skip（默认，跳过同名）| overwrite（覆盖同名）
router.post(
  '/backup/import',
  wrap(async function (req, res) {
    var mode =
      String(req.query.mode || 'skip').toLowerCase() === 'overwrite' ? 'overwrite' : 'skip';
    var raw = await readRawBody(req, 10 * 1024 * 1024);
    if (!raw.length) {
      var empty = new Error('请求体为空，请上传 zip 备份文件');
      empty.status = 400;
      throw empty;
    }

    var entries;
    try {
      entries = zipUtil.readZip(raw);
    } catch (e) {
      var bad = new Error('无法解析备份文件：' + (e && e.message ? e.message : '未知错误'));
      bad.status = 400;
      throw bad;
    }

    var mainItem = null;
    var fileItems = [];
    entries.forEach(function (entry) {
      var cls = classifyImportPath(entry.name);
      if (!cls) return;
      var content = entry.data.toString('utf8');
      if (cls.target === 'main') {
        if (!mainItem) mainItem = { content: content };
        return;
      }
      if (fileItems.some(function (f) { return f.name === cls.name; })) return;
      fileItems.push({ name: cls.name, disabled: cls.disabled, content: content });
    });

    if (!mainItem && !fileItems.length) {
      var none = new Error('备份文件中没有可导入的配置文件');
      none.status = 400;
      throw none;
    }

    var result = await serialized(async function () {
      var imported = [];
      var skipped = [];
      var backups = []; // 回滚用：{ file, content: string|null }
      var historyOps = [];

      // 主配置
      if (mainItem) {
        var mainBefore = await readTextMaybe(MAIN_CONF);
        if (mainBefore !== null && mode === 'skip') {
          skipped.push(path.basename(MAIN_CONF));
        } else {
          backups.push({ file: MAIN_CONF, content: mainBefore });
          await fs.promises.mkdir(path.dirname(MAIN_CONF), { recursive: true });
          await fs.promises.writeFile(MAIN_CONF, mainItem.content, 'utf8');
          imported.push(path.basename(MAIN_CONF));
          (function (before, content) {
            historyOps.push(function () {
              return history.recordWrite(
                'main',
                path.basename(MAIN_CONF),
                before,
                content,
                before === null ? 'create' : 'update'
              );
            });
          })(mainBefore, mainItem.content);
        }
      }

      // conf.d 配置文件
      await fs.promises.mkdir(CONF_DIR, { recursive: true });
      for (var i = 0; i < fileItems.length; i++) {
        var item = fileItems[i];
        var enabledFile = path.join(CONF_DIR, item.name);
        var disabledFile = path.join(CONF_DIR, item.name + DISABLED_SUFFIX);
        var curEnabled = await readTextMaybe(enabledFile);
        var curDisabled = await readTextMaybe(disabledFile);
        var exists = curEnabled !== null || curDisabled !== null;

        if (exists && mode === 'skip') {
          skipped.push(item.name);
          continue;
        }

        var targetFile = item.disabled ? disabledFile : enabledFile;
        var otherFile = item.disabled ? enabledFile : disabledFile;
        var otherContent = item.disabled ? curEnabled : curDisabled;
        var before = curEnabled !== null ? curEnabled : curDisabled;

        backups.push({ file: targetFile, content: item.disabled ? curDisabled : curEnabled });
        if (otherContent !== null) backups.push({ file: otherFile, content: otherContent });

        if (otherContent !== null) {
          await fs.promises.unlink(otherFile).catch(function () {});
        }
        await fs.promises.writeFile(targetFile, item.content, 'utf8');
        imported.push(item.name);

        (function (name, beforeText, content) {
          historyOps.push(function () {
            return history.recordWrite(
              'file',
              name,
              beforeText,
              content,
              beforeText === null ? 'create' : 'update'
            );
          });
        })(item.name, before, item.content);
      }

      var checked = false;
      var output = '';
      if (imported.length && nginx.canTest()) {
        try {
          var test = await nginx.testConfig();
          checked = !!test.checked;
          output = test.output || '';
        } catch (e) {
          // 校验失败：按逆序回滚全部写入
          for (var b = backups.length - 1; b >= 0; b--) {
            var bk = backups[b];
            try {
              if (bk.content === null) {
                await fs.promises.unlink(bk.file).catch(function () {});
              } else {
                await fs.promises.writeFile(bk.file, bk.content, 'utf8');
              }
            } catch (restoreErr) {
              console.error('回滚导入配置失败', restoreErr);
            }
          }
          throw syntaxError(
            '导入后配置语法校验失败，已回滚：' + (e && e.message ? e.message : '未知错误')
          );
        }
      }

      for (var h = 0; h < historyOps.length; h++) {
        await recordHistory(historyOps[h]);
      }

      return { imported: imported, skipped: skipped, checked: checked, output: output };
    });

    res.json({
      ok: true,
      imported: result.imported,
      skipped: result.skipped,
      checked: result.checked,
      output: result.output,
    });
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
