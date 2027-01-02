#!/usr/bin/env bash
# 若用 sh（dash）调用，自动重新以 bash 执行，避免 pipefail 等 bash 特性报错
if [ -z "${BASH_VERSION:-}" ]; then
    exec bash "$0" "$@"
fi
set -Eeuo pipefail

# =========================================
# Nginx 完全静态二进制编译脚本
# 平台：Linux x86_64
# 输出：go-server/nginx/sbin/nginx（再执行 package-linux.sh 同步到 app/server）
#
# 默认完全静态链接（含 libc）：不依赖 libssl.so.3 / libc.so.6 等任何 .so，
# 拷到任意 x86_64 Linux 都能跑，不受目标机 glibc 版本限制。
#
# 默认自动在 Alpine（musl）容器中构建（宿主机有 Docker 时拉起 alpine:3.21），
# 避免 glibc 静态链接的 NSS 解析限制；容器内（或本机就是 Alpine / USE_DOCKER=0）
# 时直接编译。等价的手动 docker 命令：
#   docker run --rm --network host -v "<项目绝对路径>:/src" -w /src alpine:3.21 \
#     sh -c "apk add --no-cache build-base wget perl linux-headers bash && sh ./build-nginx.sh"
#
# 可通过环境变量覆盖：
#   NGINX_VERSION / OPENSSL_VERSION / PCRE2_VERSION / ZLIB_VERSION
#   STATIC_LIBC=0      只静态 OpenSSL/PCRE2/zlib，libc 保持动态（不推荐）
#   USE_DOCKER=1|0     强制使用 / 禁用 Docker（默认 auto：非容器且 Docker 可用时使用）
#   ALPINE_IMAGE       Docker 镜像，默认 alpine:3.21
#   ALPINE_PACKAGES    容器内安装的构建依赖
#   DOCKER_NETWORK     容器网络模式，默认 Linux 用 host，其他平台用 bridge
#   BUILD_PROXY        容器内 http(s) 代理；不设置时沿用环境代理或自动探测本机代理端口，
#                      设为空字符串则强制不使用代理
# =========================================

NGINX_VERSION="${NGINX_VERSION:-1.30.9}"
OPENSSL_VERSION="${OPENSSL_VERSION:-3.5.10}"   # OpenSSL 3.5 LTS，支持至 2030-04
PCRE2_VERSION="${PCRE2_VERSION:-10.50}"
ZLIB_VERSION="${ZLIB_VERSION:-1.3.2}"
STATIC_LIBC="${STATIC_LIBC:-1}"
# nginx 未在配置里写 user 指令时使用的默认运行用户/组（编译期写入）
# Debian/Ubuntu 没有 nobody 组（只有 nogroup 组），Alpine 两者都有；
# 因此显式指定 nogroup，避免 Alpine 容器自动探测成 nobody 组导致 Debian/Ubuntu 上
# `nginx: [emerg] getgrnam("nobody") failed`。RHEL 系可设 NGINX_RUN_GROUP=nobody。
NGINX_RUN_USER="${NGINX_RUN_USER:-nobody}"
NGINX_RUN_GROUP="${NGINX_RUN_GROUP:-nogroup}"

PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# =========================================
# Docker 构建入口
#   - 宿主机上执行且 Docker 可用：挂载项目目录到 /src，在 alpine 容器内重新执行本脚本
#   - 容器内（BUILD_IN_CONTAINER=1 / /.dockerenv）、原生 Alpine 或 USE_DOCKER=0：走本机编译
# =========================================

is_in_container() {
    [ "${BUILD_IN_CONTAINER:-0}" = "1" ] && return 0
    [ -f /.dockerenv ] && return 0
    [ -f /run/.containerenv ] && return 0
    # 原生 Alpine 本身就是 musl，直接本地编译即可
    [ -f /etc/alpine-release ] && return 0
    return 1
}

# 选择容器内使用的代理：优先显式 BUILD_PROXY，其次环境变量，最后探测本机常见代理端口
resolve_build_proxy() {
    if [ "${BUILD_PROXY+set}" = "set" ]; then
        printf '%s' "${BUILD_PROXY}"
        return 0
    fi
    local p="${https_proxy:-${HTTPS_PROXY:-${http_proxy:-${HTTP_PROXY:-}}}}"
    if [ -n "${p}" ]; then
        printf '%s' "${p}"
        return 0
    fi
    local port
    for port in 7890 7897 10809 1080; do
        if (exec 3<>"/dev/tcp/127.0.0.1/${port}") 2>/dev/null; then
            printf 'http://127.0.0.1:%s' "${port}"
            return 0
        fi
    done
    return 0
}

