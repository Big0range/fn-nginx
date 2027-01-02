import { reactive } from "vue";
import {
  API,
  fetchBackupZip,
  normalizeAccountResult,
  normalizeBackupResult,
  normalizeContent,
  normalizeHistoryDetail,
  normalizeHistoryList,
  normalizeList,
  normalizeLogSources,
  normalizeLogs,
  normalizeMain,
  normalizeOverview,
  normalizePerformance,
  normalizeRestoreResult,
  normalizeStatus,
  normalizeWriteResult,
  logStreamUrl,
} from "./api";
import type {
  AccountPayload,
  ActiveKind,
  AuthPhase,
  BackupImportResult,
  BusyKind,
  ConfigFile,
  DialogOptions,
  DialogResult,
  DialogSelectItem,
  DialogSelectOption,
  HistoryDetail,
  HistoryItem,
  HistoryKind,
  ListStatus,
  LoadData,
  LogPayload,
  LogSource,
  LogSourceItem,
  LogStreamState,
  OverviewData,
  PerfItem,
  SiteInfo,
  StatusInfo,
  WriteResult,
} from "./types";
import {
  byteLength,
  CONFIG_TEMPLATES,
  extractErrorLine,
  FILE_TEMPLATE,
  groupConfigTemplates,
  PERF_PATTERNS,
  sleep,
} from "./utils";

export type ToastType = "success" | "error" | "info";

export interface DialogState {
  show: boolean;
  title: string;
  message: string;
  hint: string;
  hintError: boolean;
  hasInput: boolean;
  inputValue: string;
  inputPlaceholder: string;
  hasSelect: boolean;
  selectValue: string;
  selectOptions: DialogSelectItem[];
  selectDescriptions: Record<string, string>;
  confirmText: string;
  cancelText: string;
  danger: boolean;
}

interface AppState {
  files: ConfigFile[];
  mainFile: ConfigFile | null;
  filter: string;
  listStatus: ListStatus;
  listError: string;
  active: string | null;
  activeKind: ActiveKind | null;
  content: string;
  savedContent: string;
  dirty: boolean;
  editorLoading: boolean;
  /** 每次切换/载入文件后递增，供编辑器重置视图与焦点（需为响应式） */
  editorToken: number;
  status: StatusInfo;
  load: LoadData | null;
  loadLoading: boolean;
  loadUpdatedAt: string;
  performance: PerfItem[] | null;
  perfLoading: boolean;
  perfError: string;
  perfUpdatedAt: string;
  busy: BusyKind;
  appVersion: string;
  loadModalOpen: boolean;
  perfModalOpen: boolean;
  perfEditing: boolean;
  perfDraft: Record<string, string>;
  perfInvalid: Record<string, boolean>;
  perfAutoReload: boolean;
  navOpen: boolean;
  bannerVisible: boolean;
  bannerMessage: string;
  overviewModalOpen: boolean;
  overview: OverviewData | null;
  overviewLoading: boolean;
  overviewError: string;
  logModalOpen: boolean;
  logPickerOpen: boolean;
  logSource: LogSource;
  logSources: LogSourceItem[];
  customLogPaths: string[];
  logLines: number;
  logStreaming: boolean;
  logStreamState: LogStreamState;
  logData: LogPayload | null;
  logLoading: boolean;
  logClearing: boolean;
  logDeleting: boolean;
  logError: string;
  logToken: number;
  historyModalOpen: boolean;
  historyKind: HistoryKind | null;
  historyName: string;
  historyItems: HistoryItem[];
  historyLoading: boolean;
  historyClearing: boolean;
  historyError: string;
  historyPreviewId: string | null;
  historyPreview: HistoryDetail | null;
  historyPreviewLoading: boolean;
  historyPreviewError: string;
  feedbackModalOpen: boolean;
  /** 保存/校验失败时定位到的错误行（1 起始），null 表示无 */
  errorLine: number | null;
  /** 每次定位错误行递增，供编辑器触发滚动 */
  errorSeq: number;
  /** 正在切换启用状态的配置文件名 */
  toggleTarget: string | null;
  /** 登录认证阶段 */
  authPhase: AuthPhase;
  authUsername: string;
  /** 当前是否仍在使用默认密码 123456 */
  authUsingDefault: boolean;
  authLoading: boolean;
  authError: string;
  accountModalOpen: boolean;
  /** 是否关闭了默认密码提醒条 */
  defaultPwDismissed: boolean;
}

function readStoredFlag(key: string): boolean {
  try {
    return localStorage.getItem(key) === "1";
  } catch {
    return false;
  }
}

function writeStoredFlag(key: string, value: boolean): void {
  try {
    localStorage.setItem(key, value ? "1" : "0");
  } catch {
    /* ignore */
  }
}

function readStoredCustomLogPaths(): string[] {
  try {
    const raw = JSON.parse(
      localStorage.getItem("nginx.customLogPaths") || "[]",
    );
    if (!Array.isArray(raw)) return [];
    return raw.filter((v): v is string => typeof v === "string" && !!v.trim());
  } catch {
    return [];
  }
}

const state = reactive<AppState>({
  files: [],
  mainFile: null,
  filter: "",
  listStatus: "loading",
  listError: "",
  active: null,
  activeKind: null,
  content: "",
  savedContent: "",
  dirty: false,
  editorLoading: false,
  editorToken: 0,
  status: { known: false, running: false, pid: null, version: null },
  load: null,
  loadLoading: false,
  loadUpdatedAt: "",
  performance: null,
  perfLoading: false,
  perfError: "",
  perfUpdatedAt: "",
  busy: null,
  appVersion: "",
  loadModalOpen: false,
  perfModalOpen: false,
  perfEditing: false,
  perfDraft: {},
  perfInvalid: {},
  perfAutoReload: readStoredFlag("nginx.perfAutoReload"),
  navOpen: false,
  bannerVisible: false,
  bannerMessage: "",
  overviewModalOpen: false,
  overview: null,
  overviewLoading: false,
  overviewError: "",
  logModalOpen: false,
  logPickerOpen: false,
  logSource: "error",
  logSources: [
    { key: "error", label: "Nginx 错误日志" },
    { key: "access", label: "Nginx 访问日志" },
  ],
  customLogPaths: readStoredCustomLogPaths(),
  logLines: 200,
  logStreaming: true,
  logStreamState: "idle",
  logData: null,
  logLoading: false,
  logClearing: false,
  logDeleting: false,
  logError: "",
  logToken: 0,
  historyModalOpen: false,
  historyKind: null,
  historyName: "",
  historyItems: [],
  historyLoading: false,
  historyClearing: false,
  historyError: "",
  historyPreviewId: null,
  historyPreview: null,
  historyPreviewLoading: false,
  historyPreviewError: "",
  feedbackModalOpen: false,
  errorLine: null,
  errorSeq: 0,
  toggleTarget: null,
  authPhase: "loading",
  authUsername: "",
  authUsingDefault: false,
  authLoading: false,
  authError: "",
  accountModalOpen: false,
  defaultPwDismissed: false,
});

