/**
 * 配置历史版本记录
 *
 * 每次成功修改配置后把内容快照写入 NGINX_P/history 下：
 *   history/main/<id>.json
 *   history/files/<name>/<id>.json
 *
 * 每个目标保留最近 MAX_VERSIONS 个版本，用于查看与回滚。
 */
var fs = require('fs');
var path = require('path');
var config = require('../config');

var HISTORY_DIR = path.join(config.NGINX_P, 'history');
var MAX_VERSIONS = 30;

function isSafeName(name) {
  return !!name && /^[A-Za-z0-9_][A-Za-z0-9._-]*$/.test(name) && name.indexOf('..') === -1;
}

function targetDir(kind, name) {
  if (kind === 'main') return path.join(HISTORY_DIR, 'main');
  if (kind === 'file') {
    if (!isSafeName(name)) {
      var err = new Error('非法的历史记录目标：' + name);
      err.status = 400;
      throw err;
    }
    return path.join(HISTORY_DIR, 'files', name);
  }
  var bad = new Error('非法的历史记录类型：' + kind);
  bad.status = 400;
  throw bad;
}

function newId() {
  var now = new Date();
  var pad = function (n, w) {
    return String(n).padStart(w || 2, '0');
  };
  var stamp =
    now.getFullYear() +
    pad(now.getMonth() + 1) +
    pad(now.getDate()) +
    pad(now.getHours()) +
    pad(now.getMinutes()) +
    pad(now.getSeconds()) +
    pad(now.getMilliseconds(), 3);
  return stamp + '-' + Math.random().toString(36).slice(2, 8);
}

function toMeta(record) {
  return {
    id: record.id,
    kind: record.kind,
    name: record.name,
    action: record.action,
    createdAt: record.createdAt,
    size: record.size,
  };
}

async function prune(dir) {
  var names;
  try {
    names = (await fs.promises.readdir(dir)).filter(function (n) {
      return /\.json$/i.test(n);
    });
  } catch (e) {
    return;
  }
  if (names.length <= MAX_VERSIONS) return;
  // 文件名以时间戳开头，直接按名称升序删除最旧记录
  names.sort();
  var remove = names.slice(0, names.length - MAX_VERSIONS);
  await Promise.all(
    remove.map(function (n) {
      return fs.promises.unlink(path.join(dir, n)).catch(function () {});
    })
  );
}

async function record(kind, name, content, action) {
  var dir = targetDir(kind, name);
  await fs.promises.mkdir(dir, { recursive: true });
  var id = newId();
  var text = String(content == null ? '' : content);
  var data = {
    id: id,
    kind: kind,
    name: kind === 'main' ? name || 'nginx.conf' : name,
    action: action || 'update',
    createdAt: new Date().toISOString(),
    size: Buffer.byteLength(text, 'utf8'),
    content: text,
  };
  await fs.promises.writeFile(
    path.join(dir, id + '.json'),
    JSON.stringify(data, null, 2),
    'utf8'
  );
  await prune(dir);
  return toMeta(data);
}

/**
 * 一次写入成功后登记历史：
 * - 首次写入前若已有旧内容，先补记一条 initial，保证第一次修改也能回退到修改前
 * - 再记录本次写入后的内容
 * - before/after 相同则不重复记录
 */
async function recordWrite(kind, name, before, after, action) {
  var beforeText = before == null ? null : String(before);
  var afterText = after == null ? null : String(after);
  if (beforeText !== null && afterText !== null && beforeText === afterText) {
    return null;
  }
  if (beforeText !== null) {
    var existing = await list(kind, name);
    if (!existing.length) {
      await record(kind, name, beforeText, 'initial');
    }
  }
  return record(
    kind,
    name,
    afterText === null ? '' : afterText,
    action || (beforeText === null ? 'create' : 'update')
  );
}

async function recordDelete(kind, name, content) {
  if (content == null) return null;
  return record(kind, name, content, 'delete');
}

async function list(kind, name) {
  var dir = targetDir(kind, name);
  var names;
  try {
    names = (await fs.promises.readdir(dir)).filter(function (n) {
      return /\.json$/i.test(n);
    });
  } catch (e) {
    if (e.code === 'ENOENT') return [];
    throw e;
  }
  var items = [];
  for (var i = 0; i < names.length; i++) {
    try {
      var parsed = JSON.parse(await fs.promises.readFile(path.join(dir, names[i]), 'utf8'));
      if (parsed && parsed.id) items.push(toMeta(parsed));
    } catch (e) {
      /* 跳过损坏的记录文件 */
    }
  }
  items.sort(function (a, b) {
    if (a.createdAt !== b.createdAt) return a.createdAt < b.createdAt ? 1 : -1;
    return a.id < b.id ? 1 : -1;
  });
  return items;
}

async function get(kind, name, id) {
  var safeId = String(id || '');
  if (!/^[A-Za-z0-9_-]+$/.test(safeId)) {
    var err = new Error('非法的历史记录 ID');
    err.status = 400;
    throw err;
  }
  var dir = targetDir(kind, name);
  var file = path.join(dir, safeId + '.json');
  try {
    var record = JSON.parse(await fs.promises.readFile(file, 'utf8'));
    if (!record || record.kind !== kind) {
      var mismatch = new Error('历史记录不存在：' + safeId);
      mismatch.status = 404;
      throw mismatch;
    }
    if (kind === 'file' && record.name !== name) {
      var wrong = new Error('历史记录不属于该配置文件：' + name);
      wrong.status = 404;
      throw wrong;
    }
    return record;
  } catch (e) {
    if (e.code === 'ENOENT') {
      var missing = new Error('历史记录不存在：' + safeId);
      missing.status = 404;
      throw missing;
    }
    throw e;
  }
}

module.exports = {
  HISTORY_DIR: HISTORY_DIR,
  MAX_VERSIONS: MAX_VERSIONS,
  record: record,
  recordWrite: recordWrite,
  recordDelete: recordDelete,
  list: list,
  get: get,
};
