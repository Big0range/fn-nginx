/**
 * Nginx 进程控制
 *
 * 命令形式（与 nginx-control 一致）：
 *   nginx -p <NGINX_P> -c <NGINX_C>             启动
 *   nginx -p <NGINX_P> -c <NGINX_C> -s stop     强制停止
 *   nginx -p <NGINX_P> -c <NGINX_C> -s reload   重载
 *
 * 注意：nginx 二进制为 Linux 版本，Windows 下仅能做参数/路径校验，
 * 实际执行会返回明确的错误信息。
 *
 * 约定：所有方法返回 Promise，已知错误设置 err.status，路由层转成 { message }。
 */
const fs = require('fs');
const path = require('path');
const http = require('http');
const https = require('https');
const { execFile } = require('child_process');
const { NGINX, NGINX_P, NGINX_C, NGINX_D } = require('../config');
const sites = require('./sites');
const history = require('./history');

const EXEC_TIMEOUT = 15000;
const UI_IS_WIN = process.platform === 'win32';

// -p 的前缀必须以路径分隔符结尾，否则 nginx 拼接相对路径会出错
function prefixArg(dir) {
  return /[\\/]$/.test(dir) ? dir : dir + path.sep;
}

// pid 文件候选位置（nginx.conf 中 pid 指令相对 prefix 解析）
function pidFiles() {
  return [
    path.join(NGINX_P, 'logs', 'nginx.pid'),
    path.join(NGINX_P, 'run', 'nginx.pid'),
    path.join(NGINX_P, 'nginx.pid'),
  ];
}

function fail(message, status) {
  const err = new Error(message);
  err.status = status || 500;
  return err;
}

function isWinHint(message) {
  return UI_IS_WIN ? message + '（当前为 Windows 环境，nginx 为 Linux 二进制，无法直接执行）' : message;
}

/* ------------------------------ 执行命令 ------------------------------ */

function run(args) {
  return new Promise(function (resolve, reject) {
    execFile(
      NGINX,
      args,
      { timeout: EXEC_TIMEOUT, maxBuffer: 1024 * 1024, windowsHide: true },
      function (err, stdout, stderr) {
        if (err) {
          const output = String(stderr || err.stderr || '').trim();
          let message;
          if (err.code === 'ENOENT') {
            message = fs.existsSync(NGINX)
              ? isWinHint('无法执行 nginx 二进制：' + NGINX)
              : '找不到 nginx 可执行文件：' + NGINX;
          } else if (err.code === 'EACCES' || err.code === 'EPERM') {
            message = isWinHint('没有执行权限或无法执行：' + NGINX);
          } else if (err.killed || err.signal) {
            message = '执行 nginx 命令超时（' + EXEC_TIMEOUT + 'ms）';
          } else {
            message = isWinHint(output || err.message || '执行 nginx 命令失败');
          }
          reject(fail(message, 500));
          return;
        }
        resolve({ stdout: String(stdout || ''), stderr: String(stderr || '') });
      }
    );
  });
}

/* ------------------------------ 进程探测 ------------------------------ */

async function readPid() {
  const files = pidFiles();
  for (let i = 0; i < files.length; i++) {
    let raw;
    try {
      raw = await fs.promises.readFile(files[i], 'utf8');
    } catch (e) {
      if (e.code === 'ENOENT') continue;
      throw e;
    }
    const pid = parseInt(String(raw).trim(), 10);
    if (pid > 0) return { pid: pid, file: files[i] };
  }
  return null;
}

function isAlive(pid) {
  try {
    process.kill(pid, 0);
    return true;
  } catch (e) {
    // EPERM 表示进程存在但没有操作权限
    return e.code === 'EPERM';
  }
}

function sleep(ms) {
  return new Promise(function (resolve) {
    setTimeout(resolve, ms);
  });
}

async function pollUntil(check, timeout, interval) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    if (await check()) return true;
    await sleep(interval || 100);
  }
  return !!(await check());
}