/* ============================ Toast ============================ */
type NotifyHandler = (message: string, type: ToastType) => void;
let notifyHandler: NotifyHandler | null = null;

function registerNotifier(handler: NotifyHandler): void {
  notifyHandler = handler;
}

function toast(message: string, type: ToastType = "success"): void {
  if (notifyHandler) {
    notifyHandler(message, type);
    return;
  }
  if (type === "error") console.error(message);
  else console.info(message);
}

/* ============================ Dialog ============================ */
const dialog = reactive<DialogState>({
  show: false,
  title: "",
  message: "",
  hint: "",
  hintError: false,
  inputValue: "",
  inputPlaceholder: "",
  hasInput: false,
  hasSelect: false,
  selectValue: "",
  selectOptions: [],
  selectDescriptions: {},
  confirmText: "确定",
  cancelText: "取消",
  danger: false,
});

let dialogResolve: ((result: DialogResult) => void) | null = null;

function openDialog(options: DialogOptions): Promise<DialogResult> {
  return new Promise((resolve) => {
    dialogResolve = resolve;
    dialog.title = options.title || "确认";
    dialog.message = options.message || "";
    dialog.hasInput = !!options.input;
    dialog.inputValue = options.input?.value || "";
    dialog.inputPlaceholder = options.input?.placeholder || "";
    dialog.hasSelect = !!options.select;
    dialog.selectOptions = options.select?.options || [];
    dialog.selectDescriptions = options.select?.descriptions || {};
    const firstOption = dialog.selectOptions.find(
      (item): item is DialogSelectOption => !("type" in item),
    );
    dialog.selectValue = options.select?.value || firstOption?.value || "";
    dialog.hint = options.hint || "";
    dialog.hintError = false;
    dialog.confirmText = options.confirmText || "确定";
    dialog.cancelText = options.cancelText || "取消";
    dialog.danger = !!options.danger;
    dialog.show = true;
  });
}

function closeDialog(
  ok: boolean,
  value: string | null = null,
  selectValue: string | null = null,
): void {
  dialog.show = false;
  const resolve = dialogResolve;
  const picked =
    selectValue !== null
      ? selectValue
      : dialog.hasSelect
        ? dialog.selectValue
        : null;
  dialogResolve = null;
  if (resolve) resolve({ ok, value, selectValue: picked });
}

function setDialogError(msg: string): void {
  dialog.hint = msg;
  dialog.hintError = !!msg;
}

/* ============================ 状态 / 负载 ============================ */
function setBusy(which: BusyKind): void {
  state.busy = which;
}

function fetchLoad(): Promise<void> {
  if (!state.status.running) {
    state.load = null;
    state.loadLoading = false;
    return Promise.resolve();
  }
  state.loadLoading = true;
  return API.load()
    .then((data) => {
      state.load = data as LoadData;
      state.loadUpdatedAt = formatClock(new Date());
    })
    .catch(() => {
      state.load = null;
    })
    .then(() => {
      state.loadLoading = false;
    });
}

function openLoadModal(): void {
  state.loadModalOpen = true;
  void fetchLoad();
}

function closeLoadModal(): void {
  state.loadModalOpen = false;
}

function refreshStatus(silent = false): Promise<void> {
  return API.status()
    .then((data) => {
      state.status = normalizeStatus(data);
      if (state.listStatus === "error") state.bannerVisible = false;
    })
    .catch((err: unknown) => {
      state.status = { known: false, running: false, pid: null, version: null };
      const message = err instanceof Error ? err.message : "未知错误";
      if (!silent) toast(message, "error");
      if (state.listStatus === "error") {
        showBanner(`无法连接到后端服务：${message}`);
      }
    })
    .then(() => {
      void fetchLoad();
    });
}

function showBanner(message: string): void {
  state.bannerMessage = message;
  state.bannerVisible = true;
}

function hideBanner(): void {
  state.bannerVisible = false;
}

/* ============================ 性能参数 ============================ */
function perfMap(): Record<string, PerfItem> {
  const map: Record<string, PerfItem> = {};
  (state.performance || []).forEach((item) => {
    map[item.key] = item;
  });
  return map;
}

