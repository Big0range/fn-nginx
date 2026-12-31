# Simple Nginx

在 fnOS 上管理一个内置 Nginx 的轻量面板：直接编辑配置、启动/停止/重载、查看负载与调整常用性能参数。

前端是单文件页面（`app/server/public/index.html`，无 CDN 依赖），后端为 Express，负责读写 `nginx.conf`、`conf.d/*.conf` 并调用内置的 Nginx 二进制。

## 功能

- **账号登录**：首次启动自动初始化默认账号 `admin` / 密码 `123456`，凭证保存在 `$TRIM_PKGVAR/data/auth.json`（PBKDF2 加盐哈希，不存明文）；除登录相关接口外，所有管理接口都需要登录会话。登录后可在左侧边栏底部账号入口修改账号与密码、退出登录；仍使用默认密码时页面顶部会持续提醒
- **配置管理**：`conf.d/*.conf` 新建、编辑、删除；`nginx.conf` 主配置可直接编辑（不可删除）
  - Nginx 语法高亮、行号、Tab 缩进、`Ctrl/Cmd + S` 保存
  - 未保存切换文件时拦截提醒；文件名白名单校验，防路径穿越
  - 每次保存配置、性能参数调整、删除前均自动记录历史版本（保留最近 30 个），可在编辑器“历史”中查看任意版本内容并一键回滚
- **进程控制**：启动 / 强制停止 / 重载（停止发送 SIGTERM，3 秒内未退出则 SIGKILL 并清理 pid 文件），顶部状态胶囊显示运行状态与 PID（6 秒轮询），并显示 Nginx 版本号
- **负载状态**：活动连接、accepts、handled、requests、Reading / Writing / Waiting、worker 数量 / CPU / 内存，可收起展开
- **性能调整**：`worker_processes`、`worker_connections`、`keepalive_timeout`、`gzip` 等 10 个指令的展示与编辑，未配置项标注 nginx 默认值
- **日志查看**：支持 error/access 及自定义日志路径，展示文件大小，支持文件存在时下载完整日志文件、清空日志（需确认，截断保留文件）、删除日志文件（需确认，删除后会通知 Nginx 重新打开日志）与按关键词/级别筛选
- **意见反馈**：左侧边栏底部“意见反馈”入口，弹窗提供 GitHub Issues 与邮件（957779152@qq.com）两种反馈方式，支持复制邮箱地址

## 目录结构

```
.
├── manifest                  # fnOS 应用元信息（应用名、服务端口、依赖 nodejs_v24 等）
├── fnpack                    # 打包工具
├── cmd/                      # fnOS 生命周期脚本（main / install / uninstall / upgrade ...）
├── config/
│   ├── privilege             # 运行权限（run-as: package）
│   └── resource              # 共享目录声明
├── app/
│   ├── ui/                   # 桌面入口配置与图标
│   │   └── config            # iframe 入口，经统一网关 /app/simple-nginx 访问
│   └── server/
│       ├── app.js            # Express 入口
│       ├── routes/api.js     # 管理接口
│       ├── utils/nginx.js    # 配置解析、进程控制、负载与性能参数
│       ├── config/index.js   # 路径与环境变量统一出口
│       ├── public/index.html # 管理页面
│       └── nginx/
│           ├── sbin/nginx    # Linux x86_64 二进制
│           ├── conf/         # nginx.conf 及默认配置文件
│           ├── conf.d/       # 站点配置目录
│           └── nginx-control # 命令行启停脚本（start|stop|reload|test）
└── nginx-demo.fpk            # 打包产物示例
```

## 开发运行

```bash
cd app/server
npm install
npm start          # node ./bin/www
```

访问 `http://localhost:12400`（未设置环境变量时的默认端口）。本地未设置 `TRIM_APPDEST` 时只监听 TCP 端口，不启用统一网关。

生产环境由 fnOS 注入 `TRIM_APPDEST` 后只监听 `${TRIM_APPDEST}/app.sock`，桌面入口通过统一网关打开：`https://<NAS 域名>/app/simple-nginx`。

### Go 版服务（go-server）

`go-server/` 是与 `app/server` 完全独立的 Go 实现（仅使用标准库），接口、配置解析、账号认证、历史记录、备份 zip、环境变量与 Node 版保持一致，不引用 Node 服务的任何文件；自带的 `go-server/nginx` 与 `go-server/public` 均在本目录内。前端 `npm run build` 会同时产出 `app/server/public` 和 `go-server/public` 两份静态资源。

