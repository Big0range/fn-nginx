import type {
  AccountResult,
  BackupImportResult,
  ConfigFile,
  HistoryDetail,
  HistoryItem,
  HistoryKind,
  HistoryRestoreResult,
  LogBrowseData,
  LogBrowseEntry,
  LogBrowseShortcut,
  LogPayload,
  LogSourceItem,
  OverviewData,
  PerfItem,
  SiteConflict,
  SiteInfo,
  SiteListen,
  StatusInfo,
  WriteResult,
} from './types'

// 统一网关下页面挂在 /app/simple-nginx，接口请求需带上同样的前缀。
// 构建后 index.html 位于 /app/simple-nginx/index.html，dev 下位于 /。
const BASE = window.location.pathname
  .replace(/\/index\.html?$/i, '')
  .replace(/\/+$/, '')

export class ApiError extends Error {
  status: number
  constructor(message: string, status: number) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

interface RequestOptions {
  method?: string
  body?: unknown
  /** 直接作为请求体发送的二进制内容（如 zip 上传） */
  rawBody?: Blob
}

/** 带 20s 超时与统一错误归一化的请求层 */
function request<T = unknown>(path: string, options: RequestOptions = {}): Promise<T> {
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), 20000)

  const init: RequestInit = {
    method: options.method || 'GET',
    credentials: 'same-origin',
    cache: 'no-store',
    headers: {},
    signal: controller.signal,
  }
  if (options.rawBody !== undefined) {
    ;(init.headers as Record<string, string>)['Content-Type'] = 'application/zip'
    init.body = options.rawBody
  } else if (options.body !== undefined) {
    ;(init.headers as Record<string, string>)['Content-Type'] = 'application/json'
    init.body = JSON.stringify(options.body)
  }

  return fetch(BASE + path, init)
    .then((res) => {
      if (res.status === 204) return null
      return res.text().then((text) => {
        let data: unknown = null
        if (text) {
          try {
            data = JSON.parse(text)
          } catch {
            data = text
          }
        }
        if (!res.ok) {
          let msg =
            (data && typeof data === 'object' &&
              ((data as Record<string, unknown>).message as string ||
                (data as Record<string, unknown>).error as string ||
                (data as Record<string, unknown>).msg as string)) ||
            (typeof data === 'string' && data.trim() && data.trim().slice(0, 200)) ||
            `请求失败（HTTP ${res.status}）`
          if (res.status === 404) {
            msg = `接口未实现：${options.method || 'GET'} ${path}`
          }
          // 未登录或会话过期：通知全局回到登录页（认证接口本身的 401 交给调用方处理）
          if (res.status === 401 && path.indexOf('/api/auth/') !== 0) {
            window.dispatchEvent(new CustomEvent('nginx:unauthorized'))
          }
          throw new ApiError(String(msg), res.status)
        }
        return data
      })
    })
    .catch((err: unknown) => {
      if (err instanceof DOMException && err.name === 'AbortError') {
        throw new ApiError('请求超时，请确认服务是否正常运行', 0)
      }
      if (err instanceof TypeError) {
        throw new ApiError('无法连接后端服务', 0)
      }
      throw err
    })
    .then((data) => {
      clearTimeout(timer)
      return data as T
    })
}

