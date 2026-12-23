# 极简 Nginx 管理面板（普通 Linux 版）

一个轻量的 Nginx 配置管理 Web 面板：在线编辑 `nginx.conf` 与 `conf.d/*.conf`、语法校验、配置历史回滚、站点/端口总览、日志查看、负载/性能参数调整、nginx 启停与重载。

本项目已从飞牛 OS 应用移植为**普通 Linux 上直接运行的 Node.js 程序**，不再依赖 `manifest`、fpk 打包、`cmd/*` 生命周期脚本或 `TRIM_*` 环境变量。

## 快速开始

要求：Node.js 18+、Linux（仓库自带 x86_64 的 nginx 二进制）。

```bash
# 1. 安装后端依赖（仅首次）
cd server && npm install --omit=dev && cd ..

# 2. 启动（默认只监听 127.0.0.1:12400）
bash start.sh

# 3. 浏览器打开
# http://127.0.0.1:12400
```

首次打开会进入**账号初始化页面**，设置管理员账号与密码后才能进入面板；之后每次访问需登录。账号密码保存在 `server/data/auth.json`（PBKDF2 加盐哈希，不存明文），不依赖数据库。

如需局域网访问：

```bash
HOST=0.0.0.0 PORT=8080 bash start.sh
```

> 面板已内置登录认证，但为更稳妥，暴露到公网时仍建议再叠加一层反向代理 / HTTPS。

## 目录结构

```
html/                 前端源码（Vue 3 + Naive UI + TypeScript）
server/
  bin/www             Node 入口，TCP 监听
  app.js              Express 应用
  config/index.js     路径与端口配置
  routes/api.js       管理接口
  utils/              nginx 控制、配置解析、日志、历史版本
  public/             前端构建产物（已随仓库提供）
  nginx/              nginx 运行数据（配置、日志、pid、历史版本）
    sbin/nginx        nginx 二进制（Linux x86_64）
    conf/nginx.conf   主配置
    conf.d/*.conf     站点配置（在 Web 界面中编辑）
    logs/             访问日志、错误日志、pid
    history/          配置历史版本
build-nginx.sh        重新编译 nginx 二进制（可选）
start.sh              启动脚本
```

## 环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `HOST` | `127.0.0.1` | 监听地址，远程访问设为 `0.0.0.0` |
| `PORT` | `12400` | 面板监听端口 |
| `NGINX_HOME` | `server/nginx` | nginx 运行目录（配置/日志/pid/历史） |
| `NGINX_BIN` | `$NGINX_HOME/sbin/nginx` | nginx 可执行文件路径，可指向系统 nginx |
| `NGINX_STUB_URL` | 空 | 自定义 stub_status 地址，如 `http://127.0.0.1:12401/nginx_status` |
| `APP_VERSION` | `package.json` 版本 | 接口 `/api/version` 返回的版本号 |
| `AUTH_FILE` | `server/data/auth.json` | 账号密码凭证文件路径 |

## nginx 二进制

- 仓库内置的 `server/nginx/sbin/nginx` 是 Linux x86_64 版本，已编译 `http_stub_status_module`，因此负载统计可用。
- 其他架构或想换版本时执行 `bash build-nginx.sh`，产物覆盖 `server/nginx/sbin/nginx`（脚本不会动现有配置和日志）。
- 也可以设置 `NGINX_BIN=/usr/sbin/nginx` 使用系统 nginx；此时请确保配置与日志目录可写。
- 语法校验（`nginx -t`）依赖该二进制可执行；非 Linux 环境只能做基础括号/引号检查。

## 开发

```bash
# 前端开发（代理 /api 到 127.0.0.1:12400）
cd html && npm install && npm run dev

# 前端构建，产物写入 server/public
cd html && npm run build

# 后端开发
cd server && npm install && npm start
```

## 功能一览

- **账号密码登录与首次初始化**：凭证存本地文件（PBKDF2 哈希），所有管理接口需登录
- 配置文件 CRUD（主配置 + `conf.d/*.conf`），保存前 `nginx -t` 校验，失败自动回滚
- 配置历史版本（保留 30 个，可预览与一键回滚）
- 代码编辑器：语法高亮、查找替换、跳转行、Ctrl+S 保存、模板库
- 站点/端口总览与冲突提示
- 日志查看：尾部读取、来源筛选、关键词高亮、下载/清空/删除
- 负载状态（stub_status）与 worker 进程/CPU/内存
- 10 项性能参数编辑，保存后可自动重载
- nginx 启动 / 停止 / 重载