```bash
cd html && npm run build      # 同时生成 Node / Go 两份前端
cd ../go-server
go build -o go-server .       # 本地 Windows 开发
GOOS=linux GOARCH=amd64 go build -o go-server .   # 部署到 fnOS 的 Linux 可执行文件
./go-server                   # 默认端口 12400，读取同目录 nginx/、public/、data/
```

应用根目录优先取可执行文件所在目录（需含 `nginx/`），其次当前工作目录；生产环境设置 `TRIM_PKGVAR` 后 nginx 运行目录与数据目录分别落在 `$TRIM_PKGVAR/nginx`、`$TRIM_PKGVAR/data`，设置 `TRIM_APPDEST` 后监听 `${TRIM_APPDEST}/app.sock` 并自动把 `go-server/nginx` 复制到运行目录后启动 Nginx。

### 打包为独立 Linux 目录（package-linux.sh）

`package-linux.sh` 会把 Linux 版 `go-server` 可执行文件、前端页面 `public/` 和内置 `nginx/`（配置、站点、二进制、`nginx-control`）整合进一个自包含目录，并生成对应的 `.tar.gz`，不包含任何 Windows 产物：

```bash
./package-linux.sh                # 默认 linux/amd64，输出 dist/fn-nginx-linux-amd64/ 与同名 .tar.gz
ARCH=arm64 ./package-linux.sh     # 交叉编译 arm64
SKIP_WEB=1 ./package-linux.sh     # 跳过前端构建，复用已有 public
MAKE_TAR=0 ./package-linux.sh     # 只生成目录，不压缩
```

产物目录：

```
dist/fn-nginx-linux-amd64/
├── go-server        # Linux 服务端（CGO 关闭、-s -w 静态编译）
├── public/          # 前端页面
├── nginx/           # sbin/nginx、conf、conf.d、html、nginx-control（不含 history/logs/data）
└── README.txt       # 运行说明
```

解压到 Linux 后直接 `./go-server` 即可，默认端口 12400，首次启动自动初始化账号 `admin` / `123456`。

### 在 Windows 上开发

仓库内的 Nginx 是 Linux ELF 二进制，Windows 下无法执行，因此：

- 进程状态恒为“已停止”，启动/停止/重载会返回明确错误提示
- 版本号仍可显示（执行不了时从二进制文件内容中提取版本字符串）
- 负载数据为 `null`，页面显示 `—`
- 配置读写、性能参数编辑不受影响（只改文件，不依赖执行 Nginx）

## 访问方式（统一网关）

应用通过 fnOS 统一网关接入，不再依赖 HTTP 端口直连，因此宿主为 HTTPS 时也不会被浏览器的混合内容策略拦截：

- `app/ui/config` 声明 `gatewayPrefix: /app/simple-nginx`、`gatewaySocket: app.sock`
- 服务在 `${TRIM_APPDEST}/app.sock` 监听 Unix Socket，启动时清理残留 socket 文件并 `chmod 0666`
- 同一进程只有一个监听端点：设置了 `TRIM_APPDEST` 时只监听 Socket，未设置时（本地开发）才监听 TCP 端口
- 网关先校验 NAS 登录态，再把 `/app/simple-nginx/**` 原样转发到该 Socket
- 服务端统一剥掉 `/app/simple-nginx` 前缀，路由仍是 `/` 与 `/api/**`；前端按 `location.pathname` 自动补前缀
- 转发请求会带上 `X-Trim-Userid` / `X-Trim-Isadmin` / `X-Trim-Username`，当前仅依赖网关的登录校验，未做额外业务鉴权
- `protocol` 与 `port` 对网关入口无效，`app/ui/config` 中不再声明

## 路径与环境变量

所有路径由 `app/server/config/index.js` 统一计算：