export const API = {
  authStatus: () => request<unknown>('/api/auth/status'),
  authLogin: (username: string, password: string) =>
    request<unknown>('/api/auth/login', { method: 'POST', body: { username, password } }),
  authLogout: () => request<unknown>('/api/auth/logout', { method: 'POST' }),
  authUpdateAccount: (payload: {
    username?: string
    currentPassword: string
    newPassword?: string
  }) => request<unknown>('/api/auth/account', { method: 'POST', body: payload }),
  authReset: () => request<unknown>('/api/auth/reset', { method: 'POST' }),
  status: () => request<unknown>('/api/status'),
  load: () => request<unknown>('/api/load'),
  performance: () => request<unknown>('/api/performance'),
  savePerformance: (values: Record<string, string>) =>
    request<unknown>('/api/performance', { method: 'PUT', body: { values } }),
  version: () => request<unknown>('/api/version'),
  logs: (lines: number, source: string) =>
    request<unknown>(`/api/logs?lines=${lines}&source=${encodeURIComponent(source)}`),
  logSources: () => request<unknown>('/api/logs/sources'),
  browseLogs: (path: string) =>
    request<unknown>(`/api/logs/browse?path=${encodeURIComponent(path)}`),
  clearLogs: (source: string) =>
    request<unknown>('/api/logs/clear', { method: 'POST', body: { source } }),
  deleteLogs: (source: string) =>
    request<unknown>('/api/logs/delete', { method: 'POST', body: { source } }),
  overview: () => request<unknown>('/api/overview'),
  start: () => request<unknown>('/api/start', { method: 'POST' }),
  stop: () => request<unknown>('/api/stop', { method: 'POST' }),
  reload: () => request<unknown>('/api/reload', { method: 'POST' }),
  list: () => request<unknown>('/api/configs'),
  read: (name: string) => request<unknown>(`/api/configs/${encodeURIComponent(name)}`),
  write: (name: string, content: string) =>
    request<unknown>(`/api/configs/${encodeURIComponent(name)}`, {
      method: 'PUT',
      body: { content },
    }),
  remove: (name: string) =>
    request<unknown>(`/api/configs/${encodeURIComponent(name)}`, { method: 'DELETE' }),
  rename: (name: string, newName: string) =>
    request<unknown>(`/api/configs/${encodeURIComponent(name)}/rename`, {
      method: 'POST',
      body: { newName },
    }),
  toggle: (name: string, enabled: boolean) =>
    request<unknown>(`/api/configs/${encodeURIComponent(name)}/toggle`, {
      method: 'POST',
      body: { enabled },
    }),
  importBackup: (file: Blob, mode: 'skip' | 'overwrite') =>
    request<unknown>(`/api/backup/import?mode=${mode}`, {
      method: 'POST',
      rawBody: file,
    }),
  readMain: () => request<unknown>('/api/main-config'),
  writeMain: (content: string) =>
    request<unknown>('/api/main-config', { method: 'PUT', body: { content } }),
  history: (kind: HistoryKind, name: string) =>
    request<unknown>(
      `/api/history?kind=${encodeURIComponent(kind)}&name=${encodeURIComponent(name)}`,
    ),
  historyItem: (kind: HistoryKind, name: string, id: string) =>
    request<unknown>(
      `/api/history/item?kind=${encodeURIComponent(kind)}&name=${encodeURIComponent(name)}&id=${encodeURIComponent(id)}`,
    ),
  restoreHistory: (kind: HistoryKind, name: string, id: string) =>
    request<unknown>('/api/history/restore', {
      method: 'POST',
      body: { kind, name, id },
    }),
  clearHistory: (kind: HistoryKind, name: string) =>
    request<unknown>('/api/history/clear', {
      method: 'POST',
      body: { kind, name },
    }),
}

export function logDownloadUrl(source: string): string {
  return `${BASE}/api/logs/download?source=${encodeURIComponent(source)}`
}

export function logStreamUrl(lines: number, source: string): string {
  return `${BASE}/api/logs/stream?lines=${encodeURIComponent(String(lines))}&source=${encodeURIComponent(source)}`
}

/** 下载 conf.d 配置备份 zip（只包含 conf.d 下的 .conf / .conf.disabled 文件） */
export async function fetchBackupZip(): Promise<{ blob: Blob; filename: string }> {
  let res: Response
  try {
    res = await fetch(`${BASE}/api/backup/export`, {
      credentials: 'same-origin',
      cache: 'no-store',
    })
  } catch {
    throw new ApiError('无法连接后端服务', 0)
  }
  if (!res.ok) {
    let msg = `导出失败（HTTP ${res.status}）`
    try {
      const text = await res.text()
      if (text) {
        const data = JSON.parse(text) as Record<string, unknown>
        const raw = data && typeof data === 'object' ? data.message || data.error || data.msg : ''
        if (raw) msg = String(raw)
      }
    } catch {
      /* ignore */
    }
    if (res.status === 401) {
      window.dispatchEvent(new CustomEvent('nginx:unauthorized'))
    }
    throw new ApiError(msg, res.status)
  }
  const blob = await res.blob()
  let filename = `nginx-confd-${new Date().toISOString().slice(0, 10)}.zip`
  const cd = res.headers.get('Content-Disposition') || ''
  const m = /filename\*?=(?:UTF-8''|")?([^";]+)/i.exec(cd)
  if (m && m[1]) {
    const raw = m[1].trim()
    try {
      filename = decodeURIComponent(raw)
    } catch {
      filename = raw
    }
  }
  return { blob, filename }
}