/* ------------------------------ 配置语法校验 ------------------------------ */

/** 当前环境是否具备执行 nginx -t 的条件 */
function canTest() {
  return !UI_IS_WIN && fs.existsSync(NGINX);
}

/** 跨平台基础语法检查：引号闭合、花括号配对、注释忽略 */
function basicCheck(text) {
  var src = String(text || '');
  var depth = 0;
  var quote = null;
  var quoteLine = 0;
  var line = 1;

  for (var i = 0; i < src.length; i++) {
    var ch = src[i];
    if (quote) {
      if (ch === '\\') {
        if (src[i + 1] === '\n') line++;
        i++;
        continue;
      }
      if (ch === quote) quote = null;
      if (ch === '\n') line++;
      continue;
    }
    if (ch === '#') {
      while (i < src.length && src[i] !== '\n') i++;
      // 循环末尾的 i++ 会越过换行，这里先补上换行计数，保证报错行号准确
      if (i < src.length) line++;
      continue;
    }
    if (ch === '"' || ch === "'") {
      quote = ch;
      quoteLine = line;
      continue;
    }
    if (ch === '{') {
      depth++;
    } else if (ch === '}') {
      depth--;
      if (depth < 0) {
        return { ok: false, message: '第 ' + line + ' 行有多余的 “}”' };
      }
    }
    if (ch === '\n') line++;
  }

  if (quote) {
    return { ok: false, message: '第 ' + quoteLine + ' 行开始的引号未闭合' };
  }
  if (depth !== 0) {
    return { ok: false, message: '花括号未配对：缺少 ' + depth + ' 个 “}”' };
  }
  return { ok: true, message: '' };
}

// 运行 nginx -t（仅 Linux / 可执行环境）
async function testConfig() {
  if (!canTest()) {
    return {
      checked: false,
      output: UI_IS_WIN
        ? '当前为 Windows 环境，无法执行 nginx -t，仅完成基础语法检查'
        : '找不到 nginx 可执行文件，已跳过 nginx -t',
    };
  }
  try {
    var result = await run(['-t', '-p', prefixArg(NGINX_P), '-c', NGINX_C]);
    var output = (String(result.stderr || '') + '\n' + String(result.stdout || '')).trim();
    return { checked: true, output: output };
  } catch (e) {
    var err = new Error(e && e.message ? e.message : 'nginx 语法校验失败');
    err.status = 422;
    throw err;
  }
}

/* ------------------------------ 版本号 ------------------------------ */

// 无法执行二进制时（如 Windows 开发环境）从二进制文件中提取版本字符串
async function versionFromBinary() {
  try {
    const buf = await fs.promises.readFile(NGINX, 'latin1');
    const hit = buf.match(/nginx\/(\d+\.\d+\.\d+[\w.\-]*)/i);
    return hit ? hit[1] : null;
  } catch (e) {
    return null;
  }
}

let versionPromise = null;

function getVersion() {
  if (!versionPromise) {
    versionPromise = run(['-v'])
      .then(function (result) {
        const text = String(result.stderr || '') + '\n' + String(result.stdout || '');
        const hit = text.match(/nginx\/([\w.\-]+)/i);
        return hit ? hit[1] : null;
      })
      .catch(versionFromBinary);
  }
  return versionPromise;
}

/* ------------------------------ 负载统计 ------------------------------ */

function execCommand(cmd, args, timeout) {
  return new Promise(function (resolve, reject) {
    execFile(
      cmd,
      args,
      { timeout: timeout || 5000, maxBuffer: 2 * 1024 * 1024, windowsHide: true },
      function (err, stdout) {
        if (err) reject(err);
        else resolve(String(stdout || ''));
      }
    );
  });
}

