#!/usr/bin/env bash
# 构建并打包 Simple Nginx，可选目标：
#   - 编译 Linux 版 simple-nginx 可执行文件（源码仍为 go-server/ 目录）
#   - 复制前端页面 public/
#   - 复制内置 nginx（conf、conf.d、html、sbin/nginx、nginx-control）
#   - 按目标生成：fnOS 安装包（.fpk）和/或独立 Linux 发行包（dist/*.tar.gz）
#
# 产物：
#   - app/server/                  服务端组装目录（两种目标都先生成到这里）
#   - simple-nginx-<ver>.fpk       fnOS 安装包（fnpack build 生成，位于项目根目录）
#   - dist/simple-nginx-<version>-linux-<arch>.tar.gz
#                                  独立 Linux 发行包（含服务端、前端、内置 nginx、
#                                  start.sh / stop.sh / status.sh / README.txt）
#
# 用法：
#   ./package-linux.sh                 # 默认 all：同时生成 .fpk 与独立 Linux 包
#   ./package-linux.sh fpk             # 只生成 fnOS 安装包 .fpk
#   ./package-linux.sh linux           # 只生成 dist/ 下的独立 Linux 包
#   ./package-linux.sh all             # 两者都生成（同默认）
#   TARGET=fpk ./package-linux.sh      # 也可用环境变量指定目标（all / fpk / linux）
#   ARCH=arm64 ./package-linux.sh linux   # 交叉编译 arm64
#   SKIP_WEB=1 ./package-linux.sh      # 跳过前端构建，复用已有 public
#   SKIP_GO=1 ./package-linux.sh       # 跳过 Go 编译（要求已有 app/server/simple-nginx）
#   OUT_DIR=/path/to/dir ./package-linux.sh linux  # 服务端组装输出到其他目录
#   DIST_DIR=/path/to/dist ./package-linux.sh linux  # 指定独立 Linux 包输出目录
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
DIST_DIR="${DIST_DIR:-${ROOT}/dist}"

# 打包目标：all（默认，两种都打）/ fpk（仅 fnOS 安装包）/ linux（仅独立 Linux 包）
# 优先级：命令行第一个参数 > 环境变量 TARGET > 默认 all
TARGET="${1:-${TARGET:-all}}"
case "${TARGET}" in
    all) ;;
    fpk|fnpack) TARGET="fpk" ;;
    linux|standalone) TARGET="linux" ;;
    *) printf '[package] 错误：无效的打包目标：%s（可选：all / fpk / linux）\n' "${TARGET}" >&2; exit 1 ;;
esac

# 从 manifest 读取版本号（供独立 Linux 包命名使用），读取失败时退回 dev
VERSION="${VERSION:-$(awk -F'=' '
    /^[[:space:]]*version[[:space:]]*=/ {
        v = $2
        gsub(/^[[:space:]]+|[[:space:]]+$/, "", v)
        gsub(/\r/, "", v)
    }
    END { print v }
' "${ROOT}/manifest" 2>/dev/null || true)}"
VERSION="${VERSION:-dev}"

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
log "[1/6] 准备前端页面"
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
log "[2/6] 编译 Linux 服务端（GOOS=linux GOARCH=${ARCH}）"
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
log "[3/6] 复制 nginx 资源"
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
log "[4/6] 准备前端页面"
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
ls -1 "${OUT_DIR}" | sed "s#^#  ${OUT_DIR}/#"

# ---------- 5. 独立 Linux 发行包（服务端 + 前端 + 内置 nginx） ----------
if [ "${TARGET}" = "all" ] || [ "${TARGET}" = "linux" ]; then
    log "[5/6] 打包独立 Linux 版本（${VERSION} / linux-${ARCH}）"
    PKG_NAME="simple-nginx-${VERSION}-linux-${ARCH}"
    STAGE="${DIST_DIR}/${PKG_NAME}"
    TARBALL="${DIST_DIR}/${PKG_NAME}.tar.gz"

    command -v tar >/dev/null 2>&1 || die "未找到 tar 命令，无法生成独立 Linux 包"
    rm -rf "${STAGE}" "${TARBALL}" "${TARBALL}.tmp"
    mkdir -p "${STAGE}/nginx"
    cp    "${OUT_DIR}/${BIN_NAME}" "${STAGE}/${BIN_NAME}"
    cp -R "${OUT_DIR}/public"      "${STAGE}/public"
    cp -R "${OUT_DIR}/nginx/."     "${STAGE}/nginx/"

    # 启动脚本
    cat > "${STAGE}/start.sh" <<'EOF'