function formatClock(date: Date): string {
  const pad = (n: number): string => String(n).padStart(2, "0");
  return `${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
}

function loadPerformance(silent = false): Promise<void> {
  if (state.perfLoading) return Promise.resolve();
  state.perfLoading = true;
  state.perfError = "";
  return API.performance()
    .then((data) => {
      state.performance = normalizePerformance(data);
      state.perfUpdatedAt = formatClock(new Date());
      if (!silent) toast("性能参数已刷新", "success");
    })
    .catch((err: unknown) => {
      const message = err instanceof Error ? err.message : "未知错误";
      state.perfError = `读取性能参数失败：${message}`;
      if (!silent) toast(`刷新性能参数失败：${message}`, "error");
    })
    .finally(() => {
      state.perfLoading = false;
    });
}

function startPerfEdit(): void {
  if (!state.performance) {
    toast("性能参数尚未加载完成", "error");
    return;
  }
  state.perfEditing = true;
  const map = perfMap();
  state.perfDraft = {};
  state.perfInvalid = {};
  (
    [
      "worker_processes",
      "worker_connections",
      "keepalive_timeout",
      "gzip",
      "gzip_min_length",
      "gzip_comp_level",
      "client_max_body_size",
      "server_names_hash_bucket_size",
      "client_header_buffer_size",
      "client_body_buffer_size",
    ] as string[]
  ).forEach((key) => {
    state.perfDraft[key] = map[key] ? map[key].value : "";
  });
}

function cancelPerfEdit(): void {
  state.perfEditing = false;
  state.perfInvalid = {};
}

function savePerfEdit(): Promise<void> {
  const current = perfMap();
  const values: Record<string, string> = {};
  let invalidKey: string | null = null;

  Object.keys(state.perfDraft).forEach((key) => {
    const raw = String(state.perfDraft[key] || "").trim();
    const original = current[key] ? String(current[key].value).trim() : "";
    state.perfInvalid[key] = false;
    if (raw === original) return;
    if (!PERF_PATTERNS[key] || !PERF_PATTERNS[key].test(raw)) {
      state.perfInvalid[key] = true;
      if (!invalidKey) invalidKey = key;
      return;
    }
    values[key] = raw;
  });

  if (invalidKey) {
    toast(`${invalidKey} 取值格式不正确`, "error");
    return Promise.resolve();
  }
  if (!Object.keys(values).length) {
    toast("没有修改任何参数");
    cancelPerfEdit();
    return Promise.resolve();
  }
  if (state.active && state.activeKind === "main" && state.dirty) {
    toast("请先保存或放弃主配置的修改", "error");
    return Promise.resolve();
  }

  if (state.busy === "save") return Promise.resolve();
  setBusy("save");
  return API.savePerformance(values)
    .then(() => {
      state.perfEditing = false;
      state.perfInvalid = {};
      return loadFiles().then(() => {
        if (state.active && state.activeKind === "main" && !state.dirty) {
          void openFile(state.active, "main", true);
        }
        if (!state.perfAutoReload) {
          toast("性能参数已保存，重载后生效");
          return;
        }
        if (!(state.status.known && state.status.running)) {
          toast("性能参数已保存；Nginx 当前未运行，启动后生效");
          return;
        }
        return API.reload()
          .then(() => {
            toast("性能参数已保存，已自动重载", "success");
            return sleep(300).then(() => refreshStatus(true));
          })
          .catch((err: unknown) => {
            toast(
              "性能参数已保存，但自动重载失败：" +
                (err instanceof Error ? err.message : "未知错误"),
              "error",
            );
          });
      });
    })
    .catch((err: unknown) => {
      toast(err instanceof Error ? err.message : "保存失败", "error");
    })
    .finally(() => {
      setBusy(null);
    });
}

function setPerfAutoReload(value: boolean): void {
  state.perfAutoReload = value;
  writeStoredFlag("nginx.perfAutoReload", value);
}

function openPerfModal(): void {
  state.perfModalOpen = true;
  state.perfEditing = false;
  state.perfInvalid = {};
  // 打开时静默刷新，避免展示过期的性能参数
  void loadPerformance(true);
}

function closePerfModal(): void {
  state.perfModalOpen = false;
  state.perfEditing = false;
  state.perfInvalid = {};
}

function loadAppVersion(): Promise<void> {
  return API.version()
    .then((data) => {
      const v =
        data && typeof data === "object"
          ? (data as Record<string, unknown>).version
          : "";
      if (v) state.appVersion = String(v);
    })
    .catch(() => {
      /* ignore */
    });
}

/* ============================ 认证 ============================ */

/** 登录成功后加载业务数据（主界面挂载后执行） */
function bootstrapData(): void {
  loadAppVersion();
  void loadFiles({ autoSelect: true });
  void refreshStatus(true);
}

function initAuth(): Promise<void> {
  state.authPhase = "loading";
  state.authError = "";
  return API.authStatus()
    .then((data) => {
      const p =
        data && typeof data === "object"
          ? (data as Record<string, unknown>)
          : {};
      state.authUsingDefault = p.usingDefault === true;
      if (p.authenticated === true) {
        state.authUsername = typeof p.username === "string" ? p.username : "";
        state.authPhase = "authed";
      } else {
        state.authUsername = "";
        state.authPhase = "login";
      }
    })
    .catch((err: unknown) => {
      // 无法访问后端时停在登录页并提示，用户重试登录也会再次尝试
      state.authPhase = "login";
      state.authUsername = "";
      state.authError = err instanceof Error ? err.message : "无法连接后端服务";
    });
}

function submitLogin(username: string, password: string): Promise<void> {
  if (state.authLoading) return Promise.resolve();
  const u = username.trim();
  state.authError = "";
  if (!u) {
    state.authError = "请输入账号";
    return Promise.resolve();
  }
  if (!password) {
    state.authError = "请输入密码";
    return Promise.resolve();
  }

  state.authLoading = true;
  return API.authLogin(u, password)
    .then((data) => {
      const p =
        data && typeof data === "object"
          ? (data as Record<string, unknown>)
          : {};
      state.authUsername = typeof p.username === "string" ? p.username : u;
      state.authUsingDefault = p.usingDefault === true;
      state.authPhase = "authed";
      state.authError = "";
      state.defaultPwDismissed = false;
      bootstrapData();
    })
    .catch((err: unknown) => {
      state.authError = err instanceof Error ? err.message : "登录失败";
    })
    .finally(() => {
      state.authLoading = false;
    });
}

function resetAuthState(): void {
  state.authPhase = "login";
  state.authUsername = "";
  state.authUsingDefault = false;
  state.authError = "";
  state.navOpen = false;
  state.accountModalOpen = false;
  state.loadModalOpen = false;
  state.perfModalOpen = false;
  state.perfEditing = false;
  state.logModalOpen = false;
  state.logPickerOpen = false;
  stopLogStream();
  state.overviewModalOpen = false;
  state.historyModalOpen = false;
  state.feedbackModalOpen = false;
}

function logout(): Promise<void> {
  return API.authLogout()
    .catch(() => {
      /* 忽略登出请求失败，本地直接回到登录页 */
    })
    .then(() => {
      resetAuthState();
      toast("已退出登录", "info");
      // 刷新认证状态，保证默认密码提示与预填账号准确
      void initAuth();
    });
}

/** 接口返回 401 时由全局事件触发：会话过期回到登录页 */
function handleUnauthorized(): void {
  if (state.authPhase !== "authed") return;
  resetAuthState();
  state.authError = "登录已过期，请重新登录";
}

function openAccountModal(): void {
  state.accountModalOpen = true;
}

function closeAccountModal(): void {
  state.accountModalOpen = false;
}

function dismissDefaultPwWarning(): void {
  state.defaultPwDismissed = true;
}

/**
 * 修改账号 / 密码：成功返回 null，失败返回错误文案（供弹窗内联展示）
 */
function updateAccount(payload: AccountPayload): Promise<string | null> {
  if (state.authLoading) return Promise.resolve(null);
  const username =
    payload.username === undefined ? undefined : payload.username.trim();
  const currentPassword = String(payload.currentPassword || "");
  const newPassword = String(payload.newPassword || "");

  if (!currentPassword) return Promise.resolve("请输入当前密码");
  if (username !== undefined && !/^[A-Za-z0-9_.-]{1,32}$/.test(username)) {
    return Promise.resolve("账号仅支持 1-32 位字母、数字、点、下划线、短横线");
  }
  if (newPassword) {
    if (newPassword.length < 6) return Promise.resolve("新密码至少 6 位");
    if (newPassword.length > 128)
      return Promise.resolve("新密码过长（最多 128 位）");
    if (newPassword === currentPassword)
      return Promise.resolve("新密码不能与当前密码相同");
  }
  if (
    (username === undefined || username === state.authUsername) &&
    !newPassword
  ) {
    return Promise.resolve("账号信息没有变化");
  }

  state.authLoading = true;
  return API.authUpdateAccount({
    username: username,
    currentPassword: currentPassword,
    newPassword: newPassword || undefined,
  })
    .then((data) => {
      const res = normalizeAccountResult(data);
      const message = newPassword
        ? "密码已修改，请使用新密码重新登录"
        : "账号已修改，请使用新账号重新登录";
      // 服务端已使所有会话失效，前端回到登录页并保留新账号用于预填
      resetAuthState();
      if (res.username) state.authUsername = res.username;
      state.authError = message;
      toast(message, "success");
      return null;
    })
    .catch((err: unknown) => (err instanceof Error ? err.message : "修改失败"))
    .finally(() => {
      state.authLoading = false;
    });
}

/* ============================ 重置全部数据 ============================ */
/**
 * 恢复出厂状态：清空站点配置并恢复默认 Nginx 配置、清空配置历史、
 * 账号密码重置为 admin / 123456，当前登录失效；日志文件保留。
 */
async function resetAllData(): Promise<void> {
  if (state.authLoading) return;
  const first = await openDialog({
    title: "重置全部数据",
    message:
      "将清空本地的全部数据（站点配置、配置历史、日志、账号等），并恢复为应用自带的默认配置；账号密码恢复为 admin / 123456，当前登录将失效。此操作不可撤销，确定继续吗？",
    confirmText: "继续",
    cancelText: "取消",
    danger: true,
  });
  if (!first.ok) return;
  if (state.authLoading) return;
  const second = await openDialog({
    title: "再次确认重置",
    message:
      "重置后将删除本地所有站点配置、日志、历史与账号数据，且无法恢复。确定要执行重置吗？",
    confirmText: "确认重置",
    cancelText: "取消",
    danger: true,
  });
  if (!second.ok) return;
  if (state.authLoading) return;
  state.authLoading = true;
  return API.authReset()
    .then((data) => {
      const p =
        data && typeof data === "object"
          ? (data as Record<string, unknown>)
          : {};
      const warning = typeof p.warning === "string" ? p.warning : "";
      resetAuthState();
      state.authUsername = "admin";
      state.authUsingDefault = true;
      if (warning) toast(warning, "error");
      else
        toast(
          "已重置全部数据，请使用默认账号 admin / 123456 重新登录",
          "success",
        );
    })
    .catch((err: unknown) => {
      toast(err instanceof Error ? err.message : "重置失败", "error");
    })
    .finally(() => {
      state.authLoading = false;
    });
}

/* ============================ 文件列表 ============================ */
function loadFiles(options: { autoSelect?: boolean } = {}): Promise<void> {
  if (state.listStatus !== "ready") {
    state.listStatus = "loading";
  }
  return API.list()
    .then((data) => {
      state.files = normalizeList(data);
      state.mainFile = normalizeMain(data);
      state.listStatus = "ready";
      state.listError = "";
      hideBanner();
      void loadPerformance(true);
      if (options.autoSelect && !state.active) {
        if (state.files.length > 0) void openFile(state.files[0].name, "file");
        else if (state.mainFile) void openFile(state.mainFile.name, "main");
      }
    })
    .catch((err: unknown) => {
      state.listStatus = "error";
      state.listError = err instanceof Error ? err.message : "未知错误";
      showBanner(`无法读取配置列表：${state.listError}`);
    });
}

/* ============================ 编辑器 ============================ */
function confirmDiscard(): Promise<boolean> {
  return openDialog({
    title: "放弃未保存的改动？",
    message: `“${state.active || ""}” 还有未保存的修改，切换文件后这些改动将会丢失。`,
    confirmText: "放弃改动",
    cancelText: "继续编辑",
    danger: true,
  }).then((res) => res.ok);
}

/**
 * 请求打开某个配置文件；返回 true 表示已真正进入加载流程。
 * 编辑器组件监听 editorToken 的变化来重置内容。
 * openSeq 用于丢弃过期的读取结果，避免快速切换文件时旧响应覆盖新文件。
 */
let openSeq = 0;

function openFile(
  name: string,
  kind: ActiveKind = "file",
  force = false,
): Promise<boolean> {
  if (
    !force &&
    (state.busy === "save" ||
      state.busy === "delete" ||
      state.busy === "rename" ||
      state.busy === "toggle" ||
      state.busy === "backup")
  ) {
    toast("正在处理配置文件，请稍候", "error");
    return Promise.resolve(false);
  }
  if (
    !force &&
    name === state.active &&
    state.activeKind === kind &&
    !state.editorLoading
  ) {
    return Promise.resolve(false);
  }

  const proceed = async (): Promise<boolean> => {
    const seq = ++openSeq;
    state.active = name;
    state.activeKind = kind;
    state.editorLoading = true;
    state.content = "";
    state.savedContent = "";
    state.dirty = false;
    state.navOpen = false;
    state.errorLine = null;
    state.editorToken++;
    try {
      const data =
        kind === "main" ? await API.readMain() : await API.read(name);
      if (seq !== openSeq) return false;
      const content = normalizeContent(data);
      state.content = content;
      state.savedContent = content;
      state.dirty = false;
      state.editorLoading = false;
      state.editorToken++;
      return true;
    } catch (err: unknown) {
      if (seq !== openSeq) return false;
      state.editorLoading = false;
      state.active = null;
      state.activeKind = null;
      state.content = "";
      state.savedContent = "";
      state.dirty = false;
      state.editorToken++;
      toast(
        `读取 ${name} 失败：${err instanceof Error ? err.message : "未知错误"}`,
        "error",
      );
      return false;
    }
  };

  if (state.dirty) {
    return confirmDiscard().then((ok) => (ok ? proceed() : false));
  }
  return proceed();
}

function updateFromInput(value: string): void {
  state.content = value;
  state.dirty = state.content !== state.savedContent;
}

function saveFile(): Promise<void> {
  if (!state.active || !state.dirty || state.busy) return Promise.resolve();
  const name = state.active;
  const content = state.content;
  const isMain = state.activeKind === "main";
  const isDraft = state.activeKind === "draft";

  if (isDraft && state.files.some((f) => f.name === name)) {
    toast(`${name} 已存在`, "error");
    return Promise.resolve();
  }

  setBusy("save");
  const req = isMain ? API.writeMain(content) : API.write(name, content);
  return req
    .then((data) => {
      const res: WriteResult = normalizeWriteResult(data);
      const stillActive =
        state.active === name &&
        ((isDraft && state.activeKind === "draft") ||
          (isMain && state.activeKind === "main") ||
          (!isDraft && !isMain && state.activeKind === "file"));
      if (stillActive) {
        state.savedContent = content;
        // 保存期间用户可能继续编辑，保留未保存状态
        state.dirty = state.content !== content;
        if (isDraft) state.activeKind = "file";
      }
      state.errorLine = null;
      let suffix = "";
      if (res.checked === true) suffix = "，语法校验通过";
      else if (res.checked === false) suffix = "，基础语法检查通过";
      toast(
        name +
          (isDraft ? " 已创建" : " 已保存") +
          suffix +
          (isMain ? "，重载后生效" : ""),
        "success",
      );
      return loadFiles();
    })
    .catch((err: unknown) => {
      const message = err instanceof Error ? err.message : "未知错误";
      toast(
        message.indexOf("语法") > -1 ? message : `保存失败：${message}`,
        "error",
      );
      const line = extractErrorLine(message, name);
      if (line) {
        state.errorLine = line;
        state.errorSeq++;
      }
    })
    .then(() => {
      setBusy(null);
    });
}

function deleteFile(): Promise<void> {
  if (!state.active || state.busy || state.activeKind !== "file")
    return Promise.resolve();
  const name = state.active;
  return openDialog({
    title: "删除配置文件",
    message: `确定要删除 “${name}” 吗？此操作不可恢复。`,
    confirmText: "删除",
    danger: true,
  }).then((res) => {
    if (!res.ok) return;
    setBusy("delete");
    return API.remove(name)
      .then(() => {
        toast(`${name} 已删除`, "success");
        openSeq++;
        state.active = null;
        state.activeKind = null;
        state.content = "";
        state.savedContent = "";
        state.dirty = false;
        state.editorToken++;
        return loadFiles();
      })
      .then(() => {
        // 先解除 busy，否则重新打开文件会被 busy 保护拦截
        setBusy(null);
        if (state.files.length > 0) void openFile(state.files[0].name, "file");
        else if (state.mainFile) void openFile(state.mainFile.name, "main");
      })
      .catch((err: unknown) => {
        toast(
          `删除失败：${err instanceof Error ? err.message : "未知错误"}`,
          "error",
        );
      })
      .then(() => {
        setBusy(null);
      });
  });
}

function renameFile(target?: string): Promise<void> {
  if (state.busy) return Promise.resolve();
  const oldName = target || state.active;
  if (!oldName) return Promise.resolve();
  const isActiveFile = state.active === oldName && state.activeKind === "file";
  // 只允许重命名 conf.d 中已保存的配置文件（主配置与未保存草稿不可改名）
  if (!isActiveFile && !state.files.some((f) => f.name === oldName))
    return Promise.resolve();
  if (isActiveFile && state.dirty) {
    toast("请先保存或放弃当前未保存的修改，再重命名", "error");
    return Promise.resolve();
  }

  return openDialog({
    title: "重命名配置文件",
    message: `将 “${oldName}” 重命名为：`,
    input: { value: oldName, placeholder: "example.conf" },
    hint: "允许字母、数字、点、下划线和短横线，需以 .conf 结尾",
    confirmText: "重命名",
  }).then((res) => {
    if (!res.ok) return;
    let newName = (res.value || "").trim();
    if (!newName) {
      toast("请输入文件名", "error");
      return;
    }
    if (/[\\/]/.test(newName)) {
      toast("文件名不能包含路径分隔符", "error");
      return;
    }
    if (
      !/^[A-Za-z0-9_][A-Za-z0-9._-]*$/.test(newName) ||
      newName.indexOf("..") !== -1
    ) {
      toast("文件名需以字母、数字或下划线开头，且不能包含“..”", "error");
      return;
    }
    if (!/\.conf$/i.test(newName)) newName += ".conf";
    if (newName === oldName) {
      toast("文件名未变化");
      return;
    }
    if (newName.toLowerCase() === "stub_status.conf") {
      toast("内置配置文件名不可用", "error");
      return;
    }
    if (
      state.files.some(
        (f) =>
          f.name !== oldName && f.name.toLowerCase() === newName.toLowerCase(),
      )
    ) {
      toast(`${newName} 已存在`, "error");
      return;
    }

    setBusy("rename");
    return API.rename(oldName, newName)
      .then((data) => {
        const result = normalizeWriteResult(data);
        const finalName = result.name || newName;
        if (state.active === oldName && state.activeKind === "file") {
          state.active = finalName;
          state.savedContent = state.content;
          state.dirty = false;
        }
        if (state.historyModalOpen && state.historyName === oldName) {
          state.historyName = finalName;
          void loadHistory();
        }
        toast(`${oldName} 已重命名为 ${finalName}`, "success");
        return loadFiles();
      })
      .catch((err: unknown) => {
        const message = err instanceof Error ? err.message : "未知错误";
        toast(`重命名失败：${message}`, "error");
      })
      .then(() => {
        setBusy(null);
      });
  });
}

function openDraft(name: string, template: string = FILE_TEMPLATE): void {
  if (
    state.busy === "save" ||
    state.busy === "delete" ||
    state.busy === "rename" ||
    state.busy === "toggle" ||
    state.busy === "backup"
  ) {
    toast("正在处理配置文件，请稍候", "error");
    return;
  }
  openSeq++;
  state.active = name;
  state.activeKind = "draft";
  state.editorLoading = false;
  state.content = template;
  state.savedContent = "";
  state.dirty = true;
  state.navOpen = false;
  state.editorToken++;
}

function templateSelectOptions(): DialogSelectItem[] {
  return groupConfigTemplates().map((group) => ({
    type: "group",
    key: group.category,
    label: group.category,
    children: group.templates.map((tpl) => ({
      label: tpl.label,
      value: tpl.key,
    })),
  }));
}

function createFile(): void {
  openDialog({
    title: "新建配置文件",
    message:
      "文件将保存到 conf.d 目录，请选择模板并填写文件名（需以 .conf 结尾）。",
    input: { value: "new-site.conf", placeholder: "example.conf" },
    select: {
      value: "blank",
      options: templateSelectOptions(),
      descriptions: Object.fromEntries(
        CONFIG_TEMPLATES.map((tpl) => [tpl.key, tpl.description]),
      ),
    },
    hint: "允许字母、数字、点、下划线和短横线",
    confirmText: "创建",
  }).then((res) => {
    if (!res.ok) return;
    let name = (res.value || "").trim();
    if (!name) {
      toast("请输入文件名", "error");
      return;
    }
    if (/[\\/]/.test(name)) {
      toast("文件名不能包含路径分隔符", "error");
      return;
    }
    if (
      !/^[A-Za-z0-9_][A-Za-z0-9._-]*$/.test(name) ||
      name.indexOf("..") !== -1
    ) {
      toast("文件名需以字母、数字或下划线开头，且不能包含“..”", "error");
      return;
    }
    if (!/\.conf$/i.test(name)) name += ".conf";
    if (state.files.some((f) => f.name === name)) {
      toast(`${name} 已存在`, "error");
      return;
    }
    const tpl =
      CONFIG_TEMPLATES.find((t) => t.key === res.selectValue) ||
      CONFIG_TEMPLATES[0];
    if (state.dirty) {
      confirmDiscard().then((ok) => {
        if (ok) openDraft(name, tpl.content);
      });
    } else {
      openDraft(name, tpl.content);
    }
  });
}

/* ============================ 启用 / 停用配置 ============================ */
function toggleFile(name: string, enabled: boolean): Promise<void> {
  if (state.busy) return Promise.resolve();
  const target = state.files.find((f) => f.name === name);
  if (!target) return Promise.resolve();
  if ((target.enabled !== false) === enabled) return Promise.resolve();

  setBusy("toggle");
  state.toggleTarget = name;
  return API.toggle(name, enabled)
    .then(() => {
      toast(
        `${name} 已${enabled ? "启用" : "停用"}，重载 Nginx 后生效`,
        "success",
      );
      return loadFiles();
    })
    .catch((err: unknown) => {
      const message = err instanceof Error ? err.message : "未知错误";
      const clean =
        message.indexOf("启用后") === 0 || message.indexOf("停用后") === 0
          ? message
          : `${enabled ? "启用" : "停用"}失败：${message}`;
      toast(clean, "error");
      return loadFiles();
    })
    .then(() => {
      state.toggleTarget = null;
      setBusy(null);
    });
}

/* ============================ 配置备份 / 恢复 ============================ */
function exportBackup(): Promise<void> {
  if (state.busy) {
    toast("正在处理配置，请稍候", "error");
    return Promise.resolve();
  }
  setBusy("backup");
  return fetchBackupZip()
    .then(({ blob, filename }) => {
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = filename;
      link.style.display = "none";
      document.body.appendChild(link);
      link.click();
      link.remove();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
      toast("已导出 conf.d 配置文件", "success");
    })
    .catch((err: unknown) => {
      const message = err instanceof Error ? err.message : "未知错误";
      const clean = message.indexOf("导出失败") === 0 ? message : `导出失败：${message}`;
      toast(clean, "error");
    })
    .then(() => {
      setBusy(null);
    });
}

function finishImport(res: BackupImportResult): void {
  const parts: string[] = [];
  if (res.imported.length) parts.push(`已导入 ${res.imported.length} 个文件`);
  if (res.skipped.length) parts.push(`跳过 ${res.skipped.length} 个同名文件`);
  if (!parts.length) parts.push("没有可导入的文件");
  const suffix =
    res.checked === true
      ? "，语法校验通过"
      : res.checked === false
        ? "，基础语法检查通过"
        : "";
  toast(
    `配置导入完成：${parts.join("，")}${suffix}`,
    res.imported.length ? "success" : "info",
  );
  void loadFiles();
}

function importBackup(file: File): Promise<void> {
  if (state.busy) {
    toast("正在处理配置，请稍候", "error");
    return Promise.resolve();
  }
  setBusy("backup");
  return API.importBackup(file, "skip")
    .then((data) => {
      const res = normalizeBackupResult(data);
      if (!res.skipped.length) {
        finishImport(res);
        return;
      }
      return openDialog({
        title: "导入配置备份",
        message: `以下文件已存在：${res.skipped.join("、")}。是否覆盖导入？`,
        confirmText: "覆盖导入",
        cancelText: "保留现有",
        danger: true,
      }).then((answer) => {
        if (!answer.ok) {
          finishImport(res);
          return;
        }
        return API.importBackup(file, "overwrite").then((data2) => {
          const overwritten = normalizeBackupResult(data2);
          finishImport({ ...overwritten, skipped: [] });
        });
      });
    })
    .catch((err: unknown) => {
      const message = err instanceof Error ? err.message : "未知错误";
      const clean =
        message.indexOf("导入后") === 0 || message.indexOf("备份文件") === 0
          ? message
          : `导入失败：${message}`;
      toast(clean, "error");
    })
    .then(() => {
      setBusy(null);
    });
}

/* ============================ 电源操作 ============================ */
function powerAction(kind: "start" | "stop" | "reload"): Promise<void> {
  if (state.busy) return Promise.resolve();
  setBusy(kind);
  const label = kind === "start" ? "启动" : kind === "stop" ? "停止" : "重载";
  return API[kind]()
    .then(() => {
      toast(`Nginx ${label}指令已执行`, "success");
      return sleep(350).then(() => refreshStatus(true));
    })
    .catch((err: unknown) => {
      toast(
        `执行${label}失败：${err instanceof Error ? err.message : "未知错误"}`,
        "error",
      );
      return refreshStatus(true);
    })
    .then(() => {
      setBusy(null);
    });
}

function openNav(): void {
  state.navOpen = true;
}

function closeNav(): void {
  state.navOpen = false;
}

function toggleNav(): void {
  if (state.navOpen) closeNav();
  else openNav();
}

function retryConnection(): void {
  hideBanner();
  void loadFiles({ autoSelect: true });
  void refreshStatus(false);
}

/* ============================ 站点总览 ============================ */
function loadOverview(): Promise<void> {
  state.overviewLoading = true;
  state.overviewError = "";
  return API.overview()
    .then((data) => {
      state.overview = normalizeOverview(data);
    })
    .catch((err: unknown) => {
      state.overviewError =
        err instanceof Error ? err.message : "读取站点总览失败";
    })
    .then(() => {
      state.overviewLoading = false;
    });
}

function openOverviewModal(): void {
  state.overviewModalOpen = true;
  void loadOverview();
}

function closeOverviewModal(): void {
  state.overviewModalOpen = false;
}

/* ============================ 意见反馈 ============================ */

function openFeedbackModal(): void {
  state.feedbackModalOpen = true;
}

function closeFeedbackModal(): void {
  state.feedbackModalOpen = false;
}

function openFromOverview(site: SiteInfo): void {
  state.overviewModalOpen = false;
  void openFile(site.file, site.kind);
}

/* ============================ 日志 ============================ */
// 日志通过 SSE 实时推送：init 事件为完整尾部快照，append 事件为新增行，
// 文件被截断/轮转/删除重建时服务端会重新下发 init。
let logStreamSeq = 0;
let logStream: EventSource | null = null;

function customLogSourceItems(): LogSourceItem[] {
  return state.customLogPaths.map((p) => ({
    key: `path:${p}`,
    label: `自定义 · ${p}`,
  }));
}

function saveCustomLogPaths(): void {
  try {
    localStorage.setItem(
      "nginx.customLogPaths",
      JSON.stringify(state.customLogPaths),
    );
  } catch {
    /* ignore */
  }
}

function disposeLogStream(): void {
  logStreamSeq++;
  if (logStream) {
    logStream.close();
    logStream = null;
  }
}

function stopLogStream(): void {
  disposeLogStream();
  state.logStreamState = "idle";
  state.logLoading = false;
}

function connectLogStream(): void {
  disposeLogStream();
  if (!state.logModalOpen) return;
  const seq = logStreamSeq;
  const oneShot = !state.logStreaming;
  state.logLoading = true;
  state.logError = "";
  state.logStreamState = "connecting";

  const es = new EventSource(logStreamUrl(state.logLines, state.logSource));
  logStream = es;

  const failStream = (message: string): void => {
    state.logError = message;
    state.logLoading = false;
    disposeLogStream();
    state.logStreamState = "closed";
  };

  es.onopen = () => {
    if (seq !== logStreamSeq) return;
    state.logStreamState = "open";
  };

  es.addEventListener("init", (ev: Event) => {
    if (seq !== logStreamSeq) return;
    const raw = (ev as MessageEvent).data;
    if (typeof raw !== "string") return;
    let payload: unknown;
    try {
      payload = JSON.parse(raw);
    } catch {
      return;
    }
    state.logData = normalizeLogs(payload);
    state.logToken++;
    state.logLoading = false;
    state.logError = "";
    state.logStreamState = "open";
    if (oneShot) {
      disposeLogStream();
      state.logStreamState = "idle";
    }
  });

  es.addEventListener("append", (ev: Event) => {
    if (seq !== logStreamSeq) return;
    const current = state.logData;
    if (!current) return;
    const raw = (ev as MessageEvent).data;
    if (typeof raw !== "string") return;
    let data: Record<string, unknown>;
    try {
      const parsed: unknown = JSON.parse(raw);
      if (!parsed || typeof parsed !== "object") return;
      data = parsed as Record<string, unknown>;
    } catch {
      return;
    }
    const incoming = Array.isArray(data.lines)
      ? data.lines.map((v) => String(v))
      : [];
    if (!incoming.length) return;
    const merged = current.lines.concat(incoming);
    const cap = state.logLines;
    const lines =
      merged.length > cap ? merged.slice(merged.length - cap) : merged;
    const totalLines =
      typeof data.totalLines === "number"
        ? data.totalLines
        : current.totalLines;
    const size =
      typeof data.size === "number" && data.size >= 0
        ? data.size
        : current.size;
    state.logData = { ...current, lines, totalLines, size };
    state.logToken++;
  });

  es.addEventListener("fail", (ev: Event) => {
    if (seq !== logStreamSeq) return;
    let message = "读取日志失败";
    const raw = (ev as MessageEvent).data;
    if (typeof raw === "string") {
      try {
        const parsed: unknown = JSON.parse(raw);
        if (parsed && typeof parsed === "object") {
          const msg = (parsed as Record<string, unknown>).message;
          if (typeof msg === "string" && msg) message = msg;
        }
      } catch {
        /* ignore */
      }
    }
    failStream(message);
  });

  es.onerror = () => {
    if (seq !== logStreamSeq) return;
    if (oneShot) {
      state.logLoading = false;
      if (!state.logError)
        state.logError = "无法连接日志流，请确认服务是否正常运行";
      disposeLogStream();
      state.logStreamState = "closed";
      return;
    }
    state.logLoading = false;
    if (es.readyState === EventSource.CLOSED) {
      disposeLogStream();
      state.logStreamState = "closed";
    } else {
      // 浏览器会自动重连，重连成功后服务端会重新下发 init 快照
      state.logStreamState = "reconnecting";
    }
  };
}

function loadLogSources(): Promise<void> {
  return API.logSources()
    .then((data) => {
      const list = normalizeLogSources(data);
      const merged = list.length
        ? list
        : state.logSources.filter((s) => !s.key.startsWith("path:"));
      customLogSourceItems().forEach((item) => {
        if (!merged.some((s) => s.key === item.key)) merged.push(item);
      });
      if (merged.length) {
        state.logSources = merged;
        if (!merged.some((s) => s.key === state.logSource)) {
          state.logSource = merged[0].key;
        }
      }
    })
    .catch(() => {
      /* 保留默认来源 */
    });
}

// 手动刷新 / 切换来源/行数时重新连接日志流（关闭实时推送时只取一次快照）
function fetchLogs(): Promise<void> {
  if (state.logModalOpen) connectLogStream();
  return Promise.resolve();
}

function clearLogs(): Promise<void> {
  if (state.logClearing || state.logDeleting) return Promise.resolve();
  if (!state.logData?.exists) {
    toast("日志文件不存在", "error");
    return Promise.resolve();
  }
  const source = state.logSource;
  const label =
    state.logSources.find((item) => item.key === source)?.label || source;
  return openDialog({
    title: "清空日志文件",
    message: `确定清空 “${label}” 吗？文件内容将被清空且无法恢复。`,
    confirmText: "清空",
    danger: true,
  }).then((res) => {
    if (!res.ok) return;
    state.logClearing = true;
    return API.clearLogs(source)
      .then(() => {
        toast("日志已清空", "success");
        if (state.logSource === source) return fetchLogs();
      })
      .catch((err: unknown) => {
        toast(
          `清空失败：${err instanceof Error ? err.message : "未知错误"}`,
          "error",
        );
      })
      .then(() => {
        state.logClearing = false;
      });
  });
}

function deleteLogs(): Promise<void> {
  if (state.logClearing || state.logDeleting) return Promise.resolve();
  if (!state.logData?.exists) {
    toast("日志文件不存在", "error");
    return Promise.resolve();
  }
  const source = state.logSource;
  const label =
    state.logSources.find((item) => item.key === source)?.label || source;
  return openDialog({
    title: "删除日志文件",
    message: `确定删除 “${label}” 吗？文件将被移除且无法恢复；若 Nginx 正在运行，会自动重新打开日志并生成新文件。`,
    confirmText: "删除",
    danger: true,
  }).then((res) => {
    if (!res.ok) return;
    state.logDeleting = true;
    return API.deleteLogs(source)
      .then(() => {
        toast("日志文件已删除", "success");
        if (state.logSource === source) return fetchLogs();
      })
      .catch((err: unknown) => {
        toast(
          `删除失败：${err instanceof Error ? err.message : "未知错误"}`,
          "error",
        );
      })
      .then(() => {
        state.logDeleting = false;
      });
  });
}

function openLogModal(): void {
  state.logModalOpen = true;
  void loadLogSources().then(() => fetchLogs());
}

function closeLogModal(): void {
  state.logModalOpen = false;
  state.logPickerOpen = false;
  stopLogStream();
}

function setLogSource(source: LogSource): void {
  state.logSource = source;
  void fetchLogs();
}

function addCustomLogSource(pathValue: string): void {
  const raw = pathValue.trim();
  if (!raw) {
    toast("请输入日志文件路径", "error");
    return;
  }
  if (!/\.log$/i.test(raw) && !/log/i.test(raw)) {
    toast("仅支持读取日志文件（.log 或以 log 命名的路径/文件）", "error");
    return;
  }
  const key = `path:${raw}`;
  if (!state.customLogPaths.includes(raw)) {
    state.customLogPaths.push(raw);
    saveCustomLogPaths();
  }
  if (!state.logSources.some((s) => s.key === key)) {
    state.logSources.push({ key, label: `自定义 · ${raw}` });
  }
  state.logSource = key;
  void fetchLogs();
}

function openLogFilePicker(): void {
  state.logPickerOpen = true;
}

function closeLogFilePicker(): void {
  state.logPickerOpen = false;
}

function removeCustomLogSource(): void {
  const key = state.logSource;
  if (!key.startsWith("path:")) return;
  const raw = key.slice(5);
  state.customLogPaths = state.customLogPaths.filter((p) => p !== raw);
  saveCustomLogPaths();
  state.logSources = state.logSources.filter((s) => s.key !== key);
  if (!state.logSources.length) {
    state.logSources = [
      { key: "error", label: "Nginx 错误日志" },
      { key: "access", label: "Nginx 访问日志" },
    ];
  }
  state.logSource = state.logSources[0].key;
  toast("已移除自定义日志来源");
  void fetchLogs();
}

function setLogLines(lines: number): void {
  const n = Math.max(1, Math.min(5000, Math.floor(Number(lines) || 200)));
  if (n === state.logLines) return;
  state.logLines = n;
  void fetchLogs();
}

function toggleLogStreaming(): void {
  state.logStreaming = !state.logStreaming;
  if (!state.logModalOpen) return;
  if (state.logStreaming) {
    connectLogStream();
  } else {
    stopLogStream();
  }
}

/* ============================ 配置历史版本 ============================ */
let historySeq = 0;
let previewSeq = 0;

function formatHistoryTime(iso: string): string {
  const d = new Date(iso);
  if (isNaN(d.getTime())) return iso;
  const pad = (n: number): string => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

function openHistoryModal(): void {
  if (!state.active || state.activeKind === "draft") {
    toast("保存后才能查看历史版本", "error");
    return;
  }
  state.historyKind = state.activeKind === "main" ? "main" : "file";
  state.historyName = state.active;
  state.historyItems = [];
  state.historyError = "";
  state.historyLoading = false;
  state.historyClearing = false;
  state.historyPreviewId = null;
  state.historyPreview = null;
  state.historyPreviewLoading = false;
  state.historyPreviewError = "";
  state.historyModalOpen = true;
  void loadHistory();
}

function closeHistoryModal(): void {
  state.historyModalOpen = false;
  historySeq++;
  previewSeq++;
  state.historyLoading = false;
  state.historyClearing = false;
  state.historyPreviewLoading = false;
}

function loadHistory(): Promise<void> {
  const kind = state.historyKind;
  const name = state.historyName;
  if (!kind) return Promise.resolve();
  const seq = ++historySeq;
  state.historyLoading = true;
  state.historyError = "";
  return API.history(kind, name)
    .then((data) => {
      if (seq !== historySeq) return;
      state.historyItems = normalizeHistoryList(data);
      if (
        state.historyPreviewId &&
        !state.historyItems.some((item) => item.id === state.historyPreviewId)
      ) {
        state.historyPreviewId = null;
        state.historyPreview = null;
      }
    })
    .catch((err: unknown) => {
      if (seq !== historySeq) return;
      state.historyError =
        err instanceof Error ? err.message : "读取历史版本失败";
    })
    .then(() => {
      if (seq === historySeq) state.historyLoading = false;
    });
}

function previewHistory(id: string): Promise<void> {
  const kind = state.historyKind;
  const name = state.historyName;
  if (!kind) return Promise.resolve();
  const seq = ++previewSeq;
  state.historyPreviewId = id;
  state.historyPreview = null;
  state.historyPreviewError = "";
  state.historyPreviewLoading = true;
  return API.historyItem(kind, name, id)
    .then((data) => {
      if (seq !== previewSeq) return;
      const detail = normalizeHistoryDetail(data);
      if (!detail) throw new Error("历史版本内容无法解析");
      state.historyPreview = detail;
    })
    .catch((err: unknown) => {
      if (seq !== previewSeq) return;
      state.historyPreviewError =
        err instanceof Error ? err.message : "读取历史版本失败";
    })
    .then(() => {
      if (seq === previewSeq) state.historyPreviewLoading = false;
    });
}

function restoreHistory(id: string): Promise<void> {
  const kind = state.historyKind;
  const name = state.historyName;
  if (!kind || !name || state.busy) return Promise.resolve();
  const item = state.historyItems.find((it) => it.id === id);
  if (!item) return Promise.resolve();
  return openDialog({
    title: "回滚配置版本",
    message: `确定将 “${name}” 回滚到 ${formatHistoryTime(item.createdAt)} 的版本吗？当前未保存的修改将被覆盖。`,
    confirmText: "回滚",
    danger: true,
  }).then((res) => {
    if (!res.ok) return;
    if (state.busy) return;
    setBusy("save");
    return API.restoreHistory(kind, name, id)
      .then((data) => {
        const restored = normalizeRestoreResult(data);
        const isMain = kind === "main";
        const stillTarget =
          state.active === name &&
          ((isMain && state.activeKind === "main") ||
            (!isMain && state.activeKind === "file"));
        if (stillTarget) {
          state.content = restored.content;
          state.savedContent = restored.content;
          state.dirty = false;
          state.editorToken++;
        }
        state.historyModalOpen = false;
        historySeq++;
        previewSeq++;
        state.historyLoading = false;
        state.historyPreviewLoading = false;
        const suffix =
          restored.checked === true
            ? "，语法校验通过"
            : restored.checked === false
              ? "，基础语法检查通过"
              : "";
        toast(
          `${name} 已回滚${suffix}${isMain ? "，重载后生效" : ""}`,
          "success",
        );
        return loadFiles();
      })
      .catch((err: unknown) => {
        toast(
          `回滚失败：${err instanceof Error ? err.message : "未知错误"}`,
          "error",
        );
      })
      .then(() => {
        setBusy(null);
      });
  });
}

/* ============================ 清空配置历史 ============================ */
function clearHistory(): Promise<void> {
  const kind = state.historyKind;
  const name = state.historyName;
  if (!kind || !name || state.historyClearing) return Promise.resolve();
  if (!state.historyItems.length) {
    toast("暂无可清空的历史版本", "info");
    return Promise.resolve();
  }
  return openDialog({
    title: "清空历史记录",
    message: `确定清空 “${name}” 的全部历史版本吗？清空后无法恢复，当前配置文件内容不受影响。`,
    confirmText: "清空",
    danger: true,
  }).then(({ ok }) => {
    if (!ok) return;
    state.historyClearing = true;
    return API.clearHistory(kind, name)
      .then(() => {
        historySeq++;
        previewSeq++;
        state.historyItems = [];
        state.historyPreviewId = null;
        state.historyPreview = null;
        state.historyPreviewError = "";
        state.historyPreviewLoading = false;
        toast(`已清空 ${name} 的历史记录`, "success");
      })
      .catch((err: unknown) => {
        toast(
          `清空历史记录失败：${err instanceof Error ? err.message : "未知错误"}`,
          "error",
        );
      })
      .finally(() => {
        state.historyClearing = false;
      });
  });
}

/* ============================ 派生数据 ============================ */
function currentLoadToken(): number {
  return state.editorToken;
}

function cursorStat(): string {
  return `${state.content.split("\n").length} 行 · ${formatByteLength(state.content)}`;
}

function formatByteLength(str: string): string {
  const n = byteLength(str);
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}

export const store = {
  state,
  dialog,
  // 内部 token，供编辑器判断强制重载
  currentLoadToken,
  cursorStat,
  // actions
  toast,
  registerNotifier,
  openDialog,
  closeDialog,
  setDialogError,
  setBusy,
  fetchLoad,
  openLoadModal,
  closeLoadModal,
  refreshStatus,
  showBanner,
  hideBanner,
  loadPerformance,
  startPerfEdit,
  cancelPerfEdit,
  savePerfEdit,
  setPerfAutoReload,
  openPerfModal,
  closePerfModal,
  openOverviewModal,
  closeOverviewModal,
  openFeedbackModal,
  closeFeedbackModal,
  loadOverview,
  openFromOverview,
  loadAppVersion,
  initAuth,
  bootstrapData,
  submitLogin,
  logout,
  handleUnauthorized,
  openAccountModal,
  closeAccountModal,
  dismissDefaultPwWarning,
  updateAccount,
  resetAllData,
  loadFiles,
  confirmDiscard,
  openFile,
  updateFromInput,
  saveFile,
  deleteFile,
  renameFile,
  toggleFile,
  exportBackup,
  importBackup,
  openDraft,
  createFile,
  powerAction,
  openNav,
  closeNav,
  toggleNav,
  retryConnection,
  openLogModal,
  closeLogModal,
  loadLogSources,
  fetchLogs,
  clearLogs,
  deleteLogs,
  setLogSource,
  addCustomLogSource,
  openLogFilePicker,
  closeLogFilePicker,
  removeCustomLogSource,
  setLogLines,
  toggleLogStreaming,
  openHistoryModal,
  closeHistoryModal,
  loadHistory,
  previewHistory,
  restoreHistory,
  clearHistory,
};

export type Store = typeof store;
