import type { DiffLine, PerfField } from "./types";

export function formatBytes(n: number | undefined): string {
  if (typeof n !== "number" || !isFinite(n)) return "—";
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}

function toDate(value: unknown): Date | null {
  if (value === null || value === undefined || value === "") return null;
  if (typeof value === "number") {
    return new Date(value < 1e12 ? value * 1000 : value);
  }
  const d = new Date(value as string);
  return isNaN(d.getTime()) ? null : d;
}

export function formatTime(value: unknown): string {
  const d = toDate(value);
  if (!d) return "";
  const diff = Date.now() - d.getTime();
  if (diff < 60 * 1000) return "刚刚";
  if (diff < 60 * 60 * 1000) return `${Math.floor(diff / 60000)} 分钟前`;
  if (diff < 24 * 60 * 60 * 1000) return `${Math.floor(diff / 3600000)} 小时前`;
  if (diff < 7 * 24 * 60 * 60 * 1000)
    return `${Math.floor(diff / 86400000)} 天前`;
  const pad = (v: number) => String(v).padStart(2, "0");
  return (
    `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ` +
    `${pad(d.getHours())}:${pad(d.getMinutes())}`
  );
}

export function byteLength(str: string): number {
  try {
    return new TextEncoder().encode(str).length;
  } catch {
    return str.length;
  }
}

export function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

export function formatSize(raw: unknown): string {
  const text = String(raw === null || raw === undefined ? "" : raw).trim();
  const m = text.match(/^(\d+(?:\.\d+)?)\s*([kKmMgG]?)$/);
  if (!m) return text || "—";
  const unit = (m[2] || "").toLowerCase();
  const factor =
    unit === "k"
      ? 1024
      : unit === "m"
        ? 1048576
        : unit === "g"
          ? 1073741824
          : 1;
  const bytes = parseFloat(m[1]) * factor;
  const trim = (v: number) => String(Math.round(v * 10) / 10);
  if (bytes >= 1073741824) return `${trim(bytes / 1073741824)} GB`;
  if (bytes >= 1048576) return `${trim(bytes / 1048576)} MB`;
  if (bytes >= 1024) return `${trim(bytes / 1024)} KB`;
  return `${trim(bytes)} B`;
}

export function escapeHtml(str: string): string {
  return String(str)
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;");
}

export const PERF_FIELDS: PerfField[] = [
  {
    key: "worker_processes",
    desc: "处理进程，auto 表示自动，数字表示进程数",
    fmt: (v) => v,
  },
  { key: "worker_connections", desc: "最大并发连接数", fmt: (v) => v },
  {
    key: "keepalive_timeout",
    desc: "连接超时时间",
    fmt: (v) => `${String(v).split(/\s+/)[0].replace(/s$/i, "")} 秒`,
  },
  {
    key: "gzip",
    desc: "是否开启压缩传输",
    fmt: (v) => (/^on$/i.test(v) ? "开启" : "关闭"),
  },
  { key: "gzip_min_length", desc: "最小压缩文件大小", fmt: formatSize },
  { key: "gzip_comp_level", desc: "压缩率（1-9）", fmt: (v) => v },
  { key: "client_max_body_size", desc: "最大上传文件大小", fmt: formatSize },
  {
    key: "server_names_hash_bucket_size",
    desc: "服务器名字 hash 表大小",
    fmt: formatSize,
  },
  {
    key: "client_header_buffer_size",
    desc: "客户端请求头 buffer 大小",
    fmt: formatSize,
  },
  {
    key: "client_body_buffer_size",
    desc: "请求主体缓冲区大小",
    fmt: formatSize,
  },
];

export const PERF_PATTERNS: Record<string, RegExp> = {
  worker_processes: /^(auto|[1-9]\d{0,2})$/i,
  worker_connections: /^[1-9]\d{0,6}$/,
  keepalive_timeout: /^[1-9]\d{0,5}(?: [1-9]\d{0,5})?$/,
  gzip: /^(on|off)$/i,
  gzip_min_length: /^\d+[kKmM]?$/,
  gzip_comp_level: /^[1-9]$/,
  client_max_body_size: /^\d+[kKmMgG]?$/,
  server_names_hash_bucket_size: /^[1-9]\d{0,5}$/,
  client_header_buffer_size: /^\d+[kKmM]?$/,
  client_body_buffer_size: /^\d+[kKmM]?$/,
};

