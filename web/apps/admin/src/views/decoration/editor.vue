<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch, type CSSProperties } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { appApi, decorationApi, type DecoBlock, type TemplateView } from '@cs/api-sdk'
import { parsePluginManifest } from '@cs/plugin-contract'
import {
  MATERIALS,
  appMaterialDefinition,
  appMaterialsOf,
  builtinAppCodeOf,
  cloneBlocks,
  createBlock,
  ensureList,
  materialLabel,
  mergeAppMaterialsIntoContainer,
  moveBlockBy,
  newBlockId,
  propBoolean,
  propItems,
  propNumber,
  propString,
  pageThemeVars,
  COLOR_SCHEMES,
  type ColorScheme,
  type MaterialDefinition,
} from '@cs/page-schema'
import BlockPreview from '@/components/BlockPreview.vue'
import MediaPicker from '@/components/MediaPicker.vue'
import ColorField from '@/components/ColorField.vue'
import LinkPicker from '@/components/LinkPicker.vue'
import IconPicker from '@/components/IconPicker.vue'
import RichTextField from '@/components/RichTextField.vue'

type FieldType =
  | 'text'
  | 'textarea'
  | 'richText'
  | 'number'
  | 'color'
  | 'switch'
  | 'datetime'
  | 'select'
  | 'image'
  | 'video'
  | 'link'
  | 'tags'
  | 'icon'
  | 'list'

interface ItemField {
  key: string
  label: string
  type?: 'text' | 'textarea' | 'image' | 'link' | 'icon' | 'select'
  fitKey?: string
  options?: Array<{ label: string; value: string }>
  // 按同级字段的值决定是否显示，如内容类型为文字时只显示文字输入框。
  show?: (item: Record<string, unknown>, block: DecoBlock) => boolean
}

interface FieldDef {
  key: string
  label: string
  type: FieldType
  placeholder?: string
  fallback?: number
  addText?: string
  fitKey?: string
  options?: Array<{ label: string; value: string }>
  itemFields?: ItemField[]
  factory?: () => Record<string, unknown>
  // 开关默认开启：未设置时视为 true（如显示边框）。
  defaultTrue?: boolean
  show?: (block: DecoBlock) => boolean
}

// 顶部导航与侧边栏共用的按钮项字段：文字 / 图标 / 图片及其组合。
const ACTION_ITEM_FIELDS: ItemField[] = [
  { key: 'content', label: '内容类型', type: 'select', options: [
    { label: '文字', value: 'text' },
    { label: '图标', value: 'icon' },
    { label: '图片', value: 'image' },
    { label: '图标 + 文字', value: 'iconText' },
    { label: '图片 + 文字', value: 'imageText' },
  ] },
  { key: 'variant', label: '按钮样式', type: 'select', options: [
    { label: '普通', value: 'normal' },
    { label: '主按钮', value: 'primary' },
  ] },
  { key: 'label', label: '文字内容', show: (item) => ['text', 'iconText', 'imageText'].includes(String(item.content ?? 'text')) },
  { key: 'icon', label: '图标', type: 'icon', show: (item) => ['icon', 'iconText'].includes(String(item.content ?? '')) },
  { key: 'image', label: '图片', type: 'image', fitKey: 'imageFit', show: (item) => ['image', 'imageText'].includes(String(item.content ?? '')) },
  { key: 'link', label: '链接', type: 'link' },
]

// 个人信息：按展示样式决定右侧字段显隐。
function profileLayoutOf(block: DecoBlock): string {
  return propString(block, 'layout') || 'center'
}

function showProfilePoints(block: DecoBlock): boolean {
  return block.props.showPoints !== false && ['center', 'cover'].includes(profileLayoutOf(block))
}

// 各物料的右侧编辑字段。
const FIELDS: Record<string, FieldDef[]> = {
  hero: [
    { key: 'layout', label: '展示样式', type: 'select', options: [
      { label: '左对齐', value: 'left' },
      { label: '居中', value: 'center' },
    ] },
    { key: 'title', label: '主标题', type: 'text' },
    { key: 'subtitle', label: '副标题', type: 'text' },
    { key: 'buttonText', label: '按钮文案', type: 'text' },
    { key: 'buttonLink', label: '按钮链接', type: 'link' },
  ],
  image: [
    { key: 'layout', label: '展示样式', type: 'select', options: [
      { label: '单图', value: 'single' },
      { label: '幻灯图', value: 'slider' },
      { label: '一行一个', value: 'stack' },
      { label: '左 1 右 2', value: 'left1right2' },
      { label: '左 2 右 1', value: 'left2right1' },
      { label: '上 1 下 2', value: 'top1bottom2' },
      { label: '上 2 下 1', value: 'top2bottom1' },
    ] },
    {
      key: 'items',
      label: '图片列表',
      type: 'list',
      addText: '添加图片',
      factory: () => ({ url: '', title: '', urlFit: 'cover' }),
      itemFields: [
        { key: 'url', label: '图片', type: 'image', fitKey: 'urlFit' },
        { key: 'title', label: '图片说明' },
      ],
    },
  ],
  divider: [
    { key: 'height', label: '高度 / 留白', type: 'number', fallback: 24 },
    { key: 'color', label: '线条颜色', type: 'color' },
    { key: 'dashed', label: '虚线', type: 'switch' },
  ],
  richText: [{ key: 'content', label: '正文内容', type: 'richText' }],
  features: [
    { key: 'layout', label: '展示样式', type: 'select', options: [
      { label: '两列卡片', value: 'grid2' },
      { label: '三列卡片', value: 'grid3' },
      { label: '四列卡片', value: 'grid4' },
      { label: '一行一个', value: 'list' },
    ] },
    { key: 'title', label: '标题', type: 'text' },
    {
      key: 'items',
      label: '能力卡片',
      type: 'list',
      addText: '添加能力',
      factory: () => ({ title: '新能力', desc: '', icon: 'Lightning' }),
      itemFields: [
        { key: 'icon', label: '图标', type: 'icon' },
        { key: 'title', label: '能力标题' },
        { key: 'desc', label: '能力描述' },
      ],
    },
  ],
  gallery: [
    { key: 'layout', label: '展示样式', type: 'select', options: [
      { label: '两列', value: 'grid2' },
      { label: '三列', value: 'grid3' },
      { label: '四列', value: 'grid4' },
      { label: '一行一个', value: 'stack' },
    ] },
    { key: 'title', label: '标题', type: 'text' },
    {
      key: 'items',
      label: '图片列表',
      type: 'list',
      addText: '添加图片',
      factory: () => ({ url: '', title: '新图片' }),
      itemFields: [
        { key: 'url', label: '图片', type: 'image', fitKey: 'urlFit' },
        { key: 'title', label: '图片说明' },
      ],
    },
  ],
  tabs: [
    { key: 'layout', label: '展示样式', type: 'select', options: [
      { label: '一行两个', value: 'grid2' },
      { label: '一行一个', value: 'list' },
      { label: '一行三个', value: 'grid3' },
      { label: '一行四个', value: 'grid4' },
      { label: '胶囊', value: 'pill' },
      { label: '下划线', value: 'line' },
      { label: '方块', value: 'block' },
    ] },
    { key: 'showIcon', label: '显示图标', type: 'switch' },
    {
      key: 'showMore',
      label: '显示右侧更多图标',
      type: 'switch',
      defaultTrue: true,
      show: (block) => propString(block, 'layout') === 'list',
    },
    { key: 'showBorder', label: '显示边框', type: 'switch', defaultTrue: true },
    { key: 'borderColor', label: '边框颜色', type: 'color', show: (block) => block.props.showBorder !== false },
    { key: 'sticky', label: '滚动到顶部固定', type: 'switch' },
    { key: 'title', label: '标题', type: 'text' },
    {
      key: 'items',
      label: '导航项',
      type: 'list',
      addText: '添加导航项',
      factory: () => ({ label: '新导航', icon: 'Grid', link: '' }),
      itemFields: [
        { key: 'icon', label: '图标', type: 'icon', show: (_item, block) => propBoolean(block, 'showIcon') },
        { key: 'label', label: '名称' },
        { key: 'link', label: '跳转链接', type: 'link' },
      ],
    },
  ],
  faq: [
    { key: 'layout', label: '展示样式', type: 'select', options: [
      { label: '简洁', value: 'plain' },
      { label: '卡片', value: 'card' },
    ] },
    { key: 'title', label: '标题', type: 'text' },
    {
      key: 'items',
      label: '问答',
      type: 'list',
      addText: '添加问答',
      factory: () => ({ q: '新问题', a: '' }),
      itemFields: [
        { key: 'q', label: '问题' },
        { key: 'a', label: '回答', type: 'textarea' },
      ],
    },
  ],
  stats: [
    { key: 'layout', label: '展示样式', type: 'select', options: [
      { label: '两列', value: 'grid2' },
      { label: '三列', value: 'grid3' },
      { label: '四列', value: 'grid4' },
    ] },
    { key: 'title', label: '标题', type: 'text' },
    {
      key: 'items',
      label: '指标',
      type: 'list',
      addText: '添加指标',
      factory: () => ({ value: '0', label: '新指标' }),
      itemFields: [
        { key: 'value', label: '数值' },
        { key: 'label', label: '说明' },
      ],
    },
  ],
  brand: [
    { key: 'layout', label: '展示样式', type: 'select', options: [
      { label: '自动换行', value: 'wrap' },
      { label: '一行排列', value: 'row' },
    ] },
    { key: 'title', label: '标题', type: 'text' },
    {
      key: 'items',
      label: '品牌',
      type: 'list',
      addText: '添加品牌',
      factory: () => ({ name: '新品牌', logo: '' }),
      itemFields: [
        { key: 'name', label: '品牌名称' },
        { key: 'logo', label: 'Logo', type: 'image', fitKey: 'logoFit' },
      ],
    },
  ],
  notice: [
    { key: 'layout', label: '展示样式', type: 'select', options: [
      { label: '横幅', value: 'banner' },
      { label: '卡片', value: 'card' },
    ] },
    { key: 'text', label: '公告内容', type: 'text' },
    { key: 'linkText', label: '链接文案', type: 'text' },
    { key: 'link', label: '链接地址', type: 'link' },
  ],
  countdown: [
    { key: 'layout', label: '展示样式', type: 'select', options: [
      { label: '上下排列', value: 'column' },
      { label: '左右排列', value: 'row' },
    ] },
    { key: 'title', label: '标题', type: 'text' },
    { key: 'desc', label: '说明文案', type: 'text' },
    { key: 'endTime', label: '结束时间', type: 'datetime' },
  ],
  coupon: [
    { key: 'layout', label: '展示样式', type: 'select', options: [
      { label: '横向', value: 'row' },
      { label: '纵向', value: 'column' },
    ] },
    { key: 'title', label: '优惠券名称', type: 'text' },
    { key: 'amount', label: '面额', type: 'text', placeholder: '如 ¥20' },
    { key: 'condition', label: '使用门槛', type: 'text' },
    { key: 'code', label: '优惠码', type: 'text' },
    { key: 'expire', label: '有效期至', type: 'text' },
    { key: 'buttonText', label: '按钮文案', type: 'text' },
    { key: 'buttonLink', label: '按钮链接', type: 'link' },
  ],
  cta: [
    { key: 'layout', label: '展示样式', type: 'select', options: [
      { label: '左右排列', value: 'row' },
      { label: '居中', value: 'center' },
      { label: '纵向', value: 'column' },
    ] },
    { key: 'title', label: '标题', type: 'text' },
    { key: 'buttonText', label: '按钮文案', type: 'text' },
    { key: 'buttonLink', label: '按钮链接', type: 'link' },
  ],
  video: [
    { key: 'title', label: '标题', type: 'text' },
    { key: 'url', label: '视频', type: 'video' },
    { key: 'poster', label: '封面图', type: 'image', fitKey: 'posterFit' },
  ],
  contact: [
    { key: 'layout', label: '展示样式', type: 'select', options: [
      { label: '纵向', value: 'column' },
      { label: '横向', value: 'row' },
    ] },
    { key: 'title', label: '标题', type: 'text' },
    { key: 'desc', label: '说明文案', type: 'text' },
    { key: 'phone', label: '客服电话', type: 'text' },
    { key: 'wechat', label: '客服微信', type: 'text' },
    { key: 'buttonText', label: '按钮文案', type: 'text' },
    { key: 'buttonLink', label: '按钮链接', type: 'link' },
  ],
  // 顶部导航栏。
  navbar: [
    { key: 'global', label: '应用到所有页面', type: 'switch' },
    { key: 'brand', label: '品牌名称', type: 'text' },
    { key: 'logo', label: 'Logo', type: 'image', fitKey: 'logoFit' },
    { key: 'theme', label: '配色', type: 'select', options: [
      { label: '浅色', value: 'light' },
      { label: '深色', value: 'dark' },
    ] },
    { key: 'borderColor', label: '底部分割线颜色', type: 'color' },
    { key: 'sticky', label: '滚动固定', type: 'switch' },
    {
      key: 'stickyBg',
      label: '滚动后背景色',
      type: 'color',
      show: (block) => propBoolean(block, 'sticky'),
    },
    {
      key: 'links',
      label: '导航项',
      type: 'list',
      addText: '添加导航',
      factory: () => ({ label: '新导航', link: '/' }),
      itemFields: [
        { key: 'label', label: '名称' },
        { key: 'link', label: '链接', type: 'link' },
      ],
    },
    {
      key: 'actions',
      label: '右侧按钮',
      type: 'list',
      addText: '添加按钮',
      factory: () => ({ content: 'text', label: '新按钮', icon: '', image: '', link: '', variant: 'normal' }),
      itemFields: ACTION_ITEM_FIELDS,
    },
  ],
  // 侧边栏。
  sidebar: [
    { key: 'global', label: '应用到所有页面', type: 'switch' },
    { key: 'titleContent', label: '标题类型', type: 'select', options: [
      { label: '文字', value: 'text' },
      { label: '图标', value: 'icon' },
      { label: '图片', value: 'image' },
      { label: '图标 + 文字', value: 'iconText' },
      { label: '图片 + 文字', value: 'imageText' },
    ] },
    {
      key: 'title',
      label: '标题文字',
      type: 'text',
      show: (block) => ['text', 'iconText', 'imageText'].includes(propString(block, 'titleContent') || 'text'),
    },
    {
      key: 'titleIcon',
      label: '标题图标',
      type: 'icon',
      show: (block) => ['icon', 'iconText'].includes(propString(block, 'titleContent')),
    },
    {
      key: 'titleImage',
      label: '标题图片',
      type: 'image',
      fitKey: 'titleImageFit',
      show: (block) => ['image', 'imageText'].includes(propString(block, 'titleContent')),
    },
    { key: 'width', label: '侧边栏宽度', type: 'number', fallback: 200 },
    { key: 'collapsible', label: '显示收起按钮', type: 'switch' },
    {
      key: 'collapsedWidth',
      label: '收起后宽度',
      type: 'number',
      fallback: 64,
      show: (block) => propBoolean(block, 'collapsible'),
    },
    { key: 'layout', label: '菜单项样式', type: 'select', options: [
      { label: '图标 + 文字', value: 'iconText' },
      { label: '仅图标', value: 'icon' },
    ] },
    {
      key: 'items',
      label: '菜单项',
      type: 'list',
      addText: '添加菜单',
      factory: () => ({ icon: 'Menu', label: '新菜单', link: '' }),
      itemFields: [
        { key: 'icon', label: '图标', type: 'icon' },
        { key: 'label', label: '名称', show: (_item, block) => propString(block, 'layout') !== 'icon' },
        { key: 'link', label: '链接', type: 'link' },
      ],
    },
    {
      key: 'foot',
      label: '底部按钮',
      type: 'list',
      addText: '添加按钮',
      factory: () => ({ content: 'iconText', label: '新按钮', icon: 'Setting', image: '', link: '', variant: 'normal' }),
      itemFields: ACTION_ITEM_FIELDS,
    },
  ],
  // 底部标签栏。
  tabbar: [
    { key: 'layout', label: '展示样式', type: 'select', options: [
      { label: '图标 + 文字', value: 'iconText' },
      { label: '仅图标', value: 'icon' },
    ] },
    { key: 'borderColor', label: '顶部线条颜色', type: 'color' },
    {
      key: 'items',
      label: '标签项',
      type: 'list',
      addText: '添加标签',
      factory: () => ({ icon: 'HomeFilled', label: '新标签', image: '', link: '' }),
      itemFields: [
        { key: 'icon', label: '图标', type: 'icon' },
        { key: 'image', label: '图片', type: 'image' },
        { key: 'label', label: '名称', show: (_item, block) => propString(block, 'layout') !== 'icon' },
        { key: 'link', label: '跳转链接', type: 'link' },
      ],
    },
  ],
  // AI 创作输入区。
  aiCreator: [
    { key: 'title', label: '主标题', type: 'text' },
    { key: 'placeholder', label: 'Agent 模式提示', type: 'text' },
    { key: 'submitText', label: '生成按钮文案', type: 'text' },
    { key: 'hint', label: '底部提示', type: 'text' },
    { key: 'showAttach', label: '显示附件按钮', type: 'switch' },
    { key: 'attachText', label: '附件按钮文字', type: 'text', show: (block) => block.props?.showAttach !== false },
    {
      key: 'modes',
      label: '创作模式',
      type: 'tags',
      options: [
        { label: 'AI 对话', value: 'AI 对话' },
        { label: '图片创作', value: '图片创作' },
        { label: '视频创作', value: '视频创作' },
        { label: '音乐创作', value: '音乐创作' },
        { label: '语音配音', value: '语音配音' },
        { label: '数字人', value: '数字人' },
      ],
    },
  ],
  // 快捷应用入口。
  appEntries: [
    { key: 'layout', label: '展示样式', type: 'select', options: [
      { label: '胶囊入口', value: 'chips' },
      { label: '卡片入口', value: 'grid' },
    ] },
    { key: 'title', label: '标题', type: 'text' },
    {
      key: 'items',
      label: '入口',
      type: 'list',
      addText: '添加入口',
      factory: () => ({ title: '新入口', icon: 'MagicStick', link: '/' }),
      itemFields: [
        { key: 'title', label: '名称' },
        { key: 'icon', label: '图标', type: 'icon' },
        { key: 'link', label: '链接', type: 'link' },
      ],
    },
  ],
  // 应用列表：自动获取已上架应用，或手动指定应用。
  apps: [
    { key: 'title', label: '标题', type: 'text' },
    { key: 'subtitle', label: '副标题', type: 'text' },
    // 标题吸顶：长列表滚动时标题固定在顶部，PC 与手机端同时生效。
    { key: 'stickyTitle', label: '标题吸顶', type: 'switch' },
    {
      key: 'source',
      label: '数据来源',
      type: 'select',
      options: [
        { label: '自动获取已上架应用', value: 'auto' },
        { label: '手动指定应用', value: 'manual' },
      ],
    },
    {
      key: 'pageSize',
      label: '每页数量',
      type: 'number',
      fallback: 8,
      show: (block) => String(block.props?.source || 'auto') === 'auto',
    },
    {
      key: 'layout',
      label: '展示样式',
      type: 'select',
      options: [
        { label: '卡片', value: 'card' },
        { label: '图标宫格', value: 'icons' },
        { label: '文字列表', value: 'text' },
      ],
    },
    {
      key: 'arrange',
      label: '展示方式',
      type: 'select',
      options: [
        { label: '默认', value: 'default' },
        { label: '按分组', value: 'group' },
      ],
    },
    {
      key: 'columns',
      label: '每行显示列数',
      type: 'number',
      fallback: 3,
      // 卡片类与按分组展示时生效；图标宫格、文字列表不涉及固定列数。
      show: (block) => {
        const arrange = String(block.props?.arrange || '')
        const layout = String(block.props?.layout || 'card')
        return (
          arrange === 'group' ||
          layout === 'group' ||
          layout === 'card' ||
          layout.startsWith('grid')
        )
      },
    },
    {
      key: 'items',
      label: '指定应用',
      type: 'list',
      addText: '添加应用',
      show: (block) => String(block.props?.source || 'auto') === 'manual',
      factory: () => ({ name: '新应用', summary: '', icon: 'MagicStick', image: '', link: '', group: '' }),
      itemFields: [
        { key: 'name', label: '应用名称' },
        { key: 'summary', label: '应用描述', type: 'textarea' },
        { key: 'icon', label: '图标', type: 'icon' },
        { key: 'link', label: '链接', type: 'link' },
        { key: 'group', label: '分组名称' },
      ],
    },
  ],
  // 作品列表：瀑布流/正常列表，自动获取或手动选择。
  masonry: [
    { key: 'title', label: '标题', type: 'text' },
    { key: 'stickyTitle', label: '标题吸顶', type: 'switch' },
    // 微信小程序胶囊会遮挡标题行右侧的筛选标签，开启后标签在标题下方换行。
    { key: 'mpTitleWrap', label: '小程序标题换行', type: 'switch', defaultTrue: true, show: () => isWap.value },
    { key: 'layout', label: '展示风格', type: 'select', options: [
      { label: '瀑布流', value: 'masonry' },
      { label: '正常列表', value: 'list' },
    ] },
    { key: 'columns', label: '列数', type: 'select', options: [
      { label: '两列', value: '2' },
      { label: '三列', value: '3' },
      { label: '四列', value: '4' },
      { label: '五列', value: '5' },
    ] },
    {
      key: 'source',
      label: '排序方式',
      type: 'select',
      options: [
        { label: '最新作品', value: 'latest' },
        { label: '热门作品', value: 'popular' },
        { label: '推荐作品', value: 'recommend' },
      ],
    },
    { key: 'limit', label: '每页数量', type: 'number', fallback: 24 },
    { key: 'showFilter', label: '显示筛选', type: 'switch' },
    {
      key: 'filters',
      label: '筛选标签',
      type: 'tags',
      show: (block) => propBoolean(block, 'showFilter'),
      options: [
        { label: '全部', value: 'all' },
        { label: '图片', value: 'image' },
        { label: '视频', value: 'video' },
        { label: '音频', value: 'audio' },
        { label: '数字人', value: 'digital' },
      ],
    },
  ],
  // 悬浮按钮：图标/图片/文字，固定在页面指定位置。
  float: [
    { key: 'global', label: '应用到所有页面', type: 'switch' },
    { key: 'content', label: '内容类型', type: 'select', options: [
      { label: '图标', value: 'icon' },
      { label: '图片', value: 'image' },
      { label: '文字', value: 'text' },
    ] },
    {
      key: 'icon',
      label: '图标',
      type: 'icon',
      show: (block) => propString(block, 'content') === 'icon',
    },
    {
      key: 'image',
      label: '图片',
      type: 'image',
      show: (block) => propString(block, 'content') === 'image',
    },
    {
      key: 'text',
      label: '文字',
      type: 'text',
      show: (block) => propString(block, 'content') === 'text',
    },
    { key: 'link', label: '点击链接', type: 'link' },
    { key: 'position', label: '悬浮位置', type: 'select', options: [
      { label: '右下角', value: 'right-bottom' },
      { label: '右上角', value: 'right-top' },
      { label: '左下角', value: 'left-bottom' },
      { label: '左上角', value: 'left-top' },
      { label: '右侧居中', value: 'right-center' },
      { label: '左侧居中', value: 'left-center' },
    ] },
    { key: 'offsetX', label: '水平偏移', type: 'number', fallback: 24 },
    { key: 'offsetY', label: '垂直偏移', type: 'number', fallback: 24 },
    { key: 'size', label: '尺寸 (px)', type: 'number', fallback: 56 },
  ],
  // 我的资产。
  assets: [
    { key: 'title', label: '标题', type: 'text' },
    { key: 'stickyTitle', label: '标题吸顶', type: 'switch' },
    // 微信小程序胶囊会遮挡标题行右侧的筛选标签，开启后标签在标题下方换行。
    { key: 'mpTitleWrap', label: '小程序标题换行', type: 'switch', defaultTrue: true, show: () => isWap.value },
    { key: 'layout', label: '展示样式', type: 'select', options: [
      { label: '宫格卡片', value: 'grid' },
      { label: '两列卡片', value: 'grid2' },
      { label: '三列卡片', value: 'grid3' },
      { label: '四列卡片', value: 'grid4' },
      { label: '一行一个', value: 'list' },
      { label: '横向滑动', value: 'row' },
    ] },
    {
      key: 'columns',
      label: '每行显示列数',
      type: 'number',
      fallback: 3,
      // 仅宫格类展示需要固定列数；一行一个、横向滑动不涉及。
      show: (block) => String(block.props?.layout || 'grid').startsWith('grid'),
    },
    { key: 'pageSize', label: '每页数量', type: 'number', fallback: 12 },
    { key: 'showFilter', label: '显示标签筛选', type: 'switch' },
    {
      key: 'filters',
      label: '筛选标签',
      type: 'tags',
      show: (block) => propBoolean(block, 'showFilter'),
      options: [
        { label: '全部', value: 'all' },
        { label: '图片', value: 'image' },
        { label: '视频', value: 'video' },
        { label: '音频', value: 'audio' },
        { label: '数字人', value: 'digital' },
      ],
    },
  ],
  // 个人信息。
  profile: [
    { key: 'layout', label: '展示样式', type: 'select', options: [
      { label: '居中大头像', value: 'center' },
      { label: '左侧头像卡片', value: 'card' },
      { label: '封面大图', value: 'cover' },
      { label: '极简一行', value: 'row' },
      { label: '主色横幅', value: 'banner' },
    ] },
    { key: 'cover', label: '封面图', type: 'image', fitKey: 'coverFit', show: (block) => profileLayoutOf(block) === 'cover' },
    { key: 'showStats', label: '显示创作 / 加入统计', type: 'switch', defaultTrue: true, show: (block) => profileLayoutOf(block) !== 'row' },
    { key: 'showPoints', label: '显示点数卡片', type: 'switch', defaultTrue: true, show: (block) => ['center', 'cover'].includes(profileLayoutOf(block)) },
    { key: 'pointsLayout', label: '点数卡片样式', type: 'select', show: (block) => showProfilePoints(block), options: [
      { label: '左右排列', value: 'row' },
      { label: '居中排列', value: 'center' },
      { label: '简约横条', value: 'split' },
      { label: '双列卡片', value: 'grid' },
    ] },
    { key: 'buttonText', label: '充值按钮文案', type: 'text', show: (block) => showProfilePoints(block) },
    { key: 'buttonLink', label: '充值按钮链接', type: 'link', show: (block) => showProfilePoints(block) },
    { key: 'link', label: '个人中心链接', type: 'link', show: (block) => ['card', 'row', 'banner'].includes(profileLayoutOf(block)) },
  ],
  // 页脚。
  footer: [
    { key: 'global', label: '应用到所有页面', type: 'switch' },
    { key: 'brand', label: '品牌名称', type: 'text' },
    { key: 'desc', label: '品牌介绍', type: 'textarea' },
    { key: 'contact', label: '联系方式', type: 'text' },
    { key: 'copyright', label: '版权信息', type: 'text' },
    { key: 'icp', label: '备案信息', type: 'text' },
    {
      key: 'links',
      label: '页脚链接',
      type: 'list',
      addText: '添加链接',
      factory: () => ({ label: '新链接', link: '' }),
      itemFields: [
        { key: 'label', label: '名称' },
        { key: 'link', label: '链接', type: 'link' },
      ],
    },
  ],
  // 万能区块：布局 + 图文按钮 + 任意数量的栅格卡片。
  section: [
    {
      key: 'layout',
      label: '布局',
      type: 'select',
      options: [
        { label: '上下堆叠', value: 'stack' },
        { label: '左文右图', value: 'split' },
      ],
    },
    { key: 'title', label: '标题', type: 'text' },
    { key: 'subtitle', label: '副标题', type: 'text' },
    { key: 'text', label: '正文', type: 'textarea' },
    { key: 'image', label: '图片', type: 'image', fitKey: 'imageFit' },
    { key: 'buttonText', label: '按钮文案', type: 'text' },
    { key: 'buttonLink', label: '按钮链接', type: 'link' },
    {
      key: 'items',
      label: '栅格卡片',
      type: 'list',
      addText: '添加卡片',
      factory: () => ({ title: '卡片标题', desc: '', image: '' }),
      itemFields: [
        { key: 'title', label: '卡片标题' },
        { key: 'desc', label: '卡片描述', type: 'textarea' },
        { key: 'image', label: '卡片图片', type: 'image', fitKey: 'urlFit' },
      ],
    },
  ],
  // 自定义 HTML：兜底任意内容。
  html: [{ key: 'html', label: 'HTML 代码', type: 'textarea' }],
}

