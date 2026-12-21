#!/usr/bin/env bash
# 普通 Linux 启动入口：node server/bin/www
set -euo pipefail

cd "$(dirname "$0")"

if ! command -v node >/dev/null 2>&1; then
  echo "错误：未找到 node，请先安装 Node.js 18 或更高版本。" >&2
  exit 1
fi

NGINX_BIN="${NGINX_BIN:-$PWD/server/nginx/sbin/nginx}"
if [ ! -x "$NGINX_BIN" ]; then
  echo "提示：$NGINX_BIN 不可执行，Web 界面的启动/校验功能将不可用。" >&2
  echo "      可执行 bash build-nginx.sh 编译，或设置 NGINX_BIN 指向系统 nginx。" >&2
fi

if [ ! -f "$PWD/server/public/index.html" ]; then
  echo "提示：前端构建产物缺失，请在 html/ 目录执行 npm run build。" >&2
fi

exec node server/bin/www
