/**
 * Nginx 配置解析：站点 / 端口总览与日志文件发现
 *
 * 只做轻量词法扫描，不追求完整的 nginx 语义，覆盖 server / listen /
 * server_name / root / proxy_pass / access_log 等常用指令即可。
 */
var fs = require('fs');
var path = require('path');
var config = require('../config');

/* ------------------------------ 配置扫描 ------------------------------ */

// 面板保留配置：随包提供、不出现在配置列表中，也不允许通过配置接口读写或删除
var RESERVED_CONFIGS = ['stub_status.conf'];

function isReservedConfig(name) {
  return RESERVED_CONFIGS.indexOf(String(name || '').toLowerCase()) !== -1;
}

function tokenize(text) {
  var tokens = [];
  var i = 0;
  var line = 1;
  var len = text.length;

  while (i < len) {
    var ch = text[i];

    if (ch === '\n') {
      line++;
      i++;
      continue;
    }
    if (/\s/.test(ch)) {
      i++;
      continue;
    }
    if (ch === '#') {
      while (i < len && text[i] !== '\n') i++;
      continue;
    }
    if (ch === '{' || ch === '}' || ch === ';') {
      tokens.push({ type: ch, value: ch, line: line });
      i++;
      continue;
    }
    if (ch === '"' || ch === "'") {
      var quote = ch;
      var startLine = line;
      var value = '';
      i++;
      while (i < len && text[i] !== quote) {
        if (text[i] === '\\' && i + 1 < len) {
          value += text[i + 1];
          i += 2;
          continue;
        }
        if (text[i] === '\n') line++;
        value += text[i];
        i++;
      }
      if (i < len) i++; // 跳过闭合引号
      tokens.push({ type: 'word', value: value, line: startLine });
      continue;
    }

    var start = i;
    while (i < len && !/[\s{};#]/.test(text[i])) i++;
    tokens.push({ type: 'word', value: text.slice(start, i), line: line });
  }

  return tokens;
}

/** 把配置文本解析成 { children: [ directive | block ] } 树 */
function parseConfig(text) {
  var tokens = tokenize(String(text || ''));
  var root = { children: [] };
  var stack = [root];
  var i = 0;

  while (i < tokens.length) {
    var words = [];
    var startLine = tokens[i].line;

    while (i < tokens.length) {
      var t = tokens[i++];
      if (t.type === ';') {
        if (words.length) {
          stack[stack.length - 1].children.push({
            name: words[0],
            args: words.slice(1),
            line: startLine,
          });
        }
        break;
      }
      if (t.type === '{') {
        var node = {
          name: words[0] || '',
          args: words.slice(1),
          line: startLine,
          children: [],
        };
        stack[stack.length - 1].children.push(node);
        stack.push(node);
        break;
      }
      if (t.type === '}') {
        if (words.length) {
          stack[stack.length - 1].children.push({
            name: words[0],
            args: words.slice(1),
            line: startLine,
          });
        }
        if (stack.length > 1) stack.pop();
        break;
      }
      words.push(t.value);
    }
  }

  return root;
}

function isConfFile(name) {
  return name.charAt(0) !== '.' && /\.conf$/i.test(name);
}

var MAX_CONFIG_FILES = 200;

function hasGlob(pattern) {
  return /[*?]/.test(pattern);
}

function globSegmentRegExp(part) {
  var out = '^';
  for (var i = 0; i < part.length; i++) {
    var ch = part[i];
    if (ch === '*') out += '[^\\\\/]*';
    else if (ch === '?') out += '[^\\\\/]';
    else if (/[.*+?^${}()|[\]\\]/.test(ch)) out += '\\' + ch;
    else out += ch;
  }
  return new RegExp(out + '$');
}

/** 展开含 * / ? 的路径模式，只返回存在的文件 */
function expandGlob(pattern) {
  var normalized = path.normalize(pattern);
  var root = path.parse(normalized).root;
  var rest = normalized.slice(root.length);
  var segments = rest.split(/[\\/]+/).filter(Boolean);
  var candidates = [root];

  for (var i = 0; i < segments.length; i++) {
    var seg = segments[i];
    var next = [];
    if (!hasGlob(seg)) {
      for (var a = 0; a < candidates.length; a++) {
        var joined = path.join(candidates[a], seg);
        if (fs.existsSync(joined)) next.push(joined);
      }
    } else {
      var re = globSegmentRegExp(seg);
      for (var b = 0; b < candidates.length; b++) {
        var entries;
        try {
          entries = fs.readdirSync(candidates[b], { withFileTypes: true });
        } catch (e) {
          continue;
        }
        entries.forEach(function (ent) {
          if (re.test(ent.name)) next.push(path.join(candidates[b], ent.name));
        });
      }
    }
    candidates = next;
    if (!candidates.length) break;
  }

  var files = [];
  candidates.forEach(function (file) {
    try {
      if (fs.statSync(file).isFile()) files.push(file);
    } catch (e) {}
  });
  files.sort();
  return files;
}

function readConfigFiles(options) {
  options = options || {};
  var out = [];
  var seen = {};
  var includeBase = path.dirname(config.NGINX_C);

  function addFile(absPath, displayName, kind) {
    var abs = path.resolve(absPath);
    if (seen[abs]) return;
    seen[abs] = true;
    if (out.length >= MAX_CONFIG_FILES) return;
    var content;
    try {
      content = fs.readFileSync(abs, 'utf8');
    } catch (e) {
      return;
    }
    out.push({
      file: displayName || path.basename(abs),
      kind: kind || 'file',
      content: content,
    });
    if (options.followIncludes) scanIncludes(content);
  }

  // include 的相对路径相对于 nginx 配置目录解析
  function scanIncludes(content) {
    var tree = parseConfig(content);
    walk(tree, function (node) {
      if (node.children || node.name !== 'include') return;
      if (!node.args || !node.args.length) return;
      var raw = String(node.args[0] || '').trim();
      if (!raw || /\$/.test(raw)) return;
      var full = path.isAbsolute(raw) ? raw : path.resolve(includeBase, raw);
      var files;
      if (hasGlob(full)) files = expandGlob(full);
      else files = fs.existsSync(full) ? [full] : [];
      files.forEach(function (file) {
        addFile(file, path.basename(file), 'file');
      });
    });
  }

  addFile(config.NGINX_C, path.basename(config.NGINX_C), 'main');

  var names = [];
  try {
    names = fs.readdirSync(config.NGINX_D).filter(isConfFile).sort();
  } catch (e) {}
  names.forEach(function (name) {
    addFile(path.join(config.NGINX_D, name), name, 'file');
  });
  return out;
}

function walk(node, fn) {
  (node.children || []).forEach(function (child) {
    fn(child);
    if (child.children) walk(child, fn);
  });
}

/* ------------------------------ 站点解析 ------------------------------ */

function parseListen(arg, extraArgs) {
  var raw = String(arg || '');
  var ssl = (extraArgs || []).some(function (a) {
    return String(a).toLowerCase() === 'ssl';
  });
  if (/^unix:/i.test(raw)) {
    return { raw: raw, address: 'unix', port: null, ssl: ssl, label: raw };
  }

  var port = null;
  var host = raw;
  var hit = raw.match(/:(\d+)$/);
  if (hit) {
    port = Number(hit[1]);
    host = raw.slice(0, hit.index) || '*';
  } else if (/^\d+$/.test(raw)) {
    port = Number(raw);
    host = '*';
  } else {
    port = 80;
    host = raw;
  }

  return {
    raw: raw,
    address: host,
    port: port,
    ssl: ssl,
    label: raw + (ssl ? ' ssl' : ''),
  };
}

function directChild(server, name) {
  var list = server.children || [];
  for (var i = 0; i < list.length; i++) {
    if (list[i].name === name && !list[i].children) return list[i];
  }
  return null;
}

function findFirst(node, name, acc) {
  walk(node, function (child) {
    if (child.name === name && !child.children && child.args && child.args.length) {
      acc.push(child.args.join(' '));
    }
  });
}

function extractSite(server, fileInfo) {
  var listens = [];
  var serverNames = [];
  var root = '';
  var sslCert = '';

  (server.children || []).forEach(function (child) {
    if (child.children) return;
    var args = child.args || [];
    if (child.name === 'listen' && args.length) {
      listens.push(parseListen(args[0], args.slice(1)));
    } else if (child.name === 'server_name' && args.length) {
      args.forEach(function (n) {
        if (serverNames.indexOf(n) === -1) serverNames.push(n);
      });
    } else if (child.name === 'root' && args.length && !root) {
      root = args[0];
    } else if (child.name === 'ssl_certificate' && args.length && !sslCert) {
      sslCert = args[0];
    }
  });

  if (!listens.length) {
    listens.push({ raw: '80', address: '*', port: 80, ssl: false, label: '80（默认）', isDefault: true });
  }
  if (!serverNames.length) serverNames.push('_');

  var proxyPasses = [];
  findFirst(server, 'proxy_pass', proxyPasses);

  var ssl = listens.some(function (l) {
    return l.ssl;
  }) || !!sslCert;

  return {
    id: fileInfo.file + ':' + server.line,
    file: fileInfo.file,
    kind: fileInfo.kind,
    line: server.line,
    listens: listens,
    serverNames: serverNames,
    root: root,
    proxyPasses: proxyPasses,
    ssl: ssl,
  };
}

function getOverview() {
  var sites = [];
  var files = readConfigFiles();

  files.forEach(function (fileInfo) {
    if (isReservedConfig(fileInfo.file)) return;
    var tree = parseConfig(fileInfo.content);
    // server 块可能在 conf.d 顶层（被 http include），也可能直接写在 nginx.conf 的 http 里
    walk(tree, function (node) {
      if (node.name === 'server' && node.children) {
        sites.push(extractSite(node, fileInfo));
      }
    });
  });

  sites.sort(function (a, b) {
    var pa = a.listens[0] && a.listens[0].port != null ? a.listens[0].port : 0;
    var pb = b.listens[0] && b.listens[0].port != null ? b.listens[0].port : 0;
    if (pa !== pb) return pa - pb;
    return a.serverNames[0].localeCompare(b.serverNames[0]);
  });

  // 同一端口 + 同一 server_name 出现在多个 server 块中视为冲突
  var map = {};
  sites.forEach(function (site) {
    site.serverNames.forEach(function (name) {
      site.listens.forEach(function (listen) {
        if (listen.port == null) return;
        var key = listen.port + '|' + String(name).toLowerCase();
        if (!map[key]) {
          map[key] = { port: listen.port, serverName: name, sites: [] };
        }
        map[key].sites.push({ file: site.file, kind: site.kind, line: site.line });
      });
    });
  });

  var conflicts = [];
  Object.keys(map).forEach(function (key) {
    var item = map[key];
    var uniq = {};
    item.sites.forEach(function (s) {
      uniq[s.file + ':' + s.line] = s;
    });
    var distinct = Object.keys(uniq).map(function (k) {
      return uniq[k];
    });
    if (distinct.length > 1) {
      conflicts.push({
        port: item.port,
        serverName: item.serverName,
        sites: distinct,
        files: distinct.map(function (s) {
          return s.file;
        }),
      });
    }
  });

  return { sites: sites, conflicts: conflicts };
}

/* ------------------------------ 日志来源发现 ------------------------------ */

function toPosixRelative(file) {
  var rel = path.relative(config.NGINX_P, file);
  if (!rel || rel.indexOf('..') === 0) return file.replace(/\\/g, '/');
  return rel.split(path.sep).join('/');
}

// 解析日志路径：含 $变量 时把变量替换为 * 后按通配符匹配实际存在的文件
function resolveLogPath(raw) {
  var value = String(raw || '').trim();
  var pattern = value.replace(/\$\{[^}]+\}|\$[A-Za-z0-9_]+/g, '*');
  var full = path.isAbsolute(pattern) ? pattern : path.resolve(config.NGINX_P, pattern);
  if (hasGlob(full)) return expandGlob(full);
  return [path.normalize(full)];
}

function getLogSources() {
  var sources = [
    { key: 'error', label: 'Nginx 错误日志', file: config.LOGS.error, kind: 'default' },
    { key: 'access', label: 'Nginx 访问日志', file: config.LOGS.access, kind: 'default' },
  ];
  var seen = {};
  seen[path.resolve(sources[0].file)] = true;
  seen[path.resolve(sources[1].file)] = true;

  readConfigFiles({ followIncludes: true }).forEach(function (fileInfo) {
    var tree = parseConfig(fileInfo.content);
    walk(tree, function (node) {
      if (node.children) return;
      var name = node.name;
      if (name !== 'access_log' && name !== 'error_log') return;
      var raw = node.args && node.args[0];
      if (!raw || raw === 'off' || /^syslog:/i.test(raw)) return;
      if (raw === 'stderr' || raw === '/dev/stderr' || raw === '/dev/stdout' || raw === '/dev/null') return;

      var kind = name === 'access_log' ? 'access' : 'error';
      var kindLabel = kind === 'access' ? '访问日志' : '错误日志';
      resolveLogPath(raw).forEach(function (resolved) {
        var abs = path.resolve(resolved);
        if (seen[abs]) return;
        seen[abs] = true;

        var rel = toPosixRelative(abs);
        sources.push({
          key: kind + ':' + rel,
          label: rel + ' · ' + kindLabel,
          file: abs,
          kind: kind,
        });
      });
    });
  });

  return sources;
}

module.exports = {
  parseConfig: parseConfig,
  parseListen: parseListen,
  readConfigFiles: readConfigFiles,
  isReservedConfig: isReservedConfig,
  getOverview: getOverview,
  getLogSources: getLogSources,
};
