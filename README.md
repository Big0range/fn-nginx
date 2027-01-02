# Simple Nginx

在 fnOS 上管理一个内置 Nginx 的轻量面板：直接编辑配置、启动/停止/重载、查看负载与调整常用性能参数。

前端为 Vue 3 + Naive UI 单页应用（构建产物在 `app/server/public/`，无 CDN 依赖），后端为 Go 服务（源码在 `go-server/`，仅用标准库），负责读写 `nginx.conf`、`conf.d/*.conf` 并调用内置的 Nginx 二进制。

## 功能

- **账号登录**：首次启动自动初始化默认账号 `admin` / 密码 `123456`，凭证保存在 `$TRIM_PKGVAR/data/auth.json`（PBKDF2 加盐哈希，不存明文）；除登录相关接口外，所有管理接口都需要登录会话。顶栏右上角账号为下拉菜单，提供「修改密码」（修改账号与密码、退出登录）与「重置功能」（清空本地全部数据——站点的配置、配置历史、日志、账号等全部删除，并重新把应用包内的默认 nginx 目录复制到运行目录，账号密码恢复为 `admin` / `123456`，当前登录失效）；仍使用默认密码时页面顶部会持续提醒
- **配置管理**：`conf.d/*.conf` 新建、编辑、删除；`nginx.conf` 主配置可直接编辑（不可删除）
  - Nginx 语法高亮、行号、Tab 缩进、`Ctrl/Cmd + S` 保存
  - 未保存切换文件时拦截提醒；文件名白名单校验，防路径穿越
  - 每次保存配置、性能参数调整、删除前均自动记录历史版本（保留最近 30 个），可在编辑器“历史”中查看任意版本内容并一键回滚，也可清空当前配置的全部历史版本（需确认，不影响当前配置文件内容）
- **进程控制**：启动 / 强制停止 / 重载（停止发送 SIGTERM，3 秒内未退出则 SIGKILL 并清理 pid 文件），顶部状态胶囊显示运行状态与 PID（6 秒轮询），并显示 Nginx 版本号
- **负载状态**：活动连接、accepts、handled、requests、Reading / Writing / Waiting、worker 数量 / CPU / 内存，可收起展开
- **性能调整**：`worker_processes`、`worker_connections`、`keepalive_timeout`、`gzip` 等 10 个指令的展示与编辑，未配置项标注 nginx 默认值
- **日志查看**：支持 error/access 及自定义日志路径（在服务器文件选择器中浏览目录并选择日志文件，仅显示目录与日志文件，支持快捷入口、路径跳转和筛选；fnOS「应用设置 → 访问权限」中授权的目录与 data-share 共享目录会作为快捷入口列出，在线修改授权后无需重启即生效），通过 SSE 实时推送日志（先下发尾部快照，再增量追加新行，自动处理文件截断/轮转/删除重建，可关闭实时推送或手动重连），展示文件大小，支持文件存在时下载完整日志文件、清空日志（需确认，截断保留文件）、删除日志文件（需确认，删除后会通知 Nginx 重新打开日志）与按关键词/级别筛选
- **配置备份**：侧边栏 `conf.d` 分组标题右侧的导出 / 导入按钮，仅针对 `conf.d` 下的 `.conf` 与 `.conf.disabled` 文件（不包含 `nginx.conf` 与内置的 `stub_status.conf`）。导出为 zip（包内直接是 `xxx.conf` 文件，不含 `conf.d/` 目录层级）；导入支持 zip 根目录或任意层级 `conf.d/` 下的配置文件，同名时可选跳过或覆盖，导入后自动做语法校验失败回滚
- **意见反馈**：左侧边栏底部“意见反馈”入口，弹窗提供 GitHub Issues 与邮件（957779152@qq.com）两种反馈方式，支持复制邮箱地址

## 目录结构

