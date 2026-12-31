<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { NButton, NIcon, NInput, NSpin } from 'naive-ui'
import type { InputInst } from 'naive-ui'
import {
  AddOutline as PlusIcon,
  SaveOutline as SaveIcon,
  TimeOutline as HistoryIcon,
  TrashOutline as TrashIcon,
} from '@vicons/ionicons5'
import { store } from '../store'
import { byteLength, highlightSource } from '../utils'

const s = store.state

const codeRef = ref<HTMLTextAreaElement | null>(null)
const highlightRef = ref<HTMLPreElement | null>(null)
const gutterInnerRef = ref<HTMLDivElement | null>(null)

const cursorLine = ref(0)
const cursorCol = ref(1)
const cursorText = computed(() => `行 ${cursorLine.value + 1}, 列 ${cursorCol.value}`)

const lines = computed(() => s.content.split('\n'))
const lineNumbers = computed(() => lines.value.map((_, i) => i + 1))
const gutterWidth = computed(() => Math.max(2, String(lines.value.length).length) * 8 + 40 + 'px')

const highlighted = computed(() => highlightSource(s.content) + '\n')

const statText = computed(() => {
  const bytes = byteLength(s.content)
  const size = bytes < 1024 ? `${bytes} B` : bytes < 1024 * 1024 ? `${(bytes / 1024).toFixed(1)} KB` : `${(bytes / 1024 / 1024).toFixed(1)} MB`
  return `${lines.value.length} 行 · ${size}`
})

const showDelete = computed(() => s.activeKind === 'file')
const saveDisabled = computed(() => !s.dirty || s.busy === 'save')
const deleteDisabled = computed(() => !!s.busy || s.editorLoading)
const activeDisabled = computed(
  () =>
    s.activeKind === 'file' &&
    s.files.some((f) => f.name === s.active && f.enabled === false),
)

/* ------------------------------ 查找 / 替换 ------------------------------ */

const findOpen = ref(false)
const replaceOpen = ref(false)
const findText = ref('')
const replaceText = ref('')
const caseSensitive = ref(false)
const currentMatch = ref(-1)
const findInputRef = ref<InputInst | null>(null)

const matches = computed<number[]>(() => {
  const q = findText.value
  const content = s.content
  if (!q) return []
  const hay = caseSensitive.value ? content : content.toLowerCase()
  const needle = caseSensitive.value ? q : q.toLowerCase()
  const out: number[] = []
  if (!needle) return out
  let idx = hay.indexOf(needle)
  while (idx > -1) {
    out.push(idx)
    idx = hay.indexOf(needle, idx + Math.max(1, needle.length))
  }
  return out
})

const matchLabel = computed(() => {
  if (!findText.value) return ''
  const total = matches.value.length
  if (!total) return '0 / 0'
  return `${currentMatch.value >= 0 ? currentMatch.value + 1 : 1} / ${total}`
})

watch(
  () => [findText.value, caseSensitive.value, s.content],
  () => {
    currentMatch.value = -1
  },
)

function openFind(withReplace = false): void {
  findOpen.value = true
  if (withReplace) replaceOpen.value = true
  nextTick(() => {
    findInputRef.value?.focus()
    if (findInputRef.value) findInputRef.value.select()
  })
}

function closeFind(): void {
  findOpen.value = false
  replaceOpen.value = false
  currentMatch.value = -1
  nextTick(() => codeRef.value?.focus())
}

function selectRange(start: number, end: number): void {
  const ta = codeRef.value
  if (!ta) return
  ta.focus()
  ta.setSelectionRange(start, end)
  const before = ta.value.slice(0, start)
  const lineIdx = before.split('\n').length - 1
  const col = start - before.lastIndexOf('\n')
  const cs = getComputedStyle(ta)
  const lh = parseFloat(cs.lineHeight) || 22
  const padTop = parseFloat(cs.paddingTop) || 0
  const targetTop = lineIdx * lh + padTop - ta.clientHeight / 2 + lh / 2
  ta.scrollTop = Math.max(0, Math.min(targetTop, Math.max(0, ta.scrollHeight - ta.clientHeight)))
  const approxX = col * 8
  if (approxX < ta.scrollLeft || approxX > ta.scrollLeft + ta.clientWidth - 60) {
    ta.scrollLeft = Math.max(0, approxX - 80)
  }
  updateCursor()
  syncScroll()
}