const NGINX_KEYWORDS =
  "http|events|stream|server_name|server|location|listen|root|alias|index|proxy_pass|proxy_set_header|proxy_redirect|proxy_http_version|proxy_buffering|include|return|rewrite|try_files|error_page|access_log|error_log|log_format|worker_processes|worker_connections|pid|client_max_body_size|client_body_timeout|client_header_timeout|gzip|gzip_types|gzip_min_length|gzip_comp_level|sendfile|tcp_nopush|tcp_nodelay|keepalive_timeout|default_type|charset|add_header|set|types|if|map|upstream|ssl_certificate|ssl_certificate_key|ssl_protocols|ssl_ciphers|ssl_session_cache|ssl_session_timeout|ssl_prefer_server_ciphers|expires|fastcgi_pass|fastcgi_param|fastcgi_index|limit_req|limit_req_zone|limit_conn|auth_basic|auth_basic_user_file|deny|allow|internal|autoindex|resolver|real_ip_header|ssl|http2";

const TOKEN_RE = new RegExp(
  "(#[^\\r\\n]*)" +
    "|(\"(?:[^\"\\\\\\n]|\\\\.)*\"|'(?:[^'\\\\\\n]|\\\\.)*')" +
    "|(\\b(?:" +
    NGINX_KEYWORDS +
    ")\\b)" +
    "|(\\$[A-Za-z_][A-Za-z0-9_]*)" +
    "|(\\b\\d+(?:\\.\\d+)?(?:[kKmMgG])?\\b)" +
    "|([{};])",
  "g",
);

export function highlightSource(code: string): string {
  // 去掉可能的 CR，避免注释正则吞掉 \r 在 HTML 里多出空行
  const escaped = escapeHtml(code.replace(/\r\n?/g, "\n"));
  return escaped.replace(
    TOKEN_RE,
    (
      match: string,
      comment?: string,
      str?: string,
      keyword?: string,
      variable?: string,
      num?: string,
      punct?: string,
    ) => {
      if (comment) return `<span class="tok-comment">${comment}</span>`;
      if (str) return `<span class="tok-string">${str}</span>`;
      if (keyword) return `<span class="tok-key">${keyword}</span>`;
      if (variable) return `<span class="tok-var">${variable}</span>`;
      if (num) return `<span class="tok-num">${num}</span>`;
      if (punct) return `<span class="tok-punct">${punct}</span>`;
      return match;
    },
  );
}

/** Nginx 配置模板 */
export interface ConfigTemplate {
  key: string;
  label: string;
  category: string;
  description: string;
  content: string;
}

/**
 * 默认空白配置
 */
export const FILE_TEMPLATE = `# 基础网站配置
server {
    # 监听端口：请根据实际需要修改，确保端口没有被其他服务占用
    listen       8080;

    # 网站域名：如果没有域名，可以填写服务器 IP
    server_name  example.local;

    # 网站访问入口
    location / {
        # 网站根目录：存放 HTML、CSS、JS 等网站文件
        root   html;

        # 默认首页文件
        index  index.html index.htm;
    }
}`;

/**
 * 新建配置时可选的模板
 */