// 解析配置树中包含 stub_status 的 server 块，得到请求目标（路径 / Host / 端口 / 是否 TLS）
function stubTargetsFromConfig() {
  var targets = [];
  var seen = {};

  function addTarget(address, port, stubPath, ssl, hostHeader) {
    if (port == null) return;
    var host = '127.0.0.1';
    if (address && address !== '*' && address !== '0.0.0.0' && address !== '::' && address !== '[::]') {
      host = address === 'localhost' ? '127.0.0.1' : address;
      if (host.charAt(0) === '[' && host.charAt(host.length - 1) === ']') {
        host = host.slice(1, -1);
      }
    }
    var key = host + '|' + port + '|' + stubPath + '|' + (hostHeader || '') + '|' + (ssl ? 's' : '');
    if (seen[key]) return;
    seen[key] = true;
    targets.push({ host: host, port: port, path: stubPath, ssl: !!ssl, hostHeader: hostHeader });
  }

  sites.readConfigFiles({ followIncludes: true }).forEach(function (fileInfo) {
    var tree = sites.parseConfig(fileInfo.content);

    (function visit(node) {
      (node.children || []).forEach(function (child) {
        if (child.name === 'server' && child.children) {
          var stubPath = null;
          var hasStub = false;

          (function scan(n, locPath) {
            (n.children || []).forEach(function (c) {
              if (c.children) {
                var nextPath = locPath;
                if (c.name === 'location' && c.args && c.args.length) {
                  var args = c.args;
                  var p = args[0];
                  if (/^(?:=|~\*?|\^~)$/.test(p) && args[1]) p = args[1];
                  if (p && p.charAt(0) === '/' && !/[\^$*]/.test(p)) nextPath = p;
                }
                scan(c, nextPath);
              } else if (c.name === 'stub_status') {
                hasStub = true;
                if (stubPath === null) stubPath = locPath;
              }
            });
          })(child, '/');

          if (hasStub) {
            var listens = [];
            var hostHeader = null;
            (child.children || []).forEach(function (c) {
              if (c.children) return;
              var args = c.args || [];
              if (c.name === 'listen' && args.length) {
                listens.push(sites.parseListen(args[0], args.slice(1)));
              } else if (c.name === 'server_name' && !hostHeader) {
                for (var i = 0; i < args.length; i++) {
                  var name = args[i];
                  if (name && name !== '_' && name.indexOf('~') !== 0 && name.charAt(0) !== '*') {
                    hostHeader = name;
                    break;
                  }
                }
              }
            });
            if (!listens.length) {
              listens.push({ address: '*', port: 80, ssl: false });
            }
            listens.forEach(function (l) {
              if (l.address === 'unix') return;
              addTarget(l.address, l.port != null ? l.port : 80, stubPath || '/', l.ssl, hostHeader);
            });
          }
          return;
        }
        if (child.children) visit(child);
      });
    })(tree);
  });

  return targets;
}

function parseStubUrl(raw) {
  try {
    var u = new URL(String(raw));
    var port = u.port ? Number(u.port) : u.protocol === 'https:' ? 443 : 80;
    return {
      host: u.hostname.replace(/^\[|\]$/g, ''),
      port: port,
      path: (u.pathname || '/') + (u.search || ''),
      ssl: u.protocol === 'https:',
      hostHeader: null,
    };
  } catch (e) {
    return null;
  }
}

function formatTarget(t) {
  return (t.ssl ? 'https' : 'http') + '://' + (t.host.indexOf(':') !== -1 ? '[' + t.host + ']' : t.host) + ':' + t.port + t.path;
}

// 检测内置 nginx 是否编译了 http_stub_status_module（stub_status 不是 nginx 默认模块）
var stubModulePromise = null;

function detectStubModuleFromText(text) {
  var m = String(text || '').match(/configure arguments:([^\r\n\x00]*)/);
  if (!m) return null;
  return /(?:^|\s)--with-http_stub_status_module(?:\s|$)/.test(m[1]);
}