function goMatch(dir: 1 | -1): void {
  const list = matches.value
  if (!list.length) {
    currentMatch.value = -1
    return
  }
  let idx = currentMatch.value
  if (idx < 0 || idx >= list.length) idx = dir > 0 ? 0 : list.length - 1
  else idx = (idx + dir + list.length) % list.length
  currentMatch.value = idx
  selectRange(list[idx], list[idx] + findText.value.length)
}

function replaceCurrent(): void {
  const q = findText.value
  if (!q) return
  const list = matches.value
  if (!list.length) return
  let idx = currentMatch.value
  if (idx < 0 || idx >= list.length) idx = 0
  const start = list[idx]
  const next =
    s.content.slice(0, start) + replaceText.value + s.content.slice(start + q.length)
  store.updateFromInput(next)
  const nextStart = start + replaceText.value.length
  currentMatch.value = -1
  nextTick(() => {
    const list2 = matches.value
    if (!list2.length) {
      codeRef.value?.focus()
      return
    }
    let idx2 = list2.findIndex((pos) => pos >= nextStart)
    if (idx2 === -1) idx2 = 0
    currentMatch.value = idx2
    selectRange(list2[idx2], list2[idx2] + q.length)
  })
}

function replaceAll(): void {
  const q = findText.value
  if (!q) return
  const count = matches.value.length
  if (!count) {
    store.toast('没有可替换的匹配项', 'error')
    return
  }
  const escaped = q.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  const re = new RegExp(escaped, caseSensitive.value ? 'g' : 'gi')
  const next = s.content.replace(re, () => replaceText.value)
  store.updateFromInput(next)
  currentMatch.value = -1
  nextTick(() => {
    store.toast(`已替换 ${count} 处`, 'success')
    codeRef.value?.focus()
    syncScroll()
  })
}

/* ------------------------------ 跳转行 ------------------------------ */

const gotoOpen = ref(false)
const gotoInput = ref('')
const gotoInputRef = ref<InputInst | null>(null)

function openGoto(): void {
  gotoOpen.value = true
  gotoInput.value = String(cursorLine.value + 1)
  nextTick(() => {
    gotoInputRef.value?.focus()
    gotoInputRef.value?.select()
  })
}

function doGoto(): void {
  const n = parseInt(gotoInput.value, 10)
  gotoOpen.value = false
  if (!isFinite(n)) {
    codeRef.value?.focus()
    return
  }
  const arr = s.content.split('\n')
  const idx = Math.max(0, Math.min(arr.length - 1, n - 1))
  let pos = 0
  for (let i = 0; i < idx; i++) pos += arr[i].length + 1
  selectRange(pos, pos)
}

function cancelGoto(): void {
  gotoOpen.value = false
  nextTick(() => codeRef.value?.focus())
}

/** 保存/校验失败后定位到出错行并选中整行 */
function jumpToErrorLine(line: number): void {
  const arr = s.content.split('\n')
  const idx = Math.max(0, Math.min(arr.length - 1, line - 1))
  let pos = 0
  for (let i = 0; i < idx; i++) pos += arr[i].length + 1
  nextTick(() => {
    selectRange(pos, pos + arr[idx].length)
  })
}

/* ------------------------------ 滚动 / 光标 ------------------------------ */

function syncScroll(): void {
  const ta = codeRef.value
  if (!ta) return
  if (highlightRef.value) {
    highlightRef.value.scrollTop = ta.scrollTop
    highlightRef.value.scrollLeft = ta.scrollLeft
  }
  if (gutterInnerRef.value) {
    gutterInnerRef.value.style.transform = `translateY(${-ta.scrollTop}px)`
  }
}

function updateCursor(): void {
  const ta = codeRef.value
  if (!ta) return
  const pos = ta.selectionStart || 0
  const before = ta.value.slice(0, pos)
  const line = before.split('\n').length - 1
  const col = pos - before.lastIndexOf('\n')
  cursorLine.value = line
  cursorCol.value = col
}

function onInput(event: Event): void {
  store.updateFromInput((event.target as HTMLTextAreaElement).value)
  updateCursor()
}

