<script setup lang="ts">
import { computed } from 'vue'
import { NButton, NInput, NSelect, NSwitch, NTag } from 'naive-ui'
import { store } from '../store'
import { PERF_FIELDS } from '../utils'
import type { PerfItem } from '../types'

const s = store.state

const itemMap = computed<Record<string, PerfItem>>(() => {
  const map: Record<string, PerfItem> = {}
  ;(s.performance || []).forEach((item) => {
    map[item.key] = item
  })
  return map
})

const gzipOptions = [
  { label: 'on', value: 'on' },
  { label: 'off', value: 'off' },
]

function displayValue(field: (typeof PERF_FIELDS)[number]): string {
  const item = itemMap.value[field.key]
  if (!item) return '—'
  return field.fmt(item.value)
}

function isDefault(field: (typeof PERF_FIELDS)[number]): boolean {
  const item = itemMap.value[field.key]
  return !!item?.isDefault
}

function clearInvalid(key: string): void {
  s.perfInvalid[key] = false
}
</script>

<template>
  <div class="panel-content" aria-label="性能调整">
    <div class="panel-toolbar">
      <span class="panel-subtitle">
        <template v-if="s.busy === 'save'">保存中，请稍候…</template>
        <template v-else-if="s.perfEditing">
          编辑模式 ·
          {{ s.perfAutoReload ? '保存后自动重载生效' : '保存后点击“重载”生效' }}
        </template>
        <template v-else>
          读取并修改 nginx.conf · 共 {{ s.performance?.length || 0 }} 项
          <template v-if="s.perfUpdatedAt"> · 更新于 {{ s.perfUpdatedAt }}</template>
        </template>
      </span>
      <div class="panel-toolbar-actions">
        <span class="perf-auto-label" title="保存性能参数后自动执行 Nginx 重载">保存后自动重载</span>
        <NSwitch
          :value="s.perfAutoReload"
          size="small"
          @update:value="(v: boolean) => store.setPerfAutoReload(v)"
        />
        <template v-if="!s.perfEditing">
          <NButton
            quaternary
            size="tiny"
            :loading="s.perfLoading"
            :disabled="s.busy === 'save'"
            @click="store.loadPerformance()"
          >
            刷新
          </NButton>
          <NButton
            type="primary"
            size="tiny"
            :disabled="!s.performance || s.perfLoading || s.busy === 'save'"
            @click="store.startPerfEdit()"
          >
            编辑
          </NButton>
        </template>
        <template v-else>
          <NButton
            quaternary
            size="tiny"
            :disabled="s.busy === 'save'"
            @click="store.cancelPerfEdit()"
          >
            取消
          </NButton>
          <NButton
            type="primary"
            size="tiny"
            :loading="s.busy === 'save'"
            :disabled="s.busy === 'save'"
            @click="store.savePerfEdit()"
          >
            {{ s.busy === 'save' ? '保存中' : '保存' }}
          </NButton>
        </template>
      </div>
    </div>

    <p v-if="!s.performance" class="panel-note">
      {{ s.perfLoading ? '正在加载性能参数…' : s.perfError || '性能参数尚未加载完成' }}
    </p>
    <p v-else-if="s.perfError" class="panel-note">{{ s.perfError }}</p>

    <div class="perf-grid">
      <div v-for="field in PERF_FIELDS" :key="field.key" class="perf-item">
        <div class="perf-row">
          <span class="perf-name">{{ field.key }}</span>
          <template v-if="s.perfEditing">
            <NSelect
              v-if="field.key === 'gzip'"
              v-model:value="s.perfDraft[field.key]"
              :options="gzipOptions"
              :disabled="s.busy === 'save'"
              size="tiny"
              class="perf-select"
              :title="field.desc"
            />
            <NInput
              v-else
              v-model:value="s.perfDraft[field.key]"
              class="perf-input"
              size="tiny"
              :status="s.perfInvalid[field.key] ? 'error' : undefined"
              :disabled="s.busy === 'save'"
              :title="field.desc"
              @update:value="clearInvalid(field.key)"
            />
          </template>
          <span
            v-else
            class="perf-value"
            :class="{ 'is-default': isDefault(field) || !itemMap[field.key] }"
            :title="isDefault(field) ? '未在配置中显式设置，显示 nginx 默认值' : ''"
          >
            {{ displayValue(field) }}
            <NTag v-if="isDefault(field)" class="perf-default-tag" size="tiny" :bordered="false">
              默认
            </NTag>
          </span>
        </div>
        <div class="perf-desc">{{ field.desc }}</div>
      </div>
    </div>
  </div>
</template>
