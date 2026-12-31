/**
 * 账号密码认证（无需数据库，凭证存本地 JSON 文件）。
 *
 * 凭证文件：AUTH_FILE（默认 <DATA_DIR>/auth.json）
 *   首次启动自动初始化为默认账号 admin / 123456（PBKDF2 加盐哈希，不存明文），
 *   登录后可在面板中修改账号与密码。
 *   会话使用内存令牌（Map），token 为随机 32 字节 hex，有效期 7 天。
 */
var fs = require('fs');
var path = require('path');
var crypto = require('crypto');
var config = require('../config');

var AUTH_FILE = process.env.AUTH_FILE
  ? path.resolve(process.env.AUTH_FILE)
  : path.join(config.DATA_DIR, 'auth.json');

var DEFAULT_USERNAME = 'admin';
var DEFAULT_PASSWORD = '123456';

var PBKDF2_ITERATIONS = 120000;
var PBKDF2_KEYLEN = 64;
var PBKDF2_DIGEST = 'sha512';

var SESSION_TTL = 7 * 24 * 60 * 60 * 1000;

// 登录失败限流：同一来源 10 分钟内连续失败 8 次，锁定 60 秒
var MAX_LOGIN_FAILS = 8;
var FAIL_WINDOW = 10 * 60 * 1000;
var LOCK_DURATION = 60 * 1000;

// 内存会话表：token -> { username, createdAt, expiresAt }
var sessions = new Map();
// 登录失败记录：key -> { count, firstAt, lockedUntil }
var loginFails = new Map();

function fail(message, status) {
  var err = new Error(message);
  err.status = status || 400;
  return err;
}

function hashPassword(password, salt) {
  return crypto
    .pbkdf2Sync(String(password), salt, PBKDF2_ITERATIONS, PBKDF2_KEYLEN, PBKDF2_DIGEST)
    .toString('hex');
}

function hashBuffer(record) {
  try {
    return Buffer.from(String(record.hash || ''), 'hex');
  } catch (e) {
    return Buffer.alloc(0);
  }
}

function verifyHash(password, record) {
  var expected = hashBuffer(record);
  if (!expected.length) return false;
  var actual = Buffer.from(hashPassword(password, record.salt), 'hex');
  if (actual.length !== expected.length) return false;
  return crypto.timingSafeEqual(actual, expected);
}

function isUsingDefault(record) {
  if (typeof record.usingDefault === 'boolean') return record.usingDefault;
  // 兼容旧凭证文件：没有标记时按默认密码比对
  return verifyHash(DEFAULT_PASSWORD, record);
}

function readAuth() {
  try {
    var raw = fs.readFileSync(AUTH_FILE, 'utf8');
    var data = JSON.parse(raw);
    if (
      data &&
      typeof data.username === 'string' &&
      data.username &&
      typeof data.salt === 'string' &&
      data.salt &&
      typeof data.hash === 'string' &&
      data.hash
    ) {
      return data;
    }
  } catch (e) {
    if (e && e.code !== 'ENOENT') {
      console.error('读取账号凭证失败，将重新初始化：', e.message || e);
    }
  }
  return null;
}

function writeAuth(record) {
  var dir = path.dirname(AUTH_FILE);
  fs.mkdirSync(dir, { recursive: true });
  // 先写临时文件再原子替换，避免写入中断损坏凭证
  var tmp = AUTH_FILE + '.tmp';
  fs.writeFileSync(tmp, JSON.stringify(record, null, 2), { encoding: 'utf8', mode: 0o600 });
  fs.renameSync(tmp, AUTH_FILE);
  try {
    fs.chmodSync(AUTH_FILE, 0o600);
  } catch (e) {
    /* Windows 等平台忽略权限设置 */
  }
}

function buildRecord(username, password, usingDefault) {
  var salt = crypto.randomBytes(16).toString('hex');
  return {
    username: username,
    salt: salt,
    hash: hashPassword(password, salt),
    usingDefault: !!usingDefault,
    updatedAt: new Date().toISOString(),
  };
}

/** 凭证文件不存在时自动初始化为 admin / 123456 */
function ensureInitialized() {
  var record = readAuth();
  if (record) return record;
  record = buildRecord(DEFAULT_USERNAME, DEFAULT_PASSWORD, true);
  writeAuth(record);
  return record;
}

function newToken() {
  return crypto.randomBytes(32).toString('hex');
}

function pruneSessions() {
  var now = Date.now();
  sessions.forEach(function (session, token) {
    if (!session || session.expiresAt <= now) sessions.delete(token);
  });
}

function pruneLoginFails() {
  var now = Date.now();
  loginFails.forEach(function (entry, key) {
    if (!entry) {
      loginFails.delete(key);
      return;
    }
    if (entry.lockedUntil && entry.lockedUntil > now) return;
    if (now - entry.firstAt > FAIL_WINDOW) loginFails.delete(key);
  });
}