/* ============================ 响应归一化 ============================ */

export function normalizeList(payload: unknown): ConfigFile[] {
  let arr: unknown = payload
  if (!Array.isArray(arr) && payload && typeof payload === 'object') {
    const p = payload as Record<string, unknown>
    arr = p.files || p.data || p.list || p.items
  }
  if (!Array.isArray(arr)) return []
  const out: ConfigFile[] = []
  arr.forEach((item) => {
    const obj = (typeof item === 'string' ? { name: item } : item || {}) as Record<string, unknown>
    const rawName = obj.name || obj.file || obj.filename || obj.path
    if (!rawName) return
    const name = String(rawName).split('/').pop() || ''
    out.push({
      name,
      size: typeof obj.size === 'number' ? obj.size : undefined,
      mtime: (obj.mtime || obj.modified || obj.updatedAt || obj.mtimeMs) as
        | string
        | number
        | undefined,
      enabled: obj.enabled !== false,
    })
  })
  out.sort((a, b) => a.name.localeCompare(b.name))
  return out
}

export function normalizeMain(payload: unknown): ConfigFile | null {
  const p = payload && typeof payload === 'object' ? (payload as Record<string, unknown>) : {}
  const main = p.main
  if (!main || typeof main !== 'object') return null
  const m = main as Record<string, unknown>
  return {
    name: (m.name as string) || 'nginx.conf',
    size: typeof m.size === 'number' ? m.size : undefined,
    mtime: (m.mtime || m.modified || m.updatedAt || m.mtimeMs) as string | number | undefined,
  }
}

// 统一换行为 LF：Windows 配置里的 CRLF 会让高亮层与 textarea 行数错位
function toLf(text: string): string {
  return text.replace(/\r\n?/g, '\n')
}

export function normalizeContent(payload: unknown): string {
  if (typeof payload === 'string') return toLf(payload)
  if (payload && typeof payload === 'object') {
    const p = payload as Record<string, unknown>
    if (typeof p.content === 'string') return toLf(p.content)
    if (typeof p.data === 'string') return toLf(p.data)
    if (typeof p.text === 'string') return toLf(p.text)
  }
  return ''
}

export function normalizeStatus(payload: unknown): StatusInfo {
  const p = payload && typeof payload === 'object' ? (payload as Record<string, unknown>) : {}
  let running: boolean | null = null
  if (typeof p.running === 'boolean') running = p.running
  else if (typeof p.active === 'boolean') running = p.active
  else if (typeof p.status === 'string') {
    running = ['running', 'active', 'started', 'online'].indexOf(p.status.toLowerCase()) > -1
  }
  const pid = (p.pid || p.pidfile || null) as string | number | null
  const version = typeof p.version === 'string' && p.version ? p.version : null
  return {
    known: running !== null,
    running: running === true,
    pid,
    version,
  }
}

export function normalizePerformance(payload: unknown): PerfItem[] | null {
  if (!payload || typeof payload !== 'object') return null
  const items = (payload as Record<string, unknown>).items
  if (!Array.isArray(items)) return null
  return items
    .filter((it): it is Record<string, unknown> => !!it && typeof it === 'object')
    .map((it) => ({
      key: String(it.key ?? ''),
      value: String(it.value ?? ''),
      isDefault: !!it.isDefault,
    }))
    .filter((it) => !!it.key)
}

export function normalizeLogs(payload: unknown): LogPayload {
  const p = payload && typeof payload === 'object' ? (payload as Record<string, unknown>) : {}
  const source = typeof p.source === 'string' && p.source ? p.source : 'error'
  const rawLines = Array.isArray(p.lines) ? p.lines : []
  return {
    source,
    lines: rawLines.map((l) => String(l)),
    totalLines: typeof p.totalLines === 'number' ? p.totalLines : null,
    truncated: !!p.truncated,
    exists: p.exists !== false,
    size: typeof p.size === 'number' && isFinite(p.size) && p.size >= 0 ? p.size : 0,
  }
}