// 应用专属物料的通用内容字段：作品列表。
const APP_WORKS_FIELDS: FieldDef[] = [
  { key: 'title', label: '区块标题', type: 'text' },
  { key: 'limit', label: '展示数量', type: 'number', fallback: 8 },
]

// 应用界面（应用容器 / 交互区）的可编辑文案：留空时沿用应用自身默认标题与副标题。
// 带自带作品区的应用：容器属性里可控制「我的作品」的显示开关与展示数量。
const APP_WORKS_APPS = new Set(['image', 'video', 'music', 'speech', 'digital'])
function appHasWorks(block: DecoBlock): boolean {
  const code = propString(block, 'code') || currentAppCode.value
  return APP_WORKS_APPS.has(builtinAppCodeOf(code))
}

const APP_VIEW_FIELDS: FieldDef[] = [
  { key: 'title', label: '应用标题', type: 'text', placeholder: '留空则使用应用默认标题' },
  { key: 'subtitle', label: '应用副标题', type: 'text', placeholder: '留空则使用应用默认副标题' },
  { key: 'showWorks', label: '显示我的作品', type: 'switch', defaultTrue: true, show: appHasWorks },
  { key: 'worksLimit', label: '作品展示数量', type: 'number', fallback: 8, show: appHasWorks },
  { key: 'worksColumns', label: '作品每行显示列数', type: 'number', fallback: 4, show: appHasWorks },
]

// 平台装修额外提供的万能组件（不污染共享物料库）。
const EXTRA_MATERIALS: MaterialDefinition[] = [
  {
    type: 'navbar',
    label: '顶部导航',
    group: 'AI 页面组件',
    defaults: () => ({
      brand: '崇胜 AIGC',
      logo: '',
      theme: 'light',
      borderColor: '#f5f5f5',
      sticky: true,
      links: [
        { label: 'AI 创作', link: '/ai' },
        { label: '应用中心', link: '/apps' },
        { label: '价格套餐', link: '/pricing' },
      ],
      actions: [
        { content: 'text', label: '语言', icon: '', image: '', link: '', variant: 'normal' },
        { content: 'icon', label: '风格', icon: 'MagicStick', image: '', link: '', variant: 'normal' },
        { content: 'text', label: '登录', icon: '', image: '', link: '/login', variant: 'primary' },
      ],
    }),
  },
  {
    type: 'sidebar',
    label: '侧边栏',
    group: 'AI 页面组件',
    defaults: () => ({
      title: '创作中心',
      titleContent: 'text',
      titleIcon: '',
      titleImage: '',
      layout: 'iconText',
      width: 200,
      collapsible: true,
      collapsedWidth: 64,
      items: [
        { icon: 'HomeFilled', label: '首页', link: '/' },
        { icon: 'MagicStick', label: 'AI 创作', link: '/ai' },
        { icon: 'Picture', label: '作品广场', link: '/works' },
        { icon: 'Box', label: '应用中心', link: '/apps' },
        { icon: 'User', label: '个人中心', link: '/account' },
      ],
      foot: [
        { content: 'iconText', label: '帮助中心', icon: 'Service', image: '', link: '', variant: 'normal' },
        { content: 'iconText', label: '设置', icon: 'Setting', image: '', link: '', variant: 'normal' },
      ],
    }),
  },
  {
    type: 'tabbar',
    label: '底部标签栏',
    group: 'AI 页面组件',
    defaults: () => ({
      layout: 'iconText',
      borderColor: '#eef1f6',
      items: [
        { icon: 'HomeFilled', label: '首页', image: '', link: '/' },
        { icon: 'MagicStick', label: '创作', image: '', link: '/ai' },
        { icon: 'Picture', label: '作品', image: '', link: '/works' },
        { icon: 'User', label: '我的', image: '', link: '/account' },
      ],
    }),
  },
  {
    type: 'aiCreator',
    label: 'AI 创作区',
    group: 'AI 页面组件',
    defaults: () => ({
      title: '有什么灵感？我们来创作吧。',
      placeholder: '描述你的创意，或上传参考图…',
      submitText: '立即生成',
      hint: '',
      showAttach: true,
      // 创作模式为固定能力项，用户端按模式调用对应生成能力。
      modes: ['AI 对话', '图片创作', '视频创作', '音乐创作', '语音配音'],
    }),
  },
  {
    type: 'appEntries',
    label: '快捷入口',
    group: 'AI 页面组件',
    defaults: () => ({
      layout: 'chips',
      title: '最新动态',
      items: [
        { title: '热门 Nano Banana 应用', icon: 'MagicStick', link: '' },
        { title: '工作流', icon: 'Connection', link: '' },
        { title: '局部重绘', icon: 'Brush', link: '' },
        { title: '音频创作', icon: 'Headset', link: '' },
        { title: 'GPT 图像 2.5', icon: 'Picture', link: '' },
        { title: '电影级镜头视角', icon: 'Film', link: '' },
        { title: '创意应用', icon: 'Grid', link: '' },
      ],
    }),
  },
  {
    type: 'apps',
    label: '应用列表',
    group: '内容',
    defaults: () => ({
      title: '应用中心',
      source: 'auto',
      pageSize: 8,
      layout: 'card',
      // 默认不分组，每行三列。
      arrange: 'default',
      columns: 3,
      items: [],
    }),
  },
  {
    type: 'masonry',
    label: '作品列表',
    group: 'AI 页面组件',
    defaults: () => ({
      title: 'AI 艺术灵感画廊',
      layout: 'masonry',
      columns: '4',
      source: 'latest',
      limit: 24,
      showFilter: true,
      filters: ['all', 'image', 'video', 'audio', 'digital'],
    }),
  },
  {
    type: 'assets',
    label: '我的资产',
    group: 'AI 页面组件',
    defaults: () => ({
      title: '我的资产',
      layout: 'grid',
      // 默认每行三列，可按页面需要调整。
      columns: 4,
      pageSize: 12,
      showFilter: true,
      filters: ['all', 'image', 'video', 'audio', 'digital'],
    }),
  },
  {
    type: 'profile',
    label: '个人信息',
    group: '基础',
    defaults: () => ({
      layout: 'center',
      showStats: true,
      showPoints: true,
      pointsLayout: 'row',
      buttonText: '去充值',
      buttonLink: '/me',
      link: '/me',
    }),
  },
  {
    type: 'footer',
    label: '页脚',
    group: '基础',
    defaults: () => ({
      brand: '崇胜 AIGC',
      desc: '让每个站点都拥有自己的 AI 创作能力。',
      contact: 'support@example.com',
      copyright: '© 2026 崇胜 AIGC',
      icp: '',
      links: [
        { label: '服务协议', link: '' },
        { label: '隐私政策', link: '' },
        { label: '帮助中心', link: '' },
      ],
      // 页脚默认黑色背景，可再按页面配色调整。
      style: { background: '#000000' },
    }),
  },
  {
    type: 'section',
    label: '万能区块',
    group: '万能组件',
    defaults: () => ({
      layout: 'stack',
      title: '区块标题',
      subtitle: '',
      text: '',
      image: '',
      buttonText: '',
      buttonLink: '',
      items: [],
    }),
  },
  {
    type: 'html',
    label: '自定义 HTML',
    group: '万能组件',
    defaults: () => ({
      html: '<div style="padding: 24px; text-align: center;">在这里编写自定义内容</div>',
    }),
  },
  {
    type: 'float',
    label: '悬浮按钮',
    group: '基础',
    defaults: () => ({
      content: 'icon',
      icon: 'Service',
      image: '',
      text: '客服',
      link: '',
      position: 'right-bottom',
      offsetX: 24,
      offsetY: 24,
      size: 56,
    }),
  },
]

// 扩展物料与内置物料同类型时以扩展定义为准，避免组件库出现重复项。
const ALL_MATERIALS: MaterialDefinition[] = [
  ...MATERIALS.filter((item) => !EXTRA_MATERIALS.some((extra) => extra.type === item.type)),
  ...EXTRA_MATERIALS,
]

// 组件适用端：未标注的视为通用组件。
const TERMINALS: Record<string, 'pc' | 'wap'> = {
  notice: 'wap',
  coupon: 'wap',
  countdown: 'wap',
  contact: 'wap',
  gallery: 'pc',
  stats: 'pc',
  brand: 'pc',
  sidebar: 'pc',
  tabbar: 'wap',
}

function terminalOf(type: string): 'pc' | 'wap' | 'both' {
  return TERMINALS[type] || materialOf(type)?.terminal || 'both'
}

/** 按类型查找物料：应用专属物料优先，其次系统基础物料。 */
function materialOf(type: string): MaterialDefinition | undefined {
  return appMaterials.value.find((item) => item.type === type) || ALL_MATERIALS.find((item) => item.type === type)
}

// 物料自带背景色（如头图横幅的默认渐变），用于编辑区回显。
// 各物料内置的内外边距，用于编辑区回显默认值。
type SpacingKey = 'paddingX' | 'paddingY' | 'marginX' | 'marginY'

const DEFAULT_SPACING: Record<string, Partial<Record<SpacingKey, number>>> = {
  hero: { paddingX: 28, paddingY: 40 },
  notice: { paddingX: 14, paddingY: 10, marginX: 24, marginY: 12 },
  countdown: { paddingX: 18, paddingY: 18, marginX: 24, marginY: 12 },
  coupon: { paddingX: 16, paddingY: 14, marginX: 24, marginY: 12 },
  cta: { paddingX: 24, paddingY: 22 },
  contact: { paddingX: 18, paddingY: 18, marginX: 24, marginY: 12 },
  navbar: { paddingX: 32, paddingY: 14 },
  sidebar: { paddingX: 16, paddingY: 20 },
  tabbar: { paddingX: 0, paddingY: 0 },
  aiCreator: { paddingX: 32, paddingY: 56 },
  appEntries: { paddingX: 32, paddingY: 24 },
  apps: { paddingX: 32, paddingY: 28 },
  masonry: { paddingX: 32, paddingY: 28 },
  footer: { paddingX: 32, paddingY: 32 },
}

// 读取组件内外边距：已设置则用设置值（含 0），否则回退到物料默认值。
function spacingValue(key: SpacingKey): number {
  const block = selected.value
  if (!block) return 0
  const raw = block.props.style
  if (raw && typeof raw === 'object' && !Array.isArray(raw)) {
    const value = (raw as Record<string, unknown>)[key]
    if (value !== undefined && value !== null && value !== '') {
      const num = Number(value)
      return Number.isFinite(num) ? num : 0
    }
  }
  const preset = DEFAULT_SPACING[block.type]
  if (preset && preset[key] !== undefined) return preset[key] as number
  if (block.type === 'divider') return 0
  if (key === 'paddingX') return 24
  if (key === 'paddingY') return 22
  return 0
}

// 四向间距：上 / 右 / 下 / 左可分别设置，未设置的单边沿用成对值或物料默认值。
type SpacingSide = 'top' | 'right' | 'bottom' | 'left'
const SPACING_SIDES: Array<{ key: SpacingSide; label: string }> = [
  { key: 'top', label: '上' },
  { key: 'right', label: '右' },
  { key: 'bottom', label: '下' },
  { key: 'left', label: '左' },
]

// 应用容器的默认内间距：应用界面自带页面留白，迁移到容器后由这里统一回显与实际生效。
// WAP 端与真机页面一致，上 14、右 16、下 32、左 16；PC 端应用界面由站点页面外框留白，容器默认不加间距。
const APP_VIEW_PADDING: Record<'pc' | 'wap', Record<SpacingSide, number>> = {
  pc: { top: 0, right: 0, bottom: 0, left: 0 },
  wap: { top: 14, right: 16, bottom: 32, left: 16 },
}

function spacingSideKey(kind: 'padding' | 'margin', side: SpacingSide): string {
  return `${kind}${side.charAt(0).toUpperCase()}${side.slice(1)}`
}

function spacingSideValue(kind: 'padding' | 'margin', side: SpacingSide): number {
  const block = selected.value
  if (!block) return 0
  const raw = styleOf(block)[spacingSideKey(kind, side)]
  if (raw !== undefined && raw !== null && raw !== '') {
    const value = Number(raw)
    return Number.isFinite(value) ? value : 0
  }
  // 应用容器：未单独设置时回显容器默认内间距，与画布、用户端保持一致，避免显示成 0。
  if (block.type === 'appView' && kind === 'padding') {
    const pairKey = side === 'top' || side === 'bottom' ? 'paddingY' : 'paddingX'
    const pair = styleOf(block)[pairKey]
    if (pair !== undefined && pair !== null && pair !== '') {
      const value = Number(pair)
      if (Number.isFinite(value)) return value
    }
    return APP_VIEW_PADDING[isWap.value ? 'wap' : 'pc'][side]
  }
  const pairKey = side === 'top' || side === 'bottom' ? `${kind}Y` : `${kind}X`
  return spacingValue(pairKey as SpacingKey)
}

function setSpacingSide(kind: 'padding' | 'margin', side: SpacingSide, value: number | undefined) {
  setStyle(spacingSideKey(kind, side), value ?? 0)
}

// 各物料内部可独立设置样式的元素（标题、正文、按钮、卡片等）。
interface ElementDef {
  key: string
  label: string
}