```
.
├── manifest                  # fnOS 应用元信息（应用名、服务端口等）
├── package-linux.sh          # 打包脚本：可选生成 .fpk / 独立 Linux 包 / 两者（默认 all）
├── build-nginx.sh            # 静态编译 Nginx 二进制到 go-server/nginx/sbin/nginx
├── cmd/                      # fnOS 生命周期脚本（main / install / uninstall / upgrade ...）
├── config/
│   ├── privilege             # 运行权限（run-as: package）
│   └── resource              # 共享目录声明
├── html/                     # 前端源码（Vue 3 + TypeScript + Naive UI + Vite）
├── go-server/                # Go 服务端源码（独立自包含，含自带 nginx/ 与构建出的 public/）
│   ├── *.go                  # 入口、接口、认证、nginx 控制、历史、日志、备份等
│   ├── nginx/                # 内置 nginx 资源（conf、conf.d、html、sbin/nginx、nginx-control）
│   └── public/               # 前端构建产物（npm run build 自动同步）
└── app/
    ├── ui/                   # 桌面入口配置与图标（iframe 经统一网关 /app/simple-nginx 访问）
    └── server/               # fnOS 应用包内的服务端目录，由 package-linux.sh 生成：
        ├── simple-nginx      # Linux 可执行文件（Go 静态编译）
        ├── public/           # 前端页面
        └── nginx/            # 内置 nginx（不含 history/logs/data）
dist/                         # 独立 Linux 发行包（由 package-linux.sh 生成，已 gitignore）
├── simple-nginx-1.1.1-linux-amd64/          # 解压目录（服务端 + 前端 + nginx + 启停脚本）
└── simple-nginx-1.1.1-linux-amd64.tar.gz    # 压缩包
```

## 开发运行

后端只有 Go 实现（`go-server/`），本地开发时后端与前端开发服务器分别启动：

```bash
# 终端 1：启动后端（默认 12400，读取 go-server/nginx 与 go-server/public）
cd go-server
go run .

# 终端 2：启动前端开发服务器（热更新，/api 代理到 127.0.0.1:12400）
cd html
npm install
npm run dev        # http://localhost:5173
```

也可以不启前端开发服务器：`cd html && npm run build` 后直接访问 `http://localhost:12400`。未设置 `TRIM_APPDEST` 时只监听 TCP 端口，不启用统一网关；生产环境由 fnOS 注入 `TRIM_APPDEST` 后只监听 `${TRIM_APPDEST}/app.sock`。

应用根目录优先取可执行文件所在目录（需含 `nginx/`），其次当前工作目录；生产环境设置 `TRIM_PKGVAR` 后 nginx 运行目录与数据目录分别落在 `$TRIM_PKGVAR/nginx`、`$TRIM_PKGVAR/data`，设置 `TRIM_APPDEST` 后监听 `${TRIM_APPDEST}/app.sock` 并自动把 `nginx/` 复制到运行目录后启动 Nginx。

### 打包（package-linux.sh）

`package-linux.sh` 会编译 Linux 版 Go 服务端、准备前端页面并复制内置 `nginx/` 到 `app/server/`，再按目标打包：**fnOS 安装包 `.fpk`**、**独立 Linux 发行包**（`dist/*.tar.gz`），或者两者都打。第一个参数（或 `TARGET` 环境变量）选择目标，默认 `all`：

```bash
./package-linux.sh                # 默认 all：同时生成 .fpk 与 dist 独立 Linux 包
./package-linux.sh fpk            # 只生成 fnOS 安装包 simple-nginx.fpk
./package-linux.sh linux          # 只生成 dist/simple-nginx-<version>-linux-<arch>.tar.gz
./package-linux.sh all            # 两者都生成
TARGET=fpk ./package-linux.sh     # 也可用环境变量指定目标
ARCH=arm64 ./package-linux.sh linux       # 交叉编译 arm64（独立包名同步为 linux-arm64）
SKIP_WEB=1 ./package-linux.sh     # 跳过前端构建，复用已有 public
SKIP_GO=1 ./package-linux.sh      # 跳过 Go 编译，复用已有 app/server/simple-nginx
OUT_DIR=/path/to/dir ./package-linux.sh linux     # 服务端组装到其他目录（仅 linux 目标可用）
DIST_DIR=/path/to/dist ./package-linux.sh linux   # 指定独立 Linux 包输出目录
```

