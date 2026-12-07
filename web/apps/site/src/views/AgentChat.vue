<script setup lang="ts">
import { nextTick, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { clientAgentApi, type ClientAgent } from '@cs/api-sdk'
import { t } from '../utils/i18n'

interface ChatMessage {
  role: 'user' | 'assistant'
  content: string
  error?: boolean
}

const route = useRoute()
const router = useRouter()
const agent = ref<ClientAgent | null>(null)
const messages = ref<ChatMessage[]>([])
const input = ref('')
const sending = ref(false)
const loading = ref(false)
const listEl = ref<HTMLElement | null>(null)

async function scrollToEnd() {
  await nextTick()
  if (listEl.value) listEl.value.scrollTop = listEl.value.scrollHeight
}

async function load() {
  loading.value = true
  try {
    agent.value = await clientAgentApi.get(String(route.params.id))
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('agentChat.msgLoadFail'))
    router.replace('/agents')
  } finally {
    loading.value = false
  }
}

async function send() {
  const text = input.value.trim()
  if (!text || sending.value || !agent.value) return
  input.value = ''
  messages.value.push({ role: 'user', content: text })
  const assistant: ChatMessage = { role: 'assistant', content: '' }
  messages.value.push(assistant)
  sending.value = true
  await scrollToEnd()
  try {
    const run = await clientAgentApi.run(agent.value.id, text)
    if (run.status === 'failed') {
      assistant.content = run.output || run.errorMsg || t('agentChat.msgRunFail')
      assistant.error = true
    } else if (run.status === 'waiting_approval') {
      assistant.content = run.output || t('agentChat.msgWaitingApproval')
    } else {
      assistant.content = run.output || t('agentChat.msgNoOutput')
    }
  } catch (err) {
    assistant.content = err instanceof Error ? err.message : t('agentChat.msgRunFail')
    assistant.error = true
  } finally {
    sending.value = false
    await scrollToEnd()
  }
}

function reset() {
  if (sending.value) return
  messages.value = []
  input.value = ''
}

onMounted(load)
</script>

<template>
  <div v-loading="loading" class="agent-layout">
    <section class="card agent">
      <header>
        <div class="agent-head">
          <el-button text @click="router.push('/agents')">{{ t('agentChat.back') }}</el-button>
          <div>
            <h2>{{ agent?.name || t('agentChat.fallbackName') }}</h2>
            <p>{{ agent?.description || t('agentChat.fallbackDesc') }}</p>
          </div>
        </div>
        <div class="agent-actions">
          <el-tag v-if="agent" size="small" effect="plain">
            {{ agent.kind === 'workflow' ? t('agentChat.kindWorkflow') : t('agentChat.kindChat') }}
          </el-tag>
          <el-button text :disabled="sending || !messages.length" @click="reset">{{ t('agentChat.clear') }}</el-button>
        </div>
      </header>

      <div ref="listEl" class="messages">
        <div v-if="!messages.length" class="welcome">
          <h3>{{ agent ? t('agentChat.startWith').replace('{name}', agent.name) : t('agentChat.preparing') }}</h3>
          <p>{{ t('agentChat.welcomeHint') }}</p>
        </div>
        <div v-for="(msg, idx) in messages" :key="idx" class="msg" :class="msg.role">
          <div class="bubble" :class="{ error: msg.error }">
            {{ msg.content || (sending && idx === messages.length - 1 ? t('agentChat.thinking') : '') }}
          </div>
        </div>
      </div>

      <div class="composer">
        <el-input
          v-model="input"
          type="textarea"
          :rows="3"
          resize="none"
          :placeholder="t('agentChat.inputPlaceholder')"
          :disabled="!agent"
          @keydown.enter.exact.prevent="send"
        />
        <div class="composer-actions">
          <span v-if="sending" class="hint">{{ t('agentChat.busy') }}</span>
          <el-button type="primary" :disabled="!input.trim() || sending || !agent" @click="send">{{ t('agentChat.send') }}</el-button>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.agent-layout {
  display: flex;
  height: calc(100vh - 190px);
  min-height: 560px;
}

.agent {
  flex: 1;
  display: flex;
  flex-direction: column;
  padding: 0;
  overflow: hidden;
}

.agent header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 12px;
  padding: 14px 20px;
  border-bottom: 1px solid var(--site-line);
}

.agent-head {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  min-width: 0;
}

.agent-head h2 {
  margin: 0;
  font-size: 16px;
}

.agent-head p {
  margin: 4px 0 0;
  font-size: 12px;
  color: var(--site-muted);
}

.agent-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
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

.bubble.error {
  border-color: #f3b4b4;
  color: #c0392b;
}

.msg.user .bubble {
  background: var(--site-brand);
  border-color: var(--site-brand);
  color: #fff;
}

.composer {
  padding: 14px 16px 16px;
  border-top: 1px solid var(--site-line);
  background: var(--site-surface);
}

.composer-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 12px;
  margin-top: 10px;
}

.hint {
  font-size: 12px;
  color: var(--site-muted);
}

@media (max-width: 900px) {
  .agent-layout {
    height: auto;
  }

  .agent {
    min-height: 560px;
  }
}
</style>
