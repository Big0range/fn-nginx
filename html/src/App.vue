<script setup lang="ts">
import { onBeforeUnmount, onMounted } from 'vue'
import { NAlert, NButton, NConfigProvider, NMessageProvider } from 'naive-ui'
import TopBar from './components/TopBar.vue'
import PanelModals from './components/PanelModals.vue'
import FileSidebar from './components/FileSidebar.vue'
import CodeEditor from './components/CodeEditor.vue'
import DialogLayer from './components/DialogLayer.vue'
import MessageBridge from './components/MessageBridge.vue'
import { store } from './store'
import { themeOverrides } from './theme'

const s = store.state

function onGlobalKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape') {
    // 按弹窗叠放层级从上层往下关闭，错误横幅放在最后
    if (d.show) store.closeDialog(false)
    else if (s.feedbackModalOpen) store.closeFeedbackModal()
    else if (s.historyModalOpen) store.closeHistoryModal()
    else if (s.overviewModalOpen) store.closeOverviewModal()
    else if (s.loadModalOpen) store.closeLoadModal()
    else if (s.perfModalOpen) store.closePerfModal()
    else if (s.logModalOpen) store.closeLogModal()
    else if (s.navOpen) store.closeNav()
    else if (s.bannerVisible) store.hideBanner()
  }
}

const d = store.dialog

function onVisibilityChange(): void {
  if (!document.hidden) void store.refreshStatus(true)
}

let statusTimer: number | undefined

onMounted(() => {
  store.loadAppVersion()
  void store.loadFiles({ autoSelect: true })
  void store.refreshStatus(true)
  statusTimer = window.setInterval(() => {
    if (!document.hidden && !s.busy) void store.refreshStatus(true)
  }, 6000)
  document.addEventListener('keydown', onGlobalKeydown)
  document.addEventListener('visibilitychange', onVisibilityChange)
  window.addEventListener('beforeunload', onBeforeUnload)
})

function onBeforeUnload(event: BeforeUnloadEvent): void {
  if (s.dirty) {
    event.preventDefault()
    event.returnValue = ''
  }
}

onBeforeUnmount(() => {
  if (statusTimer) clearInterval(statusTimer)
  document.removeEventListener('keydown', onGlobalKeydown)
  document.removeEventListener('visibilitychange', onVisibilityChange)
  window.removeEventListener('beforeunload', onBeforeUnload)
})
</script>

<template>
  <NConfigProvider :theme-overrides="themeOverrides">
    <NMessageProvider placement="bottom-right" :max="4">
      <div class="app" :class="{ 'nav-open': s.navOpen }">
        <TopBar />

        <NAlert
          v-if="s.bannerVisible"
          class="banner"
          type="error"
          :bordered="false"
          closable
          @close="store.hideBanner()"
        >
          <div class="banner-inner">
            <span class="banner-text">{{ s.bannerMessage }}</span>
            <NButton
              class="banner-retry"
              size="tiny"
              secondary
              type="error"
              @click="store.retryConnection()"
            >
              重试
            </NButton>
          </div>
        </NAlert>

        <main class="workspace">
          <FileSidebar />
          <section class="editor-pane">
            <CodeEditor />
          </section>
        </main>
      </div>

      <div class="scrim" @click="store.closeNav()"></div>
      <PanelModals />
      <DialogLayer />
      <MessageBridge />
    </NMessageProvider>
  </NConfigProvider>
</template>
