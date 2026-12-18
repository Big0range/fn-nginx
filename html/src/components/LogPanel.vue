<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { NButton, NIcon, NInput, NInputNumber, NSelect, NSwitch, NTooltip } from 'naive-ui'
import {
  AddOutline as AddIcon,
  BackspaceOutline as ClearIcon,
  CloseOutline as CloseIcon,
  DownloadOutline as DownloadIcon,
  RefreshOutline as RefreshIcon,
  SearchOutline as SearchIcon,
  TrashOutline as TrashIcon,
} from '@vicons/ionicons5'
import { logDownloadUrl } from '../api'
import { store } from '../store'
import { formatBytes } from '../utils'
import type { LogInterval, LogSource } from '../types'

const s = store.state

const sourceOptions = computed(() => {
  const list = s.logSources.length
    ? s.logSources
    : [
        { key: 'error', label: 'Nginx 错误日志' },
        { key: 'access', label: 'Nginx 访问日志' },
      ]
  return list.map((item) => ({ label: item.label, value: item.key }))
})

const intervalOptions = [
  { label: '1 秒', value: 1 },
  { label: '5 秒', value: 5 },
  { label: '10 秒', value: 10 },
  { label: '30 秒', value: 30 },
  { label: '60 秒', value: 60 },
]

const levelOptions = [
  { label: '全部级别', value: 'all' },
  { label: 'debug', value: 'debug' },
  { label: 'info', value: 'info' },
  { label: 'notice', value: 'notice' },
  { label: 'warn', value: 'warn' },
  { label: 'error', value: 'error' },
  { label: 'crit', value: 'crit' },
  { label: 'alert', value: 'alert' },
  { label: 'emerg', value: 'emerg' },
]

const query = ref('')
const level = ref('all')

const bodyRef = ref<HTMLDivElement | null>(null)
const stickToBottom = ref(true)

const logLines = computed(() => s.logData?.lines || [])

const isCustomSource = computed(() => s.logSource.startsWith('path:'))

const errorLogMode = computed(
  () =>
    s.logSource === 'error' ||
    s.logSource.indexOf('error:') === 0 ||
    (isCustomSource.value && /error/i.test(s.logSource)),
)

interface LogPart {
  text: string
  hit: boolean
}
interface LogRow {
  index: number
  text: string
  parts: LogPart[]
}

function splitHighlight(text: string, q: string): LogPart[] {
  const lower = text.toLowerCase()
  const needle = q.toLowerCase()
  if (!needle) return [{ text, hit: false }]
  const parts: LogPart[] = []
  let start = 0
  let idx = lower.indexOf(needle, start)
  while (idx > -1) {
    if (idx > start) parts.push({ text: text.slice(start, idx), hit: false })
    parts.push({ text: text.slice(idx, idx + needle.length), hit: true })
    start = idx + needle.length
    idx = lower.indexOf(needle, start)
  }
  if (start < text.length) parts.push({ text: text.slice(start), hit: false })
  return parts.length ? parts : [{ text, hit: false }]
}

const hasFilter = computed(
  () => !!query.value.trim() || (errorLogMode.value && level.value !== 'all'),
)

const filteredRows = computed<LogRow[]>(() => {
  const q = query.value.trim()
  const lv = level.value
  const rows: LogRow[] = []
  logLines.value.forEach((text, index) => {
    if (errorLogMode.value && lv !== 'all') {
      const m = text.match(/\[(debug|info|notice|warn|error|crit|alert|emerg)\]/i)
      if (!m || m[1].toLowerCase() !== lv) return
    }
    if (q && text.toLowerCase().indexOf(q.toLowerCase()) === -1) return
    rows.push({
      index,
      text,
      parts: q ? splitHighlight(text, q) : [{ text, hit: false }],
    })
  })
  return rows
})