const ELEMENT_DEFS: Record<string, ElementDef[]> = {
  hero: [
    { key: 'title', label: '主标题' },
    { key: 'subtitle', label: '副标题' },
    { key: 'button', label: '按钮' },
  ],
  image: [{ key: 'title', label: '图片说明' }],
  richText: [{ key: 'content', label: '正文' }],
  features: [
    { key: 'title', label: '区块标题' },
    { key: 'card', label: '卡片' },
    { key: 'cardIcon', label: '卡片图标' },
    { key: 'cardTitle', label: '卡片标题' },
    { key: 'cardDesc', label: '卡片描述' },
  ],
  apps: [
    { key: 'title', label: '区块标题' },
    { key: 'subtitle', label: '副标题' },
    { key: 'card', label: '卡片' },
    { key: 'cardTitle', label: '卡片标题' },
    { key: 'cardDesc', label: '卡片描述' },
  ],
  gallery: [
    { key: 'title', label: '区块标题' },
    { key: 'caption', label: '图片说明' },
  ],
  tabs: [
    { key: 'title', label: '区块标题' },
    { key: 'tab', label: '导航项' },
    { key: 'tabIcon', label: '导航图标' },
  ],
  faq: [
    { key: 'title', label: '区块标题' },
    { key: 'question', label: '问题' },
    { key: 'answer', label: '回答' },
  ],
  stats: [
    { key: 'title', label: '区块标题' },
    { key: 'item', label: '指标卡片' },
    { key: 'value', label: '数值' },
    { key: 'label', label: '说明' },
  ],
  brand: [
    { key: 'title', label: '区块标题' },
    { key: 'brandItem', label: '品牌项' },
  ],
  notice: [
    { key: 'text', label: '公告文字' },
    { key: 'linkText', label: '链接文案' },
  ],
  countdown: [
    { key: 'title', label: '标题' },
    { key: 'desc', label: '说明' },
    { key: 'cell', label: '时间块' },
    { key: 'value', label: '时间数值' },
    { key: 'label', label: '时间单位' },
  ],
  coupon: [
    { key: 'amount', label: '面额' },
    { key: 'condition', label: '使用门槛' },
    { key: 'title', label: '名称' },
    { key: 'expire', label: '有效期' },
    { key: 'code', label: '优惠码' },
    { key: 'button', label: '按钮' },
  ],
  cta: [
    { key: 'title', label: '标题' },
    { key: 'button', label: '按钮' },
  ],
  video: [{ key: 'title', label: '标题' }],
  contact: [
    { key: 'title', label: '标题' },
    { key: 'desc', label: '联系信息' },
    { key: 'button', label: '按钮' },
  ],
  navbar: [
    { key: 'brand', label: '品牌名称' },
    { key: 'link', label: '导航项' },
    { key: 'action', label: '按钮' },
    { key: 'actionPrimary', label: '主按钮' },
  ],
  sidebar: [
    { key: 'title', label: '标题' },
    { key: 'item', label: '菜单项' },
    { key: 'itemActive', label: '选中菜单' },
    { key: 'action', label: '底部按钮' },
    { key: 'actionPrimary', label: '底部主按钮' },
  ],
  tabbar: [
    { key: 'bar', label: '标签栏' },
    { key: 'item', label: '标签项' },
    { key: 'itemActive', label: '选中标签' },
  ],
  aiCreator: [
    { key: 'title', label: '主标题' },
    { key: 'box', label: '创作输入框' },
    { key: 'mode', label: '模式标签' },
    { key: 'placeholder', label: '输入框提示' },
    { key: 'attach', label: '附件按钮' },
    { key: 'hint', label: '底部提示' },
    { key: 'submit', label: '生成按钮' },
  ],
  appEntries: [
    { key: 'title', label: '区块标题' },
    { key: 'entry', label: '入口项' },
    { key: 'entryIcon', label: '入口图标' },
  ],
  masonry: [
    { key: 'title', label: '区块标题' },
    { key: 'filter', label: '筛选标签' },
    { key: 'itemTitle', label: '作品标题' },
    { key: 'itemDesc', label: '作品作者' },
  ],
  assets: [
    { key: 'title', label: '区块标题' },
    { key: 'filter', label: '筛选标签' },
    { key: 'itemTitle', label: '资产名称' },
  ],
  profile: [
    { key: 'name', label: '昵称' },
    { key: 'meta', label: '统计信息' },
    { key: 'points', label: '点数余额' },
    { key: 'button', label: '充值按钮' },
  ],
  footer: [
    { key: 'brand', label: '品牌名称' },
    { key: 'desc', label: '品牌介绍' },
    { key: 'link', label: '页脚链接' },
    { key: 'copyright', label: '版权信息' },
  ],
  section: [
    { key: 'title', label: '标题' },
    { key: 'subtitle', label: '副标题' },
    { key: 'text', label: '正文' },
    { key: 'button', label: '按钮' },
    { key: 'card', label: '卡片' },
    { key: 'cardTitle', label: '卡片标题' },
    { key: 'cardDesc', label: '卡片描述' },
  ],
}

const route = useRoute()
const router = useRouter()

const loading = ref(false)
const saving = ref(false)
const resetting = ref(false)
const template = ref<TemplateView | null>(null)
const isTemplateMode = computed(() => route.name === 'TenantTemplateEditor')
// 页面装修模式下，记录页面 key 与租户页面的映射，保存时逐页写回。
const pageIds = ref<Record<string, string>>({})
// 全局组件页（顶部导航/侧边栏/页脚/悬浮按钮「应用到所有页面」）按端单独存放，不在页面列表展示。
const GLOBAL_PAGE_KEY = '__global__'
const globalPageId = ref('')
const blocks = ref<DecoBlock[]>([])
const selectedId = ref('')
const savedSnapshot = ref('')
const savedBlocks = ref<DecoBlock[]>([])
const pageStyle = ref<Record<string, unknown>>({})
const savedStyle = ref<Record<string, unknown>>({})
const inspectorTab = ref<'page' | 'content' | 'style'>('content')

// ---- 模版多页面：一套模版包含首页、作品列表、应用中心、资产、我的等页面 ----
interface TemplatePage {
  key: string
  name: string
  blocks: DecoBlock[]
  style: Record<string, unknown>
}

const STANDARD_PAGES = [
  { key: 'home', name: '首页' },
  { key: 'works', name: '作品列表' },
  { key: 'apps', name: '应用列表' },
  { key: 'assets', name: '资产' },
  { key: 'me', name: '我的' },
]

// 全局组件（导航 / 侧边栏 / 底部标签栏 / 悬浮按钮）在每个页面各保留一份，切换页面后仍然可见。
const SHARED_BLOCK_TYPES = ['navbar', 'sidebar', 'tabbar', 'float']

const pages = ref<TemplatePage[]>([])
const activePageKey = ref('home')
const savedPages = ref<TemplatePage[]>([])

const activePage = computed(() => pages.value.find((page) => page.key === activePageKey.value) || null)
const missingStandardPages = computed(() => {
  const keys = new Set(pages.value.map((page) => page.key))
  return STANDARD_PAGES.filter((def) => !keys.has(def.key))
})

// ---- 应用专属物料：装修 app-<编码> 页面时，组件库合并系统基础物料与该应用物料 ----
const appMaterials = ref<MaterialDefinition[]>([])
// 应用清单声明的默认 UI JSON：应用容器缺少装修覆盖时按它渲染。
const appUiFallback = ref<unknown>(undefined)
const currentAppCode = computed(() => {
  const key = activePage.value?.key || ''
  return key.startsWith('app-') ? key.slice(4) : ''
})

// 内置应用物料来自共享注册表，插件应用物料来自清单 materials 声明。
async function loadAppMaterials() {
  appUiFallback.value = undefined
  const code = currentAppCode.value
  if (!code) {
    appMaterials.value = []
    return
  }
  const list: MaterialDefinition[] = appMaterialsOf(code).map((item) => ({ ...item }))
  try {
    const apps = await appApi.market()
    // 页面编码可能是历史别名（如 voice-studio），按规范编码匹配应用记录。
    const app = apps.find(
      (item) => item.code === code || builtinAppCodeOf(item.code) === builtinAppCodeOf(code),
    )
    if (app) {
      const { manifest } = parsePluginManifest(app.manifest || {})
      appUiFallback.value = manifest.ui
      for (const meta of manifest.materials || []) {
        if (list.some((item) => item.type === meta.type)) continue
        list.push({
          type: meta.type,
          label: meta.label,
          group: meta.group || '应用专属',
          scope: 'app',
          terminal: meta.terminal,
          defaults: () => ({ ...(meta.defaults || {}) }),
        })
      }
    }
  } catch {
    // 应用市场读取失败时仍可编辑内置应用物料。
  }
  appMaterials.value = list
}

watch(activePageKey, () => {
  void loadAppMaterials()
})

// 当前应用声明的物料类型：画布按应用物料预览，插件自定义物料也能识别。
const appMaterialTypes = computed(() => new Set(appMaterials.value.map((item) => item.type)))

// 快速配色方案与站点风格切换共用，定义在 @cs/page-schema。
const activeScheme = computed(() => {
  const accent = String(pageStyle.value.accent ?? '').trim().toLowerCase()
  const background = String(pageStyle.value.background ?? '').trim().toLowerCase()
  const hit = COLOR_SCHEMES.find(
    (item) => item.accent.toLowerCase() === accent && item.background.toLowerCase() === background,
  )
  return hit?.key || ''
})

// 拖拽状态：从组件库拖入或画布内排序。
const dragType = ref('')
const dragIndex = ref(-1)
const dropIndex = ref(-1)

const isWap = computed(() => template.value?.terminal === 'wap')
// 底部标签栏已升级为全局组件：配置独立保存在服务端，页面只保留「是否显示」开关。
const GLOBAL_TABBAR_ID = '__global_tabbar'
const globalTabbar = ref<DecoBlock | null>(null)
const globalEnabled = ref(false)
// 上次保存时的全局底部标签栏，供「还原」恢复。
const savedGlobal = ref<{ enabled: boolean; tabbar: DecoBlock | null }>({ enabled: false, tabbar: null })
const selected = computed(() => {
  if (selectedId.value === GLOBAL_TABBAR_ID) return globalTabbar.value
  return blocks.value.find((block) => block.id === selectedId.value) || null
})
// 悬浮组件独立渲染在画布浮层，按画布边缘定位，避免占用页面高度。
const floatBlocks = computed(() => blocks.value.filter((block) => block.type === 'float'))
// 页面级开关：勾选且全局组件启用时，画布才展示底部标签栏。
const pageShowsTabbar = computed(() => {
  const value = pageStyle.value.showTabbar
  return value === true || value === 'true' || value === 1
})
// 底部标签栏在画布内以浮层展示，保证始终贴住画布可视区底部且被手机外框裁剪。
const tabbarBlock = computed(() =>
  isWap.value && globalEnabled.value && pageShowsTabbar.value ? globalTabbar.value : null,
)
const dirty = computed(() => snapshot() !== savedSnapshot.value)
const previewVisible = ref(false)

// WAP 端按机型尺寸浏览，并支持 H5 / 微信小程序 / APP 三种容器外观。
const DEVICE_GROUPS = [
  {
    label: '手机',
    options: [
      { key: 'iphone-se', label: 'iPhone SE · 375×667', width: 375, height: 667 },
      { key: 'iphone-14', label: 'iPhone 14 · 390×844', width: 390, height: 844 },
      { key: 'iphone-max', label: 'iPhone 14 Pro Max · 430×932', width: 430, height: 932 },
      { key: 'android', label: 'Android · 360×800', width: 360, height: 800 },
    ],
  },
  {
    label: '平板',
    options: [
      { key: 'ipad-mini', label: 'iPad mini · 744×1133', width: 744, height: 1133 },
      { key: 'ipad', label: 'iPad · 820×1180', width: 820, height: 1180 },
      { key: 'ipad-pro', label: 'iPad Pro · 1024×1366', width: 1024, height: 1366 },
      { key: 'android-pad', label: 'Android 平板 · 800×1280', width: 800, height: 1280 },
    ],
  },
]
const DEVICE_PRESETS = DEVICE_GROUPS.flatMap((group) => group.options)
const CONTAINER_PRESETS = [
  { label: 'H5 浏览器', value: 'h5' },
  { label: '微信小程序', value: 'miniapp' },
  { label: 'APP', value: 'app' },
]
const previewContainer = ref('miniapp')
const previewDevice = ref('iphone-14')
const currentDevice = computed(
  () => DEVICE_PRESETS.find((item) => item.key === previewDevice.value) || DEVICE_PRESETS[1],
)

// 容器外框高度：小程序 = 状态栏 + 标题栏，APP = 状态栏，H5 = 地址栏。
const wapChromeHeight = computed(() => {
  if (previewContainer.value === 'miniapp') return 70
  if (previewContainer.value === 'app') return 28
  return 34
})

const pageCss = computed(() => styleToCss(pageStyle.value, true))

// 全屏浏览铺满视口：去掉页面最大宽度与内外边距，只保留背景、文字色等观感设置。
const previewPageCss = computed(() => {
  const css: CSSProperties = { ...pageCss.value }
  delete css.marginLeft
  delete css.marginRight
  delete css.paddingTop
  delete css.paddingBottom
  delete css.paddingLeft
  delete css.paddingRight
  return css
})

// 内容最大宽度（0 为自适应）：作用在页面内容层并居中，页面背景始终铺满整宽。
const pageWidth = computed(() => {
  const value = Number(pageStyle.value.maxWidth)
  return Number.isFinite(value) && value > 0 ? value : 0
})

const pageInnerCss = computed<CSSProperties>(() => {
  if (!pageWidth.value) return {}
  return { maxWidth: `${pageWidth.value}px`, marginLeft: 'auto', marginRight: 'auto' }
})

// 侧边栏固定为页面左侧整列，正文内容整体右移，避免与侧边栏上下堆叠。
const sidebarBlock = computed(() => blocks.value.find((block) => block.type === 'sidebar') || null)
const sidebarWidth = computed(() => (sidebarBlock.value ? propNumber(sidebarBlock.value, 'width', 200) : 200))
const sidebarCollapsedWidth = computed(() =>
  sidebarBlock.value ? propNumber(sidebarBlock.value, 'collapsedWidth', 64) : 64,
)
// 收起状态由侧边栏组件内部切换并回传，画布与浏览区据此调整正文留白。
const sidebarCollapsed = ref(false)
const sidebarOffset = computed(() => (sidebarCollapsed.value ? sidebarCollapsedWidth.value : sidebarWidth.value))

const innerCss = computed<CSSProperties>(() => {
  const css: CSSProperties = { ...pageInnerCss.value }
  if (sidebarBlock.value) {
    css.position = 'relative'
    css.paddingLeft = `${sidebarOffset.value}px`
  }
  return css
})

// 滚动过程中隐藏组件悬停效果，避免鼠标经过时描边、角标闪烁。
const canvasScrolling = ref(false)
let canvasScrollTimer: number | undefined

function onCanvasScroll() {
  canvasScrolling.value = true
  hoverTools.value = null
  window.clearTimeout(canvasScrollTimer)
  canvasScrollTimer = window.setTimeout(() => {
    canvasScrolling.value = false
  }, 180)
}

// 组件悬停操作层：类型标签在框外左侧，操作按钮在框外右侧竖向排列。
// 以组件在视口中的矩形定位，避免被画布的滚动容器裁剪。
const hoverTools = ref<{
  index: number
  left: number
  badgeTop: number
  toolsLeft: number
  toolsTop: number
} | null>(null)
let hoverHideTimer = 0

// 长组件的中线可能滚出可视区，把操作层收敛在画布可视范围内。
function setHoverAnchor(index: number, rect: DOMRect) {
  const view = canvasViewportRef.value?.getBoundingClientRect()
  const viewTop = (view?.top ?? 0) + 10
  const viewBottom = (view?.bottom ?? window.innerHeight) - 10
  hoverTools.value = {
    index,
    // 悬浮按钮可能贴近窗口边缘，标签与操作条都收敛在可视范围内。
    left: Math.max(rect.left - 8, 86),
    badgeTop: Math.min(Math.max(rect.top, viewTop), viewBottom - 26),
    toolsLeft: Math.min(rect.right - 4, window.innerWidth - 116),
    toolsTop: Math.min(Math.max(rect.top + rect.height / 2 - 74, viewTop), viewBottom - 156),
  }
}

function onBlockHover(index: number, event: MouseEvent) {
  const target = event.currentTarget as HTMLElement | null
  if (!target) return
  window.clearTimeout(hoverHideTimer)
  setHoverAnchor(index, target.getBoundingClientRect())
}

// 悬浮组件与底部标签栏的占位块高度为 0，只能按真实元素的位置取锚点。
function onFloatHover(id: string, event: MouseEvent) {
  const target = (event.target as Element | null)?.closest('.pv-float, .pv-tabbar') as HTMLElement | null
  const index = blocks.value.findIndex((block) => block.id === id)
  if (!target || index < 0) return
  window.clearTimeout(hoverHideTimer)
  setHoverAnchor(index, target.getBoundingClientRect())
}

function keepHover() {
  window.clearTimeout(hoverHideTimer)
}

// 从组件移到框外按钮需要一点时间，延迟隐藏避免操作条闪没。
function scheduleHoverHide() {
  window.clearTimeout(hoverHideTimer)
  hoverHideTimer = window.setTimeout(() => {
    hoverTools.value = null
  }, 240)
}

function runHoverAction(action: (index: number, step: number) => void, step = 0) {
  const index = hoverTools.value?.index
  hoverTools.value = null
  if (index === undefined) return
  action(index, step)
}

// 画布舞台自身作为滚动容器，它的可视高度用于侧边栏吸附时占满一屏。
const canvasViewportRef = ref<HTMLElement | null>(null)
const canvasViewportHeight = ref(0)
// 画布滚动区可用宽高（去掉内边距），用于按机型比例等比缩放 WAP 外框。
const canvasAreaWidth = ref(0)
const canvasAreaHeight = ref(0)
let canvasResizeObserver: ResizeObserver | null = null

function measureCanvasViewport() {
  const el = canvasViewportRef.value
  if (!el) return
  canvasViewportHeight.value = el.clientHeight
  // 缩放比例按滚动区可用空间计算，避免用已缩放的外框高度造成循环。
  const area = el.closest('.canvas__scroll') as HTMLElement | null
  if (!area) return
  const style = window.getComputedStyle(area)
  const padX = parseFloat(style.paddingLeft) + parseFloat(style.paddingRight)
  const padY = parseFloat(style.paddingTop) + parseFloat(style.paddingBottom)
  canvasAreaWidth.value = Math.max(area.clientWidth - padX, 0)
  canvasAreaHeight.value = Math.max(area.clientHeight - padY, 0)
}

// WAP 外框按机型真实尺寸渲染，再等比缩放到可视区，保证各机型宽高比与页面排版一致。
const wapFrame = computed(() => {
  const device = currentDevice.value
  const areaWidth = canvasAreaWidth.value
  const areaHeight = canvasAreaHeight.value
  const scale = areaWidth && areaHeight
    ? Math.min(areaWidth / device.width, areaHeight / device.height, 1)
    : 1
  return {
    width: device.width,
    height: device.height,
    scale,
    scaledHeight: Math.round(device.height * scale),
  }
})

// WAP 外框占位高度按缩放后的尺寸预留，避免外层出现空白或滚动条。
const frameCss = computed<CSSProperties>(() => {
  if (!isWap.value) return {}
  return { height: `${wapFrame.value.scaledHeight}px` }
})

// 画布默认最多预览 920px，设置更宽时按真实宽度展示（画布可横向滚动）。
const stageCss = computed<CSSProperties>(() => {
  const css: Record<string, string> = {}
  if (pageWidth.value > 920) css.maxWidth = `${pageWidth.value}px`
  // 固定侧边栏需要知道画布可视高度，才能吸附时刚好占满一屏。
  if (canvasViewportHeight.value > 0) css['--canvas-vh'] = `${canvasViewportHeight.value}px`
  // WAP 外框按机型真实尺寸渲染，再用 transform 等比缩放到可视区。
  if (isWap.value) {
    css['--wap-width'] = `${wapFrame.value.width}px`
    css['--wap-height'] = `${wapFrame.value.height}px`
    css['--wap-scale'] = String(wapFrame.value.scale)
    css['--wap-chrome'] = `${wapChromeHeight.value}px`
  }
  return css as CSSProperties
})

// 吸顶组件（顶部导航、快捷导航）在画布内由外层块承担 sticky，
// 外层高度等于整页高度，滚动时才能真正吸附。
function blockSticky(block: DecoBlock) {
  return (block.type === 'navbar' || block.type === 'tabs') && propBoolean(block, 'sticky')
}

