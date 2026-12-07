<script setup lang="ts">
// 装修可覆盖标题与副标题：留空时沿用应用默认文案。
defineProps<{ title?: string; subtitle?: string }>()
import { nextTick, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import { clientAiApi, clientChatStream, clientUserApi, type AIConversation } from '@cs/api-sdk'
import { t } from '../i18n'
import { readAsDataUrl } from '../utils/media'
import ModelSelect from './ModelSelect.vue'

const route = useRoute()

const conversations = ref<AIConversation[]>([])
const conversationId = ref('')
const messages = ref<{ role: string; content: string; reasoning?: string; images?: string[] }[]>([])
const input = ref('')
const sending = ref(false)
const loading = ref(false)
const model = ref('')
const listEl = ref<HTMLElement | null>(null)
let controller: AbortController | null = null

// 对话附件：图片随消息提交给视觉模型，文本类文件拼接为参考内容。
interface ChatAttachment {
  id: string
  kind: 'image' | 'text'
  name: string
  dataUrl?: string
  content?: string
}
const attachments = ref<ChatAttachment[]>([])
const fileInput = ref<HTMLInputElement | null>(null)
const MAX_IMAGE_BYTES = 5 * 1024 * 1024
const MAX_TEXT_BYTES = 5 * 1024 * 1024
const MAX_TEXT_CHARS = 4000
const MAX_IMAGES = 4
const ATTACH_ACCEPT = 'image/*,.txt,.md,.markdown,.csv,.json,.log,.yml,.yaml,.xml,.html'

function pickAttachment() {
  fileInput.value?.click()
}

async function onAttachChange(event: Event) {
  const target = event.target as HTMLInputElement
  const files = Array.from(target.files || [])
  target.value = ''
  for (const file of files) {
    if (/^image\//i.test(file.type)) {
      if (attachments.value.filter((item) => item.kind === 'image').length >= MAX_IMAGES) {
        ElMessage.warning(t('ai.attachImageLimit').replace('{n}', String(MAX_IMAGES)))
        continue
      }
      if (file.size > MAX_IMAGE_BYTES) {
        ElMessage.warning(t('ai.attachTooLarge'))
        continue
      }
      attachments.value.push({
        id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
        kind: 'image',
        name: file.name,
        dataUrl: await readAsDataUrl(file),
      })
      continue
    }
    const isText =
      /^text\//i.test(file.type) || /\.(txt|md|markdown|csv|json|log|yml|yaml|xml|html)$/i.test(file.name)
    if (!isText) {
      ElMessage.warning(t('ai.attachUnsupported'))
      continue
    }
    if (file.size > MAX_TEXT_BYTES) {
      ElMessage.warning(t('ai.attachTooLarge'))
      continue
    }
    const content = await file.text()
    if (!content.trim()) {
      ElMessage.warning(t('ai.attachEmpty'))
      continue
    }
    if (content.length > MAX_TEXT_CHARS) {
      ElMessage.info(t('ai.attachTruncated').replace('{n}', String(MAX_TEXT_CHARS)))
    }
    attachments.value.push({
      id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
      kind: 'text',
      name: file.name,
      content,
    })
  }
}

function removeAttachment(index: number) {
  attachments.value.splice(index, 1)
}

// 文本附件正文随消息提交，超出上限时截取，避免请求过大。
function promptWithAttachments(text: string): string {
  const files = attachments.value.filter((item) => item.kind === 'text')
  if (!files.length) return text
  const body = files
    .map((file) => `${t('ai.attachRef')}${file.name}\n${(file.content || '').slice(0, MAX_TEXT_CHARS)}`)
    .join('\n\n')
  return `${text}\n\n${body}`.trim()
}

// 模型选择值 providerKey::model 拆成后端入参。
function modelParams(): { providerKey?: string; model?: string } {
  const [providerKey, key] = model.value.split('::')
  return providerKey && key ? { providerKey, model: key } : {}
}

async function loadConversations() {
  try {
    const res = await clientAiApi.conversations({ page: 1, pageSize: 50 })
    conversations.value = res.list
  } catch {
    conversations.value = []
  }
}

async function openConversation(item: AIConversation) {
  conversationId.value = item.id
  loading.value = true
  try {
    const res = await clientAiApi.messages(item.id, { page: 1, pageSize: 100 })
    messages.value = res.list
      .filter((msg) => msg.role === 'user' || msg.role === 'assistant')
      .map((msg) => ({ role: msg.role, content: msg.content, reasoning: msg.reasoning || '' }))
    await scrollToEnd()
  } finally {
    loading.value = false
  }
}

function newChat() {
  conversationId.value = ''
  messages.value = []
}

async function scrollToEnd() {
  await nextTick()
  if (listEl.value) listEl.value.scrollTop = listEl.value.scrollHeight
}

async function send() {
  const text = input.value.trim()
  const images = attachments.value.filter((item) => item.kind === 'image').map((item) => item.dataUrl || '').filter(Boolean)
  if ((!text && !images.length && !attachments.value.length) || sending.value) return
  const content = promptWithAttachments(text)
  input.value = ''
  attachments.value = []
  messages.value.push({ role: 'user', content, ...(images.length ? { images } : {}) })
  messages.value.push({ role: 'assistant', content: '' })
  const replyIndex = messages.value.length - 1
  const assistant = messages.value[replyIndex]
  sending.value = true
  controller = new AbortController()
  await scrollToEnd()

  try {
    await clientChatStream(
      {
        conversationId: conversationId.value || undefined,
        messages: messages.value
          .slice(0, -1)
          .filter((msg) => msg.content || msg.images?.length)
          .map((msg) => ({
            role: msg.role,
            content: msg.content,
            ...(msg.images?.length ? { images: msg.images } : {}),
          })),
        ...modelParams(),
      },
      {
        onStart: (data) => {
          conversationId.value = data.conversationId
        },
        onDelta: (delta) => {
          // 按索引取当前回复，保证流式增量立即触发视图更新。
          const target = messages.value[replyIndex]
          if (!target) return
          target.content += delta
          scrollToEnd()
        },
        onReasoning: (delta) => {
          // 推理模型的思考过程先于正文返回，实时展示避免看起来没有响应。
          const target = messages.value[replyIndex]
          if (!target) return
          target.reasoning = (target.reasoning || '') + delta
          scrollToEnd()
        },
        onDone: () => {
          loadConversations()
        },
      },
      controller.signal,
    )
  } catch (err) {
    if ((err as Error).name === 'AbortError') {
      if (!assistant.content) assistant.content = t('chat.stopped')
    } else {
      assistant.content = assistant.content || t('chat.failPlaceholder')
      ElMessage.error(err instanceof Error ? err.message : t('chat.msgFail'))
    }
  } finally {
    sending.value = false
    controller = null
    await loadConversations()
  }
}

function stop() {
  controller?.abort()
}

// 复制 AI 回复正文。
async function copyMessage(msg: { content: string }) {
  try {
    await navigator.clipboard.writeText(msg.content)
    ElMessage.success(t('chat.msgCopied'))
  } catch {
    ElMessage.warning(t('chat.copyFail'))
  }
}

// 举报原因：与资产详情页保持一致的快捷选项，选择「其他问题」时可补充描述。
const REPORT_REASONS = [
  { value: '内容不准确', labelKey: 'detail.reason1' },
  { value: '含有有害或违规内容', labelKey: 'detail.reason2' },
  { value: '侵犯隐私或版权', labelKey: 'detail.reason3' },
  { value: '其他问题', labelKey: 'detail.reason4' },
]
const reportVisible = ref(false)
const reportTarget = ref('')
const reportReason = ref('')
const reportOther = ref('')
const reportSubmitting = ref(false)

// 打开举报弹窗并重置上一次的选择。
function openReport(msg: { content: string }) {
  reportTarget.value = msg.content
  reportReason.value = ''
  reportOther.value = ''
  reportVisible.value = true
}

// 提交举报：必须选择原因，「其他问题」必须填写描述。
async function submitReport() {
  if (!reportReason.value) {
    ElMessage.warning(t('detail.reportRequired'))
    return
  }
  const other = reportOther.value.trim()
  if (reportReason.value === '其他问题' && !other) {
    ElMessage.warning(t('detail.reportOtherRequired'))
    return
  }
  const reason = reportReason.value === '其他问题' ? `其他问题：${other}` : reportReason.value
  reportSubmitting.value = true
  try {
    await clientUserApi.createFeedback({
      content: `[AI回复举报] 原因：${reason}\n---\n${reportTarget.value.slice(0, 1000)}`,
      page: route.fullPath,
    })
    reportVisible.value = false
    ElMessage.success(t('chat.reportDone'))
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('chat.reportFail'))
  } finally {
    reportSubmitting.value = false
  }
}

