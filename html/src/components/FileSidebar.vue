<script setup lang="ts">
import { computed } from 'vue'
import { NButton, NIcon, NInput, NSkeleton, NTag } from 'naive-ui'
import {
  AddOutline as PlusIcon,
  ChatbubbleEllipsesOutline as FeedbackIcon,
  DocumentOutline as FileIcon,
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
  if (file.size !== undefined) parts.push(formatBytes(file.size))
  const time = formatTime(file.mtime)
  if (time) parts.push(time)
  return parts.length ? parts.join(' · ') : '配置文件'
}

function isActive(name: string, kind: string): boolean {
  return s.active === name && s.activeKind === kind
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

        <template v-if="filtered.length > 0">
          <div class="list-section">conf.d</div>
          <NButton
            v-for="file in filtered"
            :key="file.name"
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
      <span>{{ s.listStatus === 'loading' ? '载入中…' : s.listStatus === 'error' ? '—' : countText }}</span>
      <NButton class="feedback-btn" quaternary size="tiny" @click="store.openFeedbackModal()">
        <template #icon>
          <NIcon :size="14"><FeedbackIcon /></NIcon>
        </template>
        意见反馈
      </NButton>
    </div>
  </aside>
</template>