export const CONFIG_TEMPLATES: ConfigTemplate[] = [
  // 1. 空白配置
  {
    key: "blank",
    label: "空白配置",
    category: "基础配置",
    description: "创建一个最简洁的 Nginx Server 配置，适合从零开始自定义。",
    content: FILE_TEMPLATE,
  },

  // 2. 静态站点
  {
    key: "static",
    label: "静态站点",
    category: "网站服务",
    description:
      "用于部署 HTML、CSS、JavaScript 等静态网站，支持首页配置和隐藏文件保护。",
    content: `# 静态网站配置
server {
    # 监听端口
    listen       8080;

    # 网站域名
    server_name  site.local;

    # 网站文件存放目录，请修改为实际的网站目录
    root   /var/www/site;

    # 默认首页文件，按顺序查找
    index  index.html index.htm;

    # 网站访问规则
    location / {
        # 优先查找实际文件或目录，不存在时返回 404
        try_files $uri $uri/ =404;
    }

    # 禁止访问隐藏文件，例如 .env、.git 等
    # 但允许访问 .well-known 目录（常用于证书验证）
    location ~ /\\.(?!well-known) {
        deny all;
    }

    # 网站访问日志
    access_log  logs/site.access.log;

    # 网站错误日志
    error_log   logs/site.error.log;
}`,
  },

  // 3. SPA 单页应用
  {
    key: "spa",
    label: "SPA 单页应用",
    category: "网站服务",
    description:
      "适用于 Vue、React 等前端单页应用，支持 History 路由刷新和静态资源缓存。",
    content: `# Vue / React 等单页应用配置
server {
    # 监听端口
    listen       8080;

    # 网站域名
    server_name  app.local;

    # 前端项目打包后的文件目录，例如 dist 目录
    root   /var/www/app;

    # 默认首页
    index  index.html;

    # 前端路由配置
    location / {
        # 路径对应文件不存在时，返回 index.html
        # 用于解决 Vue Router / React Router 刷新页面出现 404 的问题
        try_files $uri $uri/ /index.html;
    }

    # 静态资源缓存配置
    location ~* \\.(js|css|png|jpg|jpeg|gif|ico|svg|woff|woff2|ttf)$ {
        # 浏览器缓存 7 天
        expires 7d;

        # 允许浏览器缓存静态资源
        add_header Cache-Control "public";

        # 静态资源不存在时直接返回 404
        try_files $uri =404;
    }

    # 禁止访问隐藏文件，例如 .env、.git 等
    location ~ /\\.(?!well-known) {
        deny all;
    }

    # 访问日志
    access_log  logs/app.access.log;

    # 错误日志
    error_log   logs/app.error.log;
}`,
  },

  // 4. 反向代理
  {
    key: "proxy",
    label: "反向代理",
    category: "代理转发",
    description:
      "将客户端请求转发到指定后端服务，适用于 Node.js、Python、Java 等应用。",
    content: `# 后端服务配置
upstream site_backend {
    # 后端服务器地址和端口
    # 请根据实际运行的服务修改
    server 127.0.0.1:3000;

    # 保持空闲连接，提高重复请求的效率
    keepalive 32;
}

# 反向代理网站配置
server {
    # 监听端口
    listen       8080;

    # 网站域名
    server_name  app.local;

    # 允许客户端上传的最大请求体大小
    # 例如上传文件时可以根据需要调整
    client_max_body_size 100m;

    location / {
        # 将请求转发到上面定义的后端服务
        proxy_pass http://site_backend;

        # 使用 HTTP/1.1 协议与后端通信
        proxy_http_version 1.1;

        # 将原始请求域名传递给后端
        proxy_set_header Host $host;

        # 传递客户端真实 IP
        proxy_set_header X-Real-IP $remote_addr;

        # 传递客户端 IP 转发链
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;

        # 传递原始请求协议（HTTP / HTTPS）
        proxy_set_header X-Forwarded-Proto $scheme;

        # 连接后端的超时时间
        proxy_connect_timeout 60s;

        # 向后端发送请求的超时时间
        proxy_send_timeout 60s;

        # 等待后端响应的超时时间
        proxy_read_timeout 60s;
    }

    # 访问日志
    access_log  logs/proxy.access.log;

    # 错误日志
    error_log   logs/proxy.error.log;
}`,
  },

  // 5. WebSocket 代理
  {
    key: "websocket",
    label: "WebSocket 代理",
    category: "代理转发",
    description:
      "支持 WebSocket 长连接和协议升级，适用于即时通信、实时推送等场景。",
    content: `# WebSocket 反向代理配置
server {
    # 监听端口
    listen       8080;

    # 网站域名
    server_name  ws.local;

    # WebSocket 接口
    location /ws {
        # WebSocket 后端服务地址和端口
        # 请根据实际运行的服务修改
        proxy_pass http://127.0.0.1:3000;

        # WebSocket 需要使用 HTTP/1.1
        proxy_http_version 1.1;

        # 传递协议升级请求
        proxy_set_header Upgrade $http_upgrade;

        # 通知后端升级为 WebSocket 连接
        proxy_set_header Connection "upgrade";

        # 传递原始请求域名
        proxy_set_header Host $host;

        # 传递客户端真实 IP
        proxy_set_header X-Real-IP $remote_addr;

        # 传递客户端 IP 转发链
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;

        # WebSocket 长连接读取超时时间（1 小时）
        proxy_read_timeout 3600s;

        # WebSocket 长连接发送超时时间（1 小时）
        proxy_send_timeout 3600s;
    }

    # 访问日志
    access_log  logs/ws.access.log;

    # 错误日志
    error_log   logs/ws.error.log;
}`,
  },

  // 6. HTTPS 站点
  {
    key: "https",
    label: "HTTPS 站点",
    category: "安全配置",
    description:
      "配置 SSL 证书和 HTTPS 访问，并自动将 HTTP 请求重定向到 HTTPS。",
    content: `# HTTP 自动跳转 HTTPS
server {
    # 监听 HTTP 默认端口
    listen       80;

    # 网站域名，请修改为自己的域名
    server_name  example.com;

    # 将 HTTP 请求永久重定向到 HTTPS
    return 301 https://$host$request_uri;
}

# HTTPS 网站配置
server {
    # 监听 HTTPS 默认端口
    # ssl 表示启用 SSL/TLS
    listen       443 ssl;

    # 网站域名
    server_name  example.com;

    # SSL 证书文件路径
    # 请修改为实际证书文件的绝对路径
    ssl_certificate     /path/to/fullchain.pem;

    # SSL 私钥文件路径
    # 请修改为实际私钥文件的绝对路径
    ssl_certificate_key /path/to/privkey.pem;

    # 允许使用的 TLS 协议版本
    ssl_protocols TLSv1.2 TLSv1.3;

    # SSL 会话缓存，提高重复访问效率
    ssl_session_cache shared:SSL:10m;

    # SSL 会话缓存有效期
    ssl_session_timeout 10m;

    location / {
        # 后端应用地址和端口
        # 如果只需要提供静态网站，可以改用 root 和 index
        proxy_pass http://127.0.0.1:3000;

        # 传递原始请求域名
        proxy_set_header Host $host;

        # 传递客户端真实 IP
        proxy_set_header X-Real-IP $remote_addr;

        # 传递客户端 IP 转发链
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;

        # 告诉后端原始请求使用 HTTPS
        proxy_set_header X-Forwarded-Proto $scheme;
    }

    # 访问日志
    access_log  logs/https.access.log;

    # 错误日志
    error_log   logs/https.error.log;
}`,
  },

  // 7. 负载均衡
  {
    key: "loadbalance",
    label: "负载均衡",
    category: "代理转发",
    description:
      "通过 upstream 将请求分发到多个后端服务器，支持权重、最少连接和备用节点。",
    content: `# 后端服务器组
upstream backend_pool {

    # 使用最少连接算法
    # 将新请求优先分配给当前活动连接数较少的服务器
    least_conn;

    # 后端服务器 1，权重为 3
    # 权重越高，分配到的请求相对越多
    server 127.0.0.1:3001 weight=3;

    # 后端服务器 2，默认权重为 1
    server 127.0.0.1:3002;

    # 备用服务器
    # 其他可用服务器不可用时才会使用
    server 127.0.0.1:3003 backup;

    # 保持后端空闲连接
    keepalive 32;
}

# 负载均衡入口
server {
    # 监听端口
    listen       8080;

    # 网站域名
    server_name  lb.local;

    location / {
        # 将请求转发到后端服务器组
        proxy_pass http://backend_pool;

        # 使用 HTTP/1.1 协议
        proxy_http_version 1.1;

        # 传递原始请求域名
        proxy_set_header Host $host;

        # 传递客户端真实 IP
        proxy_set_header X-Real-IP $remote_addr;

        # 传递客户端 IP 转发链
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;

        # 传递原始请求协议
        proxy_set_header X-Forwarded-Proto $scheme;
    }

    # 访问日志
    access_log  logs/lb.access.log;

    # 错误日志
    error_log   logs/lb.error.log;
}`,
  },

  // 8. PHP 网站
  {
    key: "php",
    label: "PHP 网站",
    category: "网站服务",
    description:
      "适用于 PHP-FPM 网站，支持 PHP 动态解析和常见 PHP 网站入口配置。",
    content: `# PHP 网站配置
server {
    # 监听端口
    listen       8080;

    # 网站域名
    server_name  php.local;

    # PHP 网站根目录
    root   /var/www/php;

    # 默认首页，优先访问 index.php
    index  index.php index.html index.htm;

    # 网站访问规则
    location / {
        # 优先查找实际文件或目录
        # 不存在时交给 index.php 处理
        # 适用于 WordPress、ThinkPHP 等常见 PHP 应用
        try_files $uri $uri/ /index.php?$query_string;
    }

    # PHP 文件解析
    location ~ \\.php$ {
        # 防止执行不存在的 PHP 文件
        try_files $uri =404;

        # 加载 FastCGI 默认参数
        include fastcgi_params;

        # PHP-FPM 服务地址
        # 请根据实际 PHP-FPM 监听地址修改
        fastcgi_pass 127.0.0.1:9000;

        # PHP 默认入口文件
        fastcgi_index index.php;

        # 传递 PHP 文件的完整路径
        fastcgi_param SCRIPT_FILENAME $document_root$fastcgi_script_name;
    }

    # 禁止访问隐藏文件，例如 .env、.git 等
    location ~ /\\.(?!well-known) {
        deny all;
    }

    # 访问日志
    access_log  logs/php.access.log;

    # 错误日志
    error_log   logs/php.error.log;
}`,
  },

  // 9. 文件下载服务
  {
    key: "download",
    label: "文件下载服务",
    category: "网站服务",
    description:
      "用于提供文件下载服务，支持断点续传、大文件传输和目录访问控制。",
    content: `# 文件下载服务配置
server {
    # 监听端口
    listen       8080;

    # 网站域名
    server_name  download.local;

    # 文件存放目录
    # 请修改为实际需要共享的目录
    root   /var/www/downloads;

    # 开启高效文件传输
    sendfile on;

    # 优化文件传输性能
    tcp_nopush on;

    # 文件访问规则
    location / {
        # 是否开启目录浏览
        # on：允许用户查看目录中的文件列表
        # off：禁止目录浏览，只允许知道文件路径的用户访问
        autoindex off;

        # 声明支持文件断点续传
        add_header Accept-Ranges bytes;

        # 防止浏览器将文件识别为其他类型
        add_header X-Content-Type-Options nosniff;
    }

    # 禁止访问隐藏文件，例如 .env、.git 等
    location ~ /\\.(?!well-known) {
        deny all;
    }

    # 访问日志
    access_log  logs/download.access.log;

    # 错误日志
    error_log   logs/download.error.log;
}`,
  },

  // 10. API 代理
  {
    key: "api",
    label: "API 代理",
    category: "代理转发",
    description:
      "专门用于后端 API 接口转发，支持请求头透传、跨域响应和请求体大小控制。",
    content: `# API 接口代理配置
server {
    # 监听端口
    listen       8080;

    # API 服务域名
    server_name  api.local;

    # 允许客户端提交的最大请求体大小
    # 适用于文件上传、较大的 JSON 请求等场景
    client_max_body_size 50m;

    # API 接口转发
    location /api/ {
        # 后端 API 服务地址
        # 注意：此处 proxy_pass 带有 /api/ 路径
        # 会将匹配到的 /api/ 前缀替换为后端地址中的 /api/
        proxy_pass http://127.0.0.1:3000/api/;

        # 使用 HTTP/1.1 协议
        proxy_http_version 1.1;

        # 传递原始请求域名
        proxy_set_header Host $host;

        # 传递客户端真实 IP
        proxy_set_header X-Real-IP $remote_addr;

        # 传递客户端 IP 转发链
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;

        # 传递原始请求协议
        proxy_set_header X-Forwarded-Proto $scheme;

        # 连接后端的超时时间
        proxy_connect_timeout 30s;

        # 向后端发送请求的超时时间
        proxy_send_timeout 60s;

        # 等待后端响应的超时时间
        proxy_read_timeout 60s;
    }

    # 访问日志
    access_log  logs/api.access.log;

    # 错误日志
    error_log   logs/api.error.log;
}`,
  },
];

