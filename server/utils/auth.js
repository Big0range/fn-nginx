/**
 * 账号密码认证（无需数据库，凭证存本地 JSON 文件）。
 *
 * 凭证文件：<ROOT>/data/auth.json
 *   密码使用 Node 内置 crypto.pbkdf2 加盐哈希，不存明文。
 *   会话使用内存令牌（Map），token 为随机 32 字节 hex。
 *
 * 接口（见 routes/api.js）：
 *   GET  /api/auth/status   是否已初始化（setup 字段）
 *   POST /api/auth/setup    首次设置账号密码
 *   POST /api/auth/login    登录，成功返回 token
 *   POST /api/auth/logout   退出登录
 *   POST /api/auth/password 修改密码
 */
const fs = require('fs');
const path = require('path');
const crypto = require('crypto');

const { ROOT } = require('../config');

const AUTH_FILE = process.env.AUTH_FILE
  ? path.resolve(process.env.AUTH_FILE)
  : path.join(ROOT, 'data', 'auth.json');

const PBKDF2_ITERATIONS = 120000;
const PBKDF2_KEYLEN = 64;
const PBKDF2_DIGEST = 'sha512';

// 内存会话表：token -> { username, createdAt }
const sessions = new Map();

function readAuth() {
  try {
    const raw = fs.readFileSync(AUTH_FILE, 'utf8');
    const data = JSON.parse(raw);
    if (data && typeof data.username === 'string' && typeof data.salt === 'string' && typeof data.hash === 'string') {
      return { username: data.username, salt: data.salt, hash: data.hash };
    }
  } catch (e) {
    /* 不存在或损坏视为未初始化 */
  }
  return null;
}

function writeAuth(record) {
  const dir = path.dirname(AUTH_FILE);
  fs.mkdirSync(dir, { recursive: true });
  // 先写临时文件再原子替换，避免写入中断损坏凭证
  const tmp = AUTH_FILE + '.tmp';
  fs.writeFileSync(tmp, JSON.stringify(record, null, 2), 'utf8');
  fs.renameSync(tmp, AUTH_FILE);
}

function hashPassword(password, salt) {
  return crypto.pbkdf2Sync(password, salt, PBKDF2_ITERATIONS, PBKDF2_KEYLEN, PBKDF2_DIGEST).toString('hex');
}

function newToken() {
  return crypto.randomBytes(32).toString('hex');
}

function fail(message, status) {
  const err = new Error(message);
  err.status = status || 400;
  return err;
}

function isInitialized() {
  return readAuth() !== null;
}

function verify(username, password) {
  const record = readAuth();
  if (!record) return false;
  if (username !== record.username) return false;
  const hash = hashPassword(String(password), record.salt);
  return crypto.timingSafeEqual(Buffer.from(hash, 'hex'), Buffer.from(record.hash, 'hex'));
}

function setup(username, password) {
  if (isInitialized()) throw fail('已经初始化过账号，无法重复设置', 409);
  const salt = crypto.randomBytes(16).toString('hex');
  const hash = hashPassword(password, salt);
  writeAuth({ username: username, salt: salt, hash: hash });
  return { username: username };
}

function login(username, password) {
  if (!verify(username, password)) throw fail('账号或密码错误', 401);
  const token = newToken();
  sessions.set(token, { username: username, createdAt: Date.now() });
  return { token: token, username: username };
}

function logout(token) {
  if (token) sessions.delete(token);
}

// 使某个用户的全部会话失效（修改密码后调用）
function logoutAll(username) {
  for (const [token, sess] of sessions) {
    if (sess.username === username) sessions.delete(token);
  }
}

function changePassword(username, oldPassword, newPassword) {
  if (!verify(username, oldPassword)) throw fail('原密码错误', 401);
  const salt = crypto.randomBytes(16).toString('hex');
  const hash = hashPassword(newPassword, salt);
  writeAuth({ username: username, salt: salt, hash: hash });
}

function isValidToken(token) {
  return !!token && sessions.has(token);
}

function usernameOf(token) {
  const s = token ? sessions.get(token) : null;
  return s ? s.username : null;
}

module.exports = {
  isInitialized: isInitialized,
  setup: setup,
  login: login,
  logout: logout,
  logoutAll: logoutAll,
  changePassword: changePassword,
  isValidToken: isValidToken,
  usernameOf: usernameOf,
  AUTH_FILE: AUTH_FILE,
};