function checkThrottle(key) {
  pruneLoginFails();
  var entry = loginFails.get(key);
  if (!entry) return;
  if (entry.lockedUntil && entry.lockedUntil > Date.now()) {
    var wait = Math.ceil((entry.lockedUntil - Date.now()) / 1000);
    throw fail('登录失败次数过多，请 ' + wait + ' 秒后再试', 429);
  }
}

function recordLoginFail(key) {
  var now = Date.now();
  var entry = loginFails.get(key);
  if (!entry || now - entry.firstAt > FAIL_WINDOW) {
    entry = { count: 0, firstAt: now, lockedUntil: 0 };
  }
  entry.count += 1;
  if (entry.count >= MAX_LOGIN_FAILS) {
    entry.lockedUntil = now + LOCK_DURATION;
    entry.count = 0;
    entry.firstAt = now;
  }
  loginFails.set(key, entry);
}

function clearLoginFail(key) {
  loginFails.delete(key);
}

function getStatus(token) {
  var record = ensureInitialized();
  var session = token ? sessions.get(token) : null;
  if (!session || session.expiresAt <= Date.now()) {
    if (token) sessions.delete(token);
    return {
      authenticated: false,
      username: '',
      usingDefault: isUsingDefault(record),
    };
  }
  return {
    authenticated: true,
    username: session.username,
    usingDefault: isUsingDefault(record),
  };
}

function login(username, password, clientKey) {
  var record = ensureInitialized();
  var key = clientKey || 'local';
  checkThrottle(key);

  var nameOk = typeof username === 'string' && username === record.username;
  var passOk = typeof password === 'string' && verifyHash(password, record);
  if (!nameOk || !passOk) {
    recordLoginFail(key);
    throw fail('账号或密码错误', 401);
  }

  clearLoginFail(key);
  pruneSessions();
  var token = newToken();
  var now = Date.now();
  sessions.set(token, { username: record.username, createdAt: now, expiresAt: now + SESSION_TTL });
  return { token: token, username: record.username, usingDefault: isUsingDefault(record) };
}

function logout(token) {
  if (token) sessions.delete(token);
}

function getSession(token) {
  if (!token) return null;
  var session = sessions.get(token);
  if (!session) return null;
  if (session.expiresAt <= Date.now()) {
    sessions.delete(token);
    return null;
  }
  return { token: token, username: session.username };
}

function validateUsername(raw) {
  var value = String(raw === undefined || raw === null ? '' : raw).trim();
  if (!/^[A-Za-z0-9_.-]{1,32}$/.test(value)) {
    throw fail('账号仅支持 1-32 位字母、数字、点、下划线、短横线', 400);
  }
  return value;
}

function validatePassword(raw, label) {
  var value = String(raw === undefined || raw === null ? '' : raw);
  if (value.length < 6) throw fail((label || '密码') + '至少 6 位', 400);
  if (value.length > 128) throw fail((label || '密码') + '过长（最多 128 位）', 400);
  return value;
}

/**
 * 修改账号 / 密码：需要提供当前密码确认身份。
 * 修改成功后所有会话失效（含当前会话），需要重新登录。
 */
function updateAccount(token, input) {
  var session = getSession(token);
  if (!session) throw fail('未登录或会话已过期', 401);

  var record = ensureInitialized();
  var body = input || {};
  var currentPassword = String(body.currentPassword || '');
  if (!currentPassword) throw fail('请输入当前密码', 400);
  if (!verifyHash(currentPassword, record)) throw fail('当前密码错误', 401);

  var nextUsername =
    body.username === undefined || body.username === null
      ? record.username
      : validateUsername(body.username);

  var rawNewPassword = body.newPassword === undefined || body.newPassword === null
    ? ''
    : String(body.newPassword);
  var passwordChanged = rawNewPassword.length > 0;
  if (passwordChanged) {
    validatePassword(rawNewPassword, '新密码');
    if (rawNewPassword === currentPassword) throw fail('新密码不能与当前密码相同', 400);
  }

  if (!passwordChanged && nextUsername === record.username) {
    throw fail('账号信息没有变化', 400);
  }

  var next = passwordChanged
    ? buildRecord(nextUsername, rawNewPassword, false)
    : {
        username: nextUsername,
        salt: record.salt,
        hash: record.hash,
        usingDefault: isUsingDefault(record),
        updatedAt: new Date().toISOString(),
      };
  writeAuth(next);

  // 凭证变化后所有会话立即失效（包括当前会话），强制使用新凭证重新登录
  sessions.clear();

  return { username: nextUsername, usingDefault: isUsingDefault(next) };
}

module.exports = {
  AUTH_FILE: AUTH_FILE,
  DEFAULT_USERNAME: DEFAULT_USERNAME,
  ensureInitialized: ensureInitialized,
  getStatus: getStatus,
  login: login,
  logout: logout,
  getSession: getSession,
  updateAccount: updateAccount,
  isUsingDefault: isUsingDefault,
};
