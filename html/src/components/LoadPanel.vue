<script setup lang="ts">
import { computed } from 'vue'
import { NButton, NIcon } from 'naive-ui'
import { PulseOutline as ActivityIcon } from '@vicons/ionicons5'
import { store } from '../store'

const s = store.state

const metrics = computed(() => {
  const stub = s.load?.stub || null
  const proc = s.load?.process || null
  return [
    { key: 'active', label: '活动连接', value: stub ? stub.active : null },
    { key: 'accepts', label: '总连接次数', value: stub ? stub.accepts : null },
    { key: 'handled', label: '总握手次数', value: stub ? stub.handled : null },
    { key: 'requests', label: '总请求数', value: stub ? stub.requests : null },
    { key: 'reading', label: 'Reading', value: stub ? stub.reading : null },
    { key: 'writing', label: 'Writing', value: stub ? stub.writing : null },
    { key: 'waiting', label: 'Waiting', value: stub ? stub.waiting : null },
    { key: 'workers', label: '工作进程', value: proc ? proc.workers : null },
    { key: 'cpu', label: 'Workercpu', value: proc ? `${proc.cpu}%` : null },
    { key: 'memory', label: 'Workermen', value: proc ? `${proc.memory} MB` : null },
  ]
})

const loadTitle = computed(() => {
  if (!s.status.running) return 'Nginx 未运行，暂无负载数据'
  if (s.loadLoading && !s.load) return ''
  if (s.load?.stub) return ''
  const reason = s.load?.stubReason
  if (reason === 'module-missing') {
    return '当前内置 Nginx 未编译 http_stub_status_module 模块，无法获取连接与请求统计；worker 数据来自 Linux ps'
  }
  if (reason === 'not-configured') {
    return '配置中未启用 stub_status，连接与请求数据不可用；worker 数据依赖 Linux ps'
  }
  if (reason === 'unreachable') {
    return (
      '已配置 stub_status 但访问失败' +
      (s.load?.stubDetail ? '（' + s.load.stubDetail + '）' : '') +
      '；worker 数据依赖 Linux ps'
    )
  }
  return '未检测到 stub_status，连接与请求数据不可用；worker 数据依赖 Linux ps'
})
</script>

<template>
  <div class="panel-content" aria-label="Nginx 负载状态">
    <div class="panel-toolbar">
      <span class="panel-subtitle">
        <NIcon :size="15"><ActivityIcon /></NIcon>
        实时连接与工作进程统计
      </span>
      <div class="panel-toolbar-actions">
        <span v-if="s.loadUpdatedAt" class="panel-updated">更新于 {{ s.loadUpdatedAt }}</span>
        <NButton quaternary size="tiny" @click="store.fetchLoad()">刷新</NButton>
      </div>
    </div>

    <p v-if="loadTitle" class="panel-note">{{ loadTitle }}</p>

    <div class="loadbar" :title="loadTitle">
      <div v-for="m in metrics" :key="m.key" class="metric">
        <span class="metric-label">{{ m.label }}</span>
        <span class="metric-value" :class="{ 'is-empty': m.value === null }">
          {{ m.value === null ? '—' : m.value }}
        </span>
      </div>
    </div>
  </div>
</template>