#!/bin/bash
# 后台启动 simple-nginx（Go 服务端，自带前端页面，并管理内置 nginx）
set -e
cd "$(cd "$(dirname "$0")" && pwd)"
BASE="$(pwd)"

# 容器内僵尸进程 kill -0 仍会成功，按 /proc 状态排除
is_alive() {
    local pid="$1" st=""
    kill -0 "${pid}" 2>/dev/null || return 1
    if [ -r "/proc/${pid}/stat" ]; then
        st="$(awk '{print $3}' "/proc/${pid}/stat" 2>/dev/null || true)"
        [ "${st}" = "Z" ] && return 1
    fi
    return 0
}

PID_FILE="./server.pid"
if [ -f "${PID_FILE}" ]; then
    pid="$(tr -d '[:space:]' < "${PID_FILE}" 2>/dev/null || true)"
    if [ -n "${pid}" ] && is_alive "${pid}"; then
        echo "simple-nginx 已在运行（PID ${pid}）"
        exit 0
    fi
    rm -f "${PID_FILE}"
fi

[ -x "./simple-nginx" ] || chmod +x "./simple-nginx" 2>/dev/null || true
[ -x "./nginx/sbin/nginx" ] || chmod +x "./nginx/sbin/nginx" 2>/dev/null || true
[ -x "./nginx/nginx-control" ] || chmod +x "./nginx/nginx-control" 2>/dev/null || true
[ -x "./simple-nginx" ] || { echo "simple-nginx 不可执行，请执行 chmod +x simple-nginx" >&2; exit 1; }

mkdir -p "${BASE}/logs" "${BASE}/data"
nohup "./simple-nginx" >> "${BASE}/logs/simple-nginx.log" 2>&1 &
pid=$!
echo "${pid}" > "${PID_FILE}"

sleep 0.5
if ! kill -0 "${pid}" 2>/dev/null; then
    rm -f "${PID_FILE}"
    echo "启动失败，最近日志：${BASE}/logs/simple-nginx.log" >&2
    tail -n 20 "${BASE}/logs/simple-nginx.log" >&2 2>/dev/null || true
    exit 1
fi

port="${wizard_port:-${TRIM_SERVICE_PORT:-12400}}"
echo "simple-nginx 已启动（PID ${pid}）"
echo "访问地址：http://<服务器IP>:${port}/ （首次登录默认账号 admin / 123456）"
echo "运行日志：${BASE}/logs/simple-nginx.log"
echo "数据目录：${BASE}/data ；nginx 配置：${BASE}/nginx/conf、${BASE}/nginx/conf.d"
EOF

    # 停止脚本
    cat > "${STAGE}/stop.sh" <<'EOF'
#!/bin/bash
# 停止 simple-nginx 与其管理的 nginx
cd "$(cd "$(dirname "$0")" && pwd)"
BASE="$(pwd)"

# 进程是否仍存活（容器内僵尸进程 kill -0 仍会成功，按 /proc 状态排除）
is_alive() {
    local pid="$1" st=""
    kill -0 "${pid}" 2>/dev/null || return 1
    if [ -r "/proc/${pid}/stat" ]; then
        st="$(awk '{print $3}' "/proc/${pid}/stat" 2>/dev/null || true)"
        [ "${st}" = "Z" ] && return 1
    fi
    return 0
}

wait_stop() {
    local pid="$1" i=0
    while is_alive "${pid}" && [ "${i}" -lt 5 ]; do
        sleep 1
        i=$((i + 1))
    done
    ! is_alive "${pid}"
}

