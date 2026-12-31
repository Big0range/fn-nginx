#!/usr/bin/env bash
# 将 Linux 运行所需的 nginx、前端页面、Go 服务端整合到一个独立目录（并可选打包 tar.gz）。
#
# 用法：
#   ./package-linux.sh                 # 默认 amd64，输出 dist/fn-nginx-linux-amd64/
#   ARCH=arm64 ./package-linux.sh      # 交叉编译 arm64
#   SKIP_WEB=1 ./package-linux.sh      # 跳过前端构建，使用已有 go-server/public
#   SKIP_GO=1 ./package-linux.sh       # 跳过 Go 编译（要求目标二进制已存在）
#   MAKE_TAR=0 ./package-linux.sh      # 只生成目录，不生成 tar.gz
#   OUT_DIR=/path/to/out ./package-linux.sh
#
# 产物目录结构（自包含，可直接拷贝到任意 Linux x86_64/aarch64 运行）：
#   fn-nginx-linux-<arch>/
#   ├── go-server        # Linux 服务端可执行文件
#   ├── public/          # 前端页面（index.html + assets）
#   ├── nginx/           # 内置 nginx：sbin/nginx、conf、conf.d、html、nginx-control
#   └── README.txt       # 运行说明
#
# 注意：脚本只产出 Linux 版本，不包含任何 Windows 可执行文件。
if [ -z "${BASH_VERSION:-}" ]; then
    exec bash "$0" "$@"
fi
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
GO_DIR="${ROOT}/go-server"
HTML_DIR="${ROOT}/html"

ARCH="${ARCH:-amd64}"
BIN_NAME="${BIN_NAME:-go-server}"
OUT_DIR="${OUT_DIR:-${ROOT}/dist/fn-nginx-linux-${ARCH}}"
SKIP_WEB="${SKIP_WEB:-0}"
SKIP_GO="${SKIP_GO:-0}"
MAKE_TAR="${MAKE_TAR:-1}"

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

# 前端构建产物同时写入 go-server/public 与 app/server/public，优先取 go-server/public
PUBLIC_SRC=""
if [ -f "${GO_DIR}/public/index.html" ]; then
    PUBLIC_SRC="${GO_DIR}/public"
elif [ -f "${ROOT}/app/server/public/index.html" ]; then
    PUBLIC_SRC="${ROOT}/app/server/public"
    log "go-server/public 不存在，改用 app/server/public"
fi
[ -n "${PUBLIC_SRC}" ] || die "未找到前端构建产物，请先执行 cd html && npm install && npm run build，或去掉 SKIP_WEB 后重试"

# ---------- 2. Go 服务端交叉编译 ----------
log "[2/4] 编译 Linux 服务端（GOOS=linux GOARCH=${ARCH}）"
if [ "${SKIP_GO}" = "1" ]; then
    log "已设置 SKIP_GO=1，跳过 Go 编译"
elif ! command -v go >/dev/null 2>&1; then
    die "未找到 go 命令，无法编译服务端"
fi
[ -d "${GO_DIR}" ] || die "未找到 go-server 目录：${GO_DIR}"

# 清空上一次产物，保证目录内容干净（只自动清理本项目 dist 下的输出目录）
case "${OUT_DIR}" in
    "${ROOT}/dist/"*) rm -rf "${OUT_DIR}" ;;
    *)
        if [ -e "${OUT_DIR}" ]; then
            die "OUT_DIR 已存在且不在 ${ROOT}/dist 下，为避免误删请先手动清理或更换路径：${OUT_DIR}"
        fi
        ;;
esac
mkdir -p "${OUT_DIR}"

if [ "${SKIP_GO}" != "1" ]; then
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
cp -R "${NGINX_SRC}/conf"         "${OUT_DIR}/nginx/conf"
cp -R "${NGINX_SRC}/conf.d"       "${OUT_DIR}/nginx/conf.d"
cp -R "${NGINX_SRC}/html"         "${OUT_DIR}/nginx/html"
cp -R "${NGINX_SRC}/sbin"         "${OUT_DIR}/nginx/sbin"
cp    "${NGINX_SRC}/nginx-control" "${OUT_DIR}/nginx/nginx-control"

# 运行期目录不随包分发（history/logs 由程序运行时自动创建）
rm -rf "${OUT_DIR}/nginx/history" "${OUT_DIR}/nginx/logs" "${OUT_DIR}/data"

[ -f "${OUT_DIR}/nginx/sbin/nginx" ] || die "缺少 nginx 二进制：${OUT_DIR}/nginx/sbin/nginx"
is_elf "${OUT_DIR}/nginx/sbin/nginx" || die "nginx/sbin/nginx 不是 Linux ELF 可执行文件，请先运行 build-nginx.sh 重新编译"
chmod 755 "${OUT_DIR}/nginx/sbin/nginx"
chmod 755 "${OUT_DIR}/nginx/nginx-control"

