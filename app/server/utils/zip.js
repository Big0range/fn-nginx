/**
 * 极简 ZIP 读写（无第三方依赖）
 * - 写入：deflate 压缩（zlib.deflateRawSync），体积不变大时回退为 store
 * - 读取：支持 store(0) 与 deflate(8)，用于配置备份导入
 */
var zlib = require('zlib');

var CRC_TABLE = (function () {
  var table = new Array(256);
  for (var n = 0; n < 256; n++) {
    var c = n;
    for (var k = 0; k < 8; k++) {
      c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    }
    table[n] = c >>> 0;
  }
  return table;
})();

function crc32(buf) {
  var crc = 0xffffffff;
  for (var i = 0; i < buf.length; i++) {
    crc = CRC_TABLE[(crc ^ buf[i]) & 0xff] ^ (crc >>> 8);
  }
  return (crc ^ 0xffffffff) >>> 0;
}

function dosDateTime(date) {
  var year = Math.max(1980, date.getFullYear());
  return {
    time: ((date.getHours() << 11) | (date.getMinutes() << 5) | (date.getSeconds() >> 1)) & 0xffff,
    date: (((year - 1980) << 9) | ((date.getMonth() + 1) << 5) | date.getDate()) & 0xffff,
  };
}

/**
 * 生成 ZIP Buffer
 * @param {Array<{name: string, data: Buffer|string}>} entries
 */
function createZip(entries) {
  var list = entries || [];
  var dt = dosDateTime(new Date());
  var localChunks = [];
  var centralChunks = [];
  var offset = 0;

  list.forEach(function (entry) {
    var nameBuf = Buffer.from(String(entry.name || ''), 'utf8');
    var raw = Buffer.isBuffer(entry.data) ? entry.data : Buffer.from(String(entry.data == null ? '' : entry.data), 'utf8');
    var crc = crc32(raw);
    var deflated = zlib.deflateRawSync(raw);
    var useDeflate = deflated.length < raw.length;
    var data = useDeflate ? deflated : raw;
    var method = useDeflate ? 8 : 0;

    var local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0);
    local.writeUInt16LE(20, 4);
    local.writeUInt16LE(0x0800, 6); // UTF-8 文件名
    local.writeUInt16LE(method, 8);
    local.writeUInt16LE(dt.time, 10);
    local.writeUInt16LE(dt.date, 12);
    local.writeUInt32LE(crc, 14);
    local.writeUInt32LE(data.length, 18);
    local.writeUInt32LE(raw.length, 22);
    local.writeUInt16LE(nameBuf.length, 26);
    local.writeUInt16LE(0, 28);

    localChunks.push(local, nameBuf, data);

    var central = Buffer.alloc(46);
    central.writeUInt32LE(0x02014b50, 0);
    central.writeUInt16LE(20, 4);
    central.writeUInt16LE(20, 6);
    central.writeUInt16LE(0x0800, 8);
    central.writeUInt16LE(method, 10);
    central.writeUInt16LE(dt.time, 12);
    central.writeUInt16LE(dt.date, 14);
    central.writeUInt32LE(crc, 16);
    central.writeUInt32LE(data.length, 20);
    central.writeUInt32LE(raw.length, 24);
    central.writeUInt16LE(nameBuf.length, 28);
    central.writeUInt16LE(0, 30);
    central.writeUInt16LE(0, 32);
    central.writeUInt16LE(0, 34);
    central.writeUInt16LE(0, 36);
    central.writeUInt32LE(0, 38);
    central.writeUInt32LE(offset, 42);

    centralChunks.push(central, nameBuf);
    offset += local.length + nameBuf.length + data.length;
  });

  var centralBuf = Buffer.concat(centralChunks);
  var eocd = Buffer.alloc(22);
  eocd.writeUInt32LE(0x06054b50, 0);
  eocd.writeUInt16LE(0, 4);
  eocd.writeUInt16LE(0, 6);
  eocd.writeUInt16LE(list.length, 8);
  eocd.writeUInt16LE(list.length, 10);
  eocd.writeUInt32LE(centralBuf.length, 12);
  eocd.writeUInt32LE(offset, 16);
  eocd.writeUInt16LE(0, 20);

  return Buffer.concat([Buffer.concat(localChunks), centralBuf, eocd]);
}

/**
 * 解析 ZIP Buffer，返回 [{ name, data: Buffer }]
 * 限制解压后总大小，避免压缩炸弹
 */
function readZip(buf) {
  if (!Buffer.isBuffer(buf) || buf.length < 22) throw new Error('不是有效的 ZIP 文件');

  var eocd = -1;
  var minPos = Math.max(0, buf.length - 65557);
  for (var i = buf.length - 22; i >= minPos; i--) {
    if (buf.readUInt32LE(i) === 0x06054b50) {
      eocd = i;
      break;
    }
  }
  if (eocd < 0) throw new Error('不是有效的 ZIP 文件');

  var total = buf.readUInt16LE(eocd + 10);
  var cdSize = buf.readUInt32LE(eocd + 12);
  var cdOffset = buf.readUInt32LE(eocd + 16);
  if (cdOffset + cdSize > buf.length) throw new Error('ZIP 目录损坏');

  var entries = [];
  var pos = cdOffset;
  var totalOut = 0;

  for (var n = 0; n < total; n++) {
    if (pos + 46 > buf.length || buf.readUInt32LE(pos) !== 0x02014b50) {
      throw new Error('ZIP 目录损坏');
    }
    var method = buf.readUInt16LE(pos + 10);
    var crc = buf.readUInt32LE(pos + 16);
    var compSize = buf.readUInt32LE(pos + 20);
    var nameLen = buf.readUInt16LE(pos + 28);
    var extraLen = buf.readUInt16LE(pos + 30);
    var commentLen = buf.readUInt16LE(pos + 32);
    var localOffset = buf.readUInt32LE(pos + 42);
    if (pos + 46 + nameLen > buf.length) throw new Error('ZIP 目录损坏');
    var name = buf.slice(pos + 46, pos + 46 + nameLen).toString('utf8');
    pos += 46 + nameLen + extraLen + commentLen;

    if (localOffset + 30 > buf.length || buf.readUInt32LE(localOffset) !== 0x04034b50) {
      throw new Error('ZIP 文件头损坏');
    }
    var lNameLen = buf.readUInt16LE(localOffset + 26);
    var lExtraLen = buf.readUInt16LE(localOffset + 28);
    var dataStart = localOffset + 30 + lNameLen + lExtraLen;
    if (dataStart + compSize > buf.length) throw new Error('ZIP 数据损坏');

    var comp = buf.slice(dataStart, dataStart + compSize);
    var data;
    if (method === 0) data = Buffer.from(comp);
    else if (method === 8) data = zlib.inflateRawSync(comp);
    else throw new Error('不支持的 ZIP 压缩方式：' + method);

    if (data.length > 5 * 1024 * 1024) throw new Error('备份内单个文件过大');
    totalOut += data.length;
    if (totalOut > 20 * 1024 * 1024) throw new Error('备份文件解压后过大');
    if (crc32(data) !== crc) throw new Error('ZIP 校验失败：' + name);

    entries.push({ name: name, data: data });
  }

  return entries;
}

module.exports = {
  createZip: createZip,
  readZip: readZip,
};