onMounted(async () => {
  // 装修 AI 创作区跳转时带入的提示词。
  const prompt = String(route.query.prompt || '').trim()
  if (prompt) input.value = prompt
  await loadConversations()
  if (conversations.value.length) {
    await openConversation(conversations.value[0])
  }
})
</script>

<template>
  <div class="chat-layout">
    <aside class="card side">
      <el-button type="primary" class="new-chat" @click="newChat">{{ t('chat.newChat') }}</el-button>
      <div class="conv-list">
        <button
          v-for="item in conversations"
          :key="item.id"
          :class="{ active: item.id === conversationId }"
          @click="openConversation(item)"
        >
          <span>{{ item.title || t('chat.untitled') }}</span>
          <small>{{ t('chat.messageCount').replace('{n}', String(item.messageCount)) }}</small>
        </button>
        <p v-if="!conversations.length" class="empty">{{ t('chat.empty') }}</p>
      </div>
    </aside>

    <section class="card chat">
      <header>
        <div>
          <h2>{{ title || t('chat.title') }}</h2>
          <p>{{ subtitle || t('chat.subtitle') }}</p>
        </div>
      </header>

      <div ref="listEl" v-loading="loading" class="messages">
        <div v-if="!messages.length" class="welcome">
          <h3>{{ t('chat.welcomeTitle') }}</h3>
          <p>{{ t('chat.welcomeSub') }}</p>
        </div>
        <div v-for="(msg, idx) in messages" :key="idx" class="msg" :class="msg.role">
          <div class="bubble">
            <div v-if="msg.images?.length" class="bubble-images">
              <img v-for="(src, i) in msg.images" :key="i" :src="src" alt="" />
            </div>
            <!-- 推理模型的思考过程：正文返回前实时展示，正文出现后默认收起。 -->
            <details v-if="msg.role === 'assistant' && msg.reasoning" class="bubble-reasoning" :open="!msg.content">
              <summary>{{ t('chat.reasoning') }}</summary>
              <p>{{ msg.reasoning }}</p>
            </details>
            <span v-if="msg.content || msg.role === 'assistant'">{{ msg.content || t('chat.thinking') }}</span>
            <!-- 复制 / 举报与 AI 免责声明放在回复卡片内同一行，声明居右。 -->
            <div v-if="msg.role === 'assistant' && msg.content" class="bubble-foot">
              <div class="bubble-actions">
                <button type="button" @click="copyMessage(msg)">{{ t('chat.copy') }}</button>
                <button type="button" @click="openReport(msg)">{{ t('chat.report') }}</button>
              </div>
              <small class="bubble-note">{{ t('ai.disclaimer') }}</small>
            </div>
          </div>
        </div>
      </div>

      <div class="composer">
        <div v-if="attachments.length" class="attach-list">
          <div v-for="(item, index) in attachments" :key="item.id" class="attach-item" :title="item.name">
            <img v-if="item.kind === 'image'" :src="item.dataUrl" alt="" />
            <span v-else class="attach-file">{{ item.name }}</span>
            <i class="attach-remove" @click="removeAttachment(index)">×</i>
          </div>
        </div>
        <el-input
          v-model="input"
          type="textarea"
          :rows="3"
          resize="none"
          :placeholder="t('chat.inputPlaceholder')"
          @keydown.enter.exact.prevent="send"
        />
        <input ref="fileInput" type="file" class="attach-input" :accept="ATTACH_ACCEPT" multiple @change="onAttachChange" />
        <div class="composer-actions">
          <div class="composer-tools">
            <el-button size="small" @click="pickAttachment">＋ {{ t('ai.attach') }}</el-button>
            <ModelSelect v-model="model" capability="chat" />
          </div>
          <el-button v-if="sending" @click="stop">{{ t('chat.stop') }}</el-button>
          <el-button
            type="primary"
            :disabled="(!input.trim() && !attachments.length) || sending"
            @click="send"
          >
            {{ t('chat.send') }}
          </el-button>
        </div>
      </div>
    </section>

    <!-- 举报弹窗：快捷选择原因，「其他问题」需要补充描述。 -->
    <el-dialog v-model="reportVisible" :title="t('chat.reportTitle')" width="420px" append-to-body>
      <el-radio-group v-model="reportReason" class="report-reasons">
        <el-radio v-for="reason in REPORT_REASONS" :key="reason.value" :value="reason.value">
          {{ t(reason.labelKey) }}
        </el-radio>
      </el-radio-group>
      <el-input
        v-if="reportReason === '其他问题'"
        v-model="reportOther"
        type="textarea"
        :rows="3"
        maxlength="200"
        show-word-limit
        :placeholder="t('detail.reportOtherPlaceholder')"
      />
      <template #footer>
        <el-button @click="reportVisible = false">{{ t('chat.reportCancel') }}</el-button>
        <el-button type="primary" :loading="reportSubmitting" @click="submitReport">
          {{ t('chat.reportSubmit') }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.chat-layout {
  display: grid;
  grid-template-columns: 250px minmax(0, 1fr);
  gap: 16px;
  height: calc(100vh - 190px);
  min-height: 560px;
}

.side {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 14px;
  overflow: hidden;
}

.new-chat {
  width: 100%;
}

.conv-list {
  flex: 1;
  overflow: auto;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.conv-list button {
  display: flex;
  flex-direction: column;
  gap: 3px;
  text-align: left;
  padding: 10px;
  border: 0;
  border-radius: 10px;
  background: transparent;
  cursor: pointer;
  color: #4b5a6d;
}

.conv-list button span {
  max-width: 100%;
  font-size: 13px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.conv-list button small {
  font-size: 11px;
  color: var(--site-muted);
}

.conv-list button:hover,
.conv-list button.active {
  background: #eef3ff;
  color: #1d4ed8;
}

.empty {
  font-size: 12px;
  color: var(--site-muted);
  text-align: center;
  margin-top: 24px;
}

.chat {
  display: flex;
  flex-direction: column;
  padding: 0;
  overflow: hidden;
}

.chat header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  padding: 16px 20px;
  border-bottom: 1px solid var(--site-line);
}

.chat header h2 {
  margin: 0;
  font-size: 16px;
}

.chat header p {
  margin: 4px 0 0;
  font-size: 12px;
  color: var(--site-muted);
}

/* AI 回复卡片内的操作行：复制 / 举报居左，免责声明居右。 */
.bubble-foot {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 16px;
  margin-top: 8px;
  padding-top: 8px;
  border-top: 1px dashed var(--site-line);
}

.bubble-actions {
  display: flex;
  flex: none;
  gap: 12px;
}

.bubble-actions button {
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--site-muted);
  font-size: 11.5px;
  cursor: pointer;
}

.bubble-actions button:hover {
  color: var(--site-brand);
}

.bubble-note {
  flex: 1;
  min-width: 0;
  font-size: 11px;
  line-height: 1.4;
  color: var(--site-muted);
  text-align: right;
  white-space: normal;
}

/* 思考过程：灰色小块，正文出现前展开，出现后自动收起。 */
.bubble-reasoning {
  margin-bottom: 8px;
  padding: 8px 10px;
  border-radius: 8px;
  background: var(--site-surface-soft);
  color: var(--site-muted);
  font-size: 12px;
  line-height: 1.6;
  white-space: normal;
}

.bubble-reasoning summary {
  cursor: pointer;
  font-weight: 600;
}

.bubble-reasoning p {
  margin: 6px 0 0;
  white-space: pre-wrap;
}

.report-reasons {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin-bottom: 12px;
}

.messages {
  flex: 1;
  overflow: auto;
  padding: 20px;
  display: flex;
  flex-direction: column;
  gap: 12px;
  background: var(--site-surface-soft);
}

.welcome {
  margin: auto;
  text-align: center;
  color: var(--site-muted);
}

.welcome h3 {
  margin: 0 0 6px;
  color: var(--site-ink);
}

.msg {
  display: flex;
}

.msg.user {
  justify-content: flex-end;
}

.msg.assistant {
  flex-direction: column;
  align-items: flex-start;
  gap: 4px;
}

.bubble {
  max-width: 76%;
  padding: 11px 14px;
  border-radius: 14px;
  background: var(--site-surface);
  border: 1px solid var(--site-line);
  font-size: 13.5px;
  line-height: 1.7;
  white-space: pre-wrap;
  word-break: break-word;
}

.msg.user .bubble {
  background: var(--site-brand);
  border-color: var(--site-brand);
  color: #fff;
}

.bubble-images {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: 8px;
}

.bubble-images img {
  width: 96px;
  height: 96px;
  object-fit: cover;
  border-radius: 8px;
}

.composer {
  padding: 14px 16px 16px;
  border-top: 1px solid var(--site-line);
  background: var(--site-surface);
}

.attach-input {
  display: none;
}

.attach-list {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 10px;
}

.attach-item {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: center;
  width: 64px;
  height: 64px;
  border-radius: 8px;
  overflow: hidden;
  background: var(--site-surface-soft);
  border: 1px solid var(--site-line);
}

.attach-item img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.attach-file {
  padding: 4px;
  font-size: 11px;
  line-height: 1.3;
  color: var(--site-muted);
  text-align: center;
  word-break: break-all;
}

.attach-remove {
  position: absolute;
  top: 2px;
  right: 2px;
  width: 16px;
  height: 16px;
  line-height: 16px;
  text-align: center;
  border-radius: 50%;
  background: rgba(0, 0, 0, 0.5);
  color: #fff;
  font-size: 11px;
  font-style: normal;
  cursor: pointer;
}

.composer-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 10px;
}

.composer-tools {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-right: auto;
}

/* 附件上传与模型选择同一行，模型选择收窄避免挤压发送按钮。 */
.composer-tools :deep(.app-model) {
  width: 190px;
}

@media (max-width: 900px) {
  .chat-layout {
    grid-template-columns: 1fr;
    height: auto;
  }

  .side {
    max-height: 200px;
  }

  .chat {
    min-height: 560px;
  }
}
</style>
