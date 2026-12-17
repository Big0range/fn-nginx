var fs = require('fs');
var path = require('path');
var sites = require('./sites');
var config = require('../config');

var CHUNK_SIZE = 64 * 1024; // 64KB，每次向前读取的块大小
var MAX_LINES = 5000; // 单次最多返回行数，防止一次读取过多

/**
 * 从文件末尾反向分块读取，只取最后 maxLines 行。
 * 不把整个文件读入内存，适合可能非常大的日志。
 * 返回 { lines, totalLines, truncated }：
 *   lines     —— 末尾的若干行（数组）
 *   totalLines—— 文件总行数
 *   truncated —— 是否因为超过 maxLines 而截断了前面的内容
 */
function readTail(file, maxLines) {
  maxLines = Math.max(1, Math.min(MAX_LINES, parseInt(maxLines, 10) || 200));

  return new Promise(function (resolve, reject) {
    var fd;
    try {
      fd = fs.openSync(file, 'r');
    } catch (e) {
      if (e.code === 'ENOENT') {
        resolve({ lines: [], totalLines: 0, truncated: false, exists: false });
        return;
      }
      reject(e);
      return;
    }

    try {
      var size = fs.fstatSync(fd).size;
      if (size === 0) {
        resolve({ lines: [], totalLines: 0, truncated: false, exists: true });
        return;
      }

      var position = size;
      var chunks = [];
      var newlineCount = 0;
      // 多读一行用于判断是否还有更早内容
      var wanted = maxLines + 1;

      while (position > 0 && newlineCount < wanted) {
        var readLen = Math.min(CHUNK_SIZE, position);
        position -= readLen;
        var buf = Buffer.allocUnsafe(readLen);
        var bytesRead = fs.readSync(fd, buf, 0, readLen, position);
        var part = buf.slice(0, bytesRead);
        chunks.unshift(part);
        for (var i = 0; i < part.length; i++) {
          if (part[i] === 0x0a) newlineCount++; // '\n'
        }
      }

      var text = Buffer.concat(chunks).toString('utf8');
      var all = text.split('\n');
      // 末尾换行产生的空串去掉
      if (all.length && all[all.length - 1] === '') all.pop();

      var truncated = position > 0;
      // 若没读到文件开头，第一个元素是被切断的半行，丢弃
      if (truncated && all.length) all.shift();

      var totalLines = truncated ? null : all.length;
      var lines = all.length > maxLines ? all.slice(-maxLines) : all;

      resolve({
        lines: lines,
        totalLines: totalLines,
        truncated: truncated,
        exists: true,
      });
    } catch (err) {
      reject(err);
    } finally {
      fs.closeSync(fd);
    }
  });
}

function listSources() {
  return sites.getLogSources().map(function (s) {
    return { key: s.key, label: s.label };
  });
}

function badRequest(message) {
  var err = new Error(message);
  err.status = 400;
  return err;
}

/**
 * 解析用户手动指定的日志路径（source 形如 path:<路径>）：
 *  - 绝对路径直接使用；相对路径相对于 nginx 运行目录（-p）解析
 *  - 仅允许读取日志类文件（.log 或路径/文件名包含 log），避免任意文件读取
 */
function resolveCustomPath(raw) {
  var value = String(raw || '').trim();
  if (!value) throw badRequest('请输入日志文件路径');
  if (value.indexOf('\0') !== -1) throw badRequest('非法的日志文件路径');
  var file = path.isAbsolute(value)
    ? path.normalize(value)
    : path.resolve(config.NGINX_P, value);
  if (!/\.log$/i.test(file) && !/log/i.test(file)) {
    throw badRequest('仅支持读取日志文件（.log 或以 log 命名的路径/文件）');
  }
  return file;
}

function resolveFile(source) {
  var wanted = String(source || 'error');
  if (wanted.indexOf('path:') === 0) {
    return { file: resolveCustomPath(wanted.slice(5)), key: wanted };
  }

  var sources = sites.getLogSources();
  var found = null;
  for (var i = 0; i < sources.length; i++) {
    if (sources[i].key === wanted) {
      found = sources[i];
      break;
    }
  }
  if (!found) {
    for (var j = 0; j < sources.length; j++) {
      if (sources[j].key === 'error') {
        found = sources[j];
        break;
      }
    }
  }
  if (!found) found = sources[0];
  return { file: found.file, key: found.key };
}

module.exports = {
  readTail: readTail,
  resolveFile: resolveFile,
  listSources: listSources,
  MAX_LINES: MAX_LINES,
};