function hasStubModule() {
  if (!stubModulePromise) {
    stubModulePromise = run(['-V'])
      .then(function (result) {
        return detectStubModuleFromText(String(result.stderr || '') + '\n' + String(result.stdout || ''));
      })
      .catch(function () {
        return fs.promises
          .readFile(NGINX, 'latin1')
          .then(function (buf) {
            return detectStubModuleFromText(buf);
          })
          .catch(function () {
            return null;
          });
      });
  }
  return stubModulePromise;
}

function httpGet(target, timeout) {
  return new Promise(function (resolve) {
    var settled = false;
    function done(value) {
      if (!settled) {
        settled = true;
        resolve(value);
      }
    }
    var headers = {};
    if (target.hostHeader) {
      headers.Host =
        target.hostHeader +
        (target.port && target.port !== 80 && target.port !== 443 ? ':' + target.port : '');
    }
    var client = target.ssl ? https : http;
    var req;
    try {
      req = client.get(
        {
          host: target.host,
          port: target.port,
          path: target.path,
          headers: headers,
          timeout: timeout || 1500,
          rejectUnauthorized: false,
        },
        function (res) {
          var body = "";
          res.setEncoding("utf8");
          res.on("data", function (chunk) {
            body += chunk;
          });
          res.on("end", function () {
            done({
              ok: res.statusCode === 200,
              statusCode: res.statusCode,
              body: body,
            });
          });
          res.on("error", function (err) {
            done({ ok: false, error: err && err.message ? err.message : "响应错误" });
          });
        }
      );
    } catch (e) {
      done({ ok: false, error: e && e.message ? e.message : "请求失败" });
      return;
    }
    req.on("timeout", function () {
      req.destroy();
      done({ ok: false, error: "请求超时" });
    });
    req.on("error", function (err) {
      done({ ok: false, error: err && err.message ? err.message : "连接失败" });
    });
  });
}

function parseStubStatus(text) {
  var m = text.match(
    /Active connections:\s*(\d+)[\s\S]*?server accepts handled requests\s*([\d\s]+)[\s\S]*?Reading:\s*(\d+)\s*Writing:\s*(\d+)\s*Waiting:\s*(\d+)/i
  );
  if (!m) return null;
  var totals = m[2].trim().split(/\s+/).map(Number);
  if (totals.length < 3) return null;
  return {
    active: Number(m[1]),
    accepts: totals[0],
    handled: totals[1],
    requests: totals[2],
    reading: Number(m[3]),
    writing: Number(m[4]),
    waiting: Number(m[5]),
  };
}

// 返回 { stub, reason, detail }；reason 用于前端区分失败原因
async function readStubStatus() {
  var targets;
  if (process.env.NGINX_STUB_URL) {
    var custom = parseStubUrl(process.env.NGINX_STUB_URL);
    targets = custom ? [custom] : [];
  } else {
    targets = stubTargetsFromConfig();
  }

  if (!targets.length) {
    var moduleAvailable = await hasStubModule();
    if (!process.env.NGINX_STUB_URL && moduleAvailable === false) {
      return {
        stub: null,
        reason: "module-missing",
        detail: "内置 Nginx 未使用 --with-http_stub_status_module 编译",
      };
    }
    return {
      stub: null,
      reason: "not-configured",
      detail: process.env.NGINX_STUB_URL ? "NGINX_STUB_URL 格式无效" : "",
    };
  }

  var failures = [];
  for (var i = 0; i < targets.length; i++) {
    var result = await httpGet(targets[i], 1500);
    var label = formatTarget(targets[i]);
    if (result.ok) {
      var parsed = parseStubStatus(result.body);
      if (parsed) {
        return { stub: parsed, reason: "ok", detail: "" };
      }
      failures.push(label + " 返回内容无法解析");
    } else if (result.statusCode) {
      failures.push(label + " 返回 HTTP " + result.statusCode);
    } else {
      failures.push(label + "：" + (result.error || "无法连接"));
    }
  }

  var moduleOk = await hasStubModule();
  if (!process.env.NGINX_STUB_URL && moduleOk === false) {
    return {
      stub: null,
      reason: "module-missing",
      detail: "内置 Nginx 未使用 --with-http_stub_status_module 编译",
    };
  }
  return {
    stub: null,
    reason: "unreachable",
    detail: failures.slice(0, 3).join("；"),
  };
}

