#!/usr/bin/env bash
set -Eeuo pipefail

# =========================================
# 独立 nginx 二进制编译脚本
# 输出：server/nginx/sbin/nginx
# 默认使用系统 nginx 即可；仓库自带的二进制是 Linux x86_64 版本，
# 其他架构或需要 stub_status 模块时可用本脚本重新编译。
# =========================================

NGINX_VERSION="${NGINX_VERSION:-1.28.0}"

PROJECT_DIR="$(cd "$(dirname "$0")" && pwd)"
BUILD_DIR="${PROJECT_DIR}/.build-nginx"
OUTPUT_DIR="${PROJECT_DIR}/server/nginx/sbin"

SOURCE_TAR="nginx-${NGINX_VERSION}.tar.gz"
SOURCE_URL="https://nginx.org/download/${SOURCE_TAR}"
SOURCE_DIR="${BUILD_DIR}/nginx-${NGINX_VERSION}"

JOBS="$(nproc)"

echo "=================================="
echo " Nginx 独立二进制编译"
echo " Version: ${NGINX_VERSION}"
echo " Output:  ${OUTPUT_DIR}/nginx"
echo "=================================="

# 编译依赖检查（Debian/Ubuntu: apt install build-essential libpcre3-dev zlib1g-dev libssl-dev）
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
  --prefix="${PROJECT_DIR}/server/nginx" \
  --sbin-path="${OUTPUT_DIR}/nginx" \
  --conf-path=conf/nginx.conf \
  --pid-path=logs/nginx.pid \
  --lock-path=logs/nginx.lock \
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

# 只提取 nginx 二进制，不执行 make install（避免覆盖项目内的配置与日志）
echo "[5/5] 提取二进制"

cp objs/nginx "${OUTPUT_DIR}/nginx"
chmod 755 "${OUTPUT_DIR}/nginx"

echo
echo "========== 编译结果 =========="
"${OUTPUT_DIR}/nginx" -V 2>&1

echo
echo "二进制位置：${OUTPUT_DIR}/nginx"
echo "编译成功！"