const statusText = computed(() => {
  if (s.logError) return '读取失败'
  if (s.logLoading && !s.logData) return '加载中…'
  if (!s.logData?.exists) return '日志文件不存在'
  const n = logLines.value.length
  const total = s.logData?.totalLines
  const range = s.logData?.truncated
    ? `末尾 ${n} 行`
    : total === null
      ? `${n} 行`
      : `${n} / ${total} 行`
  const filtered = hasFilter.value ? ` · 匹配 ${filteredRows.value.length} 行` : ''
  return `${range}${filtered}${s.logAutoRefresh ? ` · 每 ${s.logInterval}s 自动刷新` : ''}`
})

function scrollToBottom(): void {
  const el = bodyRef.value
  if (!el) return
  el.scrollTop = el.scrollHeight
  stickToBottom.value = true
}

// 数据更新或筛选变化后滚到底部（只要用户没有主动往上翻）
watch(
  () => [s.logToken, filteredRows.value.length],
  () => {
    nextTick(() => {
      if (stickToBottom.value) scrollToBottom()
    })
  },
)

watch(
  () => s.logSource,
  () => {
    level.value = 'all'
  },
)

function onBodyScroll(): void {
  const el = bodyRef.value
  if (!el) return
  const distance = el.scrollHeight - el.scrollTop - el.clientHeight
  stickToBottom.value = distance < 24
}

function refresh(): void {
  void store.fetchLogs()
}

function onSourceChange(value: string): void {
  store.setLogSource(value as LogSource)
}

function onIntervalChange(value: number): void {
  store.setLogInterval(value as LogInterval)
  if (s.logAutoRefresh) restartTimer()
}

function downloadLogFile(): void {
  if (!s.logData?.exists) {
    store.toast('日志文件不存在', 'error')
    return
  }
  const a = document.createElement('a')
  a.href = logDownloadUrl(s.logSource)
  a.download = ''
  document.body.appendChild(a)
  a.click()
  a.remove()
}

// 自动刷新定时器（仅在自动刷新开启时运行）
let timer: number | undefined
function restartTimer(): void {
  if (timer) window.clearInterval(timer)
  timer = undefined
  if (!s.logAutoRefresh) return
  timer = window.setInterval(() => {
    if (!document.hidden) refresh()
  }, s.logInterval * 1000)
}

watch(
  () => s.logAutoRefresh,
  () => restartTimer(),
)

watch(
  () => s.logModalOpen,
  (open) => {
    if (!open) {
      if (timer) window.clearInterval(timer)
      timer = undefined
    } else {
      stickToBottom.value = true
    }
  },
)

onBeforeUnmount(() => {
  if (timer) window.clearInterval(timer)
})
</script>

