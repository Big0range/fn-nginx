<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { NButton, NInput, NModal, NSelect } from 'naive-ui'
import { store } from '../store'

const inputWrapRef = ref<HTMLElement | null>(null)
const d = store.dialog

const selectDescription = computed(() => {
  if (!d.hasSelect) return ''
  return d.selectDescriptions[d.selectValue] || ''
})

watch(
  () => d.show,
  (show) => {
    if (!show) return
    nextTick(() => {
      if (!d.hasInput) return
      const input = inputWrapRef.value?.querySelector('input')
      if (!input) return
      input.focus()
      const dot = d.inputValue.lastIndexOf('.')
      if (dot > 0) input.setSelectionRange(0, dot)
      else input.select()
    })
  },
)

function onInputValue(value: string): void {
  d.inputValue = value
  if (d.hintError) store.setDialogError('')
}

function onEnter(): void {
  store.closeDialog(true, d.hasInput ? d.inputValue : null)
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === 'Enter') {
    event.preventDefault()
    onEnter()
  }
}

function onUpdateShow(show: boolean): void {
  if (!show) store.closeDialog(false)
}
</script>

<template>
  <NModal
    :show="d.show"
    :mask-closable="true"
    :close-on-esc="false"
    :auto-focus="false"
    preset="card"
    class="panel-modal dialog-modal"
    :style="{ width: 'min(430px, calc(100vw - 32px))' }"
    @update:show="onUpdateShow"
  >
    <template #header>
      <div class="dialog-title">{{ d.title }}</div>
    </template>

    <p v-if="d.message" class="dialog-message">{{ d.message }}</p>

    <div v-if="d.hasInput" ref="inputWrapRef" class="dialog-input" @keydown="onKeydown">
      <NInput
        :value="d.inputValue"
        size="medium"
        :placeholder="d.inputPlaceholder"
        @update:value="onInputValue"
      />
    </div>

    <NSelect
      v-if="d.hasSelect"
      class="modal-select"
      size="small"
      :value="d.selectValue"
      :options="d.selectOptions"
      @update:value="(v: string) => (d.selectValue = v)"
    />

    <div v-if="selectDescription" class="modal-template-desc">{{ selectDescription }}</div>

    <div class="modal-hint" :class="{ 'is-error': d.hintError }">{{ d.hint }}</div>

    <div class="modal-actions">
      <NButton size="small" quaternary @click="store.closeDialog(false)">
        {{ d.cancelText }}
      </NButton>
      <NButton
        size="small"
        :type="d.danger ? 'error' : 'primary'"
        @click="onEnter"
      >
        {{ d.confirmText }}
      </NButton>
    </div>
  </NModal>
</template>
