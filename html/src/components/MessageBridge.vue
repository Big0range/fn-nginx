<script setup lang="ts">
import { useMessage } from 'naive-ui'
import { store } from '../store'

const message = useMessage()

store.registerNotifier((text, type) => {
  if (type === 'error') message.error(text)
  else if (type === 'info') message.info(text)
  else message.success(text)
})
</script>

<template>
  <span hidden aria-hidden="true"></span>
</template>
