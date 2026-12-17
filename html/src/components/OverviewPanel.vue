<script setup lang="ts">
import { computed } from 'vue'
import { NButton, NTag } from 'naive-ui'
import { store } from '../store'
import type { SiteInfo } from '../types'

const s = store.state

const sites = computed<SiteInfo[]>(() => s.overview?.sites || [])
const conflicts = computed(() => s.overview?.conflicts || [])

const portCount = computed(() => {
  const set: Record<string, boolean> = {}
  sites.value.forEach((site) => {
    site.listens.forEach((l) => {
      if (l.port != null) set[String(l.port)] = true
    })
  })
  return Object.keys(set).length
})

function targetText(site: SiteInfo): string {
  const parts: string[] = []
  if (site.proxyPasses.length) {
    parts.push(`proxy_pass ${site.proxyPasses.slice(0, 2).join('、')}`)
    if (site.proxyPasses.length > 2) parts.push(`等 ${site.proxyPasses.length} 处`)
  }
  if (site.root) parts.push(`root ${site.root}`)
  return parts.length ? parts.join(' · ') : '未设置 root / proxy_pass'
}

function openSite(site: SiteInfo): void {
  store.openFromOverview(site)
}
</script>

<template>
  <div class="panel-content overview-content" aria-label="站点总览">
    <div class="panel-toolbar">
      <span class="panel-subtitle">
        共 {{ sites.length }} 个站点 · {{ portCount }} 个监听端口
        <template v-if="conflicts.length"> · {{ conflicts.length }} 处冲突</template>
      </span>
      <div class="panel-toolbar-actions">
        <NButton quaternary size="tiny" :loading="s.overviewLoading" @click="store.loadOverview()">
          刷新
        </NButton>
      </div>
    </div>

    <div v-if="s.overviewError" class="ov-empty is-error">{{ s.overviewError }}</div>
    <div v-else-if="s.overviewLoading && !s.overview" class="ov-empty">正在分析配置…</div>

    <template v-else-if="s.overview">
      <div v-if="conflicts.length" class="ov-conflicts">
        <div v-for="(c, i) in conflicts" :key="i" class="ov-conflict-item">
          <strong>重复站点 / 端口冲突：</strong>
          端口 {{ c.port }} · {{ c.serverName }}（{{ c.files.join('、') }}）
        </div>
      </div>

      <div v-if="!sites.length" class="ov-empty">没有在配置中找到 server 块</div>

      <div v-else class="ov-list">
        <div v-for="site in sites" :key="site.id" class="ov-site">
          <div class="ov-site-main">
            <div class="ov-site-head">
              <span v-for="n in site.serverNames" :key="n" class="ov-name">{{ n }}</span>
              <NTag v-if="site.ssl" class="ov-tag ov-tag-ssl" size="tiny" :bordered="false">
                HTTPS
              </NTag>
              <NTag v-if="site.kind === 'main'" class="ov-tag ov-tag-main" size="tiny" :bordered="false">
                主配置
              </NTag>
            </div>
            <div class="ov-site-meta">
              <NTag class="ov-tag" size="tiny" :bordered="false">{{ site.file }}:{{ site.line }}</NTag>
              <NTag
                v-for="(l, i) in site.listens"
                :key="i"
                class="ov-listen"
                size="tiny"
                :bordered="false"
              >
                {{ l.label }}
              </NTag>
            </div>
            <div class="ov-site-target" :title="targetText(site)">{{ targetText(site) }}</div>
          </div>
          <NButton size="tiny" secondary type="primary" @click="openSite(site)">编辑</NButton>
        </div>
      </div>
    </template>
  </div>
</template>
