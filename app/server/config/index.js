const path = require('path');

const PORT = process.env.wizard_port || process.env.TRIM_SERVICE_PORT || '12400';

const NGINX = process.env.TRIM_PKGVAR ? path.resolve(process.env.TRIM_PKGVAR, './nginx/sbin/nginx') : path.resolve(__dirname, '../nginx/sbin/nginx');

const NGINX_P = path.resolve(NGINX, "../../")

const NGINX_C = path.resolve(NGINX, "../../", "conf/nginx.conf")

const NGINX_D = path.resolve(NGINX, "../../", "conf.d/")

// 应用自己的持久化数据目录（账号凭证等），生产环境放在 TRIM_PKGVAR 下，本地放 app/server/data
const DATA_DIR = process.env.TRIM_PKGVAR
    ? path.resolve(process.env.TRIM_PKGVAR, './data')
    : path.resolve(__dirname, '../data')

// Nginx 日志文件路径（不提供应用日志）
const LOGS = {
    error: path.join(NGINX_P, 'logs/error.log'),
    access: path.join(NGINX_P, 'logs/access.log')
}

module.exports = {
    PORT,
    NGINX,
    NGINX_P,
    NGINX_C,
    NGINX_D,
    DATA_DIR,
    LOGS
}