export function normalizeLogSources(payload: unknown): LogSourceItem[] {
  const raw = Array.isArray(payload)
    ? payload
    : payload && typeof payload === 'object' && Array.isArray((payload as Record<string, unknown>).sources)
      ? ((payload as Record<string, unknown>).sources as unknown[])
      : []
  const out: LogSourceItem[] = []
  raw.forEach((item) => {
    if (!item || typeof item !== 'object') return
    const o = item as Record<string, unknown>
    const key = String(o.key || '').trim()
    if (!key) return
    out.push({ key, label: String(o.label || key) })
  })
  return out
}

export function normalizeLogBrowse(payload: unknown): LogBrowseData {
  const p = payload && typeof payload === 'object' ? (payload as Record<string, unknown>) : {}
  const entries: LogBrowseEntry[] = []
  const rawEntries = Array.isArray(p.entries) ? p.entries : []
  rawEntries.forEach((item) => {
    if (!item || typeof item !== 'object') return
    const o = item as Record<string, unknown>
    const path = typeof o.path === 'string' ? o.path : ''
    const name =
      typeof o.name === 'string' && o.name ? o.name : path.split(/[\\/]/).pop() || ''
    if (!path || !name) return
    const isDir = o.isDir === true
    entries.push({
      name,
      path,
      isDir,
      selectable: isDir ? false : o.selectable !== false,
      size: typeof o.size === 'number' && isFinite(o.size) && o.size >= 0 ? o.size : 0,
      mtime: typeof o.mtime === 'string' ? o.mtime : '',
    })
  })
  const shortcuts: LogBrowseShortcut[] = []
  const rawShortcuts = Array.isArray(p.shortcuts) ? p.shortcuts : []
  rawShortcuts.forEach((item) => {
    if (!item || typeof item !== 'object') return
    const o = item as Record<string, unknown>
    const path = typeof o.path === 'string' ? o.path : ''
    if (!path) return
    shortcuts.push({
      label: typeof o.label === 'string' && o.label ? o.label : path,
      path,
    })
  })
  return {
    path: typeof p.path === 'string' ? p.path : '',
    parent: typeof p.parent === 'string' ? p.parent : '',
    selected: typeof p.selected === 'string' ? p.selected : '',
    entries,
    shortcuts,
    truncated: p.truncated === true,
  }
}

export function normalizeWriteResult(payload: unknown): WriteResult {
  if (!payload || typeof payload !== 'object') return { ok: true }
  const p = payload as Record<string, unknown>
  return {
    ok: p.ok !== false,
    name: typeof p.name === 'string' ? p.name : undefined,
    size: typeof p.size === 'number' ? p.size : undefined,
    checked: typeof p.checked === 'boolean' ? p.checked : undefined,
    output: typeof p.output === 'string' ? p.output : undefined,
  }
}

function normalizeListens(raw: unknown): SiteListen[] {
  if (!Array.isArray(raw)) return []
  const out: SiteListen[] = []
  raw.forEach((item) => {
    if (!item || typeof item !== 'object') return
    const o = item as Record<string, unknown>
    out.push({
      raw: String(o.raw || ''),
      address: typeof o.address === 'string' ? o.address : undefined,
      port: typeof o.port === 'number' ? o.port : null,
      ssl: !!o.ssl,
      label: String(o.label || o.raw || ''),
      isDefault: !!o.isDefault,
    })
  })
  return out
}

function normalizeStringList(raw: unknown): string[] {
  return Array.isArray(raw) ? raw.map((v) => String(v)).filter(Boolean) : []
}

