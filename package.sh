#!/usr/bin/env bash
set -Eeuo pipefail

# =========================================
# 打包部署脚本
# 产物：dist/nginx-panel-<os>-<arch>/
#       dist/nginx-panel-<os>-<arch>.tar.gz
# 内容包括：面板二进制 + nginx/ + html/（+ 运行说明）
# 服务器上解压后直接运行二进制即可，无需 Go / Node。
# =========================================

PROJECT_DIR="$(cd "$(dirname "$0")" && pwd)"
cd "$PROJECT_DIR"

GOOS="${GOOS:-linux}"
GOARCH="${GOARCH:-$(go env GOARCH)}"
# 支持位置参数：bash package.sh [arch] [os]
if [[ $# -ge 1 && -n "$1" ]]; then GOARCH="$1"; fi
if [[ $# -ge 2 && -n "$2" ]]; then GOOS="$2"; fi

if ! command -v go >/dev/null 2>&1; then
  echo "错误：未找到 Go 1.22+，无法编译面板二进制。" >&2
  exit 1
fi
if [[ ! -f server/public/index.html ]]; then
  echo "错误：缺少前端构建产物 server/public/index.html，请先在 html/ 目录执行 npm run build。" >&2
  exit 1
fi
if [[ ! -f server/nginx/conf/nginx.conf ]]; then
  echo "错误：缺少 server/nginx/conf/nginx.conf。" >&2
  exit 1
fi
if [[ ! -f server/nginx/sbin/nginx ]]; then
  echo "警告：server/nginx/sbin/nginx 不存在；可不打包内置 nginx，用 NGINX_BIN 指向系统 nginx。" >&2
fi
if [[ "$GOOS/$GOARCH" != "linux/amd64" ]]; then
  echo "警告：仓库内置 nginx 为 Linux x86_64 二进制，目标平台为 $GOOS/$GOARCH。" >&2
  echo "      请在目标平台执行 bash build-nginx.sh 重新编译 nginx，或使用系统 nginx（NGINX_BIN）。" >&2
fi

PKG_NAME="nginx-panel-${GOOS}-${GOARCH}"
BIN_NAME="${PKG_NAME}"
if [[ "$GOOS" == "windows" ]]; then BIN_NAME="${BIN_NAME}.exe"; fi

DIST_DIR="${PROJECT_DIR}/dist"
PKG_DIR="${DIST_DIR}/${PKG_NAME}"

echo "=================================="
echo " 打包 Nginx 管理面板"
echo " 目标平台: ${GOOS}/${GOARCH}"
echo " 输出目录: ${PKG_DIR}"
echo "=================================="

rm -rf "$PKG_DIR"
mkdir -p "$PKG_DIR/nginx" "$PKG_DIR/html"

echo "[1/4] 编译面板二进制（内嵌前端）"
CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" go build -trimpath -ldflags="-s -w" -o "${PKG_DIR}/${BIN_NAME}" .
chmod 755 "${PKG_DIR}/${BIN_NAME}"

echo "[2/4] 复制 nginx 运行目录（清理运行时日志与历史）"
cp -a "${PROJECT_DIR}/server/nginx/." "${PKG_DIR}/nginx/"
rm -rf "${PKG_DIR}/nginx/logs" "${PKG_DIR}/nginx/history"
mkdir -p "${PKG_DIR}/nginx/logs" "${PKG_DIR}/nginx/history/files" "${PKG_DIR}/nginx/history/main"
chmod 755 "${PKG_DIR}/nginx/sbin/nginx" 2>/dev/null || true

echo "[3/4] 复制前端构建产物到 html/"
cp -a "${PROJECT_DIR}/server/public/." "${PKG_DIR}/html/"

cat > "${PKG_DIR}/README.txt" <<EOF
Nginx 管理面板（${GOOS}/${GOARCH}）
====================================

直接运行（压缩包已带可执行权限，无需 chmod）：
  ./${BIN_NAME}
  默认监听 0.0.0.0:12400，浏览器打开 http://<服务器IP>:12400

修改端口或只允许本机访问：
  PORT=8080 ./${BIN_NAME}
  HOST=127.0.0.1 ./${BIN_NAME}

目录说明：
  ${BIN_NAME}    面板程序（已内嵌前端；替换 html/ 内文件可免重编更新页面）
  nginx/         nginx 运行目录（配置、日志、pid、历史版本）
  html/          前端静态页面（index.html + assets/）
  data/          首次初始化账号后自动生成，存放账号密码哈希

首次打开网页会进入账号初始化页面，设置管理员账号密码后即可登录；
凭证存本地文件，不依赖数据库。

可选环境变量：HOST、PORT、NGINX_HOME、NGINX_BIN、AUTH_FILE、
              NGINX_STUB_URL、PUBLIC_DIR、APP_VERSION。
使用系统 nginx 时设置 NGINX_BIN=/usr/sbin/nginx。
EOF

echo "[4/4] 生成压缩包（确保可执行文件带 755 权限）"
TMP_TAR="${DIST_DIR}/.${PKG_NAME}.tar"
rm -f "$TMP_TAR" "${DIST_DIR}/${PKG_NAME}.tar.gz"
tar -cf "$TMP_TAR" \
  --exclude="${PKG_NAME}/${BIN_NAME}" \
  --exclude="${PKG_NAME}/nginx/sbin/nginx" \
  -C "$DIST_DIR" "$PKG_NAME"
if [[ -f "${PKG_DIR}/nginx/sbin/nginx" ]]; then
  tar -rf "$TMP_TAR" --mode=755 -C "$DIST_DIR" \
    "${PKG_NAME}/${BIN_NAME}" "${PKG_NAME}/nginx/sbin/nginx"
else
  tar -rf "$TMP_TAR" --mode=755 -C "$DIST_DIR" "${PKG_NAME}/${BIN_NAME}"
fi
gzip -c "$TMP_TAR" > "${DIST_DIR}/${PKG_NAME}.tar.gz"
rm -f "$TMP_TAR"

echo
echo "========== 打包完成 =========="
echo "目录：${PKG_DIR}"
echo "压缩包：${DIST_DIR}/${PKG_NAME}.tar.gz"
echo
echo "上传到服务器后："
echo "  tar -xzf ${PKG_NAME}.tar.gz && cd ${PKG_NAME} && ./${BIN_NAME}"