// worker 进程数量 / CPU / 常驻内存（Linux 通过 ps 采集）
async function readWorkers() {
  if (process.platform === "win32") return null;

  var output;
  try {
    output = await execCommand("ps", ["-eo", "pcpu=,rss=,args="], 4000);
  } catch (e) {
    return null;
  }

  var workers = 0;
  var cpu = 0;
  var rss = 0;
  output.split("\n").forEach(function (line) {
    if (line.indexOf("nginx: worker process") === -1) return;
    var parts = line.trim().split(/\s+/);
    var c = parseFloat(parts[0]);
    var kb = parseInt(parts[1], 10);
    if (!isNaN(c)) cpu += c;
    if (!isNaN(kb)) rss += kb;
    workers++;
  });

  return {
    workers: workers,
    cpu: Math.round(cpu * 10) / 10,
    memory: Math.round(rss / 1024),
  };
}

async function load() {
  const results = await Promise.all([readStubStatus(), readWorkers()]);
  return {
    stub: results[0].stub,
    process: results[1],
    stubReason: results[0].reason,
    stubDetail: results[0].detail || '',
  };
}

/* ------------------------------ 性能参数 ------------------------------ */

// 未显式配置时展示 nginx 默认值
var PERF_DEFAULTS = {
  worker_processes: "1",
  worker_connections: "512",
  keepalive_timeout: "75",
  gzip: "off",
  gzip_min_length: "20",
  gzip_comp_level: "1",
  client_max_body_size: "1m",
  server_names_hash_bucket_size: "32",
  client_header_buffer_size: "1k",
  client_body_buffer_size: "8k",
};

function findDirective(text, key) {
  var re = new RegExp("^[ \\t]*" + key + "[ \\t]+([^;{]+)", "m");
  var m = text.match(re);
  return m ? m[1].replace(/\s+/g, " ").trim() : null;
}

function readMainConfig() {
  try {
    return fs.readFileSync(NGINX_C, "utf8");
  } catch (e) {
    return "";
  }
}

async function performance() {
  var text = readMainConfig();
  var items = Object.keys(PERF_DEFAULTS).map(function (key) {
    var value = findDirective(text, key);
    return {
      key: key,
      value: value || PERF_DEFAULTS[key],
      isDefault: !value,
    };
  });
  return { items: items };
}

// 每个参数允许的取值与需要写入的配置块
var PERF_RULES = {
  worker_processes: { context: "main", pattern: /^(auto|[1-9][0-9]{0,2})$/i },
  worker_connections: { context: "events", pattern: /^[1-9][0-9]{0,6}$/ },
  keepalive_timeout: { context: "http", pattern: /^[1-9][0-9]{0,5}(?:[ \t]+[1-9][0-9]{0,5})?$/ },
  gzip: { context: "http", pattern: /^(on|off)$/i },
  gzip_min_length: { context: "http", pattern: /^[0-9]+[kKmM]?$/ },
  gzip_comp_level: { context: "http", pattern: /^[1-9]$/ },
  client_max_body_size: { context: "http", pattern: /^[0-9]+[kKmMgG]?$/ },
  server_names_hash_bucket_size: { context: "http", pattern: /^[1-9][0-9]{0,5}$/ },
  client_header_buffer_size: { context: "http", pattern: /^[0-9]+[kKmM]?$/ },
  client_body_buffer_size: { context: "http", pattern: /^[0-9]+[kKmM]?$/ },
};