// 左侧组件库按分组展示，并按模版端类型过滤（含通用组件）。
// 应用页先展示该应用的专属物料，再列出系统基础物料（基础物料不受限）。
// 应用容器与应用专属物料同属该应用的能力，合并到同一个分组，便于集中查找。
const groups = computed(() => {
  const target = template.value?.terminal === 'wap' ? 'wap' : 'pc'
  const map = new Map<string, MaterialDefinition[]>()
  const isAppPage = Boolean(currentAppCode.value)
  const appGroup = appMaterials.value[0]?.group || '应用专属'
  const source = isAppPage ? [...appMaterials.value, ...ALL_MATERIALS] : ALL_MATERIALS
  const seen = new Set<string>()
  for (const material of source) {
    // 底部标签栏由全局组件统一配置，不再作为页面物料添加。
    if (material.type === 'tabbar') continue
    // 应用交互区由应用界面 JSON 提供，不作为独立物料插入；
    // 推荐文案 / 作品列表作为容器内容，公开作品列表也不在应用页提供。
    const appDef = appMaterialDefinition(material.type)
    if (appDef?.view === 'composer' || appDef?.inline) continue
    if (isAppPage && material.type === 'masonry') continue
    if (seen.has(material.type)) continue
    seen.add(material.type)
    const terminal = terminalOf(material.type)
    if (terminal !== 'both' && terminal !== target) continue
    const groupName = isAppPage && material.type === 'appView' ? appGroup : material.group
    const group = map.get(groupName) || []
    // 应用容器放在应用分组最前面，其余物料保持原有顺序。
    if (isAppPage && material.type === 'appView') group.unshift(material)
    else group.push(material)
    map.set(groupName, group)
  }
  return Array.from(map, ([name, items]) => ({ name, items }))
})

function snapshot() {
  // 全局底部标签栏随装修一起保存，改动也要计入未保存状态。
  return JSON.stringify({
    pages: pagesPayload(),
    tabbar: globalEnabled.value ? globalTabbar.value : null,
  })
}

function cloneStyle(style?: Record<string, unknown>): Record<string, unknown> {
  return JSON.parse(JSON.stringify(style || {})) as Record<string, unknown>
}

// 把样式配置转换成内联 CSS，供画布实时预览。
function styleToCss(raw: Record<string, unknown>, page = false): CSSProperties {
  const css: CSSProperties = {}
  const str = (key: string) => String(raw[key] ?? '').trim()
  const num = (key: string) => {
    const value = Number(raw[key])
    return Number.isFinite(value) ? value : 0
  }
  if (str('background')) css.background = str('background')
  if (str('backgroundImage')) {
    css.backgroundImage = `url(${str('backgroundImage')})`
    const fit = str('imageFit')
    css.backgroundSize = fit === 'fill' ? '100% 100%' : fit === 'none' ? 'auto' : fit || 'cover'
    css.backgroundPosition = 'center'
    css.backgroundRepeat = 'no-repeat'
  }
  if (str('color')) css.color = str('color')
  if (page && num('fontSize') > 0) css.fontSize = `${num('fontSize')}px`
  if (num('radius') > 0) css.borderRadius = `${num('radius')}px`
  if (page && num('paddingY') > 0) {
    css.paddingTop = `${num('paddingY')}px`
    css.paddingBottom = `${num('paddingY')}px`
  }
  if (page && num('paddingX') > 0) {
    css.paddingLeft = `${num('paddingX')}px`
    css.paddingRight = `${num('paddingX')}px`
  }
  // 主色以 CSS 变量下发，按钮 / 高亮等元素统一跟随配色方案。
  if (page && str('accent')) {
    (css as Record<string, unknown>)['--pv-accent'] = str('accent')
  }
  // 页面底色下发给物料：吸顶导航滚动后的默认背景等跟随页面配色。
  if (page && str('background')) {
    (css as Record<string, unknown>)['--pv-page-bg'] = str('background')
  }
  // 物料内部表面色：按页面明暗下发，卡片、输入框、边框自动适配暗色主题。
  if (page) Object.assign(css, pageThemeVars(raw))
  // 内容最大宽度不再约束页面容器，改由 pageInnerCss 作用在内容层，保证背景仍铺满整宽。
  // 组件最大宽度：只收窄组件自身并在页面内容区居中。
  if (!page && num('maxWidth') > 0) {
    css.maxWidth = `${num('maxWidth')}px`
    css.marginLeft = 'auto'
    css.marginRight = 'auto'
  }
  const align = str('align')
  if (align) css.textAlign = align as CSSProperties['textAlign']
  return css
}

function styleOf(block: DecoBlock): Record<string, unknown> {
  const value = block.props.style
  if (!value || typeof value !== 'object' || Array.isArray(value)) return {}
  return value as Record<string, unknown>
}

function blockCss(block: DecoBlock): CSSProperties {
  const style = styleOf(block)
  const css = styleToCss(style)
  const num = (key: string) => {
    const value = Number(style[key])
    return Number.isFinite(value) ? value : 0
  }
  const has = (key: string) => style[key] !== undefined && style[key] !== null && style[key] !== ''
  // 其他组件的背景由 BlockPreview 根节点绘制；外层再画一次会让外间距落在背景内部，看起来像内边距。
  // 应用容器的界面由 UI JSON 渲染、不读取区块样式，背景与内边距需要外层容器绘制，保证画布与前台一致。
  if (block.type === 'appView') {
    // PC 画布：应用组件不绘制页面留白，这里按区块样式绘制。
    // WAP 画布：移动端复刻组件按容器下发的内间距变量绘制，这里不再叠加。
    if (!isWap.value) {
      const pad = (key: string, pairKey: string, prop: 'paddingTop' | 'paddingRight' | 'paddingBottom' | 'paddingLeft') => {
        if (has(key)) css[prop] = `${num(key)}px`
        else if (has(pairKey)) css[prop] = `${num(pairKey)}px`
      }
      pad('paddingTop', 'paddingY', 'paddingTop')
      pad('paddingRight', 'paddingX', 'paddingRight')
      pad('paddingBottom', 'paddingY', 'paddingBottom')
      pad('paddingLeft', 'paddingX', 'paddingLeft')
    }
  } else {
    delete css.background
    delete css.backgroundImage
  }
  // 四向外边距：单边优先，未设置时回退到上下 / 左右成对值。
  const marginSide = (key: string, pair: string, prop: 'marginTop' | 'marginRight' | 'marginBottom' | 'marginLeft') => {
    if (has(key)) css[prop] = `${num(key)}px`
    else if (has(pair)) css[prop] = `${num(pair)}px`
  }
  marginSide('marginTop', 'marginY', 'marginTop')
  marginSide('marginRight', 'marginX', 'marginRight')
  marginSide('marginBottom', 'marginY', 'marginBottom')
  marginSide('marginLeft', 'marginX', 'marginLeft')
  return css
}

function styleStr(key: string): string {
  if (!selected.value) return ''
  const value = styleOf(selected.value)[key]
  return value === undefined || value === null ? '' : String(value)
}

function styleNum(key: string): number {
  if (!selected.value) return 0
  const value = Number(styleOf(selected.value)[key])
  return Number.isFinite(value) ? value : 0
}

function setStyle(key: string, value: unknown) {
  if (!selected.value) return
  const next = { ...styleOf(selected.value) }
  if (value === '' || value === undefined || value === null) delete next[key]
  else next[key] = value
  selected.value.props.style = next
}

function clearStyle() {
  if (!selected.value) return
  selected.value.props.style = {}
}

function pageStyleValue(key: string): string {
  const value = pageStyle.value[key]
  return value === undefined || value === null ? '' : String(value)
}

function pageStyleNumber(key: string): number {
  const value = Number(pageStyle.value[key])
  return Number.isFinite(value) ? value : 0
}

function setPageStyle(key: string, value: unknown) {
  const next = { ...pageStyle.value }
  if (value === '' || value === undefined || value === null || value === 0) delete next[key]
  else next[key] = value
  pageStyle.value = next
}

function terminalLabel(value?: string) {
  return value === 'wap' ? 'WAP 端' : 'PC 端'
}

function fieldsOf(type: string) {
  if (FIELDS[type]) return FIELDS[type]
  // 应用专属物料按渲染方式提供通用内容字段。
  const def = appMaterialDefinition(type)
  if (type === 'appView' || def?.view === 'composer') return APP_VIEW_FIELDS
  if (def?.view === 'works') return APP_WORKS_FIELDS
  return []
}

// 个人信息的元素随展示样式与开关变化：不同布局实际渲染的内容不同，避免设置无效项。
function profileElementDefs(block: DecoBlock): ElementDef[] {
  const layout = profileLayoutOf(block)
  // 元素样式按展示样式分开存储（如 center.name），各样式互不影响。
  const defs: ElementDef[] = [{ key: `${layout}.name`, label: '昵称' }]
  if (block.props.showStats !== false && layout !== 'row') {
    defs.push({ key: `${layout}.meta`, label: layout === 'center' ? '昵称下方统计' : '统计信息' })
  }
  if (block.props.showPoints !== false && (layout === 'center' || layout === 'cover')) {
    defs.push({ key: `${layout}.points`, label: '点数余额' })
    defs.push({ key: `${layout}.button`, label: '充值按钮' })
  }
  return defs
}

function elementsOf(type: string) {
  if (type === 'profile' && selected.value) return profileElementDefs(selected.value)
  return ELEMENT_DEFS[type] || []
}

// 元素级样式：存在 props.elements.<key> 中，随装修一起保存。
function elementStyle(key: string): Record<string, unknown> {
  const raw = selected.value?.props.elements
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return {}
  const value = (raw as Record<string, unknown>)[key]
  return value && typeof value === 'object' && !Array.isArray(value) ? (value as Record<string, unknown>) : {}
}

// 元素内置默认样式，编辑区需要回显这些值，否则会显示为 0 / 空。
type ElementStyleDefault = Partial<
  Record<
    | 'fontSize'
    | 'color'
    | 'background'
    | 'borderWidth'
    | 'borderColor'
    | 'radius'
    | 'paddingX'
    | 'paddingY'
    | 'marginTop'
    | 'marginBottom'
    | 'marginLeft'
    | 'marginRight'
    | 'align',
    string | number
  >
>

const SOLID_BUTTON: ElementStyleDefault = {
  fontSize: 13,
  color: '#ffffff',
  background: '#2f6bff',
  radius: 999,
  paddingX: 18,
  paddingY: 8,
}

const ELEMENT_DEFAULTS: Record<string, Record<string, ElementStyleDefault>> = {
  hero: {
    title: { fontSize: 30, marginBottom: 10 },
    subtitle: { fontSize: 14, marginBottom: 18 },
    button: { fontSize: 13, color: '#2f6bff', background: '#ffffff', radius: 999, paddingX: 18, paddingY: 8 },
  },
  image: {
    title: { fontSize: 12, color: '#6b7280', paddingX: 2, paddingY: 6 },
  },
  richText: {
    content: { color: '#374151' },
  },
  features: {
    title: { fontSize: 17, marginBottom: 12 },
    card: { radius: 10, paddingX: 14, paddingY: 14 },
    cardDesc: { fontSize: 13, color: '#6b7280', marginTop: 6 },
  },
  apps: {
    title: { fontSize: 20, marginBottom: 14 },
    subtitle: { fontSize: 13, color: '#6b7280' },
    card: { radius: 10, paddingX: 14, paddingY: 14, borderWidth: 1, borderColor: '#e2e8f0' },
    cardTitle: { fontSize: 14, color: '#0f172a' },
    cardDesc: { fontSize: 12, color: '#94a3b8' },
  },
  gallery: {
    title: { fontSize: 17, marginBottom: 12 },
    caption: { fontSize: 12, color: '#374151', paddingX: 8, paddingY: 6 },
  },
  tabs: {
    title: { fontSize: 17, marginBottom: 12 },
    tab: { fontSize: 12, color: '#334155', radius: 999, paddingX: 14, paddingY: 6 },
  },
  faq: {
    title: { fontSize: 17, marginBottom: 12 },
    answer: { fontSize: 13, color: '#6b7280', marginTop: 4, marginBottom: 12 },
  },
  stats: {
    title: { fontSize: 17, marginBottom: 12 },
    item: { radius: 12, background: '#f8fafc', paddingX: 14, paddingY: 14, align: 'center' },
    value: { fontSize: 20, color: '#2f6bff' },
    label: { fontSize: 12, color: '#6b7280' },
  },
  brand: {
    title: { fontSize: 17, marginBottom: 12 },
    brandItem: { fontSize: 12, color: '#374151', radius: 10, paddingX: 16, paddingY: 12 },
  },
  notice: {
    text: { fontSize: 12, color: '#b45309' },
    linkText: { fontSize: 12, color: '#b45309' },
  },
  countdown: {
    title: { color: '#ffffff' },
    desc: { fontSize: 12, color: '#b9c6d8', marginTop: 4 },
    cell: { background: 'rgba(255, 255, 255, 0.12)', radius: 10, paddingX: 4, paddingY: 6, align: 'center' },
    value: { fontSize: 18 },
    label: { fontSize: 11, color: '#b9c6d8' },
  },
  coupon: {
    amount: { fontSize: 22, color: '#e26a00', align: 'center' },
    condition: { fontSize: 11, color: '#a16207' },
    title: { fontSize: 14 },
    expire: { fontSize: 12, color: '#a16207', marginTop: 4 },
    code: { fontSize: 11, color: '#b45309', background: '#ffe7cf', radius: 6, paddingX: 8, paddingY: 1 },
    button: { fontSize: 12, color: '#ffffff', background: '#e26a00', paddingX: 12, paddingY: 6 },
  },
  cta: {
    button: SOLID_BUTTON,
  },
  video: {
    title: { fontSize: 17, marginBottom: 12 },
  },
  contact: {
    desc: { fontSize: 12, color: '#6b7280', marginTop: 4 },
    button: SOLID_BUTTON,
  },
  navbar: {
    brand: { fontSize: 16, color: '#0f172a' },
    link: { fontSize: 13, color: '#475569' },
    action: { fontSize: 13, color: '#0f172a', background: '#f1f5f9', radius: 8, paddingX: 14, paddingY: 8 },
    actionPrimary: { fontSize: 13, color: '#ffffff', background: '#2f6bff', radius: 8, paddingX: 16, paddingY: 8 },
  },
  sidebar: {
    title: { fontSize: 13, color: '#94a3b8' },
    item: { fontSize: 14, color: '#475569', radius: 10, paddingX: 12, paddingY: 10 },
    itemActive: { fontSize: 14, color: '#2f6bff', background: '#eef4ff', radius: 10, paddingX: 12, paddingY: 10 },
    action: { fontSize: 13, color: '#475569', background: '#f1f5f9', radius: 8, paddingX: 12, paddingY: 10 },
    actionPrimary: { fontSize: 13, color: '#ffffff', background: '#2f6bff', radius: 8, paddingX: 12, paddingY: 10 },
  },
  tabbar: {
    bar: { background: '#ffffff', paddingX: 8, paddingY: 6 },
    item: { fontSize: 11, color: '#94a3b8' },
    itemActive: { fontSize: 11, color: '#2f6bff' },
  },
  aiCreator: {
    title: { fontSize: 24, marginBottom: 18 },
    box: { radius: 18, paddingX: 16, paddingY: 16, borderWidth: 1, borderColor: '#e8eefb' },
    mode: { fontSize: 13, color: '#475569', radius: 999, paddingX: 12, paddingY: 5 },
    placeholder: { fontSize: 14, color: '#94a3b8' },
    attach: { fontSize: 12, color: '#475569' },
    hint: { fontSize: 12, color: '#94a3b8' },
    submit: { fontSize: 14, color: '#ffffff', background: '#2f6bff', radius: 10, paddingX: 22, paddingY: 10 },
  },
  appEntries: {
    title: { fontSize: 16, marginBottom: 12 },
    entry: { fontSize: 13, color: '#334155' },
  },
  masonry: {
    title: { fontSize: 20, marginBottom: 14 },
    filter: { fontSize: 13, color: '#64748b' },
    itemTitle: { fontSize: 13, color: '#ffffff' },
    itemDesc: { fontSize: 12, color: 'rgba(255, 255, 255, 0.8)' },
  },
  footer: {
    brand: { fontSize: 16, color: '#ffffff' },
    desc: { fontSize: 12, color: '#94a3b8' },
    link: { fontSize: 12, color: '#94a3b8' },
    copyright: { fontSize: 12, color: '#64748b' },
  },
  section: {
    title: { fontSize: 17, marginBottom: 12 },
    subtitle: { fontSize: 13, color: '#6b7280' },
    text: { color: '#4b5563', marginTop: 8 },
    button: SOLID_BUTTON,
    card: { radius: 10, paddingX: 14, paddingY: 14 },
    cardDesc: { fontSize: 13, color: '#6b7280', marginTop: 6 },
  },
}

function elementDefault(key: string, prop: string): unknown {
  // 元素 key 可能带展示样式前缀（如 center.name），默认值按基础 key 查找。
  const base = key.includes('.') ? key.split('.').pop() || key : key
  return ELEMENT_DEFAULTS[selected.value?.type || '']?.[base]?.[prop as keyof ElementStyleDefault]
}

function elementStr(key: string, prop: string): string {
  const value = elementStyle(key)[prop]
  if (value === undefined || value === null || value === '') return String(elementDefault(key, prop) ?? '')
  return String(value)
}

function elementNum(key: string, prop: string): number {
  const raw = elementStyle(key)[prop]
  if (raw !== undefined && raw !== null && raw !== '') {
    const value = Number(raw)
    return Number.isFinite(value) ? value : 0
  }
  const fallback = Number(elementDefault(key, prop))
  return Number.isFinite(fallback) ? fallback : 0
}

// 元素四向间距：单边优先，其次元素默认值，最后回退到上下 / 左右成对值。
function elementSpacingValue(key: string, kind: 'padding' | 'margin', side: SpacingSide): number {
  const prop = spacingSideKey(kind, side)
  const raw = elementStyle(key)[prop]
  if (raw !== undefined && raw !== null && raw !== '') {
    const value = Number(raw)
    return Number.isFinite(value) ? value : 0
  }
  const def = elementDefault(key, prop)
  if (def !== undefined && def !== null && def !== '') {
    const value = Number(def)
    return Number.isFinite(value) ? value : 0
  }
  const pairKey = side === 'top' || side === 'bottom' ? `${kind}Y` : `${kind}X`
  return elementNum(key, pairKey)
}

function setElementStyle(key: string, prop: string, value: unknown) {
  if (!selected.value) return
  const current = selected.value.props.elements
  const map =
    current && typeof current === 'object' && !Array.isArray(current)
      ? { ...(current as Record<string, unknown>) }
      : {}
  const target = { ...elementStyle(key) }
  // 有默认值的元素允许显式设为 0，避免改回内置值。
  const removableZero = value === 0 && elementDefault(key, prop) === undefined
  if (value === '' || value === undefined || value === null || removableZero) delete target[prop]
  else target[prop] = value
  if (Object.keys(target).length) map[key] = target
  else delete map[key]
  selected.value.props.elements = map
}

function resetElements() {
  if (selected.value) selected.value.props.elements = {}
}

// ---- 页面管理 ----
function clonePage(page: TemplatePage): TemplatePage {
  return { key: page.key, name: page.name, blocks: cloneBlocks(page.blocks), style: cloneStyle(page.style) }
}

function parsePages(raw: unknown): TemplatePage[] {
  if (!Array.isArray(raw)) return []
  const list: TemplatePage[] = []
  for (const entry of raw) {
    if (!entry || typeof entry !== 'object') continue
    const item = entry as Record<string, unknown>
    const key = String(item.key ?? '').trim()
    if (!key || list.some((page) => page.key === key)) continue
    list.push({
      key,
      name: String(item.name ?? '').trim() || key,
      blocks: cloneBlocks(Array.isArray(item.blocks) ? (item.blocks as DecoBlock[]) : []),
      style: cloneStyle(
        item.style && typeof item.style === 'object' && !Array.isArray(item.style)
          ? (item.style as Record<string, unknown>)
          : {},
      ),
    })
  }
  return list
}

function plainPages(list: TemplatePage[]): TemplatePage[] {
  return list.map((page) => clonePage(page))
}

// 当前编辑中的物料与样式优先，其余页面取已同步的内容。
function pagesPayload(): TemplatePage[] {
  // tabbar 物料已迁移为全局组件，保存页面时统一剔除。
  return pages.value.map((page) => {
    const pageBlocks = (page.key === activePageKey.value ? blocks.value : page.blocks).filter(
      (block) => block.type !== 'tabbar',
    )
    return page.key === activePageKey.value
      ? { ...page, blocks: pageBlocks, style: pageStyle.value }
      : { ...page, blocks: pageBlocks }
  })
}

// 把画布上的物料与样式写回当前页面，切换 / 保存前调用。
function syncActivePage() {
  const index = pages.value.findIndex((page) => page.key === activePageKey.value)
  if (index < 0) return
  pages.value[index] = { ...pages.value[index], blocks: blocks.value, style: pageStyle.value }
}

// 新页面沿用当前页面的全局组件（导航 / 侧边栏 / 底部标签栏 / 悬浮按钮）。
function copySharedBlocks(target: DecoBlock[], source: DecoBlock[]): DecoBlock[] {
  const used = new Set(target.map((block) => block.type))
  const head: DecoBlock[] = []
  const tail: DecoBlock[] = []
  for (const block of source) {
    if (!SHARED_BLOCK_TYPES.includes(block.type) || used.has(block.type)) continue
    used.add(block.type)
    const copy = cloneBlocks([block])[0]
    copy.id = newBlockId()
    if (block.type === 'navbar' || block.type === 'sidebar') head.push(copy)
    else tail.push(copy)
  }
  return [...head, ...target, ...tail]
}

