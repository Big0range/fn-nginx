/** 认证会话阶段：loading 校验中 / login 未登录 / authed 已登录 */
export type AuthPhase = 'loading' | 'login' | 'authed'

/** 修改账号密码提交内容 */
export interface AccountPayload {
  username?: string
  currentPassword: string
  newPassword?: string
}

/** 修改账号密码结果 */
export interface AccountResult {
  ok: boolean
  username: string
  usingDefault: boolean
}

/** 配置文件列表项 / 主配置元信息 */
export interface ConfigFile {
  name: string
  size?: number
  mtime?: string | number
  /** 是否启用（停用文件在磁盘上为 xxx.conf.disabled） */
  enabled?: boolean
}

/** 后端 /api/status 归一化后的状态 */
export interface StatusInfo {
  known: boolean
  running: boolean
  pid: string | number | null
  version: string | null
}

/** /api/load 的 stub_status 部分 */
export interface LoadStub {
  active: number
  accepts: number
  handled: number
  requests: number
  reading: number
  writing: number
  waiting: number
}

/** /api/load 的 worker 进程部分 */
export interface LoadProcess {
  workers: number
  cpu: number
  memory: number
}

/** stub_status 不可用的原因 */
export type StubReason = 'ok' | 'module-missing' | 'not-configured' | 'unreachable'

export interface LoadData {
  stub: LoadStub | null
  process: LoadProcess | null
  stubReason?: StubReason
  stubDetail?: string
}

/** /api/performance 单项 */
export interface PerfItem {
  key: string
  value: string
  isDefault?: boolean
}

/** 当前打开对象的类型 */
export type ActiveKind = 'main' | 'file' | 'draft'

/** 正在执行的耗时操作 */
export type BusyKind = 'start' | 'stop' | 'reload' | 'save' | 'delete' | 'rename' | 'toggle' | 'backup' | null

/** 列表加载状态 */
export type ListStatus = 'loading' | 'ready' | 'error'

/** 性能参数字段定义 */
export interface PerfField {
  key: string
  desc: string
  fmt: (value: string) => string
}

/** 对话框输入配置 */
export interface DialogInput {
  value?: string
  placeholder?: string
}

/** 对话框下拉选项 */
export interface DialogSelectOption {
  label: string
  value: string
}

/** 对话框下拉分组 */
export interface DialogSelectGroup {
  type: 'group'
  key: string
  label: string
  children: DialogSelectOption[]
}

/** 对话框下拉选项（普通项或分组） */
export type DialogSelectItem = DialogSelectOption | DialogSelectGroup

/** 对话框下拉配置 */
export interface DialogSelect {
  value?: string
  options: DialogSelectItem[]
  /** 选项值 -> 说明文字，用于在对话框内展示当前选中项的说明 */
  descriptions?: Record<string, string>
}

/** 对话框参数 */
export interface DialogOptions {
  title?: string
  message?: string
  input?: DialogInput
  select?: DialogSelect
  hint?: string
  confirmText?: string
  cancelText?: string
  danger?: boolean
}

/** 对话框关闭结果 */
export interface DialogResult {
  ok: boolean
  value: string | null
  selectValue: string | null
}

/* ============================ 站点总览 ============================ */

export interface SiteListen {
  raw: string
  address?: string
  port: number | null
  ssl: boolean
  label: string
  isDefault?: boolean
}

export interface SiteInfo {
  id: string
  file: string
  kind: 'main' | 'file'
  line: number
  listens: SiteListen[]
  serverNames: string[]
  root: string
  proxyPasses: string[]
  ssl: boolean
}

export interface SiteConflict {
  port: number
  serverName: string
  files: string[]
  sites: Array<{ file: string; kind: 'main' | 'file'; line: number }>
}

export interface OverviewData {
  sites: SiteInfo[]
  conflicts: SiteConflict[]
}

/* ============================ 日志 ============================ */

/** 日志来源 key（默认 error / access，另含 配置中的 access:<path>） */
export type LogSource = string

export interface LogSourceItem {
  key: string
  label: string
}

/** 服务器日志文件选择器条目（子目录或日志文件） */
export interface LogBrowseEntry {
  name: string
  path: string
  isDir: boolean
  selectable: boolean
  /** 文件大小（字节），目录为 0 */
  size: number
  /** 修改时间（RFC3339），目录为空 */
  mtime: string
}

/** 服务器日志文件选择器快捷入口 */
export interface LogBrowseShortcut {
  label: string
  path: string
}

/** /api/logs/browse 响应 */
export interface LogBrowseData {
  path: string
  /** 上级目录，空字符串表示已到根 */
  parent: string
  /** 传入文件路径时预选中的文件 */
  selected: string
  entries: LogBrowseEntry[]
  shortcuts: LogBrowseShortcut[]
  truncated: boolean
}

/** /api/logs 与 SSE init 事件响应 */
export interface LogPayload {
  source: LogSource
  lines: string[]
  totalLines: number | null
  truncated: boolean
  exists: boolean
  /** 日志文件大小（字节） */
  size: number
}

/** SSE append 事件（新增日志行） */
export interface LogAppendPayload {
  source?: LogSource
  lines: string[]
  totalLines: number | null
  size: number
}

/** 实时日志流连接状态 */
export type LogStreamState = 'idle' | 'connecting' | 'open' | 'reconnecting' | 'closed'

/** 保存配置接口的返回 */
export interface WriteResult {
  ok?: boolean
  name?: string
  size?: number
  checked?: boolean
  output?: string
}

/* ============================ 配置历史版本 ============================ */

export type HistoryKind = 'main' | 'file'

export type HistoryAction = string

export interface HistoryItem {
  id: string
  kind: HistoryKind
  name: string
  action: HistoryAction
  createdAt: string
  size: number
  /** 该版本内容是否与当前生效文件一致 */
  current?: boolean
}

export interface HistoryDetail extends HistoryItem {
  content: string
}

export interface HistoryRestoreResult {
  ok: boolean
  kind: HistoryKind
  name: string
  content: string
  checked?: boolean
  output?: string
  restoredFrom?: string
}

/* ============================ 配置备份 ============================ */

export interface BackupImportResult {
  ok: boolean
  imported: string[]
  skipped: string[]
  checked?: boolean
  output?: string
}

/* ============================ 历史差异对比 ============================ */

export type DiffType = 'same' | 'add' | 'del'

export interface DiffLine {
  type: DiffType
  oldNo: number | null
  newNo: number | null
  text: string
}
