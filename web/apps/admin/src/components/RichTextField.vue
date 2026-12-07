<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'

const props = defineProps<{ modelValue: string }>()
const emit = defineEmits<{ 'update:modelValue': [value: string] }>()

const editor = ref<HTMLElement | null>(null)
let lastHtml = ''

function sync() {
  if (!editor.value) return
  const html = editor.value.innerHTML
  if (html === lastHtml) return
  lastHtml = html
  emit('update:modelValue', html === '<br>' ? '' : html)
}

onMounted(() => {
  if (!editor.value) return
  editor.value.innerHTML = props.modelValue || ''
  lastHtml = editor.value.innerHTML
})

// 外部值变化时同步（例如切换组件），编辑中不打断光标。
watch(
  () => props.modelValue,
  (value) => {
    if (!editor.value || document.activeElement === editor.value) return
    if ((value || '') !== editor.value.innerHTML) {
      editor.value.innerHTML = value || ''
      lastHtml = editor.value.innerHTML
    }
  },
)

function exec(command: string, value?: string) {
  editor.value?.focus()
  document.execCommand(command, false, value)
  sync()
}

function addLink() {
  const url = window.prompt('请输入链接地址', 'https://')
  if (url) exec('createLink', url)
}
</script>

<template>
  <div class="rich-field">
    <div class="rich-field__toolbar">
      <button type="button" title="加粗" @mousedown.prevent @click="exec('bold')"><strong>B</strong></button>
      <button type="button" title="斜体" @mousedown.prevent @click="exec('italic')"><em>I</em></button>
      <button type="button" title="下划线" @mousedown.prevent @click="exec('underline')"><u>U</u></button>
      <button type="button" title="删除线" @mousedown.prevent @click="exec('strikeThrough')"><s>S</s></button>
      <span class="rich-field__split" />
      <button type="button" title="大标题" @mousedown.prevent @click="exec('formatBlock', 'h2')">H2</button>
      <button type="button" title="小标题" @mousedown.prevent @click="exec('formatBlock', 'h3')">H3</button>
      <button type="button" title="正文" @mousedown.prevent @click="exec('formatBlock', 'p')">正文</button>
      <span class="rich-field__split" />
      <button type="button" title="无序列表" @mousedown.prevent @click="exec('insertUnorderedList')">• 列表</button>
      <button type="button" title="有序列表" @mousedown.prevent @click="exec('insertOrderedList')">1. 列表</button>
      <button type="button" title="插入链接" @mousedown.prevent @click="addLink">链接</button>
      <button type="button" title="清除格式" @mousedown.prevent @click="exec('removeFormat')">清除</button>
    </div>
    <div
      ref="editor"
      class="rich-field__editor"
      contenteditable="true"
      data-placeholder="请输入富文本内容"
      @input="sync"
      @blur="sync"
    />
  </div>
</template>

<style scoped>
.rich-field {
  width: 100%;
  border: 1px solid var(--el-border-color);
  border-radius: 6px;
  overflow: hidden;
}

.rich-field__toolbar {
  display: flex;
  flex-wrap: wrap;
  gap: 2px;
  padding: 6px;
  border-bottom: 1px solid var(--el-border-color-lighter);
  background: var(--el-fill-color-lighter);
}

.rich-field__toolbar button {
  padding: 2px 8px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--el-text-color-regular);
  font-size: 12px;
  line-height: 20px;
  cursor: pointer;
}

.rich-field__toolbar button:hover {
  background: var(--el-fill-color);
  color: var(--el-color-primary);
}

.rich-field__split {
  width: 1px;
  margin: 2px 4px;
  background: var(--el-border-color);
}

.rich-field__editor {
  min-height: 150px;
  max-height: 320px;
  padding: 10px 12px;
  overflow-y: auto;
  font-size: 13px;
  line-height: 1.7;
  outline: none;
}

.rich-field__editor:empty::before {
  content: attr(data-placeholder);
  color: var(--el-text-color-placeholder);
}

.rich-field__editor :deep(h2) {
  margin: 10px 0 6px;
  font-size: 18px;
}

.rich-field__editor :deep(h3) {
  margin: 8px 0 4px;
  font-size: 15px;
}

.rich-field__editor :deep(p) {
  margin: 0 0 6px;
}

.rich-field__editor :deep(ul),
.rich-field__editor :deep(ol) {
  margin: 6px 0;
  padding-left: 20px;
}

.rich-field__editor :deep(a) {
  color: var(--el-color-primary);
  text-decoration: underline;
}
</style>