function starterBlock(type: string, overrides: Record<string, unknown> = {}): DecoBlock {
  const material = materialOf(type)
  return createBlock(type, { ...(material ? material.defaults() : {}), ...overrides })
}

// 标准页面的初始物料。
function starterBlocksFor(key: string, wap: boolean): DecoBlock[] {
  if (key === 'works') return [starterBlock('masonry', { title: '作品列表' })]
  if (key === 'apps') {
    return wap
      ? [starterBlock('apps', { title: '应用中心', subtitle: '已开通的应用会展示在这里。' })]
      : [starterBlock('features', { title: '应用中心', layout: 'grid3' })]
  }
  if (key === 'assets') return [starterBlock('assets', { title: '我的资产' })]
  if (key === 'me') return [starterBlock('profile', { layout: wap ? 'center' : 'card' })]
  return []
}

// 旧模版没有页面数据时：以现有物料作为首页，补齐全套标准页面。
function buildStandardPages(
  wap: boolean,
  homeBlocks: DecoBlock[],
  homeStyle: Record<string, unknown>,
): TemplatePage[] {
  const home = cloneBlocks(homeBlocks)
  return STANDARD_PAGES.map((def, index) => {
    if (index === 0) {
      return { key: def.key, name: def.name, blocks: home, style: cloneStyle(homeStyle) }
    }
    return {
      key: def.key,
      name: def.name,
      blocks: copySharedBlocks(starterBlocksFor(def.key, wap), home),
      style: cloneStyle(homeStyle),
    }
  })
}

function applyPages(list: TemplatePage[], preferKey?: string) {
  // 旧应用装修页：容器外单独摆放的推荐文案 / 作品列表并入容器内容，保存后生效。
  const terminal = template.value?.terminal === 'wap' ? 'wap' : 'pc'
  const migrated = list.map((page) => {
    if (!page.key.startsWith('app-')) return page
    const code = page.key.slice(4)
    if (!code) return page
    return { ...page, blocks: mergeAppMaterialsIntoContainer(page.blocks, code, terminal) }
  })
  pages.value = plainPages(migrated)
  const target =
    (preferKey && pages.value.find((page) => page.key === preferKey)) ||
    pages.value.find((page) => page.key === 'home') ||
    pages.value[0]
  activePageKey.value = target?.key || 'home'
  blocks.value = cloneBlocks((target?.blocks || []).filter((block) => block.type !== 'tabbar'))
  pageStyle.value = cloneStyle(target?.style || {})
  sidebarCollapsed.value = false
  // 当前页面若是应用装修页，同步加载该应用专属物料。
  void loadAppMaterials()
}

// 统一用服务端返回的数据回填编辑器（页面优先，兼容仅物料 / 样式的旧数据）。
async function applyView(view: TemplateView, preferKey?: string) {
  template.value = view
  const style = cloneStyle(view.style)
  const list = parsePages(style.pages)
  delete style.pages
  if (!list.length) {
    list.push({ key: 'home', name: '首页', blocks: cloneBlocks(view.blocks || []), style })
  }
  applyPages(list, preferKey)
  await loadGlobalComponent()
  savedGlobal.value = {
    enabled: globalEnabled.value,
    tabbar: globalTabbar.value ? cloneBlocks([globalTabbar.value])[0] : null,
  }
  savedPages.value = plainPages(pages.value)
  savedBlocks.value = cloneBlocks(blocks.value)
  savedStyle.value = cloneStyle(pageStyle.value)
  savedSnapshot.value = snapshot()
  selectedId.value = ''
  inspectorTab.value = 'page'
  hoverTools.value = null
}

// 默认的全局底部标签栏配置（未配置过时用于展示与编辑）。
function defaultGlobalTabbar(): DecoBlock {
  const block = starterBlock('tabbar', {
    items: [
      { label: '首页', icon: 'HomeFilled', link: '/' },
      { label: '资产', icon: 'Timer', link: '/assets' },
      { label: '我的', icon: 'User', link: '/profile' },
    ],
  })
  block.id = GLOBAL_TABBAR_ID
  return block
}

// 读取全局组件（WAP 底部标签栏），默认关闭。
async function loadGlobalComponent() {
  if (!isWap.value) return
  try {
    const res = await decorationApi.global('wap')
    const found = (res.blocks || []).find((block) => block.type === 'tabbar')
    globalEnabled.value = Boolean(res.enabled)
    if (found) {
      found.id = GLOBAL_TABBAR_ID
      globalTabbar.value = found
    } else if (!globalTabbar.value) {
      globalTabbar.value = defaultGlobalTabbar()
    }
  } catch {
    if (!globalTabbar.value) globalTabbar.value = defaultGlobalTabbar()
  }
}

function editGlobalTabbar() {
  // 配置还在读取或读取失败时兜底用默认标签栏，保证右侧能立即编辑。
  if (!globalTabbar.value) globalTabbar.value = defaultGlobalTabbar()
  selectedId.value = GLOBAL_TABBAR_ID
  inspectorTab.value = 'content'
}

// 全局组件不再单独保存：编辑标签栏后随顶部「保存装修」一起提交。

function pageKey(): string {
  let key = `page-${Date.now().toString(36)}`
  while (pages.value.some((page) => page.key === key)) key += 'x'
  return key
}

function switchPage(key: string) {
  if (!key || key === activePageKey.value) return
  syncActivePage()
  const target = pages.value.find((page) => page.key === key)
  if (!target) return
  activePageKey.value = key
  blocks.value = cloneBlocks(target.blocks.filter((block) => block.type !== 'tabbar'))
  pageStyle.value = cloneStyle(target.style)
  selectedId.value = ''
  inspectorTab.value = 'page'
  hoverTools.value = null
  sidebarCollapsed.value = false
}

async function addPage() {
  // 先输入名称，取消则不创建页面。
  const name = await ElMessageBox.prompt('页面名称', '新建页面', {
    inputValue: `新页面 ${pages.value.length + 1}`,
    confirmButtonText: '创建',
    cancelButtonText: '取消',
    inputValidator: (value: string) => (String(value || '').trim() ? true : '请输入页面名称'),
  })
    .then((result) => String(result.value || '').trim())
    .catch(() => '')
  if (!name) return
  syncActivePage()
  const page: TemplatePage = {
    key: pageKey(),
    name,
    blocks: copySharedBlocks([], blocks.value),
    style: cloneStyle(pageStyle.value),
  }
  pages.value.push(page)
  activePageKey.value = ''
  switchPage(page.key)
}

async function renamePage(page: TemplatePage) {
  const name = await ElMessageBox.prompt('页面名称', '重命名页面', {
    inputValue: page.name,
    confirmButtonText: '确定',
    cancelButtonText: '取消',
    inputValidator: (value: string) => (String(value || '').trim() ? true : '请输入页面名称'),
  })
    .then((result) => String(result.value || '').trim())
    .catch(() => '')
  if (!name) return
  const target = pages.value.find((item) => item.key === page.key)
  if (target) target.name = name
}

function duplicatePage(page: TemplatePage) {
  syncActivePage()
  const source = pages.value.find((item) => item.key === page.key)
  if (!source) return
  const copy = clonePage(source)
  copy.key = pageKey()
  copy.name = `${source.name} 副本`
  copy.blocks = copy.blocks.map((block) => ({ ...block, id: newBlockId() }))
  const at = pages.value.findIndex((item) => item.key === page.key)
  pages.value.splice(at + 1, 0, copy)
  activePageKey.value = ''
  switchPage(copy.key)
}

async function removePage(page: TemplatePage) {
  if (!isTemplateMode.value && STANDARD_PAGES.some((def) => def.key === page.key)) {
    ElMessage.warning('内置页面不可删除')
    return
  }
  if (pages.value.length <= 1) {
    ElMessage.warning('至少保留一个页面')
    return
  }
  const ok = await ElMessageBox.confirm(`确定删除页面「${page.name}」？页面内的组件会一并移除。`, '删除页面', {
    type: 'warning',
    confirmButtonText: '删除',
    cancelButtonText: '取消',
  })
    .then(() => true)
    .catch(() => false)
  if (!ok) return
  if (!isTemplateMode.value) {
    const id = pageIds.value[page.key]
    if (id) {
      try {
        await decorationApi.remove(id)
        delete pageIds.value[page.key]
      } catch (err) {
        ElMessage.error(err instanceof Error ? err.message : '删除页面失败')
        return
      }
    }
  }
  syncActivePage()
  const index = pages.value.findIndex((item) => item.key === page.key)
  if (index < 0) return
  pages.value.splice(index, 1)
  if (activePageKey.value === page.key) {
    const next = pages.value[Math.min(index, pages.value.length - 1)]
    activePageKey.value = ''
    if (next) switchPage(next.key)
  }
}

function onCurrentPageCommand(command: string) {
  const page = activePage.value
  if (!page) return
  if (command === 'rename') renamePage(page)
  else if (command === 'duplicate') duplicatePage(page)
  else if (command === 'remove') removePage(page)
}

// 补齐被删掉的标准页面，已有页面保持不变。
function addMissingStandardPages() {
  syncActivePage()
  const missing = missingStandardPages.value
  if (!missing.length) {
    ElMessage.info('标准页面已齐全')
    return
  }
  for (const def of missing) {
    pages.value.push({
      key: def.key,
      name: def.name,
      blocks: copySharedBlocks(starterBlocksFor(def.key, isWap.value), blocks.value),
      style: cloneStyle(pageStyle.value),
    })
  }
  ElMessage.success(`已补齐 ${missing.length} 个标准页面`)
}

// 一键切换整套模版的配色风格（应用到全部页面）。
function applyScheme(scheme: ColorScheme) {
  syncActivePage()
  pages.value = pages.value.map((page) => ({
    ...page,
    style: {
      ...cloneStyle(page.style),
      accent: scheme.accent,
      background: scheme.background,
      color: scheme.color,
    },
  }))
  pageStyle.value = {
    ...cloneStyle(pageStyle.value),
    accent: scheme.accent,
    background: scheme.background,
    color: scheme.color,
  }
}

// 页面装修：把租户内置页与自定义页组装成与平台模版一致的多页结构。
async function loadTenantPages() {
  const all = await decorationApi.pages()
  const currentId = String(route.params.id || '')
  const current = all.find((item) => item.id === currentId)
  const terminal = current?.terminal === 'pc' ? 'pc' : 'wap'
  const editable = all.filter((item) => (item.terminal || 'wap') === terminal && item.key !== GLOBAL_PAGE_KEY)
  globalPageId.value = all.find((item) => (item.terminal || 'wap') === terminal && item.key === GLOBAL_PAGE_KEY)?.id || ''
  const ids: Record<string, string> = {}
  const list: TemplatePage[] = editable.map((item) => {
    ids[item.key] = item.id
    return {
      key: item.key,
      name: item.title,
      blocks: cloneBlocks(item.blocks || []),
      style: cloneStyle(item.style || {}),
    }
  })
  const ordered: TemplatePage[] = []
  for (const def of STANDARD_PAGES) {
    const found = list.find((page) => page.key === def.key)
    if (found) ordered.push(found)
  }
  for (const page of list) {
    if (!STANDARD_PAGES.some((def) => def.key === page.key)) ordered.push(page)
  }
  pageIds.value = ids
  template.value = {
    id: '',
    name: '页面装修',
    category: '页面',
    terminal,
    description: '',
    cover: '',
    status: 'published',
    blocks: [],
    style: {},
    createdAt: '',
    updatedAt: '',
  }
  const next = ordered.length ? ordered : buildStandardPages(true, [], {})
  // 从页面列表进入时定位到所点击的页面，默认才停留在首页。
  const activeKey = current?.key && next.some((page) => page.key === current.key) ? current.key : next[0]?.key
  applyPages(next, activeKey)
  // 租户装修页与模板装修页都要读取全局底部标签栏配置，否则「编辑标签栏」拿不到组件。
  await loadGlobalComponent()
  savedGlobal.value = {
    enabled: globalEnabled.value,
    tabbar: globalTabbar.value ? cloneBlocks([globalTabbar.value])[0] : null,
  }
  savedPages.value = plainPages(pages.value)
  savedBlocks.value = cloneBlocks(blocks.value)
  savedStyle.value = cloneStyle(pageStyle.value)
  savedSnapshot.value = snapshot()
  selectedId.value = ''
  inspectorTab.value = 'page'
  hoverTools.value = null
}

async function load() {
  loading.value = true
  try {
    if (!isTemplateMode.value) {
      await loadTenantPages()
      return
    }
    const view = await decorationApi.tenantTemplate(String(route.params.id || ''))
    const style = cloneStyle(view.style)
    const stored = parsePages(style.pages)
    if (stored.length) {
      await applyView(view)
      return
    }
    // 旧模版没有页面数据：以现有物料为首页，预置标准页面并立即保存页面结构。
    delete style.pages
    const list = buildStandardPages(view.terminal === 'wap', view.blocks || [], style)
    template.value = view
    try {
      const saved = await decorationApi.saveTenantTemplate(view.id, {
        name: view.name,
        category: view.category,
        terminal: view.terminal,
        description: view.description,
        cover: view.cover,
        status: view.status,
        blocks: cloneBlocks(list[0].blocks),
        style: { ...cloneStyle(list[0].style), pages: plainPages(list) },
      })
      await applyView(saved)
    } catch {
      applyPages(list)
      await loadGlobalComponent()
      savedGlobal.value = {
        enabled: globalEnabled.value,
        tabbar: globalTabbar.value ? cloneBlocks([globalTabbar.value])[0] : null,
      }
      savedPages.value = []
      savedBlocks.value = cloneBlocks(view.blocks || [])
      savedStyle.value = cloneStyle(style)
      savedSnapshot.value = snapshot()
      ElMessage.warning('已预置标准页面，保存后生效')
    }
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载模版失败')
  } finally {
    loading.value = false
  }
}

function addBlock(type: string) {
  const material = materialOf(type)
  const block = createBlock(type, material ? material.defaults() : undefined)
  // 点击添加时插入到已选组件的下一个位置，未选中则追加到末尾。
  const current = blocks.value.findIndex((item) => item.id === selectedId.value)
  const at = current >= 0 ? current + 1 : blocks.value.length
  blocks.value.splice(at, 0, block)
  selectedId.value = block.id
  inspectorTab.value = 'content'
}

// 拖拽：组件库拖入画布，或画布内拖拽排序。
function clearDrag() {
  dragType.value = ''
  dragIndex.value = -1
  dropIndex.value = -1
}

function onPaletteDragStart(type: string, event: DragEvent) {
  clearDrag()
  dragType.value = type
  if (event.dataTransfer) event.dataTransfer.effectAllowed = 'copy'
  const current = blocks.value.findIndex((item) => item.id === selectedId.value)
  dropIndex.value = current >= 0 ? current + 1 : blocks.value.length
}

function onBlockDragStart(index: number, event: DragEvent) {
  clearDrag()
  dragIndex.value = index
  dropIndex.value = index
  if (event.dataTransfer) event.dataTransfer.effectAllowed = 'move'
}

// 根据鼠标在目标块的上/下半区，决定插入到其前还是其后。
function onBlockDragOver(index: number, event: DragEvent) {
  if (!dragType.value && dragIndex.value < 0) return
  event.preventDefault()
  if (event.dataTransfer) event.dataTransfer.dropEffect = dragType.value ? 'copy' : 'move'
  const el = event.currentTarget as HTMLElement | null
  if (!el) return
  const rect = el.getBoundingClientRect()
  dropIndex.value = event.clientY > rect.top + rect.height / 2 ? index + 1 : index
}

function onStageDragOver(event: DragEvent) {
  if (!dragType.value && dragIndex.value < 0) return
  event.preventDefault()
  dropIndex.value = blocks.value.length
}

function onDrop(event: DragEvent) {
  event.preventDefault()
  const total = blocks.value.length
  let at = dropIndex.value < 0 ? total : dropIndex.value
  if (dragType.value) {
    const material = materialOf(dragType.value)
    const block = createBlock(dragType.value, material ? material.defaults() : undefined)
    at = Math.min(Math.max(at, 0), total)
    blocks.value.splice(at, 0, block)
    selectedId.value = block.id
    inspectorTab.value = 'content'
  } else if (dragIndex.value >= 0) {
    const source = dragIndex.value
    const [moved] = blocks.value.splice(source, 1)
    if (!moved) {
      clearDrag()
      return
    }
    if (source < at) at -= 1
    at = Math.min(Math.max(at, 0), blocks.value.length)
    blocks.value.splice(at, 0, moved)
    selectedId.value = moved.id
  }
  clearDrag()
}

function selectBlock(id: string) {
  selectedId.value = id
  // 正在调样式时切换组件保持当前页，方便连续调整；从整页设置进入时回到内容页。
  if (inspectorTab.value === 'page') inspectorTab.value = 'content'
}

function move(index: number, delta: number) {
  const next = moveBlockBy(blocks.value, index, delta)
  if (next !== blocks.value) blocks.value = next
}

function duplicate(index: number) {
  const source = blocks.value[index]
  if (!source) return
  const copy = cloneBlocks([source])[0]
  copy.id = newBlockId()
  blocks.value.splice(index + 1, 0, copy)
  selectedId.value = copy.id
  inspectorTab.value = 'content'
}

function removeBlock(index: number) {
  const [removed] = blocks.value.splice(index, 1)
  if (removed?.id === selectedId.value) {
    selectedId.value = blocks.value[Math.min(index, blocks.value.length - 1)]?.id || ''
  }
}

// 右侧字段读写。
function valueOf(block: DecoBlock, field: FieldDef) {
  // 旧版应用列表的「按分组 / 两三四列」已拆分到展示方式与列数，编辑区回显时做等价映射。
  if (block.type === 'apps') {
    const legacy = propString(block, 'layout')
    if (field.key === 'layout' && (legacy === 'group' || legacy.startsWith('grid'))) return 'card'
    if (field.key === 'arrange' && !propString(block, 'arrange')) {
      return legacy === 'group' ? 'group' : 'default'
    }
    if (field.key === 'columns' && !propString(block, 'columns')) {
      const columns: Record<string, number> = { grid2: 2, grid3: 3, grid4: 4 }
      if (columns[legacy]) return columns[legacy]
    }
  }
  // 我的资产旧版两/三/四列样式：列数回显按原样式值。
  if (block.type === 'assets' && field.key === 'columns' && !propString(block, 'columns')) {
    const columns: Record<string, number> = { grid2: 2, grid3: 3, grid4: 4 }
    const legacy = propString(block, 'layout')
    if (columns[legacy]) return columns[legacy]
  }
  if (field.type === 'number') return propNumber(block, field.key, field.fallback ?? 0)
  if (field.type === 'switch') {
    if (field.defaultTrue) return block.props[field.key] !== false
    return propBoolean(block, field.key)
  }
  if (field.type === 'select') return propString(block, field.key) || field.options?.[0]?.value || ''
  return propString(block, field.key)
}

function setField(field: FieldDef, value: unknown) {
  if (!selected.value) return
  selected.value.props[field.key] = value
}

function listOf(field: FieldDef) {
  if (!selected.value) return []
  return propItems(selected.value, field.key)
}

function tagsOf(field: FieldDef): string[] {
  if (!selected.value) return []
  const raw = selected.value.props[field.key]
  if (!Array.isArray(raw)) return []
  // 兼容旧数据：标签可能存为对象数组（如创作模式 { label }），统一取文字值。
  return raw
    .map((item) => {
      if (typeof item === 'string') return item
      const data = (item || {}) as Record<string, unknown>
      return String(data.label ?? data.value ?? '')
    })
    .filter(Boolean)
}

// 登录/注册类链接的打开方式（弹窗或跳转页面）。
function linkModeIn(target: Record<string, unknown>, key: string): 'page' | 'modal' {
  return target[`${key}Mode`] === 'modal' ? 'modal' : 'page'
}

function setLinkMode(target: Record<string, unknown>, key: string, value: 'page' | 'modal') {
  target[`${key}Mode`] = value
}

function fieldLinkMode(field: FieldDef): 'page' | 'modal' {
  return selected.value ? linkModeIn(selected.value.props, field.key) : 'page'
}

function setFieldLinkMode(field: FieldDef, value: 'page' | 'modal') {
  if (!selected.value) return
  setLinkMode(selected.value.props, field.key, value)
}

// 字段按组件当前配置决定是否展示（如开启筛选时才显示筛选标签）。
function fieldVisible(field: FieldDef): boolean {
  if (!field.show || !selected.value) return true
  return field.show(selected.value)
}

function addItem(field: FieldDef) {
  if (!selected.value) return
  ensureList(selected.value, field.key).push(field.factory ? field.factory() : {})
}

function removeItem(field: FieldDef, index: number) {
  if (!selected.value) return
  listOf(field).splice(index, 1)
}

// 列表项拖拽排序：拖动左侧把手上下调整顺序。
const dragListKey = ref('')
const dragListIndex = ref<number | null>(null)
const dragListOver = ref<number | null>(null)

function listDragKey(field: FieldDef): string {
  return `${selectedId.value}:${field.key}`
}

