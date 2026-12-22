<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { clientNoticeApi, type ClientNoticeView } from '@cs/api-sdk'
import { dateLocale, t } from '../utils/i18n'

const list = ref<ClientNoticeView[]>([])
const unread = ref(0)
const loading = ref(false)
const expanded = ref<string | null>(null)
const pager = reactive({ page: 1, pageSize: 10, total: 0 })
// 内容实际溢出（折叠后仍有更多内容）的通知才显示展开/收起。
const overflowIds = ref<string[]>([])
const bodies = new Map<string, HTMLElement>()

function setBodyRef(id: string, el: unknown) {
  if (el instanceof HTMLElement) bodies.set(id, el)
  else bodies.delete(id)
}

async function measureOverflow() {
  await nextTick()
  const ids: string[] = []
  bodies.forEach((el, id) => {
    if (el.scrollHeight - el.clientHeight > 1) ids.push(id)
  })
  overflowIds.value = ids
}

function canExpand(item: ClientNoticeView) {
  return expanded.value === item.id || overflowIds.value.includes(item.id)
}

const kindLabels: Record<string, string> = {
  notice: 'notices.kindNotice',
  activity: 'notices.kindActivity',
  system: 'notices.kindSystem',
}

function kindLabel(kind: string) {
  const key = kindLabels[kind]
  return key ? t(key) : t('notices.kindNotice')
}

function formatTime(value?: string | null) {
  if (!value) return ''
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  return date.toLocaleString(dateLocale(), { hour12: false })
}

async function load() {
  loading.value = true
  try {
    const res = await clientNoticeApi.list({ page: pager.page, pageSize: pager.pageSize })
    list.value = res.list
    unread.value = res.unreadCount
    pager.total = res.total
    await measureOverflow()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('notices.msgLoadFail'))
  } finally {
    loading.value = false
  }
}

async function toggle(item: ClientNoticeView) {
  expanded.value = expanded.value === item.id ? null : item.id
  if (!item.read && expanded.value === item.id) {
    try {
      const res = await clientNoticeApi.read(item.id)
      item.read = true
      unread.value = res.unreadCount
    } catch {
      // 已读回执失败不阻断阅请
    }
  }
}

async function readAll() {
  if (!unread.value) return
  try {
    await clientNoticeApi.readAll()
    list.value.forEach((item) => {
      item.read = true
    })
    unread.value = 0
    ElMessage.success(t('notices.msgReadAll'))
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : t('notices.msgFail'))
  }
}

function changePage(page: number) {
  pager.page = page
  load()
}

onMounted(() => {
  load()
  window.addEventListener('resize', measureOverflow)
})
onUnmounted(() => window.removeEventListener('resize', measureOverflow))
</script>

<template>
  <div>
    <section class="head">
      <div>
        <h2 class="page-title">{{ t('notices.title') }}</h2>
        <p class="page-sub">{{ t('notices.subtitle') }}</p>
      </div>
      <div class="head-actions">
        <el-tag v-if="unread" type="danger" effect="dark" round>{{ t('notices.unreadCount').replace('{n}', String(unread)) }}</el-tag>
        <el-button :disabled="!unread" @click="readAll">{{ t('notices.readAll') }}</el-button>
      </div>
    </section>

    <div v-loading="loading" class="list">
      <article
        v-for="item in list"
        :key="item.id"
        class="card notice"
        :class="{ unread: !item.read }"
        @click="toggle(item)"
      >
        <div class="notice-head">
          <span v-if="!item.read" class="dot" />
          <el-tag size="small" effect="plain">{{ kindLabel(item.kind) }}</el-tag>
          <el-tag v-if="item.pinned" size="small" type="warning" effect="plain">{{ t('notices.pinned') }}</el-tag>
          <el-tag v-if="item.level === 'warning'" size="small" type="danger" effect="plain">{{ t('notices.important') }}</el-tag>
          <strong class="notice-title">{{ item.title }}</strong>
          <span class="time">{{ formatTime(item.publishedAt) }}</span>
        </div>
        <p :ref="(el: any) => setBodyRef(item.id, el)" class="notice-body" :class="{ collapsed: expanded !== item.id }">
          {{ item.content || t('notices.noContent') }}
        </p>
        <div class="notice-foot">
          <span v-if="canExpand(item)">{{ expanded === item.id ? t('notices.collapse') : t('notices.expand') }}</span>
          <span v-if="item.read" class="read-flag">{{ t('notices.read') }}</span>
        </div>
      </article>

      <el-empty v-if="!loading && !list.length" :description="t('notices.empty')" :image-size="90" />
    </div>

    <div v-if="pager.total > pager.pageSize" class="pager">
      <el-pagination
        layout="prev, pager, next"
        background
        :current-page="pager.page"
        :page-size="pager.pageSize"
        :total="pager.total"
        @current-change="changePage"
      />
    </div>
  </div>
</template>

<style scoped>
.head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  margin-bottom: 16px;
}

.head-actions {
  display: flex;
  align-items: center;
  gap: 10px;
}

.list {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-height: 200px;
}

.notice {
  padding: 16px 18px;
  cursor: pointer;
  transition: box-shadow 0.2s ease;
}

.notice:hover {
  box-shadow: 0 8px 22px rgba(20, 40, 80, 0.08);
}

.notice.unread {
  border-left: 3px solid var(--site-brand);
}

.notice-head {
  display: flex;
  align-items: center;
  gap: 8px;
}

.dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #f56c6c;
  flex-shrink: 0;
}

.notice-title {
  flex: 1;
  font-size: 14.5px;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.time {
  font-size: 12px;
  color: var(--site-muted);
  flex-shrink: 0;
}

.notice-body {
  margin: 10px 0 6px;
  font-size: 13px;
  line-height: 1.7;
  color: var(--site-muted);
  white-space: pre-wrap;
  word-break: break-word;
}

.notice-body.collapsed {
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.notice-foot {
  display: flex;
  justify-content: space-between;
  font-size: 12px;
  color: var(--site-muted);
}

.read-flag {
  color: #67c23a;
}

.pager {
  display: flex;
  justify-content: center;
  margin-top: 20px;
}
</style>
