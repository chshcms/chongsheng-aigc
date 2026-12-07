import type { MaterialDefinition } from './types'
import { appMaterialDefinition } from './appMaterials'

function pad(value: number): string {
  return String(value).padStart(2, '0')
}

/** 默认倒计时截止时间：N 天后，格式 YYYY-MM-DD HH:mm:ss */
export function endTimeInDays(days: number): string {
  const date = new Date(Date.now() + days * 86400000)
  return [
    `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`,
    `${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`,
  ].join(' ')
}

/** 全部官方物料（未知物料仍会被渲染为占位提示，保证向前兼容）。 */
export const MATERIALS: MaterialDefinition[] = [
  {
    type: 'hero',
    label: '头图横幅',
    group: '基础',
    defaults: () => ({
      title: '标题',
      subtitle: '一句话说明你的价值主张。',
      buttonText: '立即体验',
      buttonLink: '/chat',
    }),
  },
  {
    type: 'image',
    label: '图片',
    group: '基础',
    defaults: () => ({ url: '', title: '' }),
  },
  {
    type: 'divider',
    label: '分割/留白',
    group: '基础',
    defaults: () => ({ height: 24, color: '#e5e7eb', dashed: false }),
  },
  {
    type: 'richText',
    label: '富文本',
    group: '基础',
    defaults: () => ({ content: '在这里输入正文内容。' }),
  },
  {
    type: 'features',
    label: '能力卡片',
    group: '内容',
    defaults: () => ({
      title: '核心能力',
      items: [
        { title: '能力一', desc: '描述' },
        { title: '能力二', desc: '描述' },
      ],
    }),
  },
  {
    type: 'apps',
    label: '应用列表',
    group: '内容',
    defaults: () => ({
      title: '应用中心',
      subtitle: '已开通的应用会展示在这里。',
      source: 'auto',
      pageSize: 8,
      layout: 'card',
      items: [],
    }),
  },
  {
    type: 'gallery',
    label: '图文画廊',
    group: '内容',
    defaults: () => ({
      title: '案例展示',
      items: [
        { url: '', title: '作品一' },
        { url: '', title: '作品二' },
      ],
    }),
  },
  {
    type: 'tabs',
    label: '快捷导航',
    group: '内容',
    defaults: () => ({
      title: '快捷导航',
      layout: 'grid2',
      showIcon: true,
      showMore: true,
      showBorder: true,
      borderColor: '#e2e8f0',
      items: [
        { label: 'AI 对话', icon: 'ChatDotRound', link: '/chat' },
        { label: '应用中心', icon: 'Grid', link: '/apps' },
      ],
    }),
  },
  {
    type: 'faq',
    label: '常见问题',
    group: '内容',
    defaults: () => ({ title: '常见问题', items: [{ q: '问题一', a: '回答一' }] }),
  },
  {
    type: 'stats',
    label: '数据统计',
    group: '内容',
    defaults: () => ({
      title: '数据概览',
      items: [
        { value: '120万', label: '生成作品' },
        { value: '3.5万', label: '活跃用户' },
      ],
    }),
  },
  {
    type: 'brand',
    label: '品牌墙',
    group: '内容',
    defaults: () => ({
      title: '合作品牌',
      items: [
        { name: '品牌 A', logo: '' },
        { name: '品牌 B', logo: '' },
      ],
    }),
  },
  {
    type: 'notice',
    label: '公告条',
    group: '营销',
    defaults: () => ({
      text: '限时活动：新用户注册即送 100 积分',
      linkText: '查看详情',
      link: '/notices',
    }),
  },
  {
    type: 'countdown',
    label: '倒计时',
    group: '营销',
    defaults: () => ({
      title: '活动倒计时',
      desc: '距离活动结束还有',
      endTime: endTimeInDays(7),
    }),
  },
  {
    type: 'coupon',
    label: '优惠券',
    group: '营销',
    defaults: () => ({
      title: '新客专享券',
      amount: '¥20',
      condition: '满 99 元可用',
      code: 'NEW20',
      expire: '',
      buttonText: '立即领取',
      buttonLink: '/chat',
    }),
  },
  {
    type: 'cta',
    label: '行动号召',
    group: '基础',
    defaults: () => ({ title: '开始使用', buttonText: '立即开始', buttonLink: '/chat' }),
  },
  {
    type: 'video',
    label: '视频',
    group: '基础',
    defaults: () => ({ title: '', url: '', poster: '' }),
  },
  {
    type: 'appView',
    label: '应用容器',
    group: '应用',
    defaults: () => ({ code: '' }),
  },
  {
    type: 'contact',
    label: '客服联系',
    group: '基础',
    defaults: () => ({
      title: '联系我们',
      desc: '客服在线时间 9:00 - 21:00',
      phone: '400-000-0000',
      wechat: 'cs-service',
      buttonText: '在线咨询',
      buttonLink: '/chat',
    }),
  },
]

export function materialByType(type: string): MaterialDefinition | undefined {
  return MATERIALS.find((item) => item.type === type)
}

export function isKnownMaterial(type: string): boolean {
  return Boolean(materialByType(type))
}

/** AI 创作区的固定创作模式：老装修数据未保存模式时用它兜底，保证标签始终可见。 */
export const AI_CREATOR_MODES = ['AI 对话', '图片创作', '视频创作', '数字人', '音乐创作', '语音配音']

/** 装修扩展物料的展示名（定义在后台编辑器，不参与基础物料校验）。 */
const EXTRA_LABELS: Record<string, string> = {
  navbar: '顶部导航',
  sidebar: '侧边栏',
  tabbar: '底部标签栏',
  aiCreator: 'AI 创作区',
  appEntries: '快捷入口',
  apps: '应用列表',
  masonry: '作品列表',
  assets: '我的资产',
  profile: '个人信息',
  footer: '页脚',
  float: '悬浮按钮',
  html: '自定义 HTML',
}

/** 物料展示名；未知物料回退为 type 本身。 */
export function materialLabel(type: string): string {
  return materialByType(type)?.label || EXTRA_LABELS[type] || appMaterialDefinition(type)?.label || type
}

/** 物料默认 props；未知物料返回空对象。 */
export function defaultPropsOf(type: string): Record<string, unknown> {
  return materialByType(type)?.defaults() || appMaterialDefinition(type)?.defaults() || {}
}