function onListItemDragStart(field: FieldDef, index: number, event: DragEvent) {
  dragListKey.value = listDragKey(field)
  dragListIndex.value = index
  dragListOver.value = index
  if (event.dataTransfer) {
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('text/plain', String(index))
  }
}

function onListItemDragOver(field: FieldDef, index: number, event: DragEvent) {
  if (dragListKey.value !== listDragKey(field)) return
  event.preventDefault()
  dragListOver.value = index
}

function onListItemDrop(field: FieldDef, index: number) {
  if (dragListKey.value !== listDragKey(field)) return
  const from = dragListIndex.value
  dragListIndex.value = null
  dragListOver.value = null
  dragListKey.value = ''
  if (from === null || from === index) return
  const list = listOf(field)
  const moved = list.splice(from, 1)[0]
  list.splice(index, 0, moved)
}

function onListItemDragEnd() {
  dragListIndex.value = null
  dragListOver.value = null
  dragListKey.value = ''
}

// 列表项上下移动：与拖拽排序等价，便于精确微调顺序。
function moveListItem(field: FieldDef, index: number, delta: number) {
  const list = listOf(field)
  const target = index + delta
  if (target < 0 || target >= list.length) return
  const moved = list.splice(index, 1)[0]
  list.splice(target, 0, moved)
}

function setItemField(item: Record<string, unknown>, key: string, value: string) {
  item[key] = value
}

function setFit(key: string | undefined, value: string) {
  if (!selected.value || !key) return
  selected.value.props[key] = value
}

function reset() {
  globalEnabled.value = savedGlobal.value.enabled
  globalTabbar.value = savedGlobal.value.tabbar ? cloneBlocks([savedGlobal.value.tabbar])[0] : null
  if (savedPages.value.length) {
    pages.value = plainPages(savedPages.value)
    const target =
      pages.value.find((page) => page.key === activePageKey.value) || pages.value[0]
    activePageKey.value = target?.key || ''
    blocks.value = cloneBlocks((target?.blocks || []).filter((block) => block.type !== 'tabbar'))
    pageStyle.value = cloneStyle(target?.style || {})
    savedSnapshot.value = snapshot()
  } else {
    // 页面结构尚未保存时，只还原当前页的物料与样式。
    blocks.value = cloneBlocks(savedBlocks.value)
    pageStyle.value = cloneStyle(savedStyle.value)
    syncActivePage()
  }
  selectedId.value = ''
  inspectorTab.value = 'page'
  ElMessage.success('已还原到上次保存的内容')
}

// 一键重置：重新拉取总后台当前使用的模板，覆盖本站该端的页面装修与全局组件。
async function resetFromPlatformTemplate() {
  if (resetting.value) return
  const terminal = isWap.value ? 'wap' : 'pc'
  const ok = await ElMessageBox.confirm(
    '将重新拉取平台模板并覆盖本站该端全部页面的装修内容（含已发布内容），确定重置？',
    '一键重置装修',
    { type: 'warning' },
  )
    .then(() => true)
    .catch(() => false)
  if (!ok) return
  resetting.value = true
  try {
    const list = await decorationApi.tenantTemplates()
    const target =
      list.find((item) => item.terminal === terminal && item.isDefault) ||
      list.find((item) => item.terminal === terminal)
    if (!target) {
      ElMessage.warning('平台暂未上架该端的模板')
      return
    }
    await decorationApi.setTenantDefaultTemplate(target.id)
    await load()
    ElMessage.success(`已按平台模板「${target.name}」重置装修`)
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '重置失败')
  } finally {
    resetting.value = false
  }
}

// 「应用到所有页面」的导航/侧栏/页脚/悬浮按钮统一保存到全局组件页，用户端渲染其他页面时自动合并。
const GLOBAL_BLOCK_TYPES = ['navbar', 'sidebar', 'footer', 'float']

async function saveGlobalBlocks(payload: TemplatePage[]) {
  const seen = new Set<string>()
  const blocks: DecoBlock[] = []
  // 优先取当前编辑页：多个页面都配置了同类全局组件时，以用户正在编辑的那份为准，
  // 否则会被页面列表中靠前的旧配置抢先，表现为「勾选了应用到所有页面却不生效」。
  const ordered = [
    ...payload.filter((page) => page.key === activePageKey.value),
    ...payload.filter((page) => page.key !== activePageKey.value),
  ]
  for (const page of ordered) {
    for (const block of page.blocks) {
      if (block.props?.global !== true) continue
      if (!GLOBAL_BLOCK_TYPES.includes(block.type) || seen.has(block.type)) continue
      seen.add(block.type)
      blocks.push(block)
    }
  }
  const terminal = isWap.value ? 'wap' : 'pc'
  if (!globalPageId.value) {
    // 没有任何「应用到所有页面」的组件时不创建空全局页，避免发布空页面报错。
    if (!blocks.length) return
    const created = await decorationApi.create({
      key: GLOBAL_PAGE_KEY,
      terminal,
      title: '全局组件',
      blocks,
      style: {},
    })
    globalPageId.value = created.id
    await decorationApi.publish(created.id)
    return
  }
  await decorationApi.save(globalPageId.value, { title: '全局组件', blocks, style: {} })
  await decorationApi.publish(globalPageId.value)
}

async function save() {
  if (!template.value) return
  saving.value = true
  try {
    const payload = plainPages(pagesPayload())
    if (!isTemplateMode.value) {
      for (const page of payload) {
        const id = pageIds.value[page.key]
        if (id) {
          await decorationApi.save(id, { title: page.name, blocks: page.blocks, style: page.style })
          // 保存即同步站点：无需再单独发布，用户端立即读取最新内容。
          // 空页面无法发布，只保留草稿，避免「页面还没有物料」报错。
          if (page.blocks.length) await decorationApi.publish(id)
        } else {
          const created = await decorationApi.create({
            key: page.key,
            title: page.name,
            // 必须显式带上当前端类型：服务端缺省会落到 WAP，
            // 否则 PC 装修里新增的页面会被创建到 WAP 端。
            terminal: isWap.value ? 'wap' : 'pc',
            blocks: page.blocks,
            style: page.style,
          })
          pageIds.value[page.key] = created.id
          if (page.blocks.length) await decorationApi.publish(created.id)
        }
      }
      await saveGlobalBlocks(payload)
      // 全局底部标签栏与页面一起保存，开关与标签项改动都随「保存装修」生效。
      if (isWap.value) {
        const g = await decorationApi.saveGlobal({
          terminal: 'wap',
          enabled: globalEnabled.value,
          blocks: globalTabbar.value ? [globalTabbar.value] : [],
        })
        globalEnabled.value = Boolean(g.enabled)
        const found = (g.blocks || []).find((block) => block.type === 'tabbar')
        if (found) {
          found.id = GLOBAL_TABBAR_ID
          globalTabbar.value = found
        }
        savedGlobal.value = {
          enabled: globalEnabled.value,
          tabbar: globalTabbar.value ? cloneBlocks([globalTabbar.value])[0] : null,
        }
      }
      savedPages.value = payload
      savedBlocks.value = cloneBlocks(blocks.value)
      savedStyle.value = cloneStyle(pageStyle.value)
      savedSnapshot.value = snapshot()
      ElMessage.success('装修已保存，站点已更新')
      return
    }
    const home = payload.find((page) => page.key === 'home') || payload[0]
    const view = await decorationApi.saveTenantTemplate(template.value.id, {
      name: template.value.name,
      category: template.value.category,
      terminal: template.value.terminal,
      description: template.value.description,
      cover: template.value.cover,
      status: template.value.status,
      blocks: cloneBlocks(home.blocks),
      style: { ...cloneStyle(home.style), pages: payload },
    })
    await applyView(view, activePageKey.value)
    ElMessage.success('装修已保存')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    saving.value = false
  }
}

async function goBack() {
  if (dirty.value) {
    const ok = await ElMessageBox.confirm('当前装修尚未保存，确定离开？', '离开装修', { type: 'warning' })
      .then(() => true)
      .catch(() => false)
    if (!ok) return
  }
  router.push(isTemplateMode.value ? '/decoration/templates' : '/decoration')
}

onMounted(() => {
  load()
  const el = canvasViewportRef.value
  if (el && typeof ResizeObserver !== 'undefined') {
    canvasResizeObserver = new ResizeObserver(() => {
      measureCanvasViewport()
    })
    canvasResizeObserver.observe(el)
    if (el.parentElement) canvasResizeObserver.observe(el.parentElement)
    measureCanvasViewport()
  }
  window.addEventListener('resize', measureCanvasViewport)
})

onBeforeUnmount(() => {
  canvasResizeObserver?.disconnect()
  canvasResizeObserver = null
  window.removeEventListener('resize', measureCanvasViewport)
  window.clearTimeout(canvasScrollTimer)
})
</script>

