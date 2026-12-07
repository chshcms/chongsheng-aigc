<script setup lang="ts">
import { computed, ref } from 'vue'
import { appApi } from '@cs/api-sdk'

const props = defineProps<{ modelValue: string; mode?: 'page' | 'modal' }>()
const emit = defineEmits<{
  'update:modelValue': [value: string]
  'update:mode': [value: 'page' | 'modal']
}>()

type LinkMode = 'internal' | 'external' | 'event'

const visible = ref(false)
const linkType = ref<LinkMode>('internal')
const internal = ref('')
const external = ref('')
const eventLink = ref('')
const linkMode = ref<'page' | 'modal'>('page')

// 站内页面按功能归类，便于在长列表中快速定位。
const PAGE_GROUPS = [
  {
    label: '首页',
    pages: [{ label: '首页', value: '/' }],
  },
  {
    label: 'AI 创作',
    pages: [
      { label: 'AI 对话', value: '/chat' },
      { label: '图片生成', value: '/image' },
      { label: '视频生成', value: '/video' },
      { label: '音乐生成', value: '/music' },
      { label: '语音合成', value: '/speech' },
    ],
  },
  {
    label: '内容',
    pages: [
      { label: '作品广场', value: '/works' },
      { label: '应用中心', value: '/apps' },
      { label: '智能体', value: '/agents' },
    ],
  },
  {
    label: '会员与资产',
    pages: [
      { label: '价格套餐', value: '/pricing' },
      { label: '会员中心', value: '/member' },
      { label: '积分充值', value: '/recharge' },
      { label: '我的订单', value: '/orders' },
      { label: '余额记录', value: '/ledger' },
      { label: '邀请有礼', value: '/invite' },
    ],
  },
  {
    label: '用户中心',
    pages: [
      { label: '登录', value: '/login' },
      { label: '注册', value: '/register' },
      { label: '忘记密码', value: '/forgot' },
      { label: '个人中心', value: '/profile' },
      { label: '任务记录', value: '/tasks' },
      { label: '我的资产', value: '/assets' },
      { label: '账号设置', value: '/settings' },
      { label: '消息通知', value: '/notifications' },
      { label: '在线反馈', value: '/feedback' },
    ],
  },
  {
    label: '帮助与协议',
    pages: [
      { label: '帮助中心', value: '/help' },
      { label: '联系我们', value: '/contact' },
      { label: '关于我们', value: '/about' },
      { label: '隐私政策', value: '/privacy' },
      { label: '服务协议', value: '/terms' },
    ],
  },
]

// 点击事件：不跳转，由站点执行对应交互，如切换语言、切换风格。
const EVENT_GROUPS = [
  {
    label: '通用交互',
    events: [
      { label: '切换语言', value: 'event:switch-language' },
      { label: '切换风格', value: 'event:switch-theme' },
      { label: '回到顶部', value: 'event:scroll-top' },
      { label: '分享页面', value: 'event:share' },
      { label: '打开客服', value: 'event:open-service' },
    ],
  },
  {
    label: '账号',
    events: [
      { label: '打开登录弹窗', value: 'event:open-login' },
      { label: '打开注册弹窗', value: 'event:open-register' },
      { label: '打开个人中心', value: 'event:open-profile' },
      { label: '退出登录', value: 'event:logout' },
    ],
  },
]

const pageLabelMap = new Map(
  PAGE_GROUPS.flatMap((group) => group.pages.map((page) => [page.value, page.label] as const)),
)
// 应用入口链接：仅展示本站已安装的非内置应用。
const appLinks = ref<{ label: string; value: string }[]>([])
const appLabelMap = computed(() => new Map(appLinks.value.map((item) => [item.value, item.label] as const)))
let appsLoaded = false

async function loadApps() {
  if (appsLoaded) return
  appsLoaded = true
  try {
    const list = await appApi.installed()
    appLinks.value = list
      .filter((app) => !app.builtin && !!app.code)
      .map((app) => ({ label: app.name, value: `/app/${app.code}` }))
  } catch {
    appsLoaded = false
  }
}
const eventLabelMap = new Map(
  EVENT_GROUPS.flatMap((group) => group.events.map((item) => [item.value, item.label] as const)),
)

const label = computed(() => {
  const value = props.modelValue
  if (!value) return ''
  if (value.startsWith('event:')) {
    const hit = eventLabelMap.get(value)
    return hit ? `事件 · ${hit}` : value
  }
  const page = pageLabelMap.get(value)
  if (page) return `${page}（${value}）`
  const appName = appLabelMap.value.get(value)
  if (appName) return `${appName}（${value}）`
  return value
})

// 登录/注册链接可选择弹窗打开或跳转页面。
const isAuthLink = computed(() => {
  if (linkType.value !== 'internal') return false
  const value = internal.value.trim()
  if (!value) return false
  return /(^|\/)(login|register)(\/|$|\?)/i.test(value)
})

function open() {
  void loadApps()
  const value = props.modelValue || ''
  if (value.startsWith('event:')) {
    linkType.value = 'event'
    eventLink.value = value
    internal.value = ''
    external.value = ''
  } else if (value && !value.startsWith('/')) {
    linkType.value = 'external'
    external.value = value
    internal.value = ''
    eventLink.value = ''
  } else {
    linkType.value = 'internal'
    internal.value = value
    external.value = ''
    eventLink.value = ''
  }
  linkMode.value = props.mode === 'modal' ? 'modal' : 'page'
  visible.value = true
}

function chooseEvent(value: string) {
  linkType.value = 'event'
  eventLink.value = value
}

function confirm() {
  let value = ''
  if (linkType.value === 'internal') value = internal.value.trim()
  else if (linkType.value === 'external') value = external.value.trim()
  else value = eventLink.value
  emit('update:modelValue', value)
  emit('update:mode', isAuthLink.value ? linkMode.value : 'page')
  visible.value = false
}

