<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { NButton, NIcon, NInput, NModal, NSpin } from 'naive-ui'
import {
  ArrowUpOutline as UpIcon,
  DocumentTextOutline as FileIcon,
  FolderOutline as FolderIcon,
  RefreshOutline as RefreshIcon,
  SearchOutline as SearchIcon,
} from '@vicons/ionicons5'
import { API, normalizeLogBrowse } from '../api'
import { store } from '../store'
import { formatBytes, formatTime } from '../utils'
import type { LogBrowseData, LogBrowseEntry } from '../types'

const s = store.state

const data = ref<LogBrowseData | null>(null)
const loading = ref(false)
const error = ref('')
const selected = ref('')
const filter = ref('')
const pathInput = ref('')
let browseSeq = 0
let lastTarget = ''

const entries = computed<LogBrowseEntry[]>(() => {
  const list = data.value?.entries || []
  const q = filter.value.trim().toLowerCase()
  if (!q) return list
  return list.filter((item) => item.name.toLowerCase().indexOf(q) > -1)
})

const canConfirm = computed(() => !!selected.value && !loading.value)

async function browse(path: string): Promise<void> {
  const seq = ++browseSeq
  lastTarget = path
  loading.value = true
  error.value = ''
  try {
    const payload = await API.browseLogs(path)
    if (seq !== browseSeq) return
    const next = normalizeLogBrowse(payload)
    data.value = next
    pathInput.value = next.path
    filter.value = ''
    const preset = next.selected
    const presetVisible =
      !!preset && next.entries.some((item) => !item.isDir && item.path === preset)
    selected.value = presetVisible ? preset : ''
  } catch (err: unknown) {
    if (seq !== browseSeq) return
    error.value = err instanceof Error ? err.message : '读取服务器目录失败'
  } finally {
    if (seq === browseSeq) loading.value = false
  }
}

watch(
  () => s.logPickerOpen,
  (open) => {
    if (!open) {
      browseSeq++
      data.value = null
      loading.value = false
      error.value = ''
      selected.value = ''
      filter.value = ''
      pathInput.value = ''
      lastTarget = ''
      return
    }
    void browse('')
  },
)

function goUp(): void {
  if (!data.value?.parent || loading.value) return
  void browse(data.value.parent)
}

function refresh(): void {
  if (loading.value) return
  if (error.value && lastTarget) {
    void browse(lastTarget)
    return
  }
  void browse(data.value?.path || pathInput.value.trim())
}

function onPathEnter(): void {
  const raw = pathInput.value.trim()
  if (!raw || loading.value) return
  void browse(raw)
}

function onShortcut(path: string): void {
  if (loading.value) return
  void browse(path)
}

function onRowClick(entry: LogBrowseEntry): void {
  if (entry.isDir) {
    if (!loading.value) void browse(entry.path)
    return
  }
  if (!entry.selectable) return
  selected.value = entry.path
}

function onRowDblClick(entry: LogBrowseEntry): void {
  if (entry.isDir) return
  selected.value = entry.path
  confirm()
}

function confirm(): void {
  if (!canConfirm.value) return
  const picked = selected.value
  store.addCustomLogSource(picked)
  store.closeLogFilePicker()
}

function onUpdateShow(show: boolean): void {
  if (!show) store.closeLogFilePicker()
}
</script>