<template>
  <div v-loading="loading" class="deco-editor">
    <header class="deco-top">
      <div class="deco-top__left">
        <el-button link type="primary" @click="goBack">
          ← 返回{{ isTemplateMode ? '模板列表' : '页面列表' }}
        </el-button>
        <span class="deco-top__name">{{ isTemplateMode ? template?.name || '模板编辑' : '页面装修' }}</span>
        <el-tag size="small" :type="isWap ? 'warning' : 'primary'" effect="plain">
          {{ terminalLabel(template?.terminal) }}
        </el-tag>
        <span class="deco-top__state" :class="{ 'is-dirty': dirty }">{{ dirty ? '有未保存修改' : '已保存' }}</span>
      </div>
      <div class="deco-top__right">
        <el-button v-if="!isWap" @click="previewVisible = true">大屏浏览</el-button>
        <el-button v-if="!isTemplateMode" :loading="resetting" @click="resetFromPlatformTemplate">一键重置</el-button>
        <el-button :disabled="!dirty" @click="reset">还原</el-button>
        <el-button type="primary" :loading="saving" :disabled="!dirty" @click="save">保存装修</el-button>
      </div>
    </header>

    <div class="deco-pages">
      <div class="deco-pages__tabs">
        <span class="deco-pages__label">页面</span>
        <el-select
          :model-value="activePageKey"
          size="small"
          style="width: 150px"
          @change="(value: string | number | object) => switchPage(String(value))"
        >
          <el-option v-for="page in pages" :key="page.key" :label="page.name" :value="page.key" />
        </el-select>
        <el-button size="small" @click="addPage">＋ 新建页面</el-button>
        <el-dropdown
          trigger="click"
          @command="(command: string | number | object) => onCurrentPageCommand(String(command))"
        >
          <el-button size="small">页面操作</el-button>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="rename">重命名</el-dropdown-item>
              <el-dropdown-item command="duplicate">复制页面</el-dropdown-item>
              <el-dropdown-item command="remove" divided :disabled="pages.length <= 1">删除页面</el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
        <el-button
          v-if="missingStandardPages.length"
          link
          type="primary"
          size="small"
          @click="addMissingStandardPages"
        >
          补齐标准页
        </el-button>
      </div>
      <div class="deco-pages__schemes">
        <span class="deco-pages__label">配色风格</span>
        <button
          v-for="scheme in COLOR_SCHEMES"
          :key="scheme.key"
          type="button"
          class="scheme-chip"
          :class="{ 'is-active': activeScheme === scheme.key }"
          :title="`${scheme.name}（应用到全部页面）`"
          @click="applyScheme(scheme)"
        >
          <span class="scheme-chip__dot" :style="{ background: scheme.accent }" />
          <span>{{ scheme.name }}</span>
        </button>
      </div>
    </div>

    <div class="deco-body">
      <aside class="deco-panel palette">
        <div class="panel-head">组件库</div>
        <div class="palette__scroll">
          <div v-for="group in groups" :key="group.name" class="palette__group">
            <div class="palette__title">{{ group.name }}</div>
            <div class="palette__grid">
              <button
                v-for="item in group.items"
                :key="item.type"
                type="button"
                class="palette__item"
                draggable="true"
                @click="addBlock(item.type)"
                @dragstart="onPaletteDragStart(item.type, $event)"
                @dragend="clearDrag"
              >
                <span class="palette__label">{{ item.label }}</span>
                <span v-if="terminalOf(item.type) !== 'both'" class="palette__terminal">
                  {{ terminalOf(item.type) === 'wap' ? 'WAP' : 'PC' }}
                </span>
              </button>
            </div>
          </div>
        </div>
        <div v-if="isWap" class="global-comp">
          <div class="global-comp__head">
            <span>全局组件</span>
            <el-switch v-model="globalEnabled" size="small" />
          </div>
          <div class="global-comp__desc">底部标签栏 · 默认关闭，各页面单独控制是否显示；随装修保存</div>
          <div class="global-comp__actions">
            <el-button size="small" :disabled="!globalEnabled" @click="editGlobalTabbar">编辑标签栏</el-button>
          </div>
        </div>
        <div class="palette__hint">点击插入到选中组件之后，或拖拽到画布任意位置</div>
      </aside>

      <section class="canvas">
        <div class="canvas__bar">
          <span>实时预览</span>
          <span class="canvas__meta">{{ activePage?.name || '首页' }} · {{ blocks.length }} 个组件 · {{ terminalLabel(template?.terminal) }}</span>
          <template v-if="isWap">
            <div class="canvas__filters">
              <el-select v-model="previewContainer" size="small" style="width: 122px">
                <el-option v-for="item in CONTAINER_PRESETS" :key="item.value" :label="item.label" :value="item.value" />
              </el-select>
              <el-select v-model="previewDevice" size="small" style="width: 190px">
                <el-option-group v-for="group in DEVICE_GROUPS" :key="group.label" :label="group.label">
                  <el-option v-for="item in group.options" :key="item.key" :label="item.label" :value="item.key" />
                </el-option-group>
              </el-select>
            </div>
          </template>
        </div>
        <div class="canvas__scroll">
          <div class="canvas__frame" :class="{ 'is-wap': isWap }" :style="frameCss">
            <div
              ref="canvasViewportRef"
              class="canvas__stage"
              :class="[isWap ? 'is-wap' : 'is-pc', { 'is-scrolling': canvasScrolling }]"
              :style="[pageCss, stageCss]"
              @scroll.passive="onCanvasScroll"
              @dragover="onStageDragOver"
              @drop="onDrop"
            >
              <div class="canvas__floats">
                <div
                  v-for="block in floatBlocks"
                  :key="block.id"
                  class="canvas-float"
                  :class="{ 'is-selected': block.id === selectedId }"
                  :data-block-id="block.id"
                  @click.stop="selectBlock(block.id)"
                  @mouseover="onFloatHover(block.id, $event)"
                  @mouseout="scheduleHoverHide"
                >
                  <BlockPreview :block="block" editing />
                </div>
              </div>
              <!-- 底部标签栏浮层：始终贴住画布可视区底部，随画布裁剪 -->
              <div v-if="tabbarBlock" class="canvas__tabbar">
                <BlockPreview :block="tabbarBlock" editing @mouseover="onFloatHover(tabbarBlock.id, $event)" @mouseout="scheduleHoverHide" @click.stop="selectBlock(tabbarBlock.id)" />
              </div>
              <!-- WAP 容器外框：H5 地址栏 / 小程序标题栏 / APP 状态栏，滚动时保持吸顶 -->
              <div v-if="isWap" class="wap-chrome" :class="`is-${previewContainer}`">
                <div v-if="previewContainer !== 'h5'" class="device-status">
                  <span>9:41</span>
                  <span>{{ previewContainer === 'miniapp' ? '5G · 100%' : '5G ▮▮▮' }}</span>
                </div>
                <div v-if="previewContainer === 'h5'" class="device-browser">
                  <span class="device-browser__pill">aigc.example.com</span>
                </div>
                <div v-if="previewContainer === 'miniapp'" class="device-mini-nav">
                  <span class="device-mini-nav__title">{{ template?.name || '小程序' }}</span>
                  <span class="device-mini-nav__capsule">
                    <span class="device-mini-nav__more"><i /><i /><i /></span>
                    <span class="device-mini-nav__divider" />
                    <span class="device-mini-nav__close"><i /></span>
                  </span>
                </div>
              </div>
              <div
                class="canvas__inner"
                :class="{ 'has-sidebar': sidebarBlock, 'has-tabbar': tabbarBlock }"
                :style="innerCss"
              >
                <template v-for="(block, index) in blocks" :key="block.id">
                  <div v-if="dropIndex === index" class="drop-line" />
                  <div
                    class="canvas-block"
                    :class="{
                      'is-active': block.id === selectedId,
                      'is-float': block.type === 'float',
                      'is-sidebar': block.type === 'sidebar',
                      'is-sticky': blockSticky(block),
                    }"
                    :style="block.type === 'sidebar' ? { ...blockCss(block), width: `${sidebarOffset}px` } : blockCss(block)"
                    :data-block-id="block.id"
                    draggable="true"
                    @click="selectBlock(block.id)"
                    @mouseenter="onBlockHover(index, $event)"
                    @mouseleave="scheduleHoverHide"
                    @dragstart="onBlockDragStart(index, $event)"
                    @dragend="clearDrag"
                    @dragover.stop="onBlockDragOver(index, $event)"
                    @drop.stop="onDrop"
                  >
                    <BlockPreview
                      v-if="block.type !== 'float' && block.type !== 'tabbar'"
                      :block="block"
                      :app-material="appMaterialTypes.has(block.type)"
                      :terminal="isWap ? 'wap' : 'pc'"
                      :app-ui-fallback="appUiFallback"
                      :app-code="currentAppCode"
                      editing
                      @update:collapsed="sidebarCollapsed = $event"
                    />
                  </div>
                </template>
                <div v-if="dropIndex === blocks.length" class="drop-line" />
              </div>
              <div v-if="!blocks.length" class="canvas__empty">
                画布还是空的，从左侧点击或拖入组件开始装修
              </div>
            </div>
          </div>
        </div>
      </section>

      <aside class="deco-panel inspector">
        <div class="panel-head">
          <div class="inspector-tabs">
            <button
              type="button"
              class="inspector-tab"
              :class="{ 'is-active': inspectorTab === 'page' }"
              @click="inspectorTab = 'page'"
            >
              页面
            </button>
            <button
              type="button"
              class="inspector-tab"
              :class="{ 'is-active': inspectorTab === 'content' }"
              :disabled="!selected"
              @click="inspectorTab = 'content'"
            >
              内容
            </button>
            <button
              type="button"
              class="inspector-tab"
              :class="{ 'is-active': inspectorTab === 'style' }"
              :disabled="!selected"
              @click="inspectorTab = 'style'"
            >
              样式
            </button>
          </div>
          <el-tag v-if="inspectorTab !== 'page' && selected" size="small" effect="plain">
            {{ materialLabel(selected.type) }}
          </el-tag>
          <span v-else class="panel-head__hint">整页样式</span>
        </div>

        <div v-if="inspectorTab === 'page'" class="inspector__body">
          <el-form label-position="top">
            <el-form-item v-if="isWap" label="显示底部标签栏">
              <el-switch
                :model-value="pageShowsTabbar"
                @update:model-value="(v: unknown) => setPageStyle('showTabbar', Boolean(v))"
              />
            </el-form-item>
            <el-form-item label="页面背景">
              <ColorField
                :model-value="pageStyleValue('background')"
                @update:model-value="(v: string) => setPageStyle('background', v)"
              />
            </el-form-item>
            <el-form-item label="背景图">
              <MediaPicker
                :model-value="pageStyleValue('backgroundImage')"
                kind="image"
                :fit="pageStyleValue('imageFit')"
                @update:model-value="(v: string) => setPageStyle('backgroundImage', v)"
                @update:fit="(v: string) => setPageStyle('imageFit', v)"
              />
            </el-form-item>
            <el-form-item label="文字颜色">
              <el-color-picker
                :model-value="pageStyleValue('color')"
                @update:model-value="(v: unknown) => setPageStyle('color', v ? String(v) : '')"
              />
            </el-form-item>
            <el-form-item label="主色（按钮 / 高亮）">
              <ColorField
                :model-value="pageStyleValue('accent')"
                @update:model-value="(v: string) => setPageStyle('accent', v)"
              />
            </el-form-item>
            <div class="style-row">
              <el-form-item label="基础字号 (px)">
                <el-input-number
                  :min="0"
                  :max="40"
                  controls-position="right"
                  style="width: 100%"
                  :model-value="pageStyleNumber('fontSize')"
                  @update:model-value="(v: number | undefined) => setPageStyle('fontSize', v ?? 0)"
                />
              </el-form-item>
              <el-form-item label="上下留白 (px)">
                <el-input-number
                  :min="0"
                  controls-position="right"
                  style="width: 100%"
                  :model-value="pageStyleNumber('paddingY')"
                  @update:model-value="(v: number | undefined) => setPageStyle('paddingY', v ?? 0)"
                />
              </el-form-item>
            </div>
            <el-form-item label="内容最大宽度 (px，0 为自适应)">
              <el-input-number
                :min="0"
                controls-position="right"
                style="width: 100%"
                :model-value="pageStyleNumber('maxWidth')"
                @update:model-value="(v: number | undefined) => setPageStyle('maxWidth', v ?? 0)"
              />
            </el-form-item>
          </el-form>
          <p class="inspector__tip">页面样式会应用到整个画布，并随装修一起保存。</p>
        </div>

        <div v-else-if="selected" class="inspector__body">
          <template v-if="inspectorTab === 'content'">
            <el-form label-position="top">
              <template v-for="field in fieldsOf(selected.type)" :key="field.key">
                <el-form-item v-if="fieldVisible(field)" :label="field.label">
                  <el-input
                    v-if="field.type === 'text'"
                    :model-value="String(valueOf(selected, field))"
                    :placeholder="field.placeholder"
                    @update:model-value="(v: string) => setField(field, v)"
                  />
                  <RichTextField
                    v-else-if="field.type === 'richText'"
                    :model-value="String(valueOf(selected, field))"
                    @update:model-value="(v: string) => setField(field, v)"
                  />
                  <el-input
                    v-else-if="field.type === 'textarea'"
                    type="textarea"
                    :rows="4"
                    :model-value="String(valueOf(selected, field))"
                    @update:model-value="(v: string) => setField(field, v)"
                  />
                  <el-input-number
                    v-else-if="field.type === 'number'"
                    :model-value="Number(valueOf(selected, field))"
                    :min="0"
                    controls-position="right"
                    style="width: 100%"
                    @update:model-value="(v: number | undefined) => setField(field, v ?? 0)"
                  />
                  <el-color-picker
                    v-else-if="field.type === 'color'"
                    :model-value="String(valueOf(selected, field))"
                    @update:model-value="(v: unknown) => setField(field, v ? String(v) : '')"
                  />
                  <el-switch
                    v-else-if="field.type === 'switch'"
                    :model-value="Boolean(valueOf(selected, field))"
                    @update:model-value="(v: unknown) => setField(field, Boolean(v))"
                  />
                  <el-date-picker
                    v-else-if="field.type === 'datetime'"
                    :model-value="String(valueOf(selected, field))"
                    type="datetime"
                    value-format="YYYY-MM-DD HH:mm:ss"
                    placeholder="选择结束时间"
                    style="width: 100%"
                    @update:model-value="(v: unknown) => setField(field, v ? String(v) : '')"
                  />
                  <el-select
                    v-else-if="field.type === 'select'"
                    :model-value="String(valueOf(selected, field))"
                    style="width: 100%"
                    @update:model-value="(v: string) => setField(field, v)"
                  >
                    <el-option v-for="opt in field.options || []" :key="opt.value" :label="opt.label" :value="opt.value" />
                  </el-select>
                  <MediaPicker
                    v-else-if="field.type === 'image'"
                    :model-value="String(valueOf(selected, field))"
                    kind="image"
                    :fit="String(selected.props[field.fitKey || ''] ?? '')"
                    @update:model-value="(v: string) => setField(field, v)"
                    @update:fit="(v: string) => setFit(field.fitKey, v)"
                  />
                  <MediaPicker
                    v-else-if="field.type === 'video'"
                    :model-value="String(valueOf(selected, field))"
                    kind="video"
                    @update:model-value="(v: string) => setField(field, v)"
                  />
                  <LinkPicker
                    v-else-if="field.type === 'link'"
                    :model-value="String(valueOf(selected, field))"
                    :mode="fieldLinkMode(field)"
                    @update:model-value="(v: string) => setField(field, v)"
                    @update:mode="(v: 'page' | 'modal') => setFieldLinkMode(field, v)"
                  />
                  <IconPicker
                    v-else-if="field.type === 'icon'"
                    :model-value="String(valueOf(selected, field))"
                    @update:model-value="(v: string) => setField(field, v)"
                  />
                  <el-select
                    v-else-if="field.type === 'tags'"
                    :model-value="tagsOf(field)"
                    multiple
                    collapse-tags
                    style="width: 100%"
                    @update:model-value="(v: string[]) => setField(field, v)"
                  >
                    <el-option v-for="opt in field.options || []" :key="opt.value" :label="opt.label" :value="opt.value" />
                  </el-select>
                  <div v-else-if="field.type === 'list'" class="list-editor">
                    <div
                      v-for="(item, index) in listOf(field)"
                      :key="index"
                      class="list-item"
                      :class="{
                        'is-dragging': dragListKey === listDragKey(field) && dragListIndex === index,
                        'is-drag-over': dragListKey === listDragKey(field) && dragListOver === index && dragListIndex !== index,
                      }"
                      @dragover="onListItemDragOver(field, index, $event)"
                      @drop.prevent="onListItemDrop(field, index)"
                    >
                      <div class="list-item__head">
                        <span class="list-item__title">
                          <span
                            class="list-item__grip"
                            draggable="true"
                            title="拖拽调整顺序"
                            @dragstart="onListItemDragStart(field, index, $event)"
                            @dragend="onListItemDragEnd"
                          >⋮⋮</span>
                          {{ field.label }} {{ index + 1 }}
                        </span>
                        <div class="list-item__ops">
                          <el-button link size="small" :disabled="index === 0" @click="moveListItem(field, index, -1)">上移</el-button>
                          <el-button link size="small" :disabled="index >= listOf(field).length - 1" @click="moveListItem(field, index, 1)">下移</el-button>
                          <el-button link type="danger" size="small" @click="removeItem(field, index)">删除</el-button>
                        </div>
                      </div>
                      <template v-for="sub in field.itemFields" :key="sub.key">
                        <template v-if="!sub.show || sub.show(item, selected)">
                          <div v-if="sub.type === 'image'" class="list-item__field">
                            <span class="list-item__label">{{ sub.label }}</span>
                            <MediaPicker
                              :model-value="String(item[sub.key] ?? '')"
                              kind="image"
                              :fit="String(item[sub.fitKey || ''] ?? '')"
                              @update:model-value="(v: string) => setItemField(item, sub.key, v)"
                              @update:fit="(v: string) => setItemField(item, sub.fitKey || '', v)"
                            />
                          </div>
                          <div v-else-if="sub.type === 'icon'" class="list-item__field">
                            <span class="list-item__label">{{ sub.label }}</span>
                            <IconPicker
                              :model-value="String(item[sub.key] ?? '')"
                              @update:model-value="(v: string) => setItemField(item, sub.key, v)"
                            />
                          </div>
                          <div v-else-if="sub.type === 'select'" class="list-item__field">
                            <span class="list-item__label">{{ sub.label }}</span>
                            <el-select
                              :model-value="String(item[sub.key] ?? '')"
                              style="width: 100%"
                              @update:model-value="(v: string) => setItemField(item, sub.key, v)"
                            >
                              <el-option v-for="opt in sub.options || []" :key="opt.value" :label="opt.label" :value="opt.value" />
                            </el-select>
                          </div>
                          <div v-else-if="sub.type === 'link'" class="list-item__field">
                            <span class="list-item__label">{{ sub.label }}</span>
                            <LinkPicker
                              :model-value="String(item[sub.key] ?? '')"
                              :mode="linkModeIn(item, sub.key)"
                              @update:model-value="(v: string) => setItemField(item, sub.key, v)"
                              @update:mode="(v: 'page' | 'modal') => setLinkMode(item, sub.key, v)"
                            />
                          </div>
                          <el-input
                            v-else
                            :model-value="String(item[sub.key] ?? '')"
                            :placeholder="sub.label"
                            :type="sub.type === 'textarea' ? 'textarea' : 'text'"
                            :rows="sub.type === 'textarea' ? 2 : undefined"
                            class="list-item__field"
                            @update:model-value="(v: string) => setItemField(item, sub.key, v)"
                          />
                        </template>
                      </template>
                    </div>
                    <el-button size="small" @click="addItem(field)">{{ field.addText || '添加' }}</el-button>
                  </div>
                </el-form-item>
              </template>
            </el-form>
            <p v-if="!fieldsOf(selected.type).length" class="inspector__tip">
              该组件暂无内容配置项，可切换到「样式」调整外观。
            </p>
          </template>

          <template v-else>
            <div v-if="elementsOf(selected.type).length" class="style-section">
              <div class="style-section__head">
                <span>元素样式</span>
                <el-button link type="danger" size="small" @click="resetElements">重置</el-button>
              </div>
              <el-collapse class="element-collapse">
                <el-collapse-item v-for="el in elementsOf(selected.type)" :key="el.key" :title="el.label" :name="el.key">
                  <el-form label-position="top">
                    <div class="style-row">
                      <el-form-item label="文字颜色">
                        <el-color-picker
                          :model-value="elementStr(el.key, 'color')"
                          show-alpha
                          @update:model-value="(v: unknown) => setElementStyle(el.key, 'color', v ? String(v) : '')"
                        />
                      </el-form-item>
                      <el-form-item label="字号 (px)">
                        <el-input-number
                          :min="0"
                          :max="96"
                          controls-position="right"
                          style="width: 100%"
                          :model-value="elementNum(el.key, 'fontSize')"
                          @update:model-value="(v: number | undefined) => setElementStyle(el.key, 'fontSize', v ?? 0)"
                        />
                      </el-form-item>
                    </div>
                    <div class="style-row">
                      <el-form-item label="上方间距">
                        <el-input-number
                          :min="0"
                          controls-position="right"
                          style="width: 100%"
                          :model-value="elementNum(el.key, 'marginTop')"
                          @update:model-value="(v: number | undefined) => setElementStyle(el.key, 'marginTop', v ?? 0)"
                        />
                      </el-form-item>
                      <el-form-item label="下方间距">
                        <el-input-number
                          :min="0"
                          controls-position="right"
                          style="width: 100%"
                          :model-value="elementNum(el.key, 'marginBottom')"
                          @update:model-value="(v: number | undefined) => setElementStyle(el.key, 'marginBottom', v ?? 0)"
                        />
                      </el-form-item>
                    </div>
                    <div class="style-row">
                      <el-form-item label="左侧间距">
                        <el-input-number
                          :min="0"
                          controls-position="right"
                          style="width: 100%"
                          :model-value="elementNum(el.key, 'marginLeft')"
                          @update:model-value="(v: number | undefined) => setElementStyle(el.key, 'marginLeft', v ?? 0)"
                        />
                      </el-form-item>
                      <el-form-item label="右侧间距">
                        <el-input-number
                          :min="0"
                          controls-position="right"
                          style="width: 100%"
                          :model-value="elementNum(el.key, 'marginRight')"
                          @update:model-value="(v: number | undefined) => setElementStyle(el.key, 'marginRight', v ?? 0)"
                        />
                      </el-form-item>
                    </div>
                    <el-form-item label="背景">
                      <ColorField
                        :model-value="elementStr(el.key, 'background')"
                        @update:model-value="(v: string) => setElementStyle(el.key, 'background', v)"
                      />
                    </el-form-item>
                    <div class="style-row">
                      <el-form-item label="边框宽度 (px)">
                        <el-input-number
                          :min="0"
                          :max="24"
                          controls-position="right"
                          style="width: 100%"
                          :model-value="elementNum(el.key, 'borderWidth')"
                          @update:model-value="(v: number | undefined) => setElementStyle(el.key, 'borderWidth', v ?? 0)"
                        />
                      </el-form-item>
                      <el-form-item label="边框颜色">
                        <el-color-picker
                          :model-value="elementStr(el.key, 'borderColor')"
                          show-alpha
                          @update:model-value="(v: unknown) => setElementStyle(el.key, 'borderColor', v ? String(v) : '')"
                        />
                      </el-form-item>
                    </div>
                    <div class="style-row">
                      <el-form-item label="圆角 (px)">
                        <el-input-number
                          :min="0"
                          controls-position="right"
                          style="width: 100%"
                          :model-value="elementNum(el.key, 'radius')"
                          @update:model-value="(v: number | undefined) => setElementStyle(el.key, 'radius', v ?? 0)"
                        />
                      </el-form-item>
                      <el-form-item label="粗体">
                        <el-switch
                          :model-value="Boolean(elementStyle(el.key).bold)"
                          @update:model-value="(v: unknown) => setElementStyle(el.key, 'bold', Boolean(v) ? true : '')"
                        />
                      </el-form-item>
                    </div>
                    <div class="spacing-subtitle">内边距（上 / 右 / 下 / 左）</div>
                    <div class="style-row">
                      <el-form-item v-for="side in SPACING_SIDES" :key="`el-p-${side.key}`" :label="side.label">
                        <el-input-number
                          :min="0"
                          controls-position="right"
                          style="width: 100%"
                          :model-value="elementSpacingValue(el.key, 'padding', side.key)"
                          @update:model-value="(v: number | undefined) => setElementStyle(el.key, spacingSideKey('padding', side.key), v ?? 0)"
                        />
                      </el-form-item>
                    </div>
                    <el-form-item label="对齐">
                      <el-select
                        :model-value="elementStr(el.key, 'align')"
                        style="width: 100%"
                        @update:model-value="(v: string) => setElementStyle(el.key, 'align', v)"
                      >
                        <el-option label="默认" value="" />
                        <el-option label="左对齐" value="left" />
                        <el-option label="居中" value="center" />
                        <el-option label="右对齐" value="right" />
                      </el-select>
                    </el-form-item>
                  </el-form>
                </el-collapse-item>
              </el-collapse>
            </div>

            <div class="style-section">
              <div class="style-section__head">
                <span>组件样式</span>
                <el-button link type="danger" size="small" @click="clearStyle">清空样式</el-button>
              </div>
              <el-form label-position="top">
                <el-form-item label="背景">
                  <ColorField
                    :model-value="styleStr('background')"
                    @update:model-value="(v: string) => setStyle('background', v)"
                  />
                </el-form-item>
                <el-form-item label="文字颜色">
                  <el-color-picker
                    :model-value="styleStr('color')"
                    show-alpha
                    @update:model-value="(v: unknown) => setStyle('color', v ? String(v) : '')"
                  />
                </el-form-item>
                <el-form-item label="背景图">
                  <MediaPicker
                    :model-value="styleStr('backgroundImage')"
                    kind="image"
                    :fit="styleStr('imageFit')"
                    @update:model-value="(v: string) => setStyle('backgroundImage', v)"
                    @update:fit="(v: string) => setStyle('imageFit', v)"
                  />
                </el-form-item>
                <el-form-item label="组件宽度 (px，0=自适应)">
                  <el-input-number
                    :min="0"
                    controls-position="right"
                    style="width: 100%"
                    :model-value="styleNum('maxWidth')"
                    @update:model-value="(v: number | undefined) => setStyle('maxWidth', v ?? 0)"
                  />
                </el-form-item>
                <el-form-item label="组件高度 (px，0=自适应)">
                  <el-input-number
                    :min="0"
                    controls-position="right"
                    style="width: 100%"
                    :model-value="styleNum('height')"
                    @update:model-value="(v: number | undefined) => setStyle('height', v ?? 0)"
                  />
                </el-form-item>
                <div class="style-row">
                  <el-form-item label="标题字号 (px)">
                    <el-input-number
                      :min="0"
                      :max="96"
                      controls-position="right"
                      style="width: 100%"
                      :model-value="styleNum('titleSize')"
                      @update:model-value="(v: number | undefined) => setStyle('titleSize', v ?? 0)"
                    />
                  </el-form-item>
                  <el-form-item label="正文字号 (px)">
                    <el-input-number
                      :min="0"
                      :max="48"
                      controls-position="right"
                      style="width: 100%"
                      :model-value="styleNum('textSize')"
                      @update:model-value="(v: number | undefined) => setStyle('textSize', v ?? 0)"
                    />
                  </el-form-item>
                </div>
                <div class="style-row">
                  <el-form-item label="圆角 (px)">
                    <el-input-number
                      :min="0"
                      controls-position="right"
                      style="width: 100%"
                      :model-value="styleNum('radius')"
                      @update:model-value="(v: number | undefined) => setStyle('radius', v ?? 0)"
                    />
                  </el-form-item>
                  <el-form-item label="对齐">
                    <el-select
                      :model-value="styleStr('align')"
                      style="width: 100%"
                      @update:model-value="(v: string) => setStyle('align', v)"
                    >
                      <el-option label="默认" value="" />
                      <el-option label="左对齐" value="left" />
                      <el-option label="居中" value="center" />
                      <el-option label="右对齐" value="right" />
                    </el-select>
                  </el-form-item>
                </div>
                <el-form-item label="列表/按钮间距 (px，0=默认)">
                  <el-input-number
                    :min="0"
                    :max="80"
                    controls-position="right"
                    style="width: 100%"
                    :model-value="styleNum('gap')"
                    @update:model-value="(v: number | undefined) => setStyle('gap', v ?? 0)"
                  />
                </el-form-item>
                <div v-if="selected?.type === 'aiCreator'" class="style-row">
                  <el-form-item label="显示阴影">
                    <el-switch
                      :model-value="styleStr('shadow') !== 'false'"
                      @update:model-value="(v: boolean) => setStyle('shadow', v ? '' : 'false')"
                    />
                  </el-form-item>
                  <el-form-item label="阴影颜色">
                    <el-color-picker
                      :model-value="styleStr('shadowColor')"
                      show-alpha
                      @update:model-value="(v: unknown) => setStyle('shadowColor', v ? String(v) : '')"
                    />
                  </el-form-item>
                </div>
                <div v-if="selected?.type === 'aiCreator' && styleStr('shadow') !== 'false'" class="style-row">
                  <el-form-item label="阴影模糊 (px)">
                    <el-input-number
                      :min="0"
                      :max="200"
                      controls-position="right"
                      style="width: 100%"
                      :model-value="styleNum('shadowBlur')"
                      @update:model-value="(v: number | undefined) => setStyle('shadowBlur', v ?? 0)"
                    />
                  </el-form-item>
                  <el-form-item label="阴影偏移 (px)">
                    <el-input-number
                      :min="0"
                      :max="120"
                      controls-position="right"
                      style="width: 100%"
                      :model-value="styleNum('shadowY')"
                      @update:model-value="(v: number | undefined) => setStyle('shadowY', v ?? 0)"
                    />
                  </el-form-item>
                </div>
                <div class="spacing-subtitle">内边距（上 / 右 / 下 / 左）</div>
                <div class="style-row">
                  <el-form-item v-for="side in SPACING_SIDES" :key="`pad-${side.key}`" :label="side.label">
                    <el-input-number
                      :min="0"
                      controls-position="right"
                      style="width: 100%"
                      :model-value="spacingSideValue('padding', side.key)"
                      @update:model-value="(v: number | undefined) => setSpacingSide('padding', side.key, v)"
                    />
                  </el-form-item>
                </div>
                <div class="spacing-subtitle">外边距（上 / 右 / 下 / 左）</div>
                <div class="style-row">
                  <el-form-item v-for="side in SPACING_SIDES" :key="`mar-${side.key}`" :label="side.label">
                    <el-input-number
                      :min="0"
                      controls-position="right"
                      style="width: 100%"
                      :model-value="spacingSideValue('margin', side.key)"
                      @update:model-value="(v: number | undefined) => setSpacingSide('margin', side.key, v)"
                    />
                  </el-form-item>
                </div>
              </el-form>
            </div>
          </template>
        </div>
        <div v-else class="inspector__empty">
          <el-empty description="在中间画布选中一个组件后编辑" :image-size="70" />
        </div>
      </aside>
    </div>

    <el-dialog
      v-model="previewVisible"
      :fullscreen="true"
      :show-close="false"
      :close-on-click-modal="false"
      append-to-body
      modal-class="preview-modal"
      class="preview-dialog"
    >
      <button type="button" class="preview-screen__close" title="退出预览" @click="previewVisible = false">✕</button>
      <div class="preview-screen">
        <div class="preview-screen__page" :style="previewPageCss">
          <div class="preview-screen__inner" :class="{ 'has-sidebar': sidebarBlock }" :style="innerCss">
            <template v-for="block in blocks" :key="block.id">
              <BlockPreview
                v-if="block.type === 'navbar' || block.type === 'float' || propBoolean(block, 'sticky')"
                :block="block"
              />
              <!-- 与画布一致地在外层绘制组件背景；吸顶/浮层组件不加外壳，避免限制 sticky。 -->
              <div
                v-else
                class="preview-block"
                :class="{ 'is-sidebar': block.type === 'sidebar' }"
                :style="block.type === 'sidebar' ? { ...blockCss(block), width: `${sidebarOffset}px` } : blockCss(block)"
              >
                <BlockPreview :block="block" :app-material="appMaterialTypes.has(block.type)" :terminal="isWap ? 'wap' : 'pc'" :app-ui-fallback="appUiFallback" :app-code="currentAppCode" @update:collapsed="sidebarCollapsed = $event" />
              </div>
            </template>
          </div>
        </div>
      </div>
    </el-dialog>

    <!-- 组件悬停操作层：类型标签在框外左侧，操作按钮在框外右侧竖向排列 -->
    <teleport to="body">
      <div v-if="hoverTools" class="canvas-hover">
        <span
          class="canvas-hover__badge"
          :style="{ top: `${hoverTools.badgeTop}px`, left: `${hoverTools.left}px` }"
        >
          {{ materialLabel(blocks[hoverTools.index]?.type || '') }}
        </span>
        <div
          class="canvas-hover__tools"
          :style="{ top: `${hoverTools.toolsTop}px`, left: `${hoverTools.toolsLeft}px` }"
          @mouseenter="keepHover"
          @mouseleave="scheduleHoverHide"
          @click.stop
        >
          <div class="canvas-hover__tools-card">
            <el-button link size="small" :disabled="hoverTools.index === 0" @click="runHoverAction(move, -1)">上移</el-button>
            <el-button
              link
              size="small"
              :disabled="hoverTools.index === blocks.length - 1"
              @click="runHoverAction(move, 1)"
            >
              下移
            </el-button>
            <el-button link size="small" @click="runHoverAction(duplicate)">复制</el-button>
            <el-button link size="small" type="danger" @click="runHoverAction(removeBlock)">删除</el-button>
          </div>
        </div>
      </div>
    </teleport>
  </div>