// 扫描顶层块（跳过注释与引号内容），返回 { name, start, open }
function scanTopBlocks(text) {
  var blocks = [];
  var depth = 0;
  var word = "";
  var wordStart = -1;
  var inComment = false;
  var quote = null;
  var i = 0;

  while (i < text.length) {
    var ch = text[i];

    if (inComment) {
      if (ch === "\n") inComment = false;
      i++;
      continue;
    }
    if (quote) {
      if (ch === "\\") {
        i += 2;
        continue;
      }
      if (ch === quote) quote = null;
      i++;
      continue;
    }
    if (ch === "#") {
      inComment = true;
      i++;
      continue;
    }
    if (ch === '"' || ch === "'") {
      quote = ch;
      i++;
      continue;
    }

    if (depth === 0) {
      if (/[A-Za-z0-9_]/.test(ch)) {
        if (!word) wordStart = i;
        word += ch;
        i++;
        continue;
      }
      if (ch === "{") {
        if (word) blocks.push({ name: word, start: wordStart, open: i });
        depth++;
        word = "";
        i++;
        continue;
      }
      if (ch === "}") {
        if (depth > 0) depth--;
        word = "";
        i++;
        continue;
      }
      if (ch === ";") {
        word = "";
        i++;
        continue;
      }
      if (!/\s/.test(ch)) word = "";
      i++;
      continue;
    }

    if (ch === "{") depth++;
    else if (ch === "}") depth--;
    i++;
  }

  return blocks;
}

function replaceDirective(text, key, value) {
  var re = new RegExp("^([ \\t]*" + key + "[ \\t]+)[^;\\n]*;", "m");
  if (!re.test(text)) return { text: text, replaced: false };
  return {
    text: text.replace(re, function (match, lead) {
      return lead + value + ";";
    }),
    replaced: true,
  };
}

function insertDirective(text, context, key, value) {
  var blocks = scanTopBlocks(text);
  var line = key + " " + value + ";";

  if (context === "main") {
    var anchor = null;
    for (var i = 0; i < blocks.length; i++) {
      if (blocks[i].name === "events" || blocks[i].name === "http" || blocks[i].name === "stream") {
        anchor = blocks[i];
        break;
      }
    }
    if (anchor) return text.slice(0, anchor.start) + line + "\n\n" + text.slice(anchor.start);
    return line + "\n\n" + text;
  }

  for (var j = 0; j < blocks.length; j++) {
    if (blocks[j].name === context) {
      var open = blocks[j].open;
      return text.slice(0, open + 1) + "\n    " + line + text.slice(open + 1);
    }
  }
  return null;
}

async function updatePerformance(values) {
  if (!values || typeof values !== "object" || Array.isArray(values)) {
    var err = new Error("请求体缺少 values 对象");
    err.status = 400;
    throw err;
  }

  var keys = Object.keys(values);
  if (!keys.length) {
    var empty = new Error("没有需要修改的参数");
    empty.status = 400;
    throw empty;
  }

  var text = readMainConfig();
  if (!text) {
    var readErr = new Error("无法读取主配置：" + NGINX_C);
    readErr.status = 500;
    throw readErr;
  }

  var original = text;
  keys.forEach(function (key) {
    var rule = PERF_RULES[key];
    if (!rule) {
      var unknown = new Error("不支持的参数：" + key);
      unknown.status = 400;
      throw unknown;
    }
    var value = String(values[key]).trim();
    if (!rule.pattern.test(value)) {
      var invalid = new Error(key + " 取值不合法：" + value);
      invalid.status = 400;
      throw invalid;
    }
  });

  for (var i = 0; i < keys.length; i++) {
    var key = keys[i];
    var value = String(values[key]).trim();
    var result = replaceDirective(text, key, value);
    text = result.text;
    if (!result.replaced) {
      var next = insertDirective(text, PERF_RULES[key].context, key, value);
      if (next === null) {
        var missing = new Error("未找到 " + PERF_RULES[key].context + " 配置块，无法写入 " + key);
        missing.status = 400;
        throw missing;
      }
      text = next;
    }
  }

  var check = basicCheck(text);
  if (!check.ok) {
    throw fail("配置语法错误：" + check.message, 422);
  }

  await fs.promises.writeFile(NGINX_C, text, "utf8");
  try {
    await history.recordWrite("main", path.basename(NGINX_C), original, text, "performance");
  } catch (e) {
    console.error("记录性能修改历史失败", e && e.message ? e.message : e);
  }
  return performance();
}

