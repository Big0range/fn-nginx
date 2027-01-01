#!/usr/bin/env bash
# 构建并组装 fnOS 应用包内的服务端目录 app/server/：
#   - 编译 Linux 版 simple-nginx 可执行文件（源码仍为 go-server/ 目录）
#   - 复制前端页面 public/
#   - 复制内置 nginx（conf、conf.d、html、sbin/nginx、nginx-control）
#
# 产物直接落在 app/server/ 下（随后执行 ./fnpack build 即可打出 .fpk），
# 不生成压缩包，也不包含任何 Windows 可执行文件。
#
# 用法：
#   ./package-linux.sh                 # 默认 amd64
#   ARCH=arm64 ./package-linux.sh      # 交叉编译 arm64
#   SKIP_WEB=1 ./package-linux.sh      # 跳过前端构建，复用已有 public
#   SKIP_GO=1 ./package-linux.sh       # 跳过 Go 编译（要求已有 app/server/simple-nginx）
#   OUT_DIR=/path/to/dir ./package-linux.sh   # 输出到其他目录（独立部署目录）
if [ -z "${BASH_VERSION:-}" ]; then
    exec bash "$0" "$@"
fi
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
GO_DIR="${ROOT}/go-server"
HTML_DIR="${ROOT}/html"
APP_SERVER="${ROOT}/app/server"

ARCH="${ARCH:-amd64}"
BIN_NAME="${BIN_NAME:-simple-nginx}"
OUT_DIR="${OUT_DIR:-${APP_SERVER}}"
SKIP_WEB="${SKIP_WEB:-0}"
SKIP_GO="${SKIP_GO:-0}"

log() { printf '[package] %s\n' "$*"; }
die() { printf '[package] 错误：%s\n' "$*" >&2; exit 1; }

# 确认文件是 Linux ELF（避免把 Windows PE 打进包里）
is_elf() {
    local bin="$1"
    [ -f "${bin}" ] || return 1
    local magic
    magic="$(head -c 4 "${bin}" 2>/dev/null | od -An -tx1 | tr -d ' \n')"
    [ "${magic}" = "7f454c46" ] || return 1
}

# ---------- 1. 前端构建 ----------
log "[1/4] 准备前端页面"
if [ "${SKIP_WEB}" = "1" ]; then
    log "已设置 SKIP_WEB=1，跳过前端构建"
else
    if [ ! -d "${HTML_DIR}/node_modules" ]; then
        if [ -f "${HTML_DIR}/package-lock.json" ]; then
            log "检测到未安装前端依赖，执行 npm ci"
            (cd "${HTML_DIR}" && npm ci)
        else
            log "检测到未安装前端依赖，执行 npm install"
            (cd "${HTML_DIR}" && npm install)
        fi
    fi
    log "执行前端构建（npm run build）"
    (cd "${HTML_DIR}" && npm run build)
fi

# 前端构建产物同时写入 app/server/public 与 go-server/public，优先取 go-server/public
PUBLIC_SRC=""
if [ -f "${GO_DIR}/public/index.html" ]; then
    PUBLIC_SRC="${GO_DIR}/public"
elif [ -f "${APP_SERVER}/public/index.html" ]; then
    PUBLIC_SRC="${APP_SERVER}/public"
fi
[ -n "${PUBLIC_SRC}" ] || die "未找到前端构建产物，请先执行 cd html && npm install && npm run build，或去掉 SKIP_WEB 后重试"

# ---------- 2. 编译 Linux 服务端 ----------
log "[2/4] 编译 Linux 服务端（GOOS=linux GOARCH=${ARCH}）"
if [ "${SKIP_GO}" = "1" ]; then
    log "已设置 SKIP_GO=1，跳过 Go 编译"
elif ! command -v go >/dev/null 2>&1; then
    die "未找到 go 命令，无法编译服务端"
fi
[ -d "${GO_DIR}" ] || die "未找到 go-server 目录：${GO_DIR}"