</template>
<style scoped>
.deco-editor {
  display: flex;
  flex-direction: column;
  gap: 12px;
  height: calc(100vh - 98px);
  min-height: 560px;
}

.deco-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 16px;
  border: 1px solid var(--cs-line);
  border-radius: var(--cs-radius);
  background: #fff;
}

.deco-top__left {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.deco-top__name {
  font-size: 15px;
  font-weight: 650;
  color: var(--cs-ink);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.deco-top__state {
  font-size: 12px;
  color: var(--cs-muted);
}

.deco-top__state.is-dirty {
  color: #d97706;
}

.deco-top__right {
  display: flex;
  gap: 8px;
  flex-shrink: 0;
}

/* 多页面：页面切换 + 一键配色 */
.deco-pages {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 8px 12px;
  border: 1px solid var(--cs-line);
  border-radius: var(--cs-radius);
  background: #fff;
  overflow-x: auto;
}

.deco-pages__tabs {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.deco-pages__schemes {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.deco-pages__label {
  font-size: 12px;
  color: var(--cs-muted);
}

.scheme-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 4px 9px;
  border: 1px solid var(--cs-line);
  border-radius: 999px;
  background: #fff;
  font-size: 12px;
  color: var(--cs-ink-2, #475569);
  white-space: nowrap;
  cursor: pointer;
}

.scheme-chip:hover {
  border-color: var(--cs-brand);
}

.scheme-chip.is-active {
  border-color: var(--cs-brand);
  color: var(--cs-brand);
  font-weight: 600;
  box-shadow: 0 0 0 2px rgb(47 107 255 / 12%);
}

.scheme-chip__dot {
  width: 12px;
  height: 12px;
  border-radius: 50%;
}

.deco-body {
  flex: 1;
  display: grid;
  grid-template-columns: 208px minmax(0, 1fr) 320px;
  gap: 12px;
  min-height: 0;
}

.deco-panel {
  display: flex;
  flex-direction: column;
  min-height: 0;
  border: 1px solid var(--cs-line);
  border-radius: var(--cs-radius);
  background: #fff;
  overflow: hidden;
}

.panel-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 12px 14px;
  border-bottom: 1px solid var(--cs-line);
  font-size: 13px;
  font-weight: 600;
  color: var(--cs-ink);
}

.panel-head__hint {
  font-size: 12px;
  font-weight: 400;
  color: var(--cs-muted);
}

.inspector-tabs {
  display: flex;
  gap: 4px;
  padding: 3px;
  border-radius: 8px;
  background: var(--cs-bg, #f3f5f9);
}

.inspector-tab {
  padding: 4px 14px;
  border: none;
  border-radius: 6px;
  background: transparent;
  font-size: 12.5px;
  color: var(--cs-muted);
  cursor: pointer;
}

.inspector-tab.is-active {
  background: #fff;
  color: var(--cs-brand);
  font-weight: 600;
  box-shadow: 0 1px 4px rgb(15 23 42 / 10%);
}

.inspector-tab:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.style-section {
  margin-top: 6px;
  padding-top: 12px;
  border-top: 1px dashed var(--cs-line);
}

.style-section__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 10px;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--cs-ink);
}

.style-row {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}

.spacing-subtitle {
  margin: 2px 0 6px;
  font-size: 11.5px;
  color: var(--cs-muted);
}

.element-collapse {
  border-top: none;
  border-bottom: none;
}

.element-collapse :deep(.el-collapse-item__header) {
  height: 36px;
  padding: 0 4px;
  font-size: 12.5px;
  color: var(--cs-ink-2, #475569);
  background: transparent;
}

.element-collapse :deep(.el-collapse-item__wrap) {
  background: transparent;
}

.element-collapse :deep(.el-collapse-item__content) {
  padding: 8px 4px 0;
}

.style-row :deep(.el-form-item) {
  margin-bottom: 12px;
}

.palette__scroll {
  flex: 1;
  overflow-y: auto;
  padding: 10px 12px;
}

.palette__group + .palette__group {
  margin-top: 14px;
}

.palette__title {
  margin-bottom: 8px;
  font-size: 12px;
  color: var(--cs-muted);
}

.palette__grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
}

.palette__item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 4px;
  padding: 10px 6px;
  border: 1px solid var(--cs-line);
  border-radius: 8px;
  background: #fff;
  font-size: 12px;
  color: var(--cs-ink-2, #475569);
  cursor: grab;
  transition: all 0.15s;
}

.palette__item:active {
  cursor: grabbing;
}

.palette__label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.palette__terminal {
  flex-shrink: 0;
  padding: 0 4px;
  border-radius: 4px;
  background: rgb(47 107 255 / 10%);
  color: var(--cs-brand);
  font-size: 10px;
  line-height: 16px;
}

.palette__item:hover {
  border-color: var(--cs-brand);
  color: var(--cs-brand);
  background: rgb(47 107 255 / 6%);
}

.palette__hint {
  padding: 10px 14px;
  border-top: 1px solid var(--cs-line);
  font-size: 11.5px;
  color: var(--cs-muted);
}

.global-comp {
  margin: 10px 12px 6px;
  padding: 10px 12px;
  border: 1px dashed var(--cs-line);
  border-radius: 10px;
  background: var(--cs-bg);
}

.global-comp__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--cs-ink);
}

.global-comp__desc {
  margin-top: 6px;
  font-size: 11.5px;
  line-height: 1.5;
  color: var(--cs-muted);
}

.global-comp__actions {
  display: flex;
  gap: 8px;
  margin-top: 10px;
}

.global-comp__actions .el-button + .el-button {
  margin-left: 0;
}

.canvas {
  display: flex;
  flex-direction: column;
  min-height: 0;
  border: 1px solid var(--cs-line);
  border-radius: var(--cs-radius);
  background: var(--cs-bg, #f3f5f9);
  overflow: hidden;
}

.canvas__bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 16px;
  border-bottom: 1px solid var(--cs-line);
  background: #fff;
  font-size: 13px;
  font-weight: 600;
  color: var(--cs-ink);
}

.canvas__meta {
  font-size: 12px;
  font-weight: 400;
  color: var(--cs-muted);
}

.canvas__scroll {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 18px;
}

/* 画布外框：PC 直接铺满；WAP 为缩放后的机型外框预留占位高度 */
.canvas__frame {
  display: flex;
  justify-content: center;
  width: 100%;
  height: 100%;
}

.canvas__frame.is-wap {
  align-items: flex-start;
  overflow: hidden;
}

.canvas__stage {
  position: relative;
  box-sizing: border-box;
  /* 画布舞台自身即页面可视区：固定高度并内部滚动，吸顶/固定组件以它为参照。 */
  height: 100%;
  margin: 0 auto;
  background: #fff;
  box-shadow: 0 8px 24px rgb(15 23 42 / 10%);
  overflow: auto;
}

/* 悬浮组件：画布中用虚线占位，实际按钮渲染在浮层并按画布边缘定位 */
.canvas-block.is-float {
  height: 0;
  overflow: visible;
}

.canvas-block.is-float::before {
  content: '';
  position: absolute;
  top: 0;
  right: 0;
  left: 0;
  border-top: 1px dashed rgb(47 107 255 / 45%);
}

/* 悬浮按钮浮层随舞台滚动固定在可视区内，不占用页面高度 */
.canvas__floats {
  position: sticky;
  top: 0;
  z-index: 30;
  height: var(--canvas-vh, 100%);
  margin-bottom: calc(-1 * var(--canvas-vh, 100%));
  pointer-events: none;
}

.canvas-float {
  position: absolute;
  inset: 0;
  pointer-events: none;
}

/* 底部标签栏浮层会盖住页面末尾，预留出标签栏高度，避免内容被遮挡。 */
.canvas__inner.has-tabbar {
  padding-bottom: calc(60px + env(safe-area-inset-bottom));
}

/* 底部标签栏浮层：占满一屏的吸附层，内容贴底，随画布一起被裁剪。 */
.canvas__tabbar {
  position: sticky;
  top: 0;
  z-index: 32;
  display: flex;
  align-items: flex-end;
  height: var(--canvas-vh, 100%);
  margin-bottom: calc(-1 * var(--canvas-vh, 100%));
  pointer-events: none;
}

.canvas__tabbar :deep(.pv-tabbar) {
  width: 100%;
  pointer-events: auto;
}

.canvas__floats :deep(.pv--float-host) {
  position: static;
}

.canvas__floats :deep(.pv-float) {
  pointer-events: auto;
}

.canvas-float.is-selected :deep(.pv-float) {
  outline: 2px solid var(--cs-brand);
  outline-offset: 3px;
}

.canvas__stage.is-pc {
  width: 100%;
  max-width: 920px;
  border-radius: 10px;
}

.canvas__stage.is-wap {
  flex: none;
  width: var(--wap-width, 390px);
  height: var(--wap-height, 844px);
  transform: scale(var(--wap-scale, 1));
  transform-origin: top center;
  border-radius: 24px;
  border: 8px solid #0f172a;
  /* 手机端不显示滚动条，吸顶组件可以铺满整宽 */
  scrollbar-width: none;
}

.canvas__stage.is-wap::-webkit-scrollbar {
  width: 0;
  height: 0;
}

.canvas-block {
  position: relative;
  cursor: grab;
  transition: outline-color 0.15s;
}

/* 吸顶组件：由外层块承担 sticky，父级是整页高度的内容层，滚动时才能真正固定。 */
.canvas-block.is-sticky {
  position: sticky;
  top: 0;
  z-index: 20;
}

/* WAP 下吸顶组件让出容器外框（状态栏 / 标题栏 / 地址栏）的高度 */
.canvas__stage.is-wap .canvas-block.is-sticky {
  top: var(--wap-chrome, 0px);
}

/* 内层不再吸顶，避免与外层 sticky 叠加，同时保证画布内直接使用不透明背景。 */
.canvas-block.is-sticky :deep(.pv-navbar),
.canvas-block.is-sticky :deep(.pv-section) {
  position: static;
}

/* WAP 画布与站端窄屏表现一致：我的资产按两列排布（配置为一列时保持一列）；应用列表列数按装修配置展示。 */
.canvas__stage.is-wap :deep(.pv-assets.is-multi) {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}

/* 悬浮/选中描边用独立覆盖层，避免被吸顶组件等定位元素遮挡。 */
.canvas-block::after {
  content: '';
  position: absolute;
  inset: 0;
  z-index: 40;
  border: 1px dashed transparent;
  border-radius: 2px;
  pointer-events: none;
  transition: border-color 0.15s;
}

.canvas-block:active {
  cursor: grabbing;
}

/* 滚动过程中屏蔽内容层交互，悬停描边、角标与工具条不会闪烁，停止后自动恢复。 */
.canvas__stage.is-scrolling .canvas__inner {
  pointer-events: none;
}

/* 拖拽插入位置指示线 */
.drop-line {
  position: relative;
  height: 3px;
  margin: 2px 0;
  border-radius: 999px;
  background: var(--cs-brand);
  box-shadow: 0 0 0 2px rgb(47 107 255 / 18%);
}

.drop-line::before {
  content: '';
  position: absolute;
  top: 50%;
  left: -5px;
  width: 9px;
  height: 9px;
  border: 2px solid var(--cs-brand);
  border-radius: 50%;
  background: #fff;
  transform: translateY(-50%);
}

.canvas-block:hover {
  z-index: 20;
}

.canvas-block:hover::after {
  border-color: rgb(47 107 255 / 45%);
}

.canvas-block.is-active {
  z-index: 21;
}

.canvas-block.is-active::after {
  border: 2px solid var(--cs-brand);
}

/* 组件悬停操作层：独立于画布渲染，避免被滚动容器裁剪 */
.canvas-hover {
  position: fixed;
  inset: 0;
  z-index: 900;
  pointer-events: none;
}

.canvas-hover__badge {
  position: absolute;
  padding: 2px 9px;
  font-size: 11px;
  color: #fff;
  white-space: nowrap;
  background: rgb(15 23 42 / 75%);
  border-radius: 999px;
  transform: translateX(-100%);
}

/* 外层留出左侧透明桥接区，鼠标从组件移入按钮时不会掉出悬停范围 */
.canvas-hover__tools {
  position: absolute;
  padding-left: 12px;
  pointer-events: auto;
}

.canvas-hover__tools-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 76px;
  padding: 8px 12px;
  background: #fff;
  border-radius: 10px;
  box-shadow: 0 8px 20px rgb(15 23 42 / 18%);
}

.canvas-hover__tools-card :deep(.el-button) {
  justify-content: flex-start;
  height: auto;
  padding: 4px 2px;
  margin-left: 0;
  font-size: 12px;
}

/* WAP 容器类型与机型筛选，紧贴右侧 */
.canvas__filters {
  display: flex;
  gap: 6px;
  margin-left: auto;
}

.canvas__empty {
  padding: 80px 20px;
  text-align: center;
  font-size: 13px;
  color: var(--cs-muted);
}

.inspector__body {
  flex: 1;
  overflow-y: auto;
  padding: 14px;
}

.inspector__body :deep(.el-form-item) {
  margin-bottom: 14px;
}

.inspector__tip {
  margin: 8px 0 0;
  font-size: 12px;
  color: var(--cs-muted);
}

.inspector__empty {
  flex: 1;
  display: grid;
  place-items: center;
}

.list-editor {
  width: 100%;
}

.list-item {
  padding: 10px;
  margin-bottom: 10px;
  border: 1px dashed var(--cs-line);
  border-radius: 8px;
  background: var(--cs-panel-2, #f8fafc);
}

.list-item__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 6px;
  font-size: 12px;
  color: var(--cs-muted);
}

.list-item__title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.list-item__ops {
  display: inline-flex;
  align-items: center;
  gap: 2px;
}

.list-item__grip {
  cursor: grab;
  user-select: none;
  color: var(--cs-muted);
  letter-spacing: -1px;
}

.list-item__grip:active {
  cursor: grabbing;
}

.list-item.is-dragging {
  opacity: 0.45;
}

.list-item.is-drag-over {
  border-color: var(--cs-brand, #4c6ef5);
  box-shadow: inset 0 0 0 1px var(--cs-brand, #4c6ef5);
}

.list-item__field {
  margin-bottom: 6px;
}

.list-item__label {
  display: block;
  margin-bottom: 4px;
  font-size: 12px;
  color: var(--cs-muted);
}

@media (max-width: 1280px) {
  .deco-body {
    grid-template-columns: 176px minmax(0, 1fr) 280px;
  }
}

@media (max-width: 960px) {
  .deco-editor {
    height: auto;
    min-height: 0;
    gap: 10px;
  }

  .deco-top {
    flex-wrap: wrap;
    padding: 10px 12px;
  }

  .deco-top__right {
    flex-wrap: wrap;
    justify-content: flex-end;
    row-gap: 8px;
  }

  .deco-pages {
    flex-wrap: wrap;
    row-gap: 8px;
  }

  /* 小屏改为上下堆叠：画布优先展示，组件库与属性面板排在下方 */
  .deco-body {
    display: flex;
    flex-direction: column;
  }

  .canvas {
    order: -1;
    height: 72vh;
    min-height: 460px;
  }

  .palette,
  .inspector {
    max-height: 320px;
  }

  .canvas__bar {
    flex-wrap: wrap;
    row-gap: 8px;
  }

  .canvas__filters {
    flex-wrap: wrap;
    margin-left: 0;
  }
}

@media (max-width: 700px) {
  .deco-top {
    gap: 8px;
  }

  .deco-top__right {
    width: 100%;
    justify-content: flex-start;
  }

  .canvas {
    height: 64vh;
    min-height: 360px;
  }

  .canvas__filters {
    width: 100%;
  }

  .canvas__filters :deep(.el-select) {
    width: 132px;
  }

  .palette,
  .inspector {
    max-height: 280px;
  }
}

/* 大屏浏览：弹窗被 teleport 到 body，scoped 作用域拿不到，使用全局选择器覆盖 */
:global(.preview-modal .el-dialog) {
  display: flex;
  flex-direction: column;
  width: 100vw !important;
  max-width: 100vw !important;
  height: 100vh !important;
  max-height: 100vh !important;
  margin: 0 !important;
  padding: 0 !important;
  border-radius: 0;
  overflow: hidden;
}

/* Element Plus 默认给 header 留了高度，全屏预览彻底移除 */
:global(.preview-modal .el-dialog__header) {
  display: none !important;
  height: 0 !important;
  margin: 0 !important;
  padding: 0 !important;
  border: 0;
}

:global(.preview-modal .el-dialog__body) {
  flex: 1;
  min-height: 0;
  padding: 0 !important;
  overflow: hidden;
}

.preview-screen {
  height: 100%;
  overflow-y: auto;
  background: #f5f7fb;
}

.preview-screen__close {
  position: fixed;
  top: 16px;
  right: 16px;
  z-index: 3000;
  display: grid;
  place-items: center;
  width: 36px;
  height: 36px;
  padding: 0;
  color: var(--cs-ink);
  font-size: 16px;
  cursor: pointer;
  background: rgb(255 255 255 / 92%);
  border: 1px solid var(--cs-line);
  border-radius: 50%;
  box-shadow: 0 4px 14px rgb(15 23 42 / 12%);
}

.preview-screen__close:hover {
  color: var(--cs-brand);
  border-color: var(--cs-brand);
}

.preview-screen__page {
  width: 100%;
  min-height: 100%;
  margin: 0;
  padding: 0;
}

.preview-screen__inner {
  min-height: 100%;
}

/* WAP 容器外框：H5 地址栏 / 小程序标题栏 / APP 状态栏，滚动时吸顶在画布顶部 */
.wap-chrome {
  position: sticky;
  top: 0;
  z-index: 35;
  background: #fff;
}

.device-status {
  display: flex;
  flex: none;
  justify-content: space-between;
  padding: 6px 18px;
  font-size: 12px;
  color: #0f172a;
  background: #fff;
}

.device-browser {
  display: flex;
  flex: none;
  padding: 8px 14px;
  background: #f1f3f5;
}

.device-browser__pill {
  flex: 1;
  padding: 5px 12px;
  font-size: 12px;
  color: #64748b;
  text-align: center;
  background: #fff;
  border-radius: 999px;
}

.device-mini-nav {
  position: relative;
  display: flex;
  flex: none;
  align-items: center;
  justify-content: center;
  height: 44px;
  font-size: 15px;
  font-weight: 600;
  color: #0f172a;
  background: #fff;
  border-bottom: 1px solid #f0f2f5;
}

/* 微信小程序胶囊：左侧「···」+ 分隔线 + 右侧关闭圆圈 */
.device-mini-nav__capsule {
  position: absolute;
  right: 8px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  box-sizing: border-box;
  width: 87px;
  height: 32px;
  padding: 0 11px;
  background: rgb(255 255 255 / 60%);
  border: 1px solid rgb(0 0 0 / 8%);
  border-radius: 999px;
}

.device-mini-nav__more {
  display: flex;
  gap: 3px;
  align-items: center;
}

.device-mini-nav__more i {
  width: 4px;
  height: 4px;
  background: #0f172a;
  border-radius: 50%;
}

.device-mini-nav__divider {
  width: 1px;
  height: 16px;
  background: rgb(0 0 0 / 10%);
}

.device-mini-nav__close {
  display: grid;
  place-items: center;
  width: 14px;
  height: 14px;
  border: 1.5px solid #0f172a;
  border-radius: 50%;
}

.device-mini-nav__close i {
  width: 4px;
  height: 4px;
  background: #0f172a;
  border-radius: 50%;
}

/* 侧边栏作为页面左侧整列：脱离流布局，正文内容整体右移。 */
.canvas__inner.has-sidebar {
  min-height: 100%;
}

.canvas__inner.has-sidebar .canvas-block.is-sidebar,
.preview-screen__inner.has-sidebar .preview-block.is-sidebar {
  position: absolute;
  top: 0;
  bottom: 0;
  left: 0;
}

/* 画布内侧边栏吸附在可视区域顶部，高度取画布可视高度。 */
.canvas__inner.has-sidebar .canvas-block.is-sidebar :deep(.pv) {
  position: sticky;
  top: 0;
  height: min(100%, var(--canvas-vh, 100%));
  box-sizing: border-box;
}

/* 全屏浏览用的侧边栏高度。 */
.preview-screen__inner.has-sidebar .preview-block.is-sidebar :deep(.pv) {
  height: 100%;
  box-sizing: border-box;
}

</style>