function insertText(text: string): void {
  const ta = codeRef.value
  if (!ta) return
  const start = ta.selectionStart
  const end = ta.selectionEnd
  const value = ta.value.slice(0, start) + text + ta.value.slice(end)
  store.updateFromInput(value)
  nextTick(() => {
    ta.selectionStart = ta.selectionEnd = start + text.length
    updateCursor()
  })
}

function onKeydown(event: KeyboardEvent): void {
  const meta = event.ctrlKey || event.metaKey

  if (meta && (event.key === 'f' || event.key === 'F')) {
    event.preventDefault()
    openFind(false)
    return
  }
  if (meta && (event.key === 'h' || event.key === 'H')) {
    event.preventDefault()
    openFind(true)
    return
  }
  if (meta && (event.key === 'g' || event.key === 'G')) {
    event.preventDefault()
    openGoto()
    return
  }
  if (event.key === 'Escape') {
    if (findOpen.value) {
      event.preventDefault()
      closeFind()
      return
    }
    if (gotoOpen.value) {
      event.preventDefault()
      cancelGoto()
      return
    }
  }

  if (meta && (event.key === 's' || event.key === 'S')) {
    event.preventDefault()
    void store.saveFile()
    return
  }

  if (event.key === 'Tab') {
    event.preventDefault()
    insertText('    ')
    return
  }

  if (event.key === 'Enter') {
    const ta = codeRef.value
    if (!ta || ta.selectionStart !== ta.selectionEnd) return
    const before = ta.value.slice(0, ta.selectionStart)
    const lineStart = before.lastIndexOf('\n') + 1
    const indentMatch = before.slice(lineStart).match(/^[ \t]*/)
    const indent = indentMatch ? indentMatch[0] : ''
    if (indent) {
      event.preventDefault()
      insertText('\n' + indent)
    }
  }
}

function resetViewAndFocus(): void {
  const ta = codeRef.value
  if (!ta) return
  findOpen.value = false
  replaceOpen.value = false
  gotoOpen.value = false
  currentMatch.value = -1
  if (window.matchMedia && window.matchMedia('(min-width: 881px)').matches) {
    ta.focus()
    ta.setSelectionRange(0, 0)
    updateCursor()
  } else {
    cursorLine.value = 0
    cursorCol.value = 1
  }
  // 放在焦点/选区设置之后，避免浏览器按旧光标位置把滚动条拉回去
  ta.scrollTop = 0
  ta.scrollLeft = 0
  syncScroll()
}

let stopWatch: (() => void) | null = null

onMounted(() => {
  stopWatch = watch(
    () => store.currentLoadToken(),
    () => {
      nextTick(() => {
        if (!s.editorLoading) resetViewAndFocus()
      })
    },
  )
})

onBeforeUnmount(() => {
  stopWatch?.()
})

watch(
  () => s.content,
  () => {
    nextTick(syncScroll)
  },
)

watch(
  () => s.errorSeq,
  () => {
    if (s.errorLine) jumpToErrorLine(s.errorLine)
  },
)
</script>