| 变量                                | 说明                              | 生产环境                             | 本地开发                           |
| ----------------------------------- | --------------------------------- | ------------------------------------ | ---------------------------------- |
| `TRIM_PKGVAR`                       | 应用数据目录                      | 由 fnOS 注入                         | 未设置                             |
| `TRIM_APPDEST`                      | 应用安装目录                      | 由 fnOS 注入，网关 Socket 为 `$TRIM_APPDEST/app.sock` | 未设置（不启用网关） |
| `TRIM_SERVICE_PORT` / `wizard_port` | 服务端口                          | 由 fnOS 注入（对应 manifest 的 `service_port`） | 12400                    |
| `NGINX`                             | nginx 二进制                      | `$TRIM_PKGVAR/nginx/sbin/nginx`      | `app/server/nginx/sbin/nginx`      |
| `NGINX_P`                           | `-p` 前缀目录                     | `$TRIM_PKGVAR/nginx`                 | `app/server/nginx`                 |
| `NGINX_C`                           | 主配置 `-c`                       | `$TRIM_PKGVAR/nginx/conf/nginx.conf` | `app/server/nginx/conf/nginx.conf` |
| `NGINX_D`                           | 站点配置目录                      | `$TRIM_PKGVAR/nginx/conf.d`          | `app/server/nginx/conf.d`          |
| `NGINX_STUB_URL`                    | 可选，直接指定 `stub_status` 地址 | —                                    | —                                  |
| `DATA_DIR`                          | 应用持久化数据目录                | `$TRIM_PKGVAR/data`                  | `app/server/data`                  |
| `AUTH_FILE`                         | 可选，覆盖账号凭证文件路径        | —                                    | 默认 `<DATA_DIR>/auth.json`        |

> `nginx-control` 脚本使用的是 `$TRIM_APPDEST/app/server/nginx/sbin/nginx`、`$TRIM_PKGETC/nginx`、`$TRIM_PKGVAR/nginx`。部署时请保证它与管理接口实际读写的配置目录一致，否则页面里改的配置不会被真正加载。

## HTTP 接口

统一约定：错误返回非 2xx 且 `{ "message": "..." }`；JSON 响应禁用缓存。

下表为服务内部路由；经统一网关访问时实际路径为 `/app/simple-nginx` + 对应路径（例如 `/app/simple-nginx/api/status`）。

| 方法   | 路径                                       | 说明                                     |
| ------ | ------------------------------------------ | ---------------------------------------- |
| GET    | `/api/auth/status`                         | 登录状态 `{ authenticated, username, usingDefault }` |
| POST   | `/api/auth/login`                          | 登录，body `{ username, password }`，成功后写入 HttpOnly 会话 Cookie `nginx_sid` |
| POST   | `/api/auth/logout`                         | 退出登录并清除会话                       |
| POST   | `/api/auth/account`                        | 修改账号/密码，body `{ username?, currentPassword, newPassword? }` |
| GET    | `/api/configs`                             | `conf.d` 配置列表 + 主配置元信息         |
| GET    | `/api/configs/:name`                       | 读取单个配置文件 `{ content }`           |
| PUT    | `/api/configs/:name`                       | 新建或覆盖，body `{ content }`           |
| DELETE | `/api/configs/:name`                       | 删除配置文件                             |
| GET    | `/api/main-config`                         | 读取主配置 `nginx.conf`                  |
| PUT    | `/api/main-config`                         | 保存主配置，body `{ content }`           |
| GET    | `/api/history?kind=main\|file&name=`        | 列出配置历史版本（按时间倒序）           |
| GET    | `/api/history/item?kind=&name=&id=`        | 读取某个历史版本内容                     |
| POST   | `/api/history/restore`                     | 回滚到指定历史版本，body `{ kind, name, id }` |
| GET    | `/api/status`                              | `{ running, pid, version }`              |
| GET    | `/api/load`                                | `{ stub, process }` 负载数据             |
| GET    | `/api/performance`                         | `{ items: [{ key, value, isDefault }] }` |
| PUT    | `/api/performance`                         | body `{ values }`，写回 `nginx.conf`     |
| GET    | `/api/logs?lines=&source=`                 | 读取日志末尾，返回行、文件大小 `size` 等 |
| GET    | `/api/logs/sources`                        | 日志来源列表                             |
| GET    | `/api/logs/download?source=`               | 下载完整日志文件                         |
| POST   | `/api/logs/clear`                          | 清空日志文件，body `{ source }`          |
| POST   | `/api/logs/delete`                         | 删除日志文件，body `{ source }`          |
| POST   | `/api/start` / `/api/stop` / `/api/reload` | 启动 / 强制停止 / 重载 Nginx             |

除 `/api/auth/status`、`/api/auth/login`、`/api/auth/logout` 外，以上接口均需携带有效会话 Cookie（HttpOnly `nginx_sid`）。登录失败连续 8 次会锁定 60 秒；修改密码后其他已登录会话自动失效。

配置文件名校验规则：`[A-Za-z0-9_][A-Za-z0-9._-]*.conf`，禁止以 `.` 开头及包含 `..`。