# ---------- 4. 复制前端并收尾 ----------
log "[4/4] 复制前端页面并生成说明"
rm -rf "${OUT_DIR}/public"
cp -R "${PUBLIC_SRC}" "${OUT_DIR}/public"
[ -f "${OUT_DIR}/public/index.html" ] || die "前端页面复制失败：缺少 index.html"

cat > "${OUT_DIR}/README.txt" <<EOF
极简 nginx - Linux 独立运行包（目标平台：linux/${ARCH}）

目录结构
  go-server        Linux 服务端可执行文件（Go 静态编译，无需运行时依赖）
  public/          前端页面（index.html + assets）
  nginx/           内置 nginx
    sbin/nginx     Linux nginx 二进制
    conf/          nginx.conf 及默认配置
    conf.d/        站点配置目录（含 demo_12401.conf、stub_status.conf）
    html/          默认站点页面
    nginx-control  命令行启停脚本（start|stop|reload|test）

直接运行
  chmod +x go-server nginx/sbin/nginx nginx/nginx-control   # 解压后若权限丢失时执行
  ./go-server
  - 默认监听 0.0.0.0:12400，浏览器访问 http://<主机IP>:12400
  - 首次启动自动初始化账号 admin / 密码 123456，请在登录后尽快修改
  - 数据目录：./data（auth.json）
  - nginx 运行目录：./nginx（logs/、history/ 会在运行时自动创建）
  - 可用 wizard_port=<端口> 覆盖监听端口

fnOS 部署（由平台注入环境变量）
  TRIM_PKGVAR 设置后：nginx 运行目录为 \$TRIM_PKGVAR/nginx，数据目录为 \$TRIM_PKGVAR/data
  TRIM_APPDEST 设置后：监听 \$TRIM_APPDEST/app.sock，并自动把本目录 nginx/ 复制到运行目录后启动 nginx
  桌面入口经统一网关访问：https://<NAS 域名>/app/simple-nginx
EOF

log "产物已生成：${OUT_DIR}"
find "${OUT_DIR}" -maxdepth 2 -not -path '*/public/assets/*' -not -path '*/nginx/conf/*' | sort | sed "s#${OUT_DIR}#  ${OUT_DIR}#"

# ---------- 可选：tar.gz ----------
if [ "${MAKE_TAR}" = "1" ]; then
    TAR_PATH="${OUT_DIR}.tar.gz"
    OUT_PARENT="$(dirname "${OUT_DIR}")"
    OUT_BASE="$(basename "${OUT_DIR}")"
    if [ -x "${OUT_DIR}/${BIN_NAME}" ] && [ -x "${OUT_DIR}/nginx/sbin/nginx" ]; then
        # Linux 下权限位正常，直接用 tar
        tar -C "${OUT_PARENT}" -czf "${TAR_PATH}" "${OUT_BASE}"
    else
        # Windows(Git Bash/MSYS) 无法给 ELF 文件设置可执行位，
        # 用 Python tarfile 显式写入 0755/0644，保证解压后即可直接运行
        PY_BIN=""
        for cand in python3 python; do
            if command -v "${cand}" >/dev/null 2>&1; then PY_BIN="${cand}"; break; fi
        done
        if [ -z "${PY_BIN}" ]; then
            log "警告：当前环境无法保留可执行权限且未找到 python，改用普通 tar（解压后需手动 chmod +x）"
            tar -C "${OUT_PARENT}" -czf "${TAR_PATH}" "${OUT_BASE}"
        else
            "${PY_BIN}" - "${OUT_PARENT}" "${OUT_BASE}" "${TAR_PATH}" "${BIN_NAME}" <<'PY'
import os, sys, tarfile

parent, base, out, bin_name = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4]
root = os.path.join(parent, base)
exec_files = {
    base + "/" + bin_name,
    base + "/nginx/sbin/nginx",
    base + "/nginx/nginx-control",
}

with tarfile.open(out, "w:gz") as tf:
    for dirpath, dirnames, filenames in os.walk(root):
        dirnames.sort()
        filenames.sort()
        rel = os.path.relpath(dirpath, parent).replace(os.sep, "/")
        di = tarfile.TarInfo(rel)
        di.type = tarfile.DIRTYPE
        di.mode = 0o755
        di.mtime = int(os.path.getmtime(dirpath))
        tf.addfile(di)
        for name in filenames:
            full = os.path.join(dirpath, name)
            relf = rel + "/" + name
            st = os.stat(full)
            ti = tarfile.TarInfo(relf)
            ti.size = st.st_size
            ti.mtime = int(st.st_mtime)
            ti.mode = 0o755 if relf in exec_files else 0o644
            with open(full, "rb") as fh:
                tf.addfile(ti, fh)
PY
        fi
    fi
    log "压缩包已生成：${TAR_PATH}（$(du -h "${TAR_PATH}" | awk '{print $1}')）"
fi