- `fpk`：调用系统 `fnpack build`（需已安装 fnpack 并在 `PATH` 中）生成 `simple-nginx.fpk`（只走 `fnpack`，不生成独立包）
- `linux`：只生成独立 Linux 包，不调用 `fnpack`、不产生 `.fpk`
- `all`：先生成独立 Linux 包，再调用 `fnpack build`
- 目标非法时会直接报错退出（可选 `all` / `fpk` / `linux`，别名 `fnpack`、`standalone`）

生成的 `app/server/` 结构：

```
app/server/
├── simple-nginx     # Linux 服务端（CGO 关闭、-s -w 静态编译）
├── public/          # 前端页面（index.html + assets）
└── nginx/           # sbin/nginx、conf、conf.d、html、nginx-control（不含 history/logs/data）
```

选择 `linux` 或 `all` 目标时生成的独立 Linux 版本（`dist/simple-nginx-<version>-linux-<arch>/` 与同名 `.tar.gz`，版本号取自 `manifest`）：

```
simple-nginx-1.1.1-linux-amd64/
├── simple-nginx     # 服务端（Go 静态编译）
├── public/          # 前端页面
├── nginx/           # 内置 nginx（conf / conf.d / html / sbin/nginx / nginx-control）
├── start.sh         # 后台启动（nohup，PID 写入 server.pid，日志 logs/simple-nginx.log）
├── stop.sh          # 先优雅停止 nginx，再停止服务端
├── status.sh        # 查看服务端与 nginx 运行状态
└── README.txt       # 使用说明（解压即可运行，不依赖 fnOS）
```

独立 Linux 版本解压后在目录内执行 `./start.sh` 即可，默认端口 12400（可用 `wizard_port=8080 ./start.sh` 覆盖），首次启动自动初始化账号 `admin` / `123456`；也可在前台直接 `./simple-nginx`。独立包数据保存在同目录 `data/` 与 `nginx/logs/`，不依赖 `TRIM_*` 环境变量，不包含任何 Windows 可执行文件。

> 执行权限：在 Linux 上运行本脚本会为 `simple-nginx`、`nginx/sbin/nginx`、`nginx/nginx-control` 设置 `0755`；若在 Windows Git Bash 下执行，脚本无法给 ELF 文件写可执行位（会给出提示），请在 Linux 上打包或手动 `chmod 755`。运行时也有兜底：`cmd/main` 启动前会补 `simple-nginx` 的执行位，Go 服务执行 `nginx` 前及复制 `nginx/` 后也会自动补上可执行位。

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

所有路径由 `go-server/config.go` 统一计算（本地开发以 `go-server/` 目录为应用根目录）：

| 变量                                | 说明                              | 生产环境                             | 本地开发                           |
| ----------------------------------- | --------------------------------- | ------------------------------------ | ---------------------------------- |
| `TRIM_PKGVAR`                       | 应用数据目录                      | 由 fnOS 注入                         | 未设置                             |
| `TRIM_APPDEST`                      | 应用安装目录                      | 由 fnOS 注入，网关 Socket 为 `$TRIM_APPDEST/app.sock` | 未设置（不启用网关） |
| `TRIM_SERVICE_PORT` / `wizard_port` | 服务端口                          | 由 fnOS 注入（对应 manifest 的 `service_port`） | 12400                    |
| `NGINX`                             | nginx 二进制                      | `$TRIM_PKGVAR/nginx/sbin/nginx`      | `go-server/nginx/sbin/nginx`       |
| `NGINX_P`                           | `-p` 前缀目录                     | `$TRIM_PKGVAR/nginx`                 | `go-server/nginx`                  |
| `NGINX_C`                           | 主配置 `-c`                       | `$TRIM_PKGVAR/nginx/conf/nginx.conf` | `go-server/nginx/conf/nginx.conf`  |
| `NGINX_D`                           | 站点配置目录                      | `$TRIM_PKGVAR/nginx/conf.d`          | `go-server/nginx/conf.d`           |
| `NGINX_STUB_URL`                    | 可选，直接指定 `stub_status` 地址 | —                                    | —                                  |
| `DATA_DIR`                          | 应用持久化数据目录                | `$TRIM_PKGVAR/data`                  | `go-server/data`                   |
| `AUTH_FILE`                         | 可选，覆盖账号凭证文件路径        | —                                    | 默认 `<DATA_DIR>/auth.json`        |
| `TRIM_DATA_ACCESSIBLE_PATHS`        | 用户授权的可访问目录（`:` 分隔）  | 由 fnOS 注入；`cmd/config_callback` 与 `cmd/main` 同步到 `$TRIM_PKGVAR/data/accessible_paths.txt`，服务端浏览目录时读取 | 未设置                     |
| `TRIM_DATA_SHARE_PATHS`             | `data-share` 声明的共享目录（`:` 分隔） | 由 fnOS 注入；同步到 `$TRIM_PKGVAR/data/share_paths.txt` | 未设置                          |