if ! is_in_container && [ "${USE_DOCKER:-auto}" != "0" ]; then
    if command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
        DOCKER_IMAGE="${ALPINE_IMAGE:-alpine:3.21}"
        DOCKER_PACKAGES="${ALPINE_PACKAGES:-build-base wget perl linux-headers bash}"
        HOST_OS="$(uname -s 2>/dev/null || echo unknown)"
        IS_WINDOWS=0
        IS_DARWIN=0
        case "${HOST_OS}" in
            MINGW*|MSYS*|CYGWIN*) IS_WINDOWS=1 ;;
            Darwin) IS_DARWIN=1 ;;
        esac

        # Git Bash 下 Docker 需要 Windows 风格的挂载路径（如 C:/xxx）
        if [ "${IS_WINDOWS}" = "1" ]; then
            SRC_DIR="$(cd "${PROJECT_DIR}" && pwd -W 2>/dev/null || printf '%s' "${PROJECT_DIR}")"
        else
            SRC_DIR="${PROJECT_DIR}"
        fi

        # 网络模式：Linux 默认 host（容器内可直接访问宿主机 127.0.0.1 代理），其他平台默认 bridge
        DOCKER_NETWORK="${DOCKER_NETWORK:-auto}"
        if [ "${DOCKER_NETWORK}" = "auto" ]; then
            if [ "${IS_WINDOWS}" = "1" ] || [ "${IS_DARWIN}" = "1" ]; then
                DOCKER_NETWORK="bridge"
            else
                DOCKER_NETWORK="host"
            fi
        fi
        NET_ARGS=()
        if [ -n "${DOCKER_NETWORK}" ] && [ "${DOCKER_NETWORK}" != "none" ]; then
            NET_ARGS=(--network "${DOCKER_NETWORK}")
        fi

        PROXY="$(resolve_build_proxy)"
        EXTRA_ARGS=()
        # Docker Desktop 下容器内的 127.0.0.1 不指向宿主机，改写为 host.docker.internal
        if [ -n "${PROXY}" ] && { [ "${IS_WINDOWS}" = "1" ] || [ "${IS_DARWIN}" = "1" ]; }; then
            PROXY="$(printf '%s' "${PROXY}" | sed -E 's#(//)(127\.0\.0\.1|localhost)(:|/|$)#\1host.docker.internal\3#')"
            EXTRA_ARGS+=(--add-host=host.docker.internal:host-gateway)
        fi

        ENV_ARGS=(
            -e BUILD_IN_CONTAINER=1
            -e "NGINX_VERSION=${NGINX_VERSION}"
            -e "OPENSSL_VERSION=${OPENSSL_VERSION}"
            -e "PCRE2_VERSION=${PCRE2_VERSION}"
            -e "ZLIB_VERSION=${ZLIB_VERSION}"
            -e "STATIC_LIBC=${STATIC_LIBC}"
            -e "NGINX_RUN_USER=${NGINX_RUN_USER}"
            -e "NGINX_RUN_GROUP=${NGINX_RUN_GROUP}"
        )
        if [ -n "${PROXY}" ]; then
            ENV_ARGS+=(
                -e "http_proxy=${PROXY}"
                -e "https_proxy=${PROXY}"
                -e "HTTP_PROXY=${PROXY}"
                -e "HTTPS_PROXY=${PROXY}"
            )
        fi
        # 非 Windows/macOS 时把宿主机 uid/gid 传进容器，构建完把产物属主改回当前用户
        if [ "${IS_WINDOWS}" = "0" ] && [ "${IS_DARWIN}" = "0" ]; then
            ENV_ARGS+=(-e "HOST_UID=$(id -u)" -e "HOST_GID=$(id -g)")
        fi

        DOCKER_ENV=()
        if [ "${IS_WINDOWS}" = "1" ]; then
            # 防止 Git Bash 把容器内的 /src 等绝对路径参数错误转换
            DOCKER_ENV=(env MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL='*')
        fi

        echo "Docker 构建：${DOCKER_IMAGE}（${SRC_DIR} -> /src，网络 ${DOCKER_NETWORK}）"
        if [ -n "${PROXY}" ]; then
            echo "容器代理：${PROXY}"
        fi

        exec "${DOCKER_ENV[@]}" docker run --rm \
            "${NET_ARGS[@]}" "${EXTRA_ARGS[@]}" "${ENV_ARGS[@]}" \
            -v "${SRC_DIR}:/src" -w /src \
            "${DOCKER_IMAGE}" \
            sh -c "apk add --no-cache ${DOCKER_PACKAGES} && exec bash ./build-nginx.sh"
    elif [ "${USE_DOCKER:-auto}" = "1" ]; then
        echo "错误：USE_DOCKER=1 但未找到可用的 Docker" >&2
        exit 1
    else
        echo "提示：未检测到可用的 Docker，回退到本机直接编译"
    fi
