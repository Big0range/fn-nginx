#!/usr/bin/env bash
set -Eeuo pipefail

# =========================================
# Nginx Manager 独立二进制编译脚本
# 平台：Linux x86_64
# 输出：app/server/nginx/sbin/nginx
# =========================================

NGINX_VERSION="${NGINX_VERSION:-1.28.0}"

PROJECT_DIR="$(cd "$(dirname "$0")" && pwd)"
BUILD_DIR="${PROJECT_DIR}/.build-nginx"
OUTPUT_DIR="${PROJECT_DIR}/app/server/nginx/sbin"

SOURCE_TAR="nginx-${NGINX_VERSION}.tar.gz"
SOURCE_URL="https://nginx.org/download/${SOURCE_TAR}"
SOURCE_DIR="${BUILD_DIR}/nginx-${NGINX_VERSION}"

JOBS="$(nproc)"

echo "=================================="
echo " Nginx 独立二进制编译"
echo " Version: ${NGINX_VERSION}"
echo " Output:  ${OUTPUT_DIR}/nginx"
echo "=================================="

# 架构检查
if [[ "$(uname -m)" != "x86_64" ]]; then
    echo "错误：仅支持 x86_64 Linux"
    exit 1
fi

# 编译依赖检查
for cmd in gcc make wget tar; do
    command -v "$cmd" >/dev/null 2>&1 || {
        echo "缺少依赖：$cmd"
        exit 1
    }
done

mkdir -p "${BUILD_DIR}" "${OUTPUT_DIR}"

# 下载源码
if [[ ! -f "${BUILD_DIR}/${SOURCE_TAR}" ]]; then
    echo "[1/5] 下载 Nginx ${NGINX_VERSION}"
    wget -O "${BUILD_DIR}/${SOURCE_TAR}" "${SOURCE_URL}"
fi

# 解压源码
echo "[2/5] 解压源码"
rm -rf "${SOURCE_DIR}"
tar -xzf "${BUILD_DIR}/${SOURCE_TAR}" -C "${BUILD_DIR}"

cd "${SOURCE_DIR}"

# 编译配置
echo "[3/5] 配置编译"

./configure \
    --prefix=/opt/nginx \
    --sbin-path=/opt/nginx/sbin/nginx \
    --conf-path=conf/nginx.conf \
    --pid-path=run/nginx.pid \
    --lock-path=run/nginx.lock \
    --error-log-path=logs/error.log \
    --http-log-path=logs/access.log \
    --with-threads \
    --with-file-aio \
    --with-http_ssl_module \
    --with-http_v2_module \
    --with-http_realip_module \
    --with-http_gzip_static_module \
    --with-http_stub_status_module \
    --with-stream \
    --with-stream_ssl_module

# 编译
echo "[4/5] 编译二进制"
make -j"${JOBS}"

# 只提取 nginx 二进制，不执行 make install
echo "[5/5] 提取二进制"

cp objs/nginx "${OUTPUT_DIR}/nginx"
chmod 755 "${OUTPUT_DIR}/nginx"

# 验证
echo
echo "========== 编译结果 =========="
"${OUTPUT_DIR}/nginx" -V 2>&1

echo
echo "二进制位置：${OUTPUT_DIR}/nginx"
echo "编译成功！"