export function normalizeOverview(payload: unknown): OverviewData {
  const p = payload && typeof payload === 'object' ? (payload as Record<string, unknown>) : {}
  const rawSites = Array.isArray(p.sites) ? p.sites : []
  const sites: SiteInfo[] = []
  rawSites.forEach((item) => {
    if (!item || typeof item !== 'object') return
    const o = item as Record<string, unknown>
    const file = String(o.file || '')
    if (!file) return
    const serverNames = normalizeStringList(o.serverNames)
    sites.push({
      id: String(o.id || `${file}:${String(o.line || 0)}`),
      file,
      kind: o.kind === 'main' ? 'main' : 'file',
      line: typeof o.line === 'number' ? o.line : 1,
      listens: normalizeListens(o.listens),
      serverNames: serverNames.length ? serverNames : ['_'],
      root: typeof o.root === 'string' ? o.root : '',
      proxyPasses: normalizeStringList(o.proxyPasses),
      ssl: !!o.ssl,
    })
  })

  const rawConflicts = Array.isArray(p.conflicts) ? p.conflicts : []
  const conflicts: SiteConflict[] = []
  rawConflicts.forEach((item) => {
    if (!item || typeof item !== 'object') return
    const o = item as Record<string, unknown>
    const files = normalizeStringList(o.files)
    const rawSitesList = Array.isArray(o.sites) ? o.sites : []
    const conflictSites: SiteConflict['sites'] = []
    rawSitesList.forEach((s) => {
      if (!s || typeof s !== 'object') return
      const so = s as Record<string, unknown>
      conflictSites.push({
        file: String(so.file || ''),
        kind: so.kind === 'main' ? 'main' : 'file',
        line: typeof so.line === 'number' ? so.line : 1,
      })
    })
    conflicts.push({
      port: typeof o.port === 'number' ? o.port : 0,
      serverName: String(o.serverName || ''),
      files: files.length ? files : conflictSites.map((s) => s.file).filter(Boolean),
      sites: conflictSites,
    })
  })

  return { sites, conflicts }
}

export function normalizeHistoryList(payload: unknown): HistoryItem[] {
  const p = payload && typeof payload === 'object' ? (payload as Record<string, unknown>) : {}
  const raw = Array.isArray(p.items) ? p.items : Array.isArray(payload) ? payload : []
  const out: HistoryItem[] = []
  raw.forEach((item) => {
    if (!item || typeof item !== 'object') return
    const o = item as Record<string, unknown>
    const id = String(o.id || '')
    if (!id) return
    out.push({
      id,
      kind: o.kind === 'main' ? 'main' : 'file',
      name: String(o.name || ''),
      action: String(o.action || 'update'),
      createdAt: String(o.createdAt || ''),
      size: typeof o.size === 'number' ? o.size : 0,
      current: o.current === true,
    })
  })
  out.sort((a, b) => {
    if (a.createdAt !== b.createdAt) return a.createdAt < b.createdAt ? 1 : -1
    return a.id < b.id ? 1 : -1
  })
  return out
}

export function normalizeHistoryDetail(payload: unknown): HistoryDetail | null {
  if (!payload || typeof payload !== 'object') return null
  const o = payload as Record<string, unknown>
  const id = String(o.id || '')
  if (!id) return null
  return {
    id,
    kind: o.kind === 'main' ? 'main' : 'file',
    name: String(o.name || ''),
    action: String(o.action || 'update'),
    createdAt: String(o.createdAt || ''),
    size: typeof o.size === 'number' ? o.size : 0,
    content: toLf(String(o.content ?? '')),
  }
}

export function normalizeRestoreResult(payload: unknown): HistoryRestoreResult {
  const p = payload && typeof payload === 'object' ? (payload as Record<string, unknown>) : {}
  return {
    ok: p.ok !== false,
    kind: p.kind === 'main' ? 'main' : 'file',
    name: String(p.name || ''),
    content: toLf(String(p.content ?? '')),
    checked: typeof p.checked === 'boolean' ? p.checked : undefined,
    output: typeof p.output === 'string' ? p.output : undefined,
    restoredFrom: typeof p.restoredFrom === 'string' ? p.restoredFrom : undefined,
  }
}

export function normalizeBackupResult(payload: unknown): BackupImportResult {
  const p = payload && typeof payload === 'object' ? (payload as Record<string, unknown>) : {}
  const list = (v: unknown): string[] =>
    Array.isArray(v) ? v.map((x) => String(x)).filter(Boolean) : []
  return {
    ok: p.ok !== false,
    imported: list(p.imported),
    skipped: list(p.skipped),
    checked: typeof p.checked === 'boolean' ? p.checked : undefined,
    output: typeof p.output === 'string' ? p.output : undefined,
  }
}

export function normalizeAccountResult(payload: unknown): AccountResult {
  const p = payload && typeof payload === 'object' ? (payload as Record<string, unknown>) : {}
  return {
    ok: p.ok !== false,
    username: typeof p.username === 'string' ? p.username : '',
    usingDefault: p.usingDefault === true,
  }
}