<template>
  <div class="panel-content log-content" aria-label="日志">
    <div class="panel-toolbar log-toolbar">
      <NSelect
        :value="s.logSource"
        :options="sourceOptions"
        size="tiny"
        class="log-source-select"
        :consistent-menu-width="false"
        :menu-props="{ class: 'log-source-menu' }"
        @update:value="onSourceChange"
      />
      <NButton
        quaternary
        size="tiny"
        class="log-custom-btn"
        @click="store.promptCustomLogPath()"
      >
        <template #icon>
          <NIcon><AddIcon /></NIcon>
        </template>
        自定义路径
      </NButton>
      <NButton
        v-if="isCustomSource"
        quaternary
        size="tiny"
        type="error"
        class="log-custom-btn"
        @click="store.removeCustomLogSource()"
      >
        <template #icon>
          <NIcon><CloseIcon /></NIcon>
        </template>
        移除
      </NButton>

      <span class="log-lines-label">读取行数</span>
      <NInputNumber
        :value="s.logLines"
        :min="1"
        :max="5000"
        size="tiny"
        class="log-lines-input"
        :show-buttons="false"
        :update-value-on-input="false"
        @update:value="(v: number | null) => store.setLogLines(v ?? 200)"
      />

      <NInput
        v-model:value="query"
        size="tiny"
        clearable
        placeholder="筛选关键词"
        class="log-search-input"
      >
        <template #prefix>
          <NIcon :size="14"><SearchIcon /></NIcon>
        </template>
      </NInput>

      <NSelect
        v-if="errorLogMode"
        v-model:value="level"
        :options="levelOptions"
        size="tiny"
        class="log-level-select"
      />

      <div class="log-toolbar-actions">
        <span class="log-auto-label">自动刷新</span>
        <NSwitch
          :value="s.logAutoRefresh"
          size="small"
          @update:value="store.toggleLogAutoRefresh()"
        />
        <NSelect
          :value="s.logInterval"
          :options="intervalOptions"
          size="tiny"
          class="log-interval-select"
          :disabled="!s.logAutoRefresh"
          @update:value="onIntervalChange"
        />
        <NTooltip>
          <template #trigger>
            <NButton quaternary size="tiny" :loading="s.logLoading" @click="refresh">
              <template #icon>
                <NIcon><RefreshIcon /></NIcon>
              </template>
              刷新
            </NButton>
          </template>
          立即刷新日志
        </NTooltip>
        <NTooltip v-if="s.logData?.exists">
          <template #trigger>
            <NButton
              quaternary
              size="tiny"
              :disabled="s.logClearing || s.logDeleting"
              @click="downloadLogFile"
            >
              <template #icon>
                <NIcon><DownloadIcon /></NIcon>
              </template>
              下载
            </NButton>
          </template>
          下载完整日志文件
        </NTooltip>
        <NTooltip v-if="s.logData?.exists">
          <template #trigger>
            <NButton
              quaternary
              size="tiny"
              type="error"
              :loading="s.logClearing"
              :disabled="s.logClearing || s.logDeleting"
              @click="store.clearLogs()"
            >
              <template #icon>
                <NIcon><ClearIcon /></NIcon>
              </template>
              清空
            </NButton>
          </template>
          清空当前日志文件（不可恢复）
        </NTooltip>
        <NTooltip v-if="s.logData?.exists">
          <template #trigger>
            <NButton
              quaternary
              size="tiny"
              type="error"
              :loading="s.logDeleting"
              :disabled="s.logDeleting || s.logClearing"
              @click="store.deleteLogs()"
            >
              <template #icon>
                <NIcon><TrashIcon /></NIcon>
              </template>
              删除
            </NButton>
          </template>
          删除当前日志文件（不可恢复）
        </NTooltip>
      </div>
    </div>

    <div class="log-status">
      <span :class="{ 'is-error': !!s.logError }">{{ statusText }}</span>
      <span v-if="s.logData?.exists && !s.logError" class="log-size">
        文件大小 {{ formatBytes(s.logData.size) }}
      </span>
      <NButton
        class="log-jump-bottom"
        :class="{ 'is-hidden': stickToBottom || !filteredRows.length }"
        size="tiny"
        secondary
        type="primary"
        @click="scrollToBottom"
      >
        跳到底部 ↓
      </NButton>
    </div>

    <div
      ref="bodyRef"
      class="log-body"
      tabindex="0"
      @scroll="onBodyScroll"
    >
      <template v-if="s.logError">
        <div class="log-empty is-error">{{ s.logError }}</div>
      </template>
      <template v-else-if="!s.logData">
        <div class="log-empty">正在读取日志…</div>
      </template>
      <template v-else-if="!s.logData.exists">
        <div class="log-empty">
          <strong>日志文件不存在</strong>
          <span>Nginx 产生对应日志后会自动生成</span>
        </div>
      </template>
      <template v-else-if="logLines.length === 0">
        <div class="log-empty">暂无日志内容</div>
      </template>
      <template v-else-if="filteredRows.length === 0">
        <div class="log-empty">没有匹配的日志行</div>
      </template>
      <template v-else>
        <div v-for="row in filteredRows" :key="row.index" class="log-line">
          <span class="log-ln">{{ row.index + 1 }}</span>
          <span class="log-text">
            <template v-for="(p, pi) in row.parts" :key="pi">
              <mark v-if="p.hit" class="log-hit">{{ p.text }}</mark>
              <template v-else>{{ p.text }}</template>
            </template>
          </span>
        </div>
      </template>
    </div>
  </div>
</template>