fi

BUILD_DIR="${PROJECT_DIR}/.build-nginx"
OUTPUT_DIR="${PROJECT_DIR}/go-server/nginx/sbin"

NGINX_TAR="nginx-${NGINX_VERSION}.tar.gz"
NGINX_URL="https://nginx.org/download/${NGINX_TAR}"
OPENSSL_TAR="openssl-${OPENSSL_VERSION}.tar.gz"
OPENSSL_URL="https://www.openssl.org/source/${OPENSSL_TAR}"
PCRE2_TAR="pcre2-${PCRE2_VERSION}.tar.gz"
PCRE2_URL="https://github.com/PCRE2Project/pcre2/releases/download/pcre2-${PCRE2_VERSION}/${PCRE2_TAR}"
ZLIB_TAR="zlib-${ZLIB_VERSION}.tar.gz"
ZLIB_URL="https://zlib.net/fossils/${ZLIB_TAR}"

NGINX_SRC="${BUILD_DIR}/nginx-${NGINX_VERSION}"
OPENSSL_SRC="${BUILD_DIR}/openssl-${OPENSSL_VERSION}"
PCRE2_SRC="${BUILD_DIR}/pcre2-${PCRE2_VERSION}"
ZLIB_SRC="${BUILD_DIR}/zlib-${ZLIB_VERSION}"

JOBS="$(nproc)"

echo "=================================="
echo " Nginx 完全静态二进制编译"
echo " Nginx:       ${NGINX_VERSION}"
echo " OpenSSL:     ${OPENSSL_VERSION}"
echo " PCRE2:       ${PCRE2_VERSION}"
echo " zlib:        ${ZLIB_VERSION}"
echo " STATIC_LIBC: ${STATIC_LIBC}"
echo " Run user/grp: ${NGINX_RUN_USER}/${NGINX_RUN_GROUP}"
echo " Output:      ${OUTPUT_DIR}/nginx"
echo "=================================="

# 架构检查
if [[ "$(uname -m)" != "x86_64" ]]; then
    echo "错误：仅支持 x86_64 Linux"
    exit 1
fi

# 编译依赖检查（OpenSSL 的 ./config 依赖 perl）
for cmd in gcc make wget tar perl; do
    command -v "$cmd" >/dev/null 2>&1 || {
        echo "缺少依赖：$cmd"
        exit 1
    }
done

mkdir -p "${BUILD_DIR}" "${OUTPUT_DIR}"

download() {
    local file="$1" url="$2" name="$3"
    if [[ -s "${BUILD_DIR}/${file}" ]]; then
        echo "  复用 ${name} ${file}"
    else
        echo "  下载 ${name} ${file}"
        wget -O "${BUILD_DIR}/${file}" "${url}"
    fi
}

extract() {
    local file="$1" dir="$2"
    rm -rf "${dir}"
    tar -xzf "${BUILD_DIR}/${file}" -C "${BUILD_DIR}"
}

# 下载源码（已缓存则跳过）
echo "[1/6] 准备源码"
download "${NGINX_TAR}"   "${NGINX_URL}"   "Nginx"
download "${OPENSSL_TAR}" "${OPENSSL_URL}" "OpenSSL"
download "${PCRE2_TAR}"   "${PCRE2_URL}"   "PCRE2"
download "${ZLIB_TAR}"    "${ZLIB_URL}"    "zlib"

# 解压源码
echo "[2/6] 解压源码"
extract "${NGINX_TAR}"   "${NGINX_SRC}"
extract "${OPENSSL_TAR}" "${OPENSSL_SRC}"
extract "${PCRE2_TAR}"   "${PCRE2_SRC}"
extract "${ZLIB_TAR}"    "${ZLIB_SRC}"

cd "${NGINX_SRC}"

# 编译配置：三个依赖都指定源码目录，nginx 会自行编译并链接 .a 静态库
#   --with-openssl   -> $OPENSSL/.openssl/lib/libssl.a + libcrypto.a（nginx 自动加 no-shared no-threads）
#   --with-pcre      -> $PCRE/.libs/libpcre2-8.a（自动识别 PCRE2 源码）
#   --with-zlib      -> $ZLIB/libz.a
#   --with-ld-opt=-static -> 连 libc 一起静态链接，彻底消除 GLIBC_x.xx not found
echo "[3/6] 配置编译（完全静态链接）"