/** 模板分类展示顺序 */
export const TEMPLATE_CATEGORY_ORDER = ["基础配置", "网站服务", "代理转发", "安全配置"];

export interface ConfigTemplateGroup {
  category: string;
  templates: ConfigTemplate[];
}

/** 按 category 自动分组，分类顺序按 TEMPLATE_CATEGORY_ORDER，未列出的分类排在末尾 */
export function groupConfigTemplates(): ConfigTemplateGroup[] {
  const groups = new Map<string, ConfigTemplateGroup>();
  CONFIG_TEMPLATES.forEach((tpl) => {
    let group = groups.get(tpl.category);
    if (!group) {
      group = { category: tpl.category, templates: [] };
      groups.set(tpl.category, group);
    }
    group.templates.push(tpl);
  });
  const rank = (category: string): number => {
    const index = TEMPLATE_CATEGORY_ORDER.indexOf(category);
    return index === -1 ? TEMPLATE_CATEGORY_ORDER.length : index;
  };
  return [...groups.values()].sort((a, b) => rank(a.category) - rank(b.category));
}
/* ============================ 配置差异对比 ============================ */

/**
 * 逐行差异（LCS）：oldText 为历史版本，newText 为当前内容
 * 超大文本降级为整体删除 + 整体新增，避免 DP 内存过大
 */
