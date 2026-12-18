<script setup lang="ts">
import { NButton, NIcon } from 'naive-ui'
import {
  CopyOutline as CopyIcon,
  LogoGithub as GithubIcon,
  MailOutline as MailIcon,
  OpenOutline as OpenIcon,
} from '@vicons/ionicons5'
import { store } from '../store'

const GITHUB_URL = 'https://github.com/Big0range/fn-nginx/issues'
const EMAIL = '957779152@qq.com'

function openGithub(): void {
  window.open(GITHUB_URL, '_blank', 'noopener,noreferrer')
}

function writeMail(): void {
  window.location.href = `mailto:${EMAIL}`
}

async function copyEmail(): Promise<void> {
  if (navigator.clipboard && window.isSecureContext) {
    try {
      await navigator.clipboard.writeText(EMAIL)
      store.toast('邮箱地址已复制')
      return
    } catch {
      /* 继续走降级复制 */
    }
  }
  const textarea = document.createElement('textarea')
  textarea.value = EMAIL
  textarea.style.position = 'fixed'
  textarea.style.opacity = '0'
  document.body.appendChild(textarea)
  textarea.select()
  let ok = false
  try {
    ok = document.execCommand('copy')
  } catch {
    ok = false
  }
  document.body.removeChild(textarea)
  store.toast(ok ? '邮箱地址已复制' : `复制失败，请手动复制：${EMAIL}`, ok ? 'success' : 'error')
}
</script>

<template>
  <div class="panel-content feedback-panel" aria-label="意见反馈">
    <p class="feedback-tip">遇到问题或有改进建议？可以通过以下任一方式联系：</p>

    <div class="feedback-options">
      <div class="feedback-option">
        <span class="feedback-icon github"><NIcon :size="21"><GithubIcon /></NIcon></span>
        <div class="feedback-option-text">
          <strong>GitHub Issues</strong>
          <span>在项目仓库提交问题或建议，便于跟踪和公开讨论</span>
        </div>
        <NButton size="small" secondary type="primary" @click="openGithub">
          <template #icon>
            <NIcon><OpenIcon /></NIcon>
          </template>
          打开
        </NButton>
      </div>

      <div class="feedback-option">
        <span class="feedback-icon mail"><NIcon :size="21"><MailIcon /></NIcon></span>
        <div class="feedback-option-text">
          <strong>邮件反馈</strong>
          <span>发送邮件至 <b>{{ EMAIL }}</b></span>
        </div>
        <div class="feedback-option-actions">
          <NButton size="small" secondary type="primary" @click="writeMail">
            <template #icon>
              <NIcon><MailIcon /></NIcon>
            </template>
            写邮件
          </NButton>
          <NButton size="small" quaternary aria-label="复制邮箱地址" @click="copyEmail">
            <template #icon>
              <NIcon><CopyIcon /></NIcon>
            </template>
            复制
          </NButton>
        </div>
      </div>
    </div>

    <p class="feedback-note">反馈时建议说明问题现象与复现步骤；涉及 Nginx 配置时，可附上当前配置片段与报错日志。</p>
  </div>
</template>
