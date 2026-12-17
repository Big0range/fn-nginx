<script setup lang="ts">
import { NIcon, NModal } from 'naive-ui'
import {
  DocumentTextOutline as LogIcon,
  GlobeOutline as GlobeIcon,
  PulseOutline as ActivityIcon,
  SpeedometerOutline as GaugeIcon,
} from '@vicons/ionicons5'
import LoadPanel from './LoadPanel.vue'
import PerformancePanel from './PerformancePanel.vue'
import LogPanel from './LogPanel.vue'
import OverviewPanel from './OverviewPanel.vue'
import { store } from '../store'

const s = store.state
</script>

<template>
  <NModal
    :show="s.loadModalOpen"
    :mask-closable="true"
    :close-on-esc="false"
    :auto-focus="false"
    preset="card"
    class="panel-modal"
    :style="{ width: 'min(920px, calc(100vw - 32px))' }"
    @update:show="(v: boolean) => (v ? store.openLoadModal() : store.closeLoadModal())"
  >
    <template #header>
      <div class="panel-modal-header">
        <span class="panel-modal-icon"><NIcon :size="17"><ActivityIcon /></NIcon></span>
        <span>负载状态</span>
      </div>
    </template>
    <LoadPanel />
  </NModal>

  <NModal
    :show="s.perfModalOpen"
    :mask-closable="true"
    :close-on-esc="false"
    :auto-focus="false"
    preset="card"
    class="panel-modal"
    :style="{ width: 'min(920px, calc(100vw - 32px))' }"
    @update:show="(v: boolean) => (v ? store.openPerfModal() : store.closePerfModal())"
  >
    <template #header>
      <div class="panel-modal-header">
        <span class="panel-modal-icon"><NIcon :size="17"><GaugeIcon /></NIcon></span>
        <span>性能调整</span>
      </div>
    </template>
    <PerformancePanel />
  </NModal>

  <NModal
    :show="s.logModalOpen"
    :mask-closable="true"
    :close-on-esc="false"
    :auto-focus="false"
    preset="card"
    class="panel-modal log-modal"
    :style="{ width: 'min(1120px, calc(100vw - 32px))' }"
    @update:show="(v: boolean) => (v ? store.openLogModal() : store.closeLogModal())"
  >
    <template #header>
      <div class="panel-modal-header">
        <span class="panel-modal-icon"><NIcon :size="17"><LogIcon /></NIcon></span>
        <span>日志</span>
      </div>
    </template>
    <LogPanel />
  </NModal>

  <NModal
    :show="s.overviewModalOpen"
    :mask-closable="true"
    :close-on-esc="false"
    :auto-focus="false"
    preset="card"
    class="panel-modal overview-modal"
    :style="{ width: 'min(940px, calc(100vw - 32px))' }"
    @update:show="(v: boolean) => (v ? store.openOverviewModal() : store.closeOverviewModal())"
  >
    <template #header>
      <div class="panel-modal-header">
        <span class="panel-modal-icon"><NIcon :size="17"><GlobeIcon /></NIcon></span>
        <span>站点 / 端口总览</span>
      </div>
    </template>
    <OverviewPanel />
  </NModal>
</template>