<template>
  <div class="editor" v-show="!!s.active">
    <div class="editor-head">
      <div class="file-title">
        <span class="file-title-text" :title="s.active || ''">{{ s.active || '—' }}</span>
        <span v-if="activeDisabled" class="disabled-tag">已禁用</span>
        <span v-if="s.dirty" class="dirty">未保存</span>
      </div>
      <div class="editor-actions">
        <NButton
          v-if="s.active && s.activeKind !== 'draft'"
          quaternary
          size="small"
          :disabled="!!s.busy || s.editorLoading"
          title="查看历史版本并回滚"
          @click="store.openHistoryModal()"
        >
          <template #icon>
            <NIcon><HistoryIcon /></NIcon>
          </template>
          历史
        </NButton>
        <NButton
          v-if="showDelete"
          quaternary
          type="error"
          size="small"
          :loading="s.busy === 'delete'"
          :disabled="deleteDisabled"
          title="删除此配置文件"
          @click="store.deleteFile()"
        >
          <template #icon>
            <NIcon><TrashIcon /></NIcon>
          </template>
          删除
        </NButton>
        <NButton
          type="primary"
          size="small"
          :loading="s.busy === 'save'"
          :disabled="saveDisabled"
          @click="store.saveFile()"
        >
          <template #icon>
            <NIcon><SaveIcon /></NIcon>
          </template>
          保存
        </NButton>
      </div>
    </div>

    <div v-if="findOpen" class="editor-find" @keydown.stop>
      <div class="find-row">
        <NInput
          ref="findInputRef"
          v-model:value="findText"
          size="tiny"
          placeholder="查找…"
          class="find-input"
          @keydown.enter.prevent="goMatch(1)"
          @keydown.esc.prevent="closeFind"
        />
        <span class="find-count">{{ matchLabel }}</span>
        <NButton size="tiny" quaternary @click="goMatch(-1)">上一个</NButton>
        <NButton size="tiny" quaternary @click="goMatch(1)">下一个</NButton>
        <NButton
          size="tiny"
          :type="caseSensitive ? 'primary' : 'default'"
          secondary
          title="区分大小写"
          @click="caseSensitive = !caseSensitive"
        >
          Aa
        </NButton>
        <NButton size="tiny" quaternary @click="replaceOpen = !replaceOpen">替换</NButton>
        <NButton size="tiny" quaternary @click="closeFind">关闭</NButton>
      </div>
      <div v-if="replaceOpen" class="find-row">
        <NInput
          v-model:value="replaceText"
          size="tiny"
          placeholder="替换为…"
          class="find-input"
          @keydown.enter.prevent="replaceCurrent"
          @keydown.esc.prevent="closeFind"
        />
        <NButton size="tiny" secondary @click="replaceCurrent">替换</NButton>
        <NButton size="tiny" secondary @click="replaceAll">全部替换</NButton>
      </div>
    </div>

    <div class="editor-body">
      <div class="gutter" :style="{ width: gutterWidth }" aria-hidden="true">
        <div ref="gutterInnerRef" class="gutter-inner">
          <span
            v-for="n in lineNumbers"
            :key="n"
            :class="{ 'is-active': n - 1 === cursorLine, 'is-error': s.errorLine === n }"
          >{{ n }}</span>
        </div>
      </div>
      <div class="code-area">
        <pre ref="highlightRef" class="code-highlight" aria-hidden="true" v-html="highlighted"></pre>
        <textarea
          ref="codeRef"
          class="code-input"
          :value="s.content"
          wrap="off"
          spellcheck="false"
          autocapitalize="off"
          autocomplete="off"
          autocorrect="off"
          aria-label="配置文件内容"
          @input="onInput"
          @scroll="syncScroll"
          @click="updateCursor"
          @keyup="updateCursor"
          @select="updateCursor"
          @keydown="onKeydown"
        ></textarea>
      </div>
      <div v-if="s.editorLoading" class="editor-loading">
        <NSpin size="small" stroke="#7fe0b0" />
        <span>载入配置…</span>
      </div>
    </div>

    <div class="editor-foot">
      <span v-if="!gotoOpen" class="editor-cursor" title="点击或 Ctrl+G 跳转到指定行" @click="openGoto">
        {{ cursorText }}
      </span>
      <span v-else class="editor-goto">
        <span>跳转到行</span>
        <NInput
          ref="gotoInputRef"
          v-model:value="gotoInput"
          class="goto-input"
          size="tiny"
          @keydown.enter.prevent="doGoto"
          @keydown.esc.prevent="cancelGoto"
          @focusout="cancelGoto"
        />
      </span>
      <span>{{ statText }}</span>
      <span class="hint"><kbd>Ctrl</kbd><kbd>S</kbd> 保存</span>
    </div>
  </div>

  <div v-if="!s.active" class="empty">
    <div class="empty-art" aria-hidden="true">
      <span class="ea-prompt">conf.d</span>
      <span class="ea-sigil">❯</span>
      <span class="ea-cmd">open &lt;config&gt;</span>
      <span class="ea-caret"></span>
    </div>
    <h2>还没有打开配置文件</h2>
    <p>从左侧列表选择一个 .conf 文件进行编辑，或新建一个站点配置。</p>
    <NButton secondary type="primary" @click="store.createFile()">
      <template #icon>
        <NIcon><PlusIcon /></NIcon>
      </template>
      新建配置
    </NButton>
  </div>
</template>
