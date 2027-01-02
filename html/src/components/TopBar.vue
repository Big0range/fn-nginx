<script setup lang="ts">
import { computed, h } from "vue";
import { NButton, NDropdown, NIcon, NTag, NTooltip } from "naive-ui";
import {
  DocumentTextOutline as LogIcon,
  GlobeOutline as GlobeIcon,
  KeyOutline as KeyIcon,
  PulseOutline as ActivityIcon,
  MenuOutline as MenuIcon,
  PersonCircleOutline as AccountIcon,
  PlayOutline as PlayIcon,
  RefreshCircleOutline as ResetIcon,
  RefreshOutline as RefreshIcon,
  SpeedometerOutline as GaugeIcon,
  StopOutline as StopIcon,
} from "@vicons/ionicons5";
import { store } from "../store";

const s = store.state;

const statusText = computed(() => {
  if (!s.status.known)
    return s.listStatus === "error" ? "服务不可达" : "状态未知";
  return s.status.running ? "运行中" : "已停止";
});

const dotClass = computed(() => {
  if (!s.status.known) return "dot dot-unknown";
  return s.status.running ? "dot dot-run" : "dot dot-stop";
});

const versionLabel = computed(() =>
  s.status.version ? `nginx/${s.status.version}` : "版本未知",
);

const startDisabled = computed(
  () => !!s.busy || (s.status.known && s.status.running),
);
const stopDisabled = computed(
  () => !!s.busy || !(s.status.known && s.status.running),
);
const reloadDisabled = stopDisabled;

const accountOptions = computed(() => [
  {
    label: "修改密码",
    key: "password",
    icon: () => h(NIcon, null, { default: () => h(KeyIcon) }),
  },
  {
    label: "重置功能",
    key: "reset",
    disabled: s.authLoading,
    icon: () => h(NIcon, null, { default: () => h(ResetIcon) }),
    props: { style: { color: "var(--danger)" } },
  },
]);

function onAccountAction(key: string | number): void {
  if (key === "password") store.openAccountModal();
  else if (key === "reset") void store.resetAllData();
}
</script>

<template>
  <header class="topbar">
    <NButton
      class="menu-btn"
      quaternary
      circle
      aria-label="切换配置文件列表"
      :aria-expanded="s.navOpen ? 'true' : 'false'"
      @click="store.toggleNav()"
    >
      <template #icon>
        <NIcon><MenuIcon /></NIcon>
      </template>
    </NButton>

    <div class="brand">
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
      <span
        class="status-dot"
        :class="dotClass"
        role="status"
        :title="`Nginx 状态：${statusText}`"
        :aria-label="`Nginx 状态：${statusText}`"
      ></span>
    </div>

    <NTag
      class="status-pill"
      round
      :bordered="false"
      role="status"
      aria-live="polite"
    >
      <span :class="dotClass" aria-hidden="true"></span>
      <span>{{ statusText }}</span>
      <span
        v-if="s.status.known && s.status.running && s.status.pid"
        class="pill-sub"
      >
        PID {{ s.status.pid }}
      </span>
    </NTag>

    <NTag
      v-if="s.appVersion"
      class="version-chip"
      size="small"
      :bordered="false"
      title="系统版本"
    >
      系统版本/{{ s.appVersion }}
    </NTag>
    <NTag
      class="version-chip"
      :class="{ 'is-unknown': !s.status.version }"
      size="small"
      :bordered="false"
      :title="s.status.version ? 'Nginx 版本' : '无法获取 Nginx 版本'"
    >
      {{ versionLabel }}
    </NTag>

    <div class="topbar-actions">
      <NTooltip>
        <template #trigger>
          <NButton quaternary size="small" @click="store.openLoadModal()">
            <template #icon>
              <NIcon><ActivityIcon /></NIcon>
            </template>
            <span class="btn-text">负载</span>
          </NButton>
        </template>
        查看负载状态
      </NTooltip>
      <NTooltip>
        <template #trigger>
          <NButton quaternary size="small" @click="store.openPerfModal()">
            <template #icon>
              <NIcon><GaugeIcon /></NIcon>
            </template>
            <span class="btn-text">性能</span>
          </NButton>
        </template>
        调整性能参数
      </NTooltip>
      <NTooltip>
        <template #trigger>
          <NButton quaternary size="small" @click="store.openLogModal()">
            <template #icon>
              <NIcon><LogIcon /></NIcon>
            </template>
            <span class="btn-text">日志</span>
          </NButton>
        </template>
        查看运行日志
      </NTooltip>
      <NTooltip>
        <template #trigger>
          <NButton quaternary size="small" @click="store.openOverviewModal()">
            <template #icon>
              <NIcon><GlobeIcon /></NIcon>
            </template>
            <span class="btn-text">站点</span>
          </NButton>
        </template>
        查看站点与端口总览
      </NTooltip>
      <span class="action-divider" aria-hidden="true"></span>
      <NTooltip>
        <template #trigger>
          <NButton
            quaternary
            size="small"
            :loading="s.busy === 'reload'"
            :disabled="reloadDisabled"
            @click="store.powerAction('reload')"
          >
            <template #icon>
              <NIcon><RefreshIcon /></NIcon>
            </template>
            <span class="btn-text">重载</span>
          </NButton>
        </template>
        重新加载配置
      </NTooltip>
      <NTooltip>
        <template #trigger>
          <NButton
            secondary
            type="error"
            size="small"
            :loading="s.busy === 'stop'"
            :disabled="stopDisabled"
            @click="store.powerAction('stop')"
          >
            <template #icon>
              <NIcon><StopIcon /></NIcon>
            </template>
            <span class="btn-text">停止</span>
          </NButton>
        </template>
        停止 Nginx
      </NTooltip>
      <NTooltip>
        <template #trigger>
          <NButton
            type="primary"
            size="small"
            :loading="s.busy === 'start'"
            :disabled="startDisabled"
            @click="store.powerAction('start')"
          >
            <template #icon>
              <NIcon><PlayIcon /></NIcon>
            </template>
            <span class="btn-text">启动</span>
          </NButton>
        </template>
        启动 Nginx
      </NTooltip>
      <span class="action-divider" aria-hidden="true"></span>
      <NDropdown
        :options="accountOptions"
        trigger="click"
        placement="bottom-end"
        @select="onAccountAction"
      >
        <NButton
          class="account-entry"
          quaternary
          size="small"
          :aria-label="`账号菜单：${s.authUsername || '未登录'}`"
        >
          <template #icon>
            <NIcon><AccountIcon /></NIcon>
          </template>
          <span class="btn-text">{{ s.authUsername || '账号' }}</span>
        </NButton>
      </NDropdown>
    </div>
  </header>
</template>