> `manifest` 中 `disable_authorization_path = false` 用于在 fnOS 应用设置页显示「访问权限」入口，用户授权后目录会出现在日志文件选择器左侧快捷入口（`授权 · <目录名>` / `共享 · <目录名>`）。授权目录变更时 fnOS 只调用 `cmd/config_init` / `cmd/config_callback` 而不会重启应用，因此路径列表会写入 `$TRIM_PKGVAR/data/` 下的文本文件，由服务端实时读取；若无权限访问仍会返回 403 并提示到应用设置中授权。

> `nginx-control` 脚本使用脚本所在 `nginx/` 目录下的 `sbin/nginx`（不依赖安装路径），配置目录为 `$TRIM_PKGETC/nginx`、运行目录为 `$TRIM_PKGVAR/nginx`。部署时请保证它与管理接口实际读写的配置目录一致，否则页面里改的配置不会被真正加载。

## HTTP 接口

统一约定：错误返回非 2xx 且 `{ "message": "..." }`；JSON 响应禁用缓存。

下表为服务内部路由；经统一网关访问时实际路径为 `/app/simple-nginx` + 对应路径（例如 `/app/simple-nginx/api/status`）。

| 方法   | 路径                                       | 说明                                     |
| ------ | ------------------------------------------ | ---------------------------------------- |
| GET    | `/api/auth/status`                         | 登录状态 `{ authenticated, username, usingDefault }` |
| POST   | `/api/auth/login`                          | 登录，body `{ username, password }`，成功后写入 HttpOnly 会话 Cookie `nginx_sid` |
| POST   | `/api/auth/logout`                         | 退出登录并清除会话                       |
| POST   | `/api/auth/account`                        | 修改账号/密码，body `{ username?, currentPassword, newPassword? }` |
| POST   | `/api/auth/reset`                          | 重置全部数据：清空本地运行数据目录（nginx 配置/日志/历史、账号数据等），从应用包重新复制默认 nginx 目录并初始化 `admin` / `123456`，所有会话失效（Nginx 原本在运行时自动重启） |
| GET    | `/api/configs`                             | `conf.d` 配置列表 + 主配置元信息         |
| GET    | `/api/configs/:name`                       | 读取单个配置文件 `{ content }`           |
| PUT    | `/api/configs/:name`                       | 新建或覆盖，body `{ content }`           |
| DELETE | `/api/configs/:name`                       | 删除配置文件                             |
| GET    | `/api/main-config`                         | 读取主配置 `nginx.conf`                  |
| PUT    | `/api/main-config`                         | 保存主配置，body `{ content }`           |
| GET    | `/api/history?kind=main\|file&name=`        | 列出配置历史版本（按时间倒序）           |
| GET    | `/api/history/item?kind=&name=&id=`        | 读取某个历史版本内容                     |
| POST   | `/api/history/restore`                     | 回滚到指定历史版本，body `{ kind, name, id }` |
| POST   | `/api/history/clear`                       | 清空指定配置的全部历史版本，body `{ kind, name }` |
| GET    | `/api/backup/export`                       | 导出 `conf.d` 下配置文件 zip             |
| POST   | `/api/backup/import?mode=skip\|overwrite`  | 导入 `conf.d` 配置文件 zip，仅识别 `.conf` / `.conf.disabled` |
| GET    | `/api/status`                              | `{ running, pid, version }`              |
| GET    | `/api/load`                                | `{ stub, process }` 负载数据             |
| GET    | `/api/performance`                         | `{ items: [{ key, value, isDefault }] }` |
| PUT    | `/api/performance`                         | body `{ values }`，写回 `nginx.conf`     |
| GET    | `/api/logs?lines=&source=`                 | 一次性读取日志末尾，返回行、文件大小 `size` 等 |
| GET    | `/api/logs/stream?lines=&source=`          | SSE 实时推送日志：`init` 事件为尾部快照，`append` 事件为新增行，`fail` 事件为错误 |
| GET    | `/api/logs/sources`                        | 日志来源列表                             |
| GET    | `/api/logs/browse?path=`                   | 浏览服务器目录（只列子目录与日志文件），供选择自定义日志路径 |
| GET    | `/api/logs/download?source=`               | 下载完整日志文件                         |
| POST   | `/api/logs/clear`                          | 清空日志文件，body `{ source }`          |
| POST   | `/api/logs/delete`                         | 删除日志文件，body `{ source }`          |
| POST   | `/api/start` / `/api/stop` / `/api/reload` | 启动 / 强制停止 / 重载 Nginx             |

