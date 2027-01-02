<script setup lang="ts">
import { computed, ref } from 'vue'
import { NButton, NIcon, NInput, NSkeleton, NSwitch, NTag, NTooltip } from 'naive-ui'
import {
  AddOutline as PlusIcon,
  ChatbubbleEllipsesOutline as FeedbackIcon,
  CloudUploadOutline as ImportIcon,
  CreateOutline as RenameIcon,
  DocumentOutline as FileIcon,
  DownloadOutline as ExportIcon,
  RefreshOutline as ReloadIcon,
  SearchOutline as SearchIcon,
} from '@vicons/ionicons5'
import { store } from '../store'
import { formatBytes, formatTime } from '../utils'
import type { ConfigFile } from '../types'

const s = store.state

const filtered = computed(() => {
  const q = s.filter.trim().toLowerCase()
  return s.files.filter((f) => !q || f.name.toLowerCase().indexOf(q) > -1)
})

const mainVisible = computed(() => {
  const q = s.filter.trim().toLowerCase()
  return s.mainFile && (!q || s.mainFile.name.toLowerCase().indexOf(q) > -1)
})

const countText = computed(() => {
  const q = s.filter.trim().toLowerCase()
  const base = q ? `${filtered.value.length} / ${s.files.length}` : `${s.files.length}`
  return `${base} 个文件${s.mainFile ? ' · 主配置' : ''}`
})

function fileSub(file: ConfigFile): string {
  const parts: string[] = []
  if (file.enabled === false) parts.push('已禁用')
  if (file.size !== undefined) parts.push(formatBytes(file.size))
  const time = formatTime(file.mtime)
  if (time) parts.push(time)
  return parts.length ? parts.join(' · ') : '配置文件'
}

function isActive(name: string, kind: string): boolean {
  return s.active === name && s.activeKind === kind
}

/* ------------------------------ 启用 / 停用 ------------------------------ */
function toggleLoading(file: ConfigFile): boolean {
  return s.busy === 'toggle' && s.toggleTarget === file.name
}

function onToggle(file: ConfigFile, value: boolean): void {
  void store.toggleFile(file.name, value)
}

/* ------------------------------ 备份 / 恢复 ------------------------------ */
const backupInputRef = ref<HTMLInputElement | null>(null)

function onExportClick(): void {
  void store.exportBackup()
}

function onImportClick(): void {
  backupInputRef.value?.click()
}

function onBackupPick(event: Event): void {
  const input = event.target as HTMLInputElement
  const file = input.files && input.files[0]
  input.value = ''
  if (file) void store.importBackup(file)
}
</script>

