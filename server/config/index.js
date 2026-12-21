const path = require('path');

const ROOT = path.resolve(__dirname, '..');

// 监听配置：默认只监听本机，远程访问请显式设置 HOST=0.0.0.0 并自行做访问控制
const PORT = process.env.PORT || '12400';
const HOST = process.env.HOST || '127.0.0.1';

// nginx 运行目录：默认使用项目内的 server/nginx，也可用 NGINX_HOME 覆盖
const NGINX_HOME = process.env.NGINX_HOME
  ? path.resolve(process.env.NGINX_HOME)
  : path.join(ROOT, 'nginx');

const NGINX = process.env.NGINX_BIN
  ? path.resolve(process.env.NGINX_BIN)
  : path.join(NGINX_HOME, 'sbin', 'nginx');

const NGINX_P = NGINX_HOME;
const NGINX_C = path.join(NGINX_HOME, 'conf', 'nginx.conf');
const NGINX_D = path.join(NGINX_HOME, 'conf.d');

// Nginx 日志文件路径（不提供应用日志）
const LOGS = {
  error: path.join(NGINX_P, 'logs', 'error.log'),
  access: path.join(NGINX_P, 'logs', 'access.log'),
};

module.exports = {
  ROOT,
  PORT,
  HOST,
  NGINX_HOME,
  NGINX,
  NGINX_P,
  NGINX_C,
  NGINX_D,
  LOGS,
};
