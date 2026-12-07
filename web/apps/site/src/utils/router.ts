import { createRouter, createWebHistory } from 'vue-router'
import { getToken } from '@cs/shared'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', name: 'home', component: () => import('../views/Home.vue') },
    { path: '/login', name: 'login', component: () => import('../views/Login.vue') },
    // 装修链接里的别名路径统一收敛到实际页面。
    { path: '/register', redirect: (to) => ({ path: '/login', query: { ...to.query, mode: 'register' } }) },
    { path: '/forgot', name: 'forgot', component: () => import('../views/Forgot.vue') },
    { path: '/apps', name: 'apps', component: () => import('../views/Apps.vue') },
    { path: '/agents', name: 'agents', component: () => import('../views/Agents.vue'), meta: { auth: true } },
    { path: '/agents/:id', name: 'agent-chat', component: () => import('../views/AgentChat.vue'), meta: { auth: true } },
    { path: '/pricing', name: 'pricing', component: () => import('../views/Pricing.vue') },
    { path: '/invite', name: 'invite', component: () => import('../views/Invite.vue') },
    { path: '/help', name: 'help', component: () => import('../views/Help.vue') },
    { path: '/contact', name: 'contact', component: () => import('../views/Contact.vue') },
    { path: '/about', name: 'about', component: () => import('../views/InfoPage.vue') },
    { path: '/works', redirect: '/p/works' },
    { path: '/my/works', redirect: '/p/works' },
    { path: '/profile', redirect: '/me' },
    { path: '/settings', name: 'settings', component: () => import('../views/Settings.vue'), meta: { auth: true } },
    { path: '/notifications', redirect: '/notices' },
    // 会员、订单、充值复用「我的 - 订阅与账单」。
    { path: '/member', redirect: '/recharge?tab=plans' },
    { path: '/orders', name: 'orders', component: () => import('../views/Orders.vue'), meta: { auth: true } },
    { path: '/order', redirect: '/orders' },
    { path: '/ledger', name: 'ledger', component: () => import('../views/Ledger.vue'), meta: { auth: true } },
    { path: '/tasks', name: 'tasks', component: () => import('../views/Tasks.vue'), meta: { auth: true } },
    { path: '/feedback', name: 'feedback', component: () => import('../views/Feedback.vue'), meta: { auth: true } },
    { path: '/recharge', name: 'recharge', component: () => import('../views/Recharge.vue'), meta: { auth: true } },
    { path: '/privacy', redirect: '/agreements/privacy' },
    { path: '/terms', redirect: '/agreements/terms' },
    // 我的资产独立页面：渲染 assets 装修页，未配置资产物料时自动补默认资产列表。
    { path: '/assets', name: 'assets', component: () => import('../views/Assets.vue'), meta: { auth: true } },
    // 作品 / 资产详情：与 WAP 端一致，列表点击后进入，展示媒体、基本信息与下载/举报。
    { path: '/asset-detail', name: 'asset-detail', component: () => import('../views/AssetDetail.vue') },
    // 历史装修链接仍可能指向 /p/assets，统一落到独立资产页。
    { path: '/p/assets', redirect: (to) => ({ path: '/assets', query: to.query }) },
    { path: '/app/:code', name: 'app', component: () => import('../views/AppPage.vue'), meta: { auth: true } },
    { path: '/chat', redirect: '/app/chat' },
    { path: '/image', redirect: '/app/ai-drawing' },
    { path: '/video', redirect: '/app/short-video' },
    { path: '/music', redirect: '/app/music-studio' },
    { path: '/speech', redirect: '/app/voice-studio' },
    { path: '/canvas', redirect: '/app/ai-canvas' },
    // 数字人应用入口（应用目录 entryPath 为 /digital）收敛到应用页。
    { path: '/digital', redirect: '/app/digital-human' },
    { path: '/digital-human', redirect: '/app/digital-human' },
    { path: '/me', name: 'me', component: () => import('../views/Me.vue'), meta: { auth: true } },
    { path: '/notices', name: 'notices', component: () => import('../views/Notices.vue'), meta: { auth: true } },
    // 协议详情：登录注册页的协议链接在新标签页打开。
    { path: '/agreements/:key', name: 'agreement', component: () => import('../views/AgreementView.vue') },
    { path: '/p/:key', name: 'page', component: () => import('../views/PageView.vue') },
  ],
})

router.beforeEach((to) => {
  // embed=1 是后台装修画布的内嵌预览，只展示应用界面外壳，允许未登录渲染，避免预览里跳到登录页。
  const embedPreview = to.name === 'app' && String(to.query.embed || '') === '1'
  if (to.meta.auth && !getToken() && !embedPreview) {
    return { name: 'login', query: { redirect: to.fullPath } }
  }
  return true
})

export default router