历史版本存放在 Nginx 运行目录的 `history/` 下（`main/` 为 `nginx.conf`，`files/<name>/` 为各站点配置），每个文件最多保留最近 30 个版本；回滚同样经过语法校验。回滚后的内容就是所选历史版本，不会重复写入快照；仅当回滚前的内容不在历史记录中（例如文件被外部手工修改）时会补存一份“回滚前备份”。历史列表通过 `current` 字段标记与当前文件内容一致的版本。

### 性能参数写入规则

- 已存在的指令：原位替换第一次出现的值
- 缺失的指令：`worker_processes` 写入顶层，`worker_connections` 写入 `events {}`，其余写入 `http {}`
- 取值有白名单校验（`auto`/数字、`on|off`、压缩级别 `1-9`、尺寸 `1|20m|512k` 等）
- 保存后需点击“重载”才会生效

## 负载数据说明

- 连接与请求统计依赖 Nginx 的 `stub_status` 模块（`http_stub_status_module`）。**该模块不是 Nginx 默认编译项**，当前仓库自带的 `app/server/nginx/sbin/nginx`（1.16.1）未使用 `--with-http_stub_status_module` 编译，因此连接与请求数据不可用，面板会明确提示模块缺失。需要使用该统计时，请自行编译包含 `--with-http_stub_status_module` 的 Nginx 并替换二进制。
- 二进制支持该模块后，在主配置或站点配置中添加：

```nginx
location = /nginx_status {
    stub_status;
    allow 127.0.0.1;
    deny all;
}
```

仓库默认在 `conf.d/stub_status.conf` 提供了一份仅允许本机访问的 `stub_status` 配置（`server_name nginx_status.local`，与示例站点共用 12401 端口）；该文件为面板保留配置，不会出现在配置列表与站点总览中，也不能通过配置接口查看、修改或删除。旧安装的运行目录里若没有这个文件，可重新复制 `nginx` 目录或在面板中手动添加等效的 `location` 配置。

后端会从主配置和 `conf.d`（含 `include` 引入的文件）中解析 `stub_status` 所在 server 块的 location 路径、`listen` 端口 / 地址与 `server_name` 并请求对应地址；也可用环境变量 `NGINX_STUB_URL` 直接指定地址。未配置或访问失败时面板会显示对应原因。

- worker 数量 / CPU / 内存通过 `ps` 汇总 `nginx: worker process`，仅在 Linux 下可用，不依赖 `stub_status`。

## 构建与部署

在 Linux / fnOS 环境下执行（`fnpack` 为 Linux 二进制）：

```bash
./fnpack build      # 生成 .fpk 安装包
```

- 依赖 `nodejs_v24`（`install_dep_apps`），安装后由 `cmd/install_callback` 执行 `npm install`
- 服务通过 `cmd/main` 启动，PID 记录在 `$TRIM_PKGVAR/app.pid`，日志写入 `$TRIM_PKGVAR/info.log`
- 桌面入口为 iframe，经统一网关 `/app/simple-nginx` 访问（`app/ui/config`）

### 重新编译 Nginx 二进制

`build-nginx.sh` 会把 OpenSSL、PCRE2、zlib 以及 libc 全部静态链接进 `app/server/nginx/sbin/nginx`，产物不依赖 `libssl.so.3`、`libc.so.6` 等任何 `.so`，拷到任意 x86_64 Linux 都能运行，不受目标机 glibc 版本限制（避免 `version 'GLIBC_2.34' not found`）。构建末尾会自动校验动态依赖，若仍有 `.so` 依赖则直接报错。

**推荐在 Alpine（musl）容器中构建**，避免 glibc 静态链接在域名解析（NSS）上的限制：

```bash
docker run --rm -v "<项目绝对路径>:/src" -w /src alpine:3.21 \
  sh -c "apk add --no-cache build-base wget perl linux-headers && sh ./build-nginx.sh"
```

Windows 的 Git Bash 下 `<项目绝对路径>` 形如 `/d/git/fnos-apps/fn-nginx`；Linux 下直接 `sh build-nginx.sh` 亦可（在 glibc 较新的机器上编出的 glibc 静态二进制仍可启动，但解析域名建议用上面的 Alpine 构建）。

可选：覆盖默认版本，或退回只静态 OpenSSL/PCRE2/zlib（`STATIC_LIBC=0`，不推荐）：

```bash
NGINX_VERSION=1.28.0 OPENSSL_VERSION=3.5.10 PCRE2_VERSION=10.50 ZLIB_VERSION=1.3.2 sh build-nginx.sh
```