export function diffLines(oldText: string, newText: string): DiffLine[] {
  const a = oldText.replace(/\r\n?/g, "\n").split("\n");
  const b = newText.replace(/\r\n?/g, "\n").split("\n");
  const n = a.length;
  const m = b.length;

  if (n * m > 4000000) {
    const out: DiffLine[] = [];
    a.forEach((text, i) => out.push({ type: "del", oldNo: i + 1, newNo: null, text }));
    b.forEach((text, j) => out.push({ type: "add", oldNo: null, newNo: j + 1, text }));
    return out;
  }

  const dp: Uint32Array[] = new Array(n + 1);
  for (let i = 0; i <= n; i++) dp[i] = new Uint32Array(m + 1);
  for (let i = n - 1; i >= 0; i--) {
    for (let j = m - 1; j >= 0; j--) {
      dp[i][j] = a[i] === b[j] ? dp[i + 1][j + 1] + 1 : Math.max(dp[i + 1][j], dp[i][j + 1]);
    }
  }

  const out: DiffLine[] = [];
  let i = 0;
  let j = 0;
  let oldNo = 1;
  let newNo = 1;
  while (i < n && j < m) {
    if (a[i] === b[j]) {
      out.push({ type: "same", oldNo: oldNo++, newNo: newNo++, text: a[i] });
      i++;
      j++;
    } else if (dp[i + 1][j] >= dp[i][j + 1]) {
      out.push({ type: "del", oldNo: oldNo++, newNo: null, text: a[i] });
      i++;
    } else {
      out.push({ type: "add", oldNo: null, newNo: newNo++, text: b[j] });
      j++;
    }
  }
  while (i < n) out.push({ type: "del", oldNo: oldNo++, newNo: null, text: a[i++] });
  while (j < m) out.push({ type: "add", oldNo: null, newNo: newNo++, text: b[j++] });
  return out;
}

/**
 * 从错误信息中提取出错行号：
 *  - 基础语法检查：“第 12 行有多余的 }”
 *  - nginx -t 输出：“... in /path/conf.d/site.conf:12”
 */
export function extractErrorLine(message: string, fileName?: string): number | null {
  if (!message) return null;
  const zh = message.match(/第\s*(\d+)\s*行/);
  if (zh) {
    const line = parseInt(zh[1], 10);
    if (line > 0) return line;
  }
  const re = /([A-Za-z0-9_.-]+\.conf):(\d+)/g;
  let hit: RegExpExecArray | null;
  let fallback: number | null = null;
  while ((hit = re.exec(message))) {
    const line = parseInt(hit[2], 10);
    if (!line) continue;
    if (fileName && hit[1].toLowerCase() === fileName.toLowerCase()) return line;
    if (fallback === null) fallback = line;
  }
  return fallback;
}
