<script setup lang="ts">
import { ref, watch } from 'vue'
import { NButton, NIcon, NInput, NSpin } from 'naive-ui'
import { KeyOutline, LockClosedOutline, PersonOutline } from '@vicons/ionicons5'
import { store } from '../store'

const s = store.state

const username = ref('')
const password = ref('')

// 校验完成前先显示加载态；默认账号预填 admin，修改凭证后回到登录页预填当前账号
watch(
  () => [s.authPhase, s.authUsingDefault, s.authUsername] as const,
  () => {
    if (s.authPhase !== 'login' || username.value) return
    if (s.authUsingDefault) username.value = 'admin'
    else if (s.authUsername) username.value = s.authUsername
  },
  { immediate: true },
)

function submit(): void {
  void store.submitLogin(username.value, password.value)
}
</script>

<template>
  <div class="auth-screen">
    <div v-if="s.authPhase === 'loading'" class="auth-card auth-card-loading">
      <div class="auth-brand">
        <div class="brand-mark" aria-hidden="true">
          <svg
            width="20"
            height="20"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2.6"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <path d="M6 18V6l12 12V6"></path>
          </svg>
        </div>
        <div class="brand-text">
          <h1>Nginx</h1>
        </div>
      </div>
      <div class="auth-loading-inline">
        <NSpin size="small" />
        <span>正在校验登录状态…</span>
      </div>
    </div>

    <div v-else class="auth-card">
      <div class="auth-brand">
        <div class="brand-mark" aria-hidden="true">
          <svg
            width="20"
            height="20"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2.6"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <path d="M6 18V6l12 12V6"></path>
          </svg>
        </div>
        <div class="brand-text">
          <h1>Nginx 配置管理</h1>
        </div>
      </div>

      <div class="auth-title-row">
        <h2 class="auth-title">账号登录</h2>
        <span class="auth-lock" aria-hidden="true"><NIcon :size="18"><LockClosedOutline /></NIcon></span>
      </div>
      <p class="auth-sub">请输入账号和密码进入管理面板。</p>

      <form class="auth-form" autocomplete="on" @submit.prevent="submit">
        <NInput
          v-model:value="username"
          class="auth-input"
          size="large"
          placeholder="账号"
          aria-label="账号"
          autocomplete="username"
          :disabled="s.authLoading"
        >
          <template #prefix>
            <NIcon :size="16"><PersonOutline /></NIcon>
          </template>
        </NInput>

        <NInput
          v-model:value="password"
          class="auth-input"
          size="large"
          type="password"
          show-password-on="click"
          placeholder="密码"
          aria-label="密码"
          autocomplete="current-password"
          :disabled="s.authLoading"
        >
          <template #prefix>
            <NIcon :size="16"><KeyOutline /></NIcon>
          </template>
        </NInput>

        <p v-if="s.authError" class="auth-error" role="alert">{{ s.authError }}</p>

        <NButton
          type="primary"
          size="large"
          block
          attr-type="submit"
          :loading="s.authLoading"
          class="auth-submit"
        >
          登录
        </NButton>
      </form>

      <p v-if="s.authUsingDefault" class="auth-default-hint">
        首次使用默认账号 <code>admin</code> / 密码 <code>123456</code>，登录后请及时在右上角账号菜单修改密码。
      </p>
    </div>
  </div>
</template>