CONFIGURE_ARGS=(
    --prefix=/opt/nginx
    --user="${NGINX_RUN_USER}"
    --group="${NGINX_RUN_GROUP}"
    --sbin-path=/opt/nginx/sbin/nginx
    --conf-path=conf/nginx.conf
    --pid-path=run/nginx.pid
    --lock-path=run/nginx.lock
    --error-log-path=logs/error.log
    --http-log-path=logs/access.log
    --with-openssl="${OPENSSL_SRC}"
    --with-openssl-opt="no-shared no-tests"
    --with-pcre="${PCRE2_SRC}"
    --with-pcre-jit
    --with-zlib="${ZLIB_SRC}"
    --with-threads
    --with-file-aio
    --with-http_ssl_module
    --with-http_v2_module
    --with-http_realip_module
    --with-http_gzip_static_module
    --with-http_stub_status_module
    --with-stream
    --with-stream_ssl_module
)

if [[ "${STATIC_LIBC}" == "1" ]]; then
    CONFIGURE_ARGS+=(--with-ld-opt="-static")
fi

./configure "${CONFIGURE_ARGS[@]}"

# 编译
echo "[4/6] 编译二进制"
make -j"${JOBS}"

# 只提取 nginx 二进制，不执行 make install
echo "[5/6] 提取二进制"
cp objs/nginx "${OUTPUT_DIR}/nginx"
chmod 755 "${OUTPUT_DIR}/nginx"

if command -v strip >/dev/null 2>&1; then
    strip --strip-all "${OUTPUT_DIR}/nginx"
fi

# 校验运行时动态依赖：完全静态模式下不允许任何 .so 依赖
echo "[6/6] 校验动态依赖"
check_dynamic_deps() {
    local bin="$1" deps bad
    if command -v readelf >/dev/null 2>&1; then
        deps="$(readelf -d "${bin}" 2>/dev/null | sed -n 's/.*(NEEDED).*\[\([^]]*\)\].*/\1/p' || true)"
    elif command -v ldd >/dev/null 2>&1; then
        if ldd "${bin}" 2>&1 | grep -qi 'not a dynamic executable\|statically linked'; then
            deps=""
        else
            deps="$(ldd "${bin}" \
                | awk '/=>/ {print $1} /^[[:space:]]*\/[^[:space:]]+[[:space:]]*\(0x/ {print $1}' \
                | xargs -r -n1 basename)"
        fi
    else
        echo "警告：未找到 readelf/ldd，跳过动态依赖校验"
        return 0
    fi

    echo "运行时动态依赖："
    if [[ -n "${deps}" ]]; then
        echo "${deps}" | sed 's/^/  - /'
    else
        echo "  （无，完全静态链接）"
    fi

    if [[ "${STATIC_LIBC}" == "1" ]]; then
        if [[ -n "${deps}" ]]; then
            echo "错误：完全静态模式下仍存在动态库依赖，拷到老系统可能报 GLIBC_x.xx not found："
            echo "${deps}" | sed 's/^/  - /'
            exit 1
        fi
    else
        bad="$(printf '%s\n' "${deps}" | grep -Ei '^lib(ssl|crypto|pcre|pcre2-8|z)\.so' || true)"
        if [[ -n "${bad}" ]]; then
            echo "错误：二进制仍依赖以下动态库，静态链接未生效："
            echo "${bad}" | sed 's/^/  - /'
            exit 1
        fi
    fi
}

check_dynamic_deps "${OUTPUT_DIR}/nginx"

# 容器内以 root 构建，把产物与下载缓存目录的属主改回宿主机用户，避免仓库里出现 root 属主文件
if [ "${BUILD_IN_CONTAINER:-0}" = "1" ] && [ "$(id -u)" = "0" ] \
    && [ -n "${HOST_UID:-}" ] && [ -n "${HOST_GID:-}" ]; then
    chown -R "${HOST_UID}:${HOST_GID}" "${OUTPUT_DIR}" 2>/dev/null || true
    chown -R "${HOST_UID}:${HOST_GID}" "${BUILD_DIR}" 2>/dev/null || true
fi

# 验证
echo
echo "========== 编译结果 =========="
"${OUTPUT_DIR}/nginx" -V 2>&1

echo
if [ -f /etc/alpine-release ]; then
    echo "构建机 libc：musl $(cat /etc/alpine-release)"
elif command -v ldd >/dev/null 2>&1; then
    echo "构建机 libc：$(ldd --version 2>&1 | head -n1)"
fi
if [[ "${STATIC_LIBC}" == "1" ]]; then
    echo "二进制已完全静态链接，不依赖目标机 glibc 版本。"
else
    echo "提示：STATIC_LIBC=0 下 libc 仍为动态链接，目标机 glibc 版本需不低于构建机。"
fi
echo "二进制位置：${OUTPUT_DIR}/nginx"
echo "编译成功！"