除 `/api/auth/status`、`/api/auth/login`、`/api/auth/logout` 外，以上接口均需携带有效会话 Cookie（HttpOnly `nginx_sid`）。登录失败连续 8 次会锁定 60 秒；修改密码或重置全部数据后，所有已登录会话自动失效。

配置文件名校验规则：`[A-Za-z0-9_][A-Za-z0-9._-]*.conf`，禁止以 `.` 开头及包含 `..`。

历史版本存放在 Nginx 运行目录的 `history/` 下（`main/` 为 `nginx.conf`，`files/<name>/` 为各站点配置），每个文件最多保留最近 30 个版本；回滚同样经过语法校验，也可在历史弹窗中清空当前配置的全部历史版本（仅删除该配置的历史目录，不影响当前配置文件）。回滚后的内容就是所选历史版本，不会重复写入快照；仅当回滚前的内容不在历史记录中（例如文件被外部手工修改）时会补存一份“回滚前备份”。历史列表通过 `current` 字段标记与当前文件内容一致的版本。

### 性能参数写入规则

- 已存在的指令：原位替换第一次出现的值
- 缺失的指令：`worker_processes` 写入顶层，`worker_connections` 写入 `events {}`，其余写入 `http {}`
- 取值有白名单校验（`auto`/数字、`on|off`、压缩级别 `1-9`、尺寸 `1|20m|512k` 等）
- 保存后需点击“重载”才会生效

## 负载数据说明

- 连接与请求统计依赖 Nginx 的 `stub_status` 模块（`http_stub_status_module`）。**该模块不是 Nginx 默认编译项**，当前仓库自带的 `go-server/nginx/sbin/nginx`（1.16.1）未使用 `--with-http_stub_status_module` 编译，因此连接与请求数据不可用，面板会明确提示模块缺失。需要使用该统计时，请自行编译包含 `--with-http_stub_status_module` 的 Nginx 并替换二进制。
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

在 Linux / fnOS 环境下执行（需系统已安装 `fnpack` 命令，如 `/usr/local/bin/fnpack`）：

```bash
./package-linux.sh        # 默认 all：组装 app/server/ + 生成 .fpk + 生成 dist 独立 Linux 包
./package-linux.sh fpk    # 只打 fnOS 安装包 simple-nginx.fpk
./package-linux.sh linux  # 只打独立 Linux 包 dist/simple-nginx-<version>-linux-<arch>.tar.gz
```

