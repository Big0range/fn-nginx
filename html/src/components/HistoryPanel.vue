<script setup lang="ts">
import { NButton, NTag } from 'naive-ui'
import { store } from '../store'

const s = store.state

type TagType = 'default' | 'primary' | 'info' | 'success' | 'warning' | 'error'

const ACTION_META: Record<string, { label: string; type: TagType }> = {
  initial: { label: '初始版本', type: 'default' },
  create: { label: '创建', type: 'success' },
  update: { label: '保存修改', type: 'info' },
  performance: { label: '性能调整', type: 'primary' },
  backup: { label: '回滚前备份', type: 'default' },
  restore: { label: '回滚恢复', type: 'warning' },
  delete: { label: '删除前备份', type: 'error' },
}

function actionLabel(action: string): string {
  return ACTION_META[action]?.label || action
}

function actionType(action: string): TagType {
  return ACTION_META[action]?.type || 'default'
}

function formatTime(iso: string): string {
  const d = new Date(iso)
  if (isNaN(d.getTime())) return iso
  const pad = (n: number): string => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

function formatSize(size: number): string {
  if (!size || size < 0) return '0 B'
  if (size < 1024) return `${size} B`
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`
  return `${(size / 1024 / 1024).toFixed(1)} MB`
}
</script>

<template>
  <div class="panel-content history-panel" aria-label="配置历史版本">
    <div class="panel-toolbar">
      <span class="panel-subtitle">
        {{ s.historyName }} · 共 {{ s.historyItems.length }} 个历史版本（最多保留 30 个）
      </span>
      <div class="panel-toolbar-actions">
        <NButton
          quaternary
          size="tiny"
          :loading="s.historyLoading"
          :disabled="s.busy === 'save'"
          @click="store.loadHistory()"
        >
          刷新
        </NButton>
      </div>
    </div>

    <p v-if="s.historyError" class="panel-note">{{ s.historyError }}</p>

    <div v-if="s.historyLoading && !s.historyItems.length" class="history-empty">
      正在加载历史版本…
    </div>
    <div v-else-if="!s.historyItems.length" class="history-empty">
      暂无历史版本。保存一次修改后会自动记录，之后可在这里回滚。
    </div>
    <div v-else class="history-layout">
      <div class="history-list">
        <div
          v-for="item in s.historyItems"
          :key="item.id"
          class="history-row"
          :class="{ 'is-active': s.historyPreviewId === item.id }"
        >
          <div class="history-row-main">
            <span class="history-time">{{ formatTime(item.createdAt) }}</span>
            <NTag
              class="history-tag"
              size="tiny"
              :bordered="false"
              :type="actionType(item.action)"
            >
              {{ actionLabel(item.action) }}
            </NTag>
            <span v-if="item.current" class="history-latest">当前</span>
            <span class="history-size">{{ formatSize(item.size) }}</span>
          </div>
          <div class="history-row-actions">
            <NButton
              size="tiny"
              quaternary
              :loading="s.historyPreviewLoading && s.historyPreviewId === item.id"
              @click="store.previewHistory(item.id)"
            >
              查看
            </NButton>
            <NButton
              size="tiny"
              secondary
              type="warning"
              :disabled="s.busy === 'save'"
              @click="store.restoreHistory(item.id)"
            >
              回滚
            </NButton>
          </div>
        </div>
      </div>

      <div class="history-preview">
        <div v-if="!s.historyPreviewId" class="history-preview-hint">
          选择左侧某个版本，点击“查看”预览内容，点击“回滚”恢复到该版本。
        </div>
        <div v-else-if="s.historyPreviewLoading" class="history-preview-hint">
          正在加载版本内容…
        </div>
        <p v-else-if="s.historyPreviewError" class="panel-note">
          {{ s.historyPreviewError }}
        </p>
        <template v-else-if="s.historyPreview">
          <div class="history-preview-head">
            <span>{{ formatTime(s.historyPreview.createdAt) }}</span>
            <NTag size="tiny" :bordered="false" :type="actionType(s.historyPreview.action)">
              {{ actionLabel(s.historyPreview.action) }}
            </NTag>
            <span>{{ formatSize(s.historyPreview.size) }}</span>
          </div>
          <pre class="history-preview-code">{{ s.historyPreview.content }}</pre>
        </template>
      </div>
    </div>
  </div>
</template>