# 先停 nginx（与面板“停止”一致，-s quit 优雅退出，超时才强制结束）
if [ -x "./nginx/sbin/nginx" ]; then
    for pf in "./nginx/logs/nginx.pid" "./nginx/run/nginx.pid" "./nginx/nginx.pid"; do
        [ -s "${pf}" ] || continue
        npid="$(tr -d '[:space:]' < "${pf}" 2>/dev/null || true)"
        if [ -n "${npid}" ] && is_alive "${npid}"; then
            "./nginx/sbin/nginx" -p "${BASE}/nginx/" -c "${BASE}/nginx/conf/nginx.conf" -s quit >/dev/null 2>&1 || true
            if wait_stop "${npid}"; then
                echo "已停止 nginx（PID ${npid}）"
            else
                kill -TERM "${npid}" 2>/dev/null || true
                if wait_stop "${npid}"; then
                    echo "已停止 nginx（PID ${npid}）"
                else
                    kill -KILL "${npid}" 2>/dev/null || true
                    wait_stop "${npid}" || true
                    echo "已强制结束 nginx（PID ${npid}）"
                fi
            fi
        fi
        rm -f "${pf}"
    done
fi

# 再停 Go 服务端
if [ -f "./server.pid" ]; then
    pid="$(tr -d '[:space:]' < "./server.pid" 2>/dev/null || true)"
    if [ -n "${pid}" ] && is_alive "${pid}"; then
        kill -TERM "${pid}" 2>/dev/null || true
        if wait_stop "${pid}"; then
            echo "已停止 simple-nginx（PID ${pid}）"
        else
            kill -KILL "${pid}" 2>/dev/null || true
            wait_stop "${pid}" || true
            echo "已强制结束 simple-nginx（PID ${pid}）"
        fi
    fi
    rm -f "./server.pid"
fi

echo "已完成停止操作"
EOF

    # 状态脚本
    cat > "${STAGE}/status.sh" <<'EOF'
#!/bin/bash
# 查看 simple-nginx 与 nginx 运行状态
cd "$(cd "$(dirname "$0")" && pwd)"

# 容器内僵尸进程 kill -0 仍会成功，按 /proc 状态排除
is_alive() {
    local pid="$1" st=""
    kill -0 "${pid}" 2>/dev/null || return 1
    if [ -r "/proc/${pid}/stat" ]; then
        st="$(awk '{print $3}' "/proc/${pid}/stat" 2>/dev/null || true)"
        [ "${st}" = "Z" ] && return 1
    fi
    return 0
}

code=0
if [ -f "./server.pid" ]; then
    pid="$(tr -d '[:space:]' < "./server.pid" 2>/dev/null || true)"
    if [ -n "${pid}" ] && is_alive "${pid}"; then
        echo "simple-nginx：运行中（PID ${pid}）"
    else
        echo "simple-nginx：未运行（残留 server.pid）"
        code=3
    fi
else
    echo "simple-nginx：未运行"
    code=3
fi

npid=""
for pf in "./nginx/logs/nginx.pid" "./nginx/run/nginx.pid" "./nginx/nginx.pid"; do
    [ -s "${pf}" ] || continue
    npid="$(tr -d '[:space:]' < "${pf}" 2>/dev/null || true)"
    [ -n "${npid}" ] && break
done
if [ -n "${npid}" ] && is_alive "${npid}"; then
    echo "nginx：运行中（PID ${npid}）"
else
    echo "nginx：未运行"
fi

exit "${code}"
EOF

    # 说明文件
    cat > "${STAGE}/README.txt" <<EOF
Simple Nginx 独立 Linux 版 ${VERSION}（linux-${ARCH}）
====================================================

这是一个可直接在普通 Linux（Debian / Ubuntu / fnOS 等 x86_64 或对应架构）上
运行的独立版本，不依赖 fnOS 环境，也不依赖系统安装 nginx、openssl 等。

包含内容：
  ${BIN_NAME}         服务端（Go 静态编译，仅用标准库）
  public/              前端页面（Vue 3 单页应用，无 CDN 依赖）
  nginx/               内置 nginx：静态编译的 nginx 二进制、默认配置与欢迎页
  start.sh / stop.sh   后台启动 / 停止脚本
  status.sh            查看运行状态

快速开始：
  解压后进入目录执行：
    ./start.sh
  浏览器访问：
    http://<服务器IP>:12400/
  首次登录默认账号：admin / 123456（请登录后尽快在右上角修改密码）