<template>
  <aside class="sidebar" aria-label="配置文件列表">
    <div class="sidebar-head">
      <div class="search">
        <NInput
          v-model:value="s.filter"
          class="sidebar-search"
          size="medium"
          clearable
          placeholder="搜索配置文件"
          aria-label="搜索配置文件"
        >
          <template #prefix>
            <NIcon :size="16"><SearchIcon /></NIcon>
          </template>
        </NInput>
      </div>
      <NButton quaternary circle title="刷新列表" aria-label="刷新列表" @click="store.loadFiles()">
        <template #icon>
          <NIcon><ReloadIcon /></NIcon>
        </template>
      </NButton>
      <NButton type="primary" circle title="新建配置" aria-label="新建配置" @click="store.createFile()">
        <template #icon>
          <NIcon><PlusIcon /></NIcon>
        </template>
      </NButton>
    </div>

    <div class="file-list">
      <template v-if="s.listStatus === 'loading' && s.files.length === 0">
        <NSkeleton v-for="i in 5" :key="i" class="skeleton-row" :height="46" width="100%" />
      </template>

      <div v-else-if="s.listStatus === 'error' && s.files.length === 0" class="list-note">
        <strong>列表加载失败</strong>
        <span>{{ s.listError }}</span>
        <div style="margin-top: 10px">
          <NButton quaternary size="small" @click="store.loadFiles({ autoSelect: true })">重新加载</NButton>
        </div>
      </div>

      <template v-else>
        <template v-if="mainVisible && s.mainFile">
          <div class="list-section">主配置</div>
          <NButton
            class="file-item"
            quaternary
            block
            :aria-current="isActive(s.mainFile.name, 'main') ? 'true' : 'false'"
            @click="store.openFile(s.mainFile!.name, 'main'); store.closeNav()"
          >
            <span class="file-icon"><NIcon :size="16"><FileIcon /></NIcon></span>
            <span class="file-text">
              <span class="file-name">{{ s.mainFile.name }}<NTag class="file-tag" size="tiny" :bordered="false">MAIN</NTag></span>
              <span class="file-sub">{{ fileSub(s.mainFile) }}</span>
            </span>
          </NButton>
        </template>

        <div class="list-section list-section-confd">
          <span>conf.d</span>
          <span class="list-section-actions">
            <NTooltip placement="top">
              <template #trigger>
                <NButton
                  class="list-section-btn"
                  quaternary
                  circle
                  size="tiny"
                  aria-label="导出 conf.d 配置"
                  @click="onExportClick"
                >
                  <template #icon>
                    <NIcon :size="14"><ExportIcon /></NIcon>
                  </template>
                </NButton>
              </template>
              导出 conf.d 配置
            </NTooltip>
            <NTooltip placement="top">
              <template #trigger>
                <NButton
                  class="list-section-btn"
                  quaternary
                  circle
                  size="tiny"
                  aria-label="导入 conf.d 配置"
                  @click="onImportClick"
                >
                  <template #icon>
                    <NIcon :size="14"><ImportIcon /></NIcon>
                  </template>
                </NButton>
              </template>
              导入 conf.d 配置
            </NTooltip>
          </span>
        </div>
        <template v-if="filtered.length > 0">
          <div
            v-for="file in filtered"
            :key="file.name"
            class="file-row"
            :class="{
              'is-active': isActive(file.name, 'file'),
              'is-disabled': file.enabled === false,
            }"
          >
            <NButton
              class="file-item"
              quaternary
              block
              :aria-current="isActive(file.name, 'file') ? 'true' : 'false'"
              @click="store.openFile(file.name, 'file'); store.closeNav()"
            >
              <span class="file-icon"><NIcon :size="16"><FileIcon /></NIcon></span>
              <span class="file-text">
                <span class="file-name">{{ file.name }}</span>
                <span class="file-sub">{{ fileSub(file) }}</span>
              </span>
            </NButton>
            <NSwitch
              class="file-switch"
              size="small"
              :value="file.enabled !== false"
              :loading="toggleLoading(file)"
              :disabled="!!s.busy && !toggleLoading(file)"
              :title="file.enabled === false ? '点击启用此配置' : '点击停用此配置'"
              :aria-label="file.enabled === false ? `启用 ${file.name}` : `停用 ${file.name}`"
              @update:value="(v: boolean) => onToggle(file, v)"
            />
            <button
              type="button"
              class="file-rename"
              title="重命名"
              :aria-label="`重命名 ${file.name}`"
              @click.stop.prevent="store.renameFile(file.name)"
            >
              <NIcon :size="16"><RenameIcon /></NIcon>
            </button>
          </div>
        </template>

        <div
          v-if="!mainVisible && filtered.length === 0"
          class="list-note"
        >
          <template v-if="s.files.length === 0 && !s.mainFile">
            <strong>暂无配置文件</strong>
            <span>conf.d 目录下还没有 .conf 文件</span>
            <div style="margin-top: 10px">
              <NButton quaternary size="small" @click="store.createFile()">新建配置</NButton>
            </div>
          </template>
          <template v-else>
            <strong>没有匹配结果</strong>
            <span>调整搜索关键词试试</span>
          </template>
        </div>
      </template>
    </div>

    <div class="sidebar-foot">
      <span class="sidebar-count">{{ s.listStatus === 'loading' ? '载入中…' : s.listStatus === 'error' ? '—' : countText }}</span>
      <NButton
        class="feedback-btn"
        quaternary
        size="tiny"
        @click="store.openFeedbackModal()"
      >
        <template #icon>
          <NIcon :size="14"><FeedbackIcon /></NIcon>
        </template>
        意见反馈
      </NButton>
    </div>
    <input
      ref="backupInputRef"
      type="file"
      accept=".zip,application/zip"
      hidden
      @change="onBackupPick"
    />
  </aside>
</template>
