<script setup lang="ts">
import { ref, watch } from 'vue'
import { NButton, NInput } from 'naive-ui'
import { store } from '../store'

const s = store.state

const username = ref('')
const currentPassword = ref('')
const newPassword = ref('')
const confirmPassword = ref('')
const error = ref('')

function reset(): void {
  username.value = s.authUsername
  currentPassword.value = ''
  newPassword.value = ''
  confirmPassword.value = ''
  error.value = ''
}

watch(
  () => s.accountModalOpen,
  (open) => {
    if (open) reset()
  },
  // 弹窗内容在关闭时会被销毁，重新打开属于新挂载，需要立即回填当前账号
  { immediate: true },
)

function submit(): void {
  error.value = ''
  const name = username.value.trim()
  const next = newPassword.value
  if (!name) {
    error.value = '请输入账号'
    return
  }
  if (!/^[A-Za-z0-9_.-]{1,32}$/.test(name)) {
    error.value = '账号仅支持 1-32 位字母、数字、点、下划线、短横线'
    return
  }
  if (!currentPassword.value) {
    error.value = '请输入当前密码以确认身份'
    return
  }
  if (next !== confirmPassword.value) {
    error.value = '两次输入的新密码不一致'
    return
  }
  if (next && next.length < 6) {
    error.value = '新密码至少 6 位'
    return
  }
  if (next && next.length > 128) {
    error.value = '新密码过长（最多 128 位）'
    return
  }
  if (next && next === currentPassword.value) {
    error.value = '新密码不能与当前密码相同'
    return
  }
  if (name === s.authUsername && !next) {
    error.value = '账号信息没有变化'
    return
  }
  void store
    .updateAccount({
      username: name,
      currentPassword: currentPassword.value,
      newPassword: next || undefined,
    })
    .then((err) => {
      if (err) {
        error.value = err
        return
      }
      reset()
    })
}

function onLogout(): void {
  void store.logout()
}
</script>

<template>
  <div class="panel-content account-panel" aria-label="账号与密码">
    <div v-if="s.authUsingDefault" class="account-warning" role="alert">
      当前仍在使用默认密码 <code>123456</code>，请尽快修改以保护管理面板。
    </div>

    <div class="account-form">
      <label class="account-field">
        <span class="account-label">当前账号</span>
        <NInput
          v-model:value="username"
          placeholder="账号"
          maxlength="32"
          :disabled="s.authLoading"
          @keyup.enter="submit"
        />
      </label>

      <label class="account-field">
        <span class="account-label">当前密码 <em>（修改任何信息都需要验证）</em></span>
        <NInput
          v-model:value="currentPassword"
          type="password"
          show-password-on="click"
          placeholder="请输入当前密码"
          :disabled="s.authLoading"
          @keyup.enter="submit"
        />
      </label>

      <div class="account-divider"><span>修改密码（不修改请留空）</span></div>

      <label class="account-field">
        <span class="account-label">新密码</span>
        <NInput
          v-model:value="newPassword"
          type="password"
          show-password-on="click"
          placeholder="至少 6 位"
          :disabled="s.authLoading"
          @keyup.enter="submit"
        />
      </label>

      <label class="account-field">
        <span class="account-label">确认新密码</span>
        <NInput
          v-model:value="confirmPassword"
          type="password"
          show-password-on="click"
          placeholder="再次输入新密码"
          :disabled="s.authLoading"
          @keyup.enter="submit"
        />
      </label>

      <p v-if="error" class="account-error" role="alert">{{ error }}</p>

      <div class="account-actions">
        <NButton quaternary type="error" :disabled="s.authLoading" @click="onLogout">
          退出登录
        </NButton>
        <div class="account-actions-right">
          <NButton :disabled="s.authLoading" @click="store.closeAccountModal()">取消</NButton>
          <NButton type="primary" :loading="s.authLoading" @click="submit">保存修改</NButton>
        </div>
      </div>
    </div>
  </div>
</template>