<template>
  <NModal
    :show="s.logPickerOpen"
    :mask-closable="true"
    :close-on-esc="false"
    :auto-focus="false"
    preset="card"
    class="panel-modal log-picker-modal"
    :style="{ width: 'min(720px, calc(100vw - 32px))' }"
    @update:show="onUpdateShow"
  >
    <template #header>
      <div class="panel-modal-header">
        <span class="panel-modal-icon"><NIcon :size="17"><FolderIcon /></NIcon></span>
        <span>选择服务器日志文件</span>
      </div>
    </template>

    <div class="log-picker">
      <div class="log-picker-nav">
        <NButton
          size="tiny"
          quaternary
          :disabled="!data?.parent || loading"
          @click="goUp"
        >
          <template #icon>
            <NIcon><UpIcon /></NIcon>
          </template>
          上级
        </NButton>
        <NInput
          v-model:value="pathInput"
          size="tiny"
          class="log-picker-path"
          placeholder="输入服务器目录或日志文件路径，回车跳转"
          @keydown.enter.prevent="onPathEnter"
        />
        <NButton size="tiny" quaternary :loading="loading" @click="refresh">
          <template #icon>
            <NIcon><RefreshIcon /></NIcon>
          </template>
          刷新
        </NButton>
      </div>

      <div class="log-picker-body">
        <div v-if="data?.shortcuts.length" class="log-picker-side">
          <div class="log-picker-side-title">快捷入口</div>
          <div
            v-for="sc in data.shortcuts"
            :key="sc.path"
            class="log-picker-shortcut"
            :class="{ 'is-active': data?.path === sc.path }"
            :title="sc.path"
            @click="onShortcut(sc.path)"
          >
            {{ sc.label }}
          </div>
        </div>

        <div class="log-picker-main">
          <div class="log-picker-search">
            <NInput
              v-model:value="filter"
              size="tiny"
              clearable
              placeholder="筛选当前目录"
              :disabled="!data || !!error"
            >
              <template #prefix>
                <NIcon :size="13"><SearchIcon /></NIcon>
              </template>
            </NInput>
          </div>

          <div class="log-picker-list">
            <div v-if="loading && !data" class="log-picker-empty">
              <NSpin size="small" />
              <span>正在读取服务器目录…</span>
            </div>
            <div v-else-if="error" class="log-picker-empty is-error">
              <span>{{ error }}</span>
              <NButton size="tiny" secondary type="error" @click="refresh">重试</NButton>
            </div>
            <template v-else>
              <div v-if="data?.path" class="log-picker-crumb">
                <span class="log-picker-crumb-label">当前目录</span>
                <span class="log-picker-crumb-path">{{ data.path }}</span>
              </div>
              <div v-if="data?.truncated" class="log-picker-note">
                目录条目较多，仅显示前 2000 项，可输入具体路径或使用筛选定位
              </div>
              <div v-if="!entries.length" class="log-picker-empty">
                {{ filter.trim() ? '没有匹配的子目录或日志文件' : '当前目录下没有子目录或日志文件' }}
              </div>
              <div
                v-for="entry in entries"
                :key="entry.path"
                class="log-picker-row"
                :class="{
                  'is-dir': entry.isDir,
                  'is-selected': !entry.isDir && selected === entry.path,
                }"
                @click="onRowClick(entry)"
                @dblclick="onRowDblClick(entry)"
              >
                <NIcon class="log-picker-row-icon" :size="16">
                  <FolderIcon v-if="entry.isDir" />
                  <FileIcon v-else />
                </NIcon>
                <span class="log-picker-row-name">{{ entry.name }}</span>
                <span class="log-picker-row-meta">
                  <template v-if="entry.isDir">目录</template>
                  <template v-else>
                    {{ formatBytes(entry.size) }}
                    <template v-if="entry.mtime"> · {{ formatTime(entry.mtime) }}</template>
                  </template>
                </span>
              </div>
            </template>
          </div>
          <div class="log-picker-tip">
            仅显示服务器上的目录与日志文件（.log 或文件名包含 log），双击文件可直接读取；fnOS 应用设置中授权的目录会出现在左侧快捷入口
          </div>
        </div>
      </div>

      <div class="log-picker-foot">
        <span class="log-picker-selected" :title="selected">
          {{ selected || '未选择日志文件' }}
        </span>
        <div class="log-picker-actions">
          <NButton size="small" quaternary @click="store.closeLogFilePicker()">取消</NButton>
          <NButton size="small" type="primary" :disabled="!canConfirm" @click="confirm">
            读取
          </NButton>
        </div>
      </div>
    </div>
  </NModal>
</template>