- 不再依赖 `nodejs_v24`，`app/server/simple-nginx` 为静态编译的 Linux 可执行文件
- 服务通过 `cmd/main` 直接启动 `${TRIM_APPDEST}/server/simple-nginx`，PID 记录在 `$TRIM_PKGVAR/app.pid`，日志写入 `$TRIM_PKGVAR/info.log`
- 桌面入口为 iframe，经统一网关 `/app/simple-nginx` 访问（`app/ui/config`）
- 卸载流程：`cmd/uninstall_init` 先停止 nginx 与 Go 服务；`cmd/uninstall_callback` **不删除用户数据**，仅清理运行期 Socket（`$TRIM_APPDEST/app.sock` 等），`$TRIM_PKGVAR` 下的配置（`nginx/conf`、`nginx/conf.d`）、配置历史（`nginx/history`）、日志（`nginx/logs`、`info.log`）与账号数据（`data/`）全部保留，重新安装后可直接继续使用；`cmd/install_callback` 在保留旧数据目录时会把新包内的 nginx 二进制与 `stub_status.conf` 同步过去，不覆盖已有用户配置

### 重新编译 Nginx 二进制

`build-nginx.sh` 会把 OpenSSL、PCRE2、zlib 以及 libc 全部静态链接进 `go-server/nginx/sbin/nginx`（之后执行 `./package-linux.sh` 会同步到 `app/server/nginx/sbin/nginx`），产物不依赖 `libssl.so.3`、`libc.so.6` 等任何 `.so`，拷到任意 x86_64 Linux 都能运行，不受目标机 glibc 版本限制（避免 `version 'GLIBC_2.34' not found`）。构建末尾会自动校验动态依赖，若仍有 `.so` 依赖则直接报错。

二进制按 Linux 内核系统调用运行，兼容 Debian / Ubuntu / fnOS 等发行版（已在 Debian 12 容器实测启动、启停、重载、日志 SSE 与文件选择器）。编译时默认显式写入 `--user=nobody --group=nogroup`：Debian/Ubuntu 没有 `nobody` 组（只有 `nogroup`），若沿用 Alpine 自动探测出的 `nobody` 组，在 Debian/Ubuntu 上 `nginx` 会报 `nginx: [emerg] getgrnam("nobody") failed`。可用 `NGINX_RUN_USER` / `NGINX_RUN_GROUP` 覆盖（RHEL 系可设 `NGINX_RUN_GROUP=nobody`）。

`build-nginx.sh` 默认通过 Docker 在 Alpine（musl）容器中构建：脚本会自动把项目目录挂载到 `/src`，在 `alpine:3.21` 内安装构建依赖并编译，避免 glibc 静态链接在域名解析（NSS）上的限制，Windows 的 Git Bash 下也可直接执行（自动转换挂载路径）。Linux 宿主机默认使用 `--network host`，若检测到环境变量代理或本机 `127.0.0.1:7890` 等代理端口会自动传给容器，也可显式指定 `BUILD_PROXY`：

```bash
./build-nginx.sh
# 等价于手动执行：
docker run --rm --network host -v "<项目绝对路径>:/src" -w /src alpine:3.21 \
  sh -c "apk add --no-cache build-base wget perl linux-headers bash && sh ./build-nginx.sh"
```

- 没有 Docker 或需要本机直接编译时：`USE_DOCKER=0 ./build-nginx.sh`（需自行安装 gcc/make/wget/perl，建议在 Alpine 上执行）
- 容器内执行本脚本时会自动跳过 Docker 启动步骤，不会递归拉起容器
- 可选环境变量：`ALPINE_IMAGE`（默认 `alpine:3.21`）、`DOCKER_NETWORK`（默认 Linux `host`、其他平台 `bridge`）、`BUILD_PROXY`（设为空字符串禁用代理）、`ALPINE_PACKAGES`、`NGINX_RUN_USER` / `NGINX_RUN_GROUP`（nginx 默认运行用户/组，默认 `nobody` / `nogroup`）
- 版本覆盖示例（这些变量会自动传入容器）：

```bash
NGINX_VERSION=1.28.0 OPENSSL_VERSION=3.5.10 PCRE2_VERSION=10.50 ZLIB_VERSION=1.3.2 ./build-nginx.sh
```

也可退回只静态 OpenSSL/PCRE2/zlib（`STATIC_LIBC=0`，不推荐）。