# 清理上一次生成的产物（只清 OUT_DIR 内的已知条目，不动 nginx 源码以外的文件）
KEEP_PUBLIC=0
if [ "${PUBLIC_SRC}" = "${OUT_DIR}/public" ]; then KEEP_PUBLIC=1; fi
mkdir -p "${OUT_DIR}"
# 清理旧版本产物名（曾用名 go-server），避免升级包内残留两个服务端二进制
if [ "${BIN_NAME}" != "go-server" ]; then rm -f "${OUT_DIR}/go-server"; fi
rm -rf "${OUT_DIR}/nginx" "${OUT_DIR}/data"
if [ "${KEEP_PUBLIC}" = "0" ]; then rm -rf "${OUT_DIR}/public"; fi

if [ "${SKIP_GO}" != "1" ]; then
    rm -f "${OUT_DIR}/${BIN_NAME}"
    (cd "${GO_DIR}" && CGO_ENABLED=0 GOOS=linux GOARCH="${ARCH}" \
        go build -trimpath -ldflags "-s -w" -o "${OUT_DIR}/${BIN_NAME}" .)
fi
[ -f "${OUT_DIR}/${BIN_NAME}" ] || die "服务端可执行文件不存在：${OUT_DIR}/${BIN_NAME}"
is_elf "${OUT_DIR}/${BIN_NAME}" || die "${OUT_DIR}/${BIN_NAME} 不是 Linux ELF 可执行文件"
chmod 755 "${OUT_DIR}/${BIN_NAME}"

# ---------- 3. 复制 nginx 资源 ----------
log "[3/4] 复制 nginx 资源"
NGINX_SRC="${GO_DIR}/nginx"
[ -d "${NGINX_SRC}" ] || die "未找到 nginx 目录：${NGINX_SRC}"
for d in conf conf.d html sbin; do
    [ -d "${NGINX_SRC}/${d}" ] || die "nginx 缺少目录：${NGINX_SRC}/${d}"
done
[ -f "${NGINX_SRC}/nginx-control" ] || die "nginx 缺少 nginx-control 脚本"

mkdir -p "${OUT_DIR}/nginx"
cp -R "${NGINX_SRC}/conf"          "${OUT_DIR}/nginx/conf"
cp -R "${NGINX_SRC}/conf.d"        "${OUT_DIR}/nginx/conf.d"
cp -R "${NGINX_SRC}/html"          "${OUT_DIR}/nginx/html"
cp -R "${NGINX_SRC}/sbin"          "${OUT_DIR}/nginx/sbin"
cp    "${NGINX_SRC}/nginx-control" "${OUT_DIR}/nginx/nginx-control"

# 运行期目录不随包分发（history/logs 由程序运行时自动创建）
rm -rf "${OUT_DIR}/nginx/history" "${OUT_DIR}/nginx/logs"

[ -f "${OUT_DIR}/nginx/sbin/nginx" ] || die "缺少 nginx 二进制：${OUT_DIR}/nginx/sbin/nginx"
is_elf "${OUT_DIR}/nginx/sbin/nginx" || die "nginx/sbin/nginx 不是 Linux ELF 可执行文件，请先运行 build-nginx.sh 重新编译"
chmod 755 "${OUT_DIR}/nginx/sbin/nginx"
chmod 755 "${OUT_DIR}/nginx/nginx-control"

# ---------- 4. 复制前端页面 ----------
log "[4/4] 准备前端页面"
if [ "${KEEP_PUBLIC}" = "0" ]; then
    cp -R "${PUBLIC_SRC}" "${OUT_DIR}/public"
fi
[ -f "${OUT_DIR}/public/index.html" ] || die "前端页面缺失：${OUT_DIR}/public/index.html"

if [ ! -x "${OUT_DIR}/${BIN_NAME}" ] || [ ! -x "${OUT_DIR}/nginx/sbin/nginx" ]; then
    log "提示：当前环境（如 Windows Git Bash）无法给 Linux 二进制设置可执行位；"
    log "      请确认在 Linux 上执行本脚本，或在 Linux 上打包前执行："
    log "      chmod 755 app/server/${BIN_NAME} app/server/nginx/sbin/nginx app/server/nginx/nginx-control"
fi

log "服务端目录已就绪：${OUT_DIR}"
find "${OUT_DIR}" -maxdepth 2 -not -path '*/public/assets/*' -not -path '*/nginx/conf/*' | sort | sed "s#${OUT_DIR}#  ${OUT_DIR}#"

if [ "${OUT_DIR}" = "${APP_SERVER}" ]; then
    log "可执行 ./fnpack build 生成 .fpk 安装包"
fi
