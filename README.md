# 极简 Nginx 管理面板（普通 Linux · Go 版）

一个轻量的 Nginx 配置管理 Web 面板：在线编辑 `nginx.conf` 与 `conf.d/*.conf`、语法校验、配置历史回滚、站点/端口总览、日志查看、负载/性能参数调整、nginx 启停与重载。

后端由 **Go（仅标准库，零第三方依赖）** 编写，前端 Vue 构建产物已内嵌进单个可执行文件；已从飞牛 OS 应用移植为普通 Linux 上直接运行，不再依赖 `manifest`、fpk 打包、`cmd/*` 生命周期脚本或 `TRIM_*` 环境变量。

## 打包部署（推荐）

在开发机（需 Go 1.22+）执行一条命令即可生成部署包：

```bash
bash package.sh
# 其他架构：bash package.sh arm64
```

产物在 `dist/` 下：

```
dist/nginx-panel-linux-amd64/
  nginx-panel-linux-amd64   面板二进制（已内嵌前端）
  nginx/                    nginx 运行目录（配置、日志、历史）
  html/                     前端静态资源（可单独替换，无需重编二进制）
  README.txt
dist/nginx-panel-linux-amd64.tar.gz
```

把整个目录或 tar.gz 拷到 Linux 服务器，**解压后直接运行二进制**：

```bash
tar -xzf nginx-panel-linux-amd64.tar.gz
cd nginx-panel-linux-amd64
./nginx-panel-linux-amd64
# 浏览器打开 http://<服务器IP>:12400
```

默认监听 `0.0.0.0:12400`，服务器不需要安装 Go 或 Node。程序自动探测同目录下的 `nginx/` 与 `html/`，账号凭证保存在 `data/auth.json`（首次初始化时自动创建）。如需改端口或只监听本机：`PORT=8080 ./nginx-panel-linux-amd64`、`HOST=127.0.0.1 ./nginx-panel-linux-amd64`。

## 在仓库内直接运行

```bash
./nginx-panel-linux-amd64
```

仓库布局下会自动探测 `server/nginx` 与 `server/data`；其他目录部署时可用 `NGINX_HOME` 指定 nginx 运行目录。

首次打开会进入**账号初始化页面**，设置管理员账号与密码后才能进入面板；之后每次访问需登录。账号密码使用 PBKDF2-SHA512 加盐哈希（兼容旧 Node 版凭证文件），不依赖数据库。

> 面板已内置登录认证，但暴露到公网时仍建议再叠加一层反向代理 / HTTPS。

## 目录结构

```
main.go                Go 入口，内嵌 server/public 前端产物
go.mod                 Go 模块定义（无外部依赖）
internal/
  config/              路径与端口配置（环境变量）
  auth/                账号密码文件凭证、PBKDF2 哈希、会话管理
  api/                 HTTP 路由、登录校验、静态资源服务
  sites/               nginx 配置解析、站点总览、日志来源发现
  history/             配置历史版本记录与回滚
  logutil/             日志尾部读取、清空、删除
  nginx/               nginx 进程控制、语法校验、负载与性能参数
html/                  前端源码（Vue 3 + Naive UI + TypeScript）
server/
  public/              前端构建产物（已随仓库提供，已内嵌进二进制）
  nginx/               nginx 运行数据（配置、日志、pid、历史版本）
    sbin/nginx         nginx 二进制（Linux x86_64）
    conf/nginx.conf    主配置
    conf.d/*.conf      站点配置（在 Web 界面中编辑）
    logs/              访问日志、错误日志、pid
    history/           配置历史版本
nginx-panel-linux-amd64  已编译好的 Linux x86_64 面板单文件（直接运行）
package.sh               生成「二进制 + nginx/ + html/」部署包
build-nginx.sh           重新编译 nginx 二进制（可选）
dist/                    打包输出目录
```

## 环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `HOST` | `0.0.0.0` | 监听地址，设为 `127.0.0.1` 可仅允许本机访问 |
| `PORT` | `12400` | 面板监听端口 |
| `NGINX_HOME` | 自动探测 | nginx 运行目录（仓库布局为 `server/nginx`，打包布局为 `nginx/`） |
| `NGINX_BIN` | `$NGINX_HOME/sbin/nginx` | nginx 可执行文件路径，可指向系统 nginx |
| `NGINX_STUB_URL` | 空 | 自定义 stub_status 地址，如 `http://127.0.0.1:12401/nginx_status` |
| `AUTH_FILE` | 自动探测 | 账号密码凭证文件（仓库布局 `server/data/auth.json`，打包布局 `data/auth.json`） |
| `APP_VERSION` | `1.2.0` | 接口 `/api/version` 返回的版本号 |
| `PUBLIC_DIR` | 自动探测 | 非空时从指定目录读取前端产物；打包布局自动使用同目录 `html/` |

## nginx 二进制

- 仓库内置的 `server/nginx/sbin/nginx` 是 Linux x86_64 版本，已编译 `http_stub_status_module`，因此负载统计可用。
- 其他架构或想换版本时执行 `bash build-nginx.sh`，产物覆盖 `server/nginx/sbin/nginx`（脚本不会动现有配置和日志）。
- 也可以设置 `NGINX_BIN=/usr/sbin/nginx` 使用系统 nginx；此时请确保配置与日志目录可写。
- 语法校验（`nginx -t`）依赖该二进制可执行；非 Linux 环境只能做基础括号/引号检查。

## 开发

```bash
# 编译对应平台的单个可执行文件
GOOS=linux GOARCH=amd64 go build -o nginx-panel-linux-amd64 .
go build -o nginx-panel .

# 前端开发（代理 /api 到 127.0.0.1:12400）
cd html && npm install && npm run dev

# 前端构建，产物写入 server/public，随后重新执行 go build 即可内嵌新版本
cd html && npm run build
```

## 功能一览

- **账号密码登录与首次初始化**：凭证存本地文件（PBKDF2 哈希），支持 Cookie / Bearer 双通道会话，所有管理接口需登录
- 配置文件 CRUD（主配置 + `conf.d/*.conf`），保存前 `nginx -t` 校验，失败自动回滚
- 配置历史版本（保留 30 个，可预览与一键回滚）
- 代码编辑器：语法高亮、查找替换、跳转行、Ctrl+S 保存、模板库
- 站点/端口总览与冲突提示
- 日志查看：尾部读取、来源筛选、关键词高亮、下载/清空/删除
- 负载状态（stub_status）与 worker 进程/CPU/内存
- 10 项性能参数编辑，保存后可自动重载
- nginx 启动 / 停止 / 重载