/* ------------------------------ 对外方法 ------------------------------ */

async function status() {
  const version = await getVersion();
  const found = await readPid();
  if (!found) return { running: false, pid: null, version: version };
  if (!isAlive(found.pid)) return { running: false, pid: null, version: version };
  return { running: true, pid: found.pid, version: version };
}

async function start() {
  const current = await status();
  if (current.running) {
    throw fail('Nginx 已在运行（PID ' + current.pid + '）', 409);
  }

  if (!fs.existsSync(NGINX)) {
    throw fail('找不到 nginx 可执行文件：' + NGINX);
  }
  if (!fs.existsSync(NGINX_C)) {
    throw fail('找不到主配置文件：' + NGINX_C);
  }

  // 运行目录与日志目录是 pid 文件的前提
  await fs.promises.mkdir(NGINX_P, { recursive: true });
  await fs.promises.mkdir(path.join(NGINX_P, 'logs'), { recursive: true });

  await run(['-p', prefixArg(NGINX_P), '-c', NGINX_C]);

  const started = await pollUntil(async function () {
    return (await status()).running;
  }, 3000);

  if (!started) {
    throw fail('启动命令已执行，但未检测到 Nginx 进程，请检查 logs/error.log');
  }

  const after = await status();
  return { ok: true, pid: after.pid };
}

async function stop() {
  const current = await status();
  if (!current.running) {
    throw fail('Nginx 未运行', 409);
  }

  // 强制停止（SIGTERM），不等待活跃请求
  await run(['-p', prefixArg(NGINX_P), '-c', NGINX_C, '-s', 'stop']);

  let stopped = await pollUntil(async function () {
    return !(await status()).running;
  }, 3000);

  // 仍未退出则直接 SIGKILL
  if (!stopped && current.pid) {
    try {
      process.kill(current.pid, 'SIGKILL');
    } catch (e) {}
    stopped = await pollUntil(async function () {
      return !(await status()).running;
    }, 2000);
  }

  if (!stopped) {
    throw fail('Nginx 进程无法终止（PID ' + current.pid + '），请检查 logs/error.log');
  }

  // 进程已退出，清理可能残留的 pid 文件，避免下次误判为运行中
  const files = pidFiles();
  for (let i = 0; i < files.length; i++) {
    try {
      await fs.promises.unlink(files[i]);
    } catch (e) {}
  }

  return { ok: true };
}

async function reload() {
  const current = await status();
  if (!current.running) {
    throw fail('Nginx 未运行', 409);
  }

  await run(['-p', prefixArg(NGINX_P), '-c', NGINX_C, '-s', 'reload']);
  return { ok: true };
}

async function reopenLogs() {
  try {
    const current = await status();
    if (!current.running) return { ok: false, skipped: true };
    process.kill(current.pid, 'SIGUSR1');
    return { ok: true };
  } catch (e) {
    return { ok: false, message: e && e.message ? e.message : String(e) };
  }
}

module.exports = {
  status: status,
  reopenLogs: reopenLogs,
  start: start,
  stop: stop,
  reload: reload,
  load: load,
  performance: performance,
  updatePerformance: updatePerformance,
  canTest: canTest,
  basicCheck: basicCheck,
  testConfig: testConfig,
};
