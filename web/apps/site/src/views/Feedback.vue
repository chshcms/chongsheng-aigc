<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { clientUserApi, type UserFeedback } from '@cs/api-sdk'
import { dateLocale, t } from '../utils/i18n'

// 在线反馈：提交问题与联系方式，并查看站点的处理与回复。
const content = ref('')
const contact = ref('')
const submitting = ref(false)
const loading = ref(false)
const list = ref<UserFeedback[]>([])

const STATUS: Record<string, { key: string; type: 'warning' | 'success' | 'info' }> = {
  open: { key: 'feedback.statusOpen', type: 'warning' },
  replied: { key: 'feedback.statusReplied', type: 'success' },
  closed: { key: 'feedback.statusClosed', type: 'info' },
}

function statusOf(value: string) {
  const item = STATUS[value]
  return item ? { label: t(item.key), type: item.type } : { label: value || t('feedback.defaultStatus'), type: 'info' as const }
}

function formatTime(value: string) {
  if (!value) return '-'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString(dateLocale(), { hour12: false })
}

async function load() {
  loading.value = true
  try {
    list.value = await clientUserApi.feedbacks()
  } finally {
    loading.value = false
  }
}

async function submit() {
  const text = content.value.trim()
  if (!text) {
    ElMessage.warning(t('feedback.msgContentRequired'))
    return
  }
  submitting.value = true
  try {
    await clientUserApi.createFeedback({ content: text, contact: contact.value.trim() })
    content.value = ''
    ElMessage.success(t('feedback.msgSuccess'))
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('feedback.msgFail'))
  } finally {
    submitting.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="feedback-page">
    <header class="page-head">
      <h1>{{ t('feedback.title') }}</h1>
      <p>{{ t('feedback.subtitle') }}</p>
    </header>

    <section class="card">
      <h2>{{ t('feedback.submitTitle') }}</h2>
      <el-input
        v-model="content"
        type="textarea"
        :rows="6"
        maxlength="500"
        show-word-limit
        :placeholder="t('feedback.contentPlaceholder')"
      />
      <div class="contact-row">
        <el-input v-model="contact" maxlength="64" :placeholder="t('feedback.contactPlaceholder')" />
        <el-button type="primary" :loading="submitting" @click="submit">{{ t('feedback.submit') }}</el-button>
      </div>
    </section>

    <section class="card">
      <h2>{{ t('feedback.mine') }}</h2>
      <div v-loading="loading" class="list">
        <el-empty v-if="!list.length && !loading" :description="t('feedback.empty')" />
        <article v-for="item in list" :key="item.id" class="item">
          <div class="item-head">
            <span class="time">{{ formatTime(item.createdAt) }}</span>
            <el-tag :type="statusOf(item.status).type" size="small">{{ statusOf(item.status).label }}</el-tag>
          </div>
          <p class="content">{{ item.content }}</p>
          <p v-if="item.contact" class="contact">{{ t('feedback.contactLabel').replace('{contact}', item.contact) }}</p>
          <div v-if="item.reply" class="reply">
            <strong>{{ t('feedback.siteReply') }}</strong>
            <p>{{ item.reply }}</p>
          </div>
        </article>
      </div>
    </section>
  </div>
</template>

<style scoped>
.feedback-page {
  width: 100%;
  max-width: 860px;
}

.page-head h1 {
  margin: 0;
  font-size: 24px;
  color: var(--site-ink, #0f172a);
}

.page-head p {
  margin: 8px 0 18px;
  font-size: 13px;
  color: var(--site-muted, #536174);
}

.card {
  padding: 20px 22px;
  margin-bottom: 14px;
  border-radius: 16px;
  background: var(--site-surface, #fff);
  border: 1px solid var(--site-line, #e5e9f2);
}

.card h2 {
  margin: 0 0 14px;
  font-size: 15px;
  color: var(--site-ink, #0f172a);
}

.contact-row {
  display: flex;
  gap: 10px;
  margin-top: 12px;
}

.list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.item {
  padding: 14px 16px;
  border-radius: 12px;
  border: 1px solid var(--site-line, #e5e9f2);
}

.item-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.item-head .time {
  font-size: 12px;
  color: var(--site-muted, #536174);
}

.item .content {
  margin: 8px 0 0;
  font-size: 13.5px;
  line-height: 1.7;
  color: var(--site-ink, #0f172a);
  white-space: pre-wrap;
}

.item .contact {
  margin: 6px 0 0;
  font-size: 12px;
  color: var(--site-muted, #536174);
}

.reply {
  margin-top: 10px;
  padding: 10px 12px;
  border-radius: 10px;
  font-size: 13px;
  background: var(--site-surface-soft, #f6f8fc);
}

.reply strong {
  font-size: 12px;
  color: var(--site-brand, #2f6bff);
}

.reply p {
  margin: 6px 0 0;
  line-height: 1.7;
  color: var(--site-ink, #0f172a);
  white-space: pre-wrap;
}

@media (max-width: 640px) {
  .contact-row {
    flex-direction: column;
  }
}
</style>
