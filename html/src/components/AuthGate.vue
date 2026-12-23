<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  NButton,
  NInput,
  NModal,
  NIcon,
  NSpin,
} from 'naive-ui'
import { LockClosedOutline, PersonOutline, KeyOutline } from '@vicons/ionicons5'
import { store } from '../store'
import type { PasswordPayload } from '../types'

const s = store.state

const username = ref('')
const password = ref('')
const confirm = ref('')

const isSetup = computed(() => s.authPhase === 'setup')
const loading = computed(() => s.authPhase === 'loading' && !!s.authError)

// 修改密码弹窗字段
const oldPassword = ref('')
const newPassword = ref('')
const newPassword2 = ref('')
const pwError = ref('')

function submit(): void {
  void store.submitAuth(isSetup.value ? 'setup' : 'login', username.value, password.value, confirm.value)
}

function onConfirmPw(): void {
  pwError.value = ''
  if (newPassword.value.length < 6) {
    pwError.value = '新密码至少 6 位'
    return
  }
  if (newPassword.value !== newPassword2.value) {
    pwError.value = '两次输入的新密码不一致'
    return
  }
  const payload: PasswordPayload = { oldPassword: oldPassword.value, newPassword: newPassword.value }
  void store.changePassword(payload).then(() => {
    oldPassword.value = ''
    newPassword.value = ''
    newPassword2.value = ''
  })
}

function closePwModal(): void {
  pwError.value = ''
  oldPassword.value = ''
  newPassword.value = ''
  newPassword2.value = ''
  store.closePasswordModal()
}

watch(
  () => s.authPhase,
  (phase) => {
    if (phase === 'setup') {
      password.value = ''
      confirm.value = ''
    }
  },
)
</script>

<template>
  <div class="auth-screen">
    <div class="auth-card">
      <div class="auth-brand">
        <div class="brand-mark">
          <NIcon :size="20"><LockClosedOutline /></NIcon>
        </div>
        <div class="brand-text">
          <h1>Nginx · 配置管理</h1>
          <p v-if="s.appVersion">v{{ s.appVersion }}</p>
        </div>
      </div>

      <template v-if="isSetup">
        <h2 class="auth-title">初始化账号</h2>
        <p class="auth-sub">首次使用，请设置管理员账号与密码。该账号用于保护本管理面板。</p>
      </template>
      <template v-else>
        <h2 class="auth-title">登录</h2>
        <p class="auth-sub">请输入管理员账号与密码进入管理面板。</p>
      </template>

      <div class="auth-form">
        <NInput
          v-model:value="username"
          class="auth-input"
          placeholder="账号"
          :disabled="s.authLoading"
          @keyup.enter="submit"
        >
          <template #prefix><NIcon :size="16"><PersonOutline /></NIcon></template>
        </NInput>

        <NInput
          v-model:value="password"
          class="auth-input"
          type="password"
          show-password-on="click"
          placeholder="密码"
          :disabled="s.authLoading"
          @keyup.enter="submit"
        >
          <template #prefix><NIcon :size="16"><KeyOutline /></NIcon></template>
        </NInput>

        <NInput
          v-if="isSetup"
          v-model:value="confirm"
          class="auth-input"
          type="password"
          show-password-on="click"
          placeholder="确认密码"
          :disabled="s.authLoading"
          @keyup.enter="submit"
        >
          <template #prefix><NIcon :size="16"><KeyOutline /></NIcon></template>
        </NInput>

        <p v-if="s.authError" class="auth-error">{{ s.authError }}</p>

        <NButton
          type="primary"
          block
          :loading="s.authLoading"
          class="auth-submit"
          @click="submit"
        >
          {{ isSetup ? '初始化并进入' : '登录' }}
        </NButton>
      </div>
    </div>

    <div v-if="loading" class="auth-loading">
      <NSpin size="small" />
      <span>{{ s.authError }}</span>
    </div>
  </div>

  <NModal
    v-model:show="s.passwordModalOpen"
    preset="card"
    class="password-modal"
    :mask-closable="false"
    title="修改密码"
    @update:show="closePwModal"
  >
    <div class="password-form">
      <NInput
        v-model:value="oldPassword"
        type="password"
        show-password-on="click"
        placeholder="原密码"
      />
      <NInput
        v-model:value="newPassword"
        type="password"
        show-password-on="click"
        placeholder="新密码（至少 6 位）"
      />
      <NInput
        v-model:value="newPassword2"
        type="password"
        show-password-on="click"
        placeholder="确认新密码"
        @keyup.enter="onConfirmPw"
      />
      <p v-if="pwError" class="auth-error">{{ pwError }}</p>
      <div class="modal-actions">
        <NButton @click="closePwModal">取消</NButton>
        <NButton type="primary" :loading="s.authLoading" @click="onConfirmPw">保存</NButton>
      </div>
    </div>
  </NModal>
</template>