常用操作：
  前台运行（便于查看日志，Ctrl+C 退出）：
    ./simple-nginx
  指定端口（默认 12400）：
    wizard_port=8080 ./start.sh
  停止：
    ./stop.sh
  查看状态：
    ./status.sh

目录与配置：
  ./data/auth.json            账号凭证（首次启动自动生成）
  ./logs/simple-nginx.log     start.sh 启动时的服务端运行日志
  ./nginx/conf/nginx.conf     主配置
  ./nginx/conf.d/*.conf       站点配置
  ./nginx/logs/               nginx 的 error.log / access.log
  ./nginx/html/               nginx 默认欢迎页
  ./nginx/sbin/nginx          内置 nginx 二进制

说明：
  1. 首次在面板里点击“启动”后 nginx 才会开始监听端口；nginx 相关配置均可在面板中
     编辑，每次保存都会自动保留最近 30 个历史版本。
  2. nginx 以 nobody 用户运行，站点目录（如 /var/www、/srv 等）需保证该用户可读；
     若监听 1024 以下端口或无权限读取的目录，请以 root 运行或用端口转发。
  3. 如需开机自启，可用 systemd 托管（示例，按实际路径修改）：
       [Unit]
       Description=Simple Nginx
       After=network.target
       [Service]
       Type=forking
       PIDFile=/opt/simple-nginx/server.pid
       ExecStart=/opt/simple-nginx/start.sh
       ExecStop=/opt/simple-nginx/stop.sh
       Restart=on-failure
       [Install]
       WantedBy=multi-user.target
EOF

    chmod 755 "${STAGE}/${BIN_NAME}" "${STAGE}/nginx/sbin/nginx" \
        "${STAGE}/nginx/nginx-control" "${STAGE}/start.sh" \
        "${STAGE}/stop.sh" "${STAGE}/status.sh" 2>/dev/null || true
    chmod 644 "${STAGE}/README.txt" 2>/dev/null || true

    (cd "${DIST_DIR}" && tar -czf "${TARBALL}.tmp" "${PKG_NAME}" && mv -f "${TARBALL}.tmp" "${TARBALL}")
    log "独立 Linux 包已生成：${TARBALL}（$(wc -c < "${TARBALL}" | tr -d ' ') 字节）"
    log "  解压目录：${STAGE}"
else
    log "目标为 ${TARGET}，跳过独立 Linux 包"
fi

# ---------- 6. fnOS 安装包（.fpk） ----------
if [ "${TARGET}" = "all" ] || [ "${TARGET}" = "fpk" ]; then
    log "[6/6] 打包 fnOS 安装包（fnpack build）"
    [ "${OUT_DIR}" = "${APP_SERVER}" ] || die "打包 .fpk 要求 OUT_DIR 为默认的 app/server（当前：${OUT_DIR}）"
    [ -x "${ROOT}/fnpack" ] || chmod +x "${ROOT}/fnpack" 2>/dev/null || true
    [ -x "${ROOT}/fnpack" ] || die "fnpack 不可执行，请先执行：chmod +x ${ROOT}/fnpack"
    # 先移除旧包，确保下面校验的是本次生成的文件
    FPK_NAME="$(awk -F'=' '
        /^[[:space:]]*appname[[:space:]]*=/ {
            v = $2
            gsub(/^[[:space:]]+|[[:space:]]+$/, "", v)
            gsub(/\r/, "", v)
        }
        END { print v }
    ' "${ROOT}/manifest" 2>/dev/null || true)"
    FPK_NAME="${FPK_NAME:-simple-nginx}"
    rm -f "${ROOT}/${FPK_NAME}.fpk"
    (cd "${ROOT}" && ./fnpack build)
    FPK_FILE="${ROOT}/${FPK_NAME}.fpk"
    if [ ! -f "${FPK_FILE}" ]; then
        FPK_FILE="$(ls -t "${ROOT}"/*.fpk 2>/dev/null | head -n 1 || true)"
    fi
    [ -n "${FPK_FILE}" ] && [ -f "${FPK_FILE}" ] || die "fnpack build 未生成 .fpk 文件"
    log "fnOS 安装包已生成：${FPK_FILE}（$(wc -c < "${FPK_FILE}" | tr -d ' ') 字节）"
else
    log "目标为 ${TARGET}，跳过 fnOS 安装包（.fpk）"
fi