function clear() {
  emit('update:modelValue', '')
  visible.value = false
}
</script>

<template>
  <div class="link-picker" @click="open">
    <span v-if="label" class="link-picker__value">{{ label }}</span>
    <span v-else class="link-picker__placeholder">选择页面、站外链接或点击事件</span>
    <span class="link-picker__icon">⌄</span>
  </div>

  <el-dialog v-model="visible" title="选择链接" width="560px" append-to-body>
    <div class="link-picker__body">
      <el-radio-group v-model="linkType" size="small">
        <el-radio-button value="internal">站内页面</el-radio-button>
        <el-radio-button value="external">站外链接</el-radio-button>
        <el-radio-button value="event">点击事件</el-radio-button>
      </el-radio-group>

      <!-- 站内页面：按分类平铺选择，支持直接输入自定义路径 -->
      <div v-if="linkType === 'internal'" class="link-picker__panels">
        <div v-for="group in PAGE_GROUPS" :key="group.label" class="link-picker__group">
          <div class="link-picker__group-label">{{ group.label }}</div>
          <div class="link-picker__group-items">
            <button
              v-for="page in group.pages"
              :key="page.value"
              type="button"
              class="link-picker__chip"
              :class="{ 'is-active': internal === page.value }"
              @click="internal = page.value"
            >
              <span class="link-picker__chip-label">{{ page.label }}</span>
              <span class="link-picker__chip-path">{{ page.value }}</span>
            </button>
          </div>
        </div>
        <div v-if="appLinks.length" class="link-picker__group">
          <div class="link-picker__group-label">应用</div>
          <div class="link-picker__group-items">
            <button
              v-for="app in appLinks"
              :key="app.value"
              type="button"
              class="link-picker__chip"
              :class="{ 'is-active': internal === app.value }"
              @click="internal = app.value"
            >
              <span class="link-picker__chip-label">{{ app.label }}</span>
              <span class="link-picker__chip-path">{{ app.value }}</span>
            </button>
          </div>
        </div>
        <el-input v-model="internal" size="small" placeholder="也可直接输入站内路径，如 /my/orders" />
      </div>

      <!-- 站外链接 -->
      <el-input
        v-else-if="linkType === 'external'"
        v-model="external"
        placeholder="https://example.com/page"
        style="margin-top: 12px"
      />

      <!-- 点击事件 -->
      <div v-else class="link-picker__panels">
        <div v-for="group in EVENT_GROUPS" :key="group.label" class="link-picker__group">
          <div class="link-picker__group-label">{{ group.label }}</div>
          <div class="link-picker__group-items">
            <button
              v-for="item in group.events"
              :key="item.value"
              type="button"
              class="link-picker__chip"
              :class="{ 'is-active': eventLink === item.value }"
              @click="chooseEvent(item.value)"
            >
              <span class="link-picker__chip-label">{{ item.label }}</span>
              <span class="link-picker__chip-path">{{ item.value.replace('event:', '') }}</span>
            </button>
          </div>
        </div>
      </div>

      <div v-if="isAuthLink" class="link-picker__mode">
        <span class="link-picker__mode-label">跳转方式</span>
        <el-radio-group v-model="linkMode" size="small">
          <el-radio-button value="page">跳转页面</el-radio-button>
          <el-radio-button value="modal">弹窗</el-radio-button>
        </el-radio-group>
      </div>
    </div>
    <template #footer>
      <div class="link-picker__footer">
        <el-button link type="danger" size="small" @click="clear">清除</el-button>
        <div class="link-picker__actions">
          <el-button size="small" @click="visible = false">取消</el-button>
          <el-button size="small" type="primary" @click="confirm">确定</el-button>
        </div>
      </div>
    </template>
  </el-dialog>
</template>

<style scoped>
.link-picker {
  display: flex;
  align-items: center;
  gap: 6px;
  width: 100%;
  padding: 5px 11px;
  border: 1px solid var(--el-border-color);
  border-radius: 6px;
  font-size: 13px;
  cursor: pointer;
  transition: border-color 0.15s;
}

.link-picker:hover {
  border-color: var(--cs-brand);
}

.link-picker__value {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--cs-ink);
}

.link-picker__placeholder {
  flex: 1;
  color: var(--el-text-color-placeholder);
}

.link-picker__icon {
  color: var(--cs-muted);
}

.link-picker__panels {
  display: flex;
  flex-direction: column;
  gap: 12px;
  max-height: 380px;
  margin-top: 12px;
  overflow-y: auto;
  padding-right: 4px;
}

.link-picker__group {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.link-picker__group-label {
  font-size: 12px;
  font-weight: 600;
  color: var(--cs-muted);
}

.link-picker__group-items {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
}

.link-picker__chip {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 7px 10px;
  text-align: left;
  cursor: pointer;
  background: #f8fafc;
  border: 1px solid var(--cs-line);
  border-radius: 8px;
  transition: all 0.15s;
}

.link-picker__chip:hover {
  border-color: var(--cs-brand);
}

.link-picker__chip.is-active {
  background: rgb(47 107 255 / 8%);
  border-color: var(--cs-brand);
}

.link-picker__chip-label {
  font-size: 13px;
  color: var(--cs-ink);
}

.link-picker__chip-path {
  font-size: 11px;
  color: var(--cs-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.link-picker__mode {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-top: 14px;
  padding-top: 12px;
  border-top: 1px solid var(--cs-line);
}

.link-picker__mode-label {
  font-size: 12px;
  color: var(--cs-muted);
}

.link-picker__footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 14px;
}

.link-picker__actions {
  display: flex;
  gap: 8px;
}
</style>
