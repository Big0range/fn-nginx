<script setup lang="ts">
import { onBeforeUnmount, onMounted } from 'vue'
import { NAlert, NButton, NConfigProvider, NMessageProvider } from 'naive-ui'
import TopBar from './components/TopBar.vue'
import PanelModals from './components/PanelModals.vue'
import FileSidebar from './components/FileSidebar.vue'
import CodeEditor from './components/CodeEditor.vue'
import DialogLayer from './components/DialogLayer.vue'
import LogFilePicker from './components/LogFilePicker.vue'
import MessageBridge from './components/MessageBridge.vue'
import AuthGate from './components/AuthGate.vue'
import { store } from './store'
import { themeOverrides } from './theme'

const s = store.state

function onGlobalKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape') {
    // 按弹窗叠放层级从上层往下关闭，错误横幅放在最后
    if (d.show) store.closeDialog(false)
    else if (s.logPickerOpen) store.closeLogFilePicker()
    else if (s.accountModalOpen) store.closeAccountModal()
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

let statusPolling = false

/** 轮询状态：页面隐藏、正在执行操作或上一次请求未返回时跳过，避免请求堆积 */
function pollStatus(): void {
  if (s.authPhase !== 'authed' || document.hidden || s.busy || statusPolling) return
  statusPolling = true
  void store.refreshStatus(true).finally(() => {
    statusPolling = false
  })
}

function onVisibilityChange(): void {
  if (!document.hidden) pollStatus()
}

function onUnauthorized(): void {
  store.handleUnauthorized()
}

let statusTimer: number | undefined

onMounted(() => {
  // 先确认登录状态，已登录才加载业务数据
  void store.initAuth().then(() => {
    if (s.authPhase === 'authed') store.bootstrapData()
  })
  statusTimer = window.setInterval(pollStatus, 6000)
  document.addEventListener('keydown', onGlobalKeydown)
  document.addEventListener('visibilitychange', onVisibilityChange)
  document.addEventListener('nginx:unauthorized', onUnauthorized)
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
  document.removeEventListener('nginx:unauthorized', onUnauthorized)
  window.removeEventListener('beforeunload', onBeforeUnload)
})
</script>

<template>
  <NConfigProvider :theme-overrides="themeOverrides">
    <NMessageProvider placement="bottom-right" :max="4">
      <!-- 未登录时显示登录页，登录成功后才挂载主界面 -->
      <AuthGate v-if="s.authPhase !== 'authed'" />
      <template v-else>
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

        <NAlert
          v-if="s.authUsingDefault && !s.defaultPwDismissed"
          class="banner default-pw-alert"
          type="warning"
          :bordered="false"
          closable
          @close="store.dismissDefaultPwWarning()"
        >
          <div class="banner-inner">
            <span class="banner-text">
              当前仍在使用默认密码（{{ s.authUsername }} / 123456），请尽快修改以保护管理面板。
            </span>
            <NButton
              class="banner-retry"
              size="tiny"
              secondary
              type="warning"
              @click="store.openAccountModal()"
            >
              修改账号密码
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
      </template>

      <div v-if="s.authPhase === 'authed'" class="scrim" @click="store.closeNav()"></div>
      <PanelModals />
      <LogFilePicker />
      <DialogLayer />
      <MessageBridge />
    </NMessageProvider>
  </NConfigProvider>
</template>
