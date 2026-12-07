<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { authApi, type MenuItem } from '@cs/api-sdk'
import { useMenuStore } from '@/stores/menu'
import { useUserStore } from '@/stores/user'

const route = useRoute()
const router = useRouter()
const userStore = useUserStore()
const menuStore = useMenuStore()

const mobileNavOpen = ref(false)

// 桌面端侧边栏收起状态：默认展开，窗口宽度小于 1024 时自动收起。
const collapsed = ref(window.innerWidth < 1240)
const isMobile = ref(window.innerWidth <= 900)
const menuCollapsed = computed(() => collapsed.value && !isMobile.value)

function toggleCollapsed() {
  collapsed.value = !collapsed.value
}

let wasNarrow = window.innerWidth < 1240

function handleResize() {
  isMobile.value = window.innerWidth <= 900
  const narrow = window.innerWidth < 1240
  if (narrow !== wasNarrow) {
    collapsed.value = narrow
    wasNarrow = narrow
  }
}

onMounted(() => window.addEventListener('resize', handleResize))
onBeforeUnmount(() => window.removeEventListener('resize', handleResize))

function toggleMobileNav() {
  mobileNavOpen.value = !mobileNavOpen.value
}

function goHome() {
  mobileNavOpen.value = false
  const query = siteCode.value ? `?site=${encodeURIComponent(siteCode.value)}` : ''
  window.open(`${window.location.origin}/${query}`, '_blank', 'noopener')
}

function onMenuSelect() {
  mobileNavOpen.value = false
}

const passwordVisible = ref(false)
const passwordSaving = ref(false)
const passwordForm = reactive({ oldPassword: '', newPassword: '', confirmPassword: '' })

function openPassword() {
  passwordForm.oldPassword = ''
  passwordForm.newPassword = ''
  passwordForm.confirmPassword = ''
  passwordVisible.value = true
}

async function submitPassword() {
  if (!passwordForm.oldPassword) {
    ElMessage.warning('请输入原密码')
    return
  }
  if (passwordForm.newPassword.length < 6) {
    ElMessage.warning('新密码至少 6 位')
    return
  }
  if (passwordForm.newPassword !== passwordForm.confirmPassword) {
    ElMessage.warning('两次输入的新密码不一致')
    return
  }
  passwordSaving.value = true
  try {
    await authApi.changePassword({ oldPassword: passwordForm.oldPassword, newPassword: passwordForm.newPassword })
    passwordVisible.value = false
    ElMessage.success('密码已修改，请重新登录')
    await userStore.logout()
    menuStore.reset(router)
    await router.replace('/login')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '修改失败')
  } finally {
    passwordSaving.value = false
  }
}

const siteName = computed(() => userStore.tenant?.name || userStore.tenant?.code || '我的站点')
const siteCode = computed(() => userStore.tenant?.code || '')
const initials = computed(() => userStore.displayName.slice(0, 1).toUpperCase())

// 侧边栏直接使用后端菜单树；已安装应用的入口统一在「应用管理」中维护，不再单独生成「应用」分组。
const sidebarMenus = computed<MenuItem[]>(() => menuStore.menus)

// 手风琴二级导航：同一时间只展开一个分组，默认展开当前页面所在分组。
const activeGroup = computed(() => {
  const path = route.path
  for (const item of sidebarMenus.value) {
    if (item.path === path) return item.key
    for (const child of item.children || []) {
      if (path === child.path || path.startsWith(`${child.path}/`)) return item.key
    }
  }
  return sidebarMenus.value[0]?.key || ''
})

const activeTitle = computed(() => {
  const path = route.path
  for (const item of sidebarMenus.value) {
    if (item.path === path) return item.title
    for (const child of item.children || []) {
      if (path === child.path || path.startsWith(`${child.path}/`)) {
        return child.title || item.title
      }
    }
  }
  return ''
})

async function handleLogout() {
  try {
    await ElMessageBox.confirm('退出后需要重新登录，确定继续？', '退出登录', {
      confirmButtonText: '退出',
      cancelButtonText: '取消',
      type: 'warning',
    })
  } catch {
    return
  }
  await userStore.logout()
  menuStore.reset(router)
  await router.replace('/login')
}
</script>

<template>
  <div class="tenant-layout" :class="{ 'nav-open': mobileNavOpen }">
    <div v-if="mobileNavOpen" class="nav-mask" @click="mobileNavOpen = false" />

    <aside class="tenant-aside" :class="{ collapsed }">
      <div class="site-brand">
        <div class="site-logo">{{ siteName.slice(0, 1) }}</div>
        <div v-if="!menuCollapsed" class="site-meta">
          <strong>{{ siteName }}</strong>
          <span>{{ siteCode || '—' }}</span>
        </div>
      </div>

      <el-scrollbar class="menu-scroll">
        <el-menu
          :key="activeGroup"
          :default-active="route.path"
          :default-openeds="activeGroup ? [activeGroup] : []"
          :collapse="menuCollapsed"
          :collapse-transition="false"
          unique-opened
          router
          class="tenant-menu"
          :class="{ 'tenant-menu--collapsed': menuCollapsed }"
          @select="onMenuSelect"
        >
          <template v-for="item in sidebarMenus" :key="item.key">
            <el-sub-menu v-if="item.children?.length" :index="item.key">
              <template #title>
                <el-icon v-if="item.icon"><component :is="item.icon" /></el-icon>
                <span>{{ item.title }}</span>
              </template>
              <el-menu-item
                v-for="child in item.children"
                :key="child.key"
                :index="child.path"
              >
                <template #title>{{ child.title }}</template>
              </el-menu-item>
            </el-sub-menu>

            <el-menu-item v-else :index="item.path">
              <el-icon v-if="item.icon"><component :is="item.icon" /></el-icon>
              <template #title>{{ item.title }}</template>
            </el-menu-item>
          </template>
        </el-menu>
      </el-scrollbar>

      <button class="aside-collapse" type="button" :title="collapsed ? '展开侧边栏' : '收起侧边栏'" @click="toggleCollapsed">
        <el-icon><Expand v-if="collapsed" /><Fold v-else /></el-icon>
        <span v-if="!menuCollapsed">收起</span>
      </button>
    </aside>

    <div class="tenant-shell">
      <header class="tenant-topbar">
        <div class="topbar-left">
          <button class="nav-toggle" type="button" :title="mobileNavOpen ? '收起导航' : '展开导航'" @click="toggleMobileNav">
            <el-icon><Fold v-if="mobileNavOpen" /><Expand v-else /></el-icon>
          </button>
          <div class="page-title">
            <strong>{{ activeTitle }}</strong>
          </div>
        </div>

        <div class="topbar-right">
          <button class="home-link" type="button" title="访问站点首页" @click="goHome">
            <el-icon><HomeFilled /></el-icon>
            <span>首页</span>
          </button>

          <el-dropdown trigger="click">
            <div class="user-entry">
              <span class="avatar">{{ initials }}</span>
              <span class="user-name">{{ userStore.displayName }}</span>
              <el-icon class="arrow"><ArrowDown /></el-icon>
            </div>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item @click="openPassword">
                  <el-icon><Lock /></el-icon>
                  修改密码
                </el-dropdown-item>
                <el-dropdown-item divided @click="handleLogout">
                  <el-icon><SwitchButton /></el-icon>
                  退出登录
                </el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </div>
      </header>

      <main class="tenant-main">
        <router-view v-slot="{ Component }">
          <transition name="tenant-fade" mode="out-in">
            <component :is="Component" />
          </transition>
        </router-view>
      </main>
    </div>

    <el-dialog v-model="passwordVisible" title="修改密码" width="420px" :close-on-click-modal="false">
      <el-form label-width="88px" @submit.prevent>
        <el-form-item label="原密码">
          <el-input v-model="passwordForm.oldPassword" type="password" show-password placeholder="请输入原密码" />
        </el-form-item>
        <el-form-item label="新密码">
          <el-input v-model="passwordForm.newPassword" type="password" show-password placeholder="至少 6 位" />
        </el-form-item>
        <el-form-item label="确认新密码">
          <el-input v-model="passwordForm.confirmPassword" type="password" show-password placeholder="再次输入新密码" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="passwordVisible = false">取消</el-button>
        <el-button type="primary" :loading="passwordSaving" @click="submitPassword">确认修改</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.tenant-layout {
  display: flex;
  min-height: 100vh;
  background: #f5f7fa;
}

.tenant-aside {
  position: sticky;
  top: 0;
  display: flex;
  flex-direction: column;
  width: 232px;
  height: 100vh;
  flex-shrink: 0;
  background: #fff;
  border-right: 1px solid #e9edf3;
  transition: width 0.2s ease;
}

.tenant-aside.collapsed {
  width: 64px;
}

.tenant-aside.collapsed .site-brand {
  justify-content: center;
  padding: 0;
}

.aside-collapse {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  height: 38px;
  margin: 8px;
  flex-shrink: 0;
  border: none;
  border-radius: 8px;
  background: #f4f7fb;
  color: #5b6b82;
  font-size: 12.5px;
  cursor: pointer;
  transition: background 0.15s ease, color 0.15s ease;
}

.aside-collapse:hover {
  background: #e9eff9;
  color: var(--cs-brand, #2f6bff);
}

.site-brand {
  display: flex;
  align-items: center;
  gap: 10px;
  height: 60px;
  padding: 0 18px;
  border-bottom: 1px solid #f0f3f8;
  flex-shrink: 0;
}

.home-link {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  height: 32px;
  padding: 0 10px;
  flex-shrink: 0;
  border: none;
  border-radius: 8px;
  background: #f4f7fb;
  color: #5b6b82;
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  transition: background 0.15s ease, color 0.15s ease;
}

.home-link:hover {
  background: #e9eff9;
  color: var(--cs-brand, #2f6bff);
}

.site-logo {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border-radius: 9px;
  background: linear-gradient(135deg, var(--cs-brand, #2f6bff), #7aa0ff);
  color: #fff;
  font-size: 14px;
  font-weight: 700;
}

.site-meta {
  display: flex;
  flex-direction: column;
  min-width: 0;
  line-height: 1.25;
}

.site-meta strong {
  font-size: 13.5px;
  color: #1f2733;
  max-width: 150px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.site-meta span {
  font-size: 11px;
  color: #9aa5b4;
}

.menu-scroll {
  flex: 1;
  min-height: 0;
  padding: 8px;
}

.tenant-menu {
  border-right: none;
  background: transparent;
}

.tenant-menu :deep(.el-menu-item),
.tenant-menu :deep(.el-sub-menu__title) {
  height: 42px;
  line-height: 42px;
  margin: 5px 0;
  padding-left: 12px !important;
  border-radius: 8px;
  font-size: 13.5px;
  color: #526175;
}

.tenant-menu :deep(.el-sub-menu .el-menu-item) {
  padding-left: 36px !important;
  font-size: 13px;
}

/* Element Plus 收起态菜单固定 64px，侧栏内边距会让它比父容器宽，导致图标视觉偏右。 */
.tenant-menu.tenant-menu--collapsed {
  width: 100%;
}

.tenant-menu.tenant-menu--collapsed :deep(.el-menu-item),
.tenant-menu.tenant-menu--collapsed :deep(.el-sub-menu__title),
.tenant-menu :deep(.el-menu-item .el-menu-tooltip__trigger)  {
  padding: 0 !important;
  justify-content: center;
}

/* 收起时图标居中：移除图标右间距并隐藏文字占位。 */
.tenant-menu.tenant-menu--collapsed :deep(.el-menu-item .el-icon),
.tenant-menu.tenant-menu--collapsed :deep(.el-sub-menu__title .el-icon) {
  margin: 0 !important;
}

.tenant-menu.tenant-menu--collapsed :deep(.el-menu-item > span),
.tenant-menu.tenant-menu--collapsed :deep(.el-sub-menu__title > span) {
  display: none;
}

.tenant-menu :deep(.el-menu-item:hover),
.tenant-menu :deep(.el-sub-menu__title:hover) {
  background: #f4f7fb;
}

.tenant-menu :deep(.el-menu-item.is-active) {
  background: rgb(47 107 255 / 8%);
  color: var(--cs-brand, #2f6bff);
  font-weight: 500;
}

.tenant-menu :deep(.el-sub-menu__title) {
  font-weight: 500;
  color: #334155;
}

.tenant-shell {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-width: 0;
}

.tenant-topbar {
  position: sticky;
  top: 0;
  z-index: 20;
  display: flex;
  flex-wrap: nowrap;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  height: 60px;
  padding: 0 24px;
  background: #fff;
  border-bottom: 1px solid #e9edf3;
}

.topbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.topbar-left {
  display: flex;
  flex: 1;
  align-items: center;
  gap: 12px;
  min-width: 0;
}

.nav-toggle {
  display: none;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  flex-shrink: 0;
  border: none;
  border-radius: 8px;
  background: #f4f7fb;
  color: #526175;
  font-size: 16px;
  cursor: pointer;
}

.nav-toggle:hover {
  background: #e9eff9;
  color: var(--cs-brand, #2f6bff);
}

.nav-mask {
  display: none;
}

.page-title {
  display: flex;
  align-items: baseline;
  gap: 10px;
  min-width: 0;
  flex: 1;
  overflow: hidden;
}

.page-title strong {
  font-size: 15px;
  color: #1f2733;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.page-title span {
  font-size: 12px;
  color: #9aa5b4;
}

.user-entry {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 4px 8px 4px 4px;
  border-radius: 999px;
  cursor: pointer;
  flex-shrink: 0;
}

.user-entry:hover {
  background: #f4f7fb;
}

.avatar {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  border-radius: 50%;
  background: linear-gradient(135deg, var(--cs-brand, #2f6bff), #7aa0ff);
  color: #fff;
  font-size: 12px;
  font-weight: 600;
}

.user-name {
  font-size: 12.5px;
  color: #2b3a4d;
  max-width: 110px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.arrow {
  color: #9aa7b6;
  font-size: 12px;
}

.tenant-main {
  flex: 1;
  min-width: 0;
  padding: 16px;
}

.tenant-fade-enter-active,
.tenant-fade-leave-active {
  transition: all 0.16s ease;
}

.tenant-fade-enter-from {
  opacity: 0;
  transform: translateY(5px);
}

.tenant-fade-leave-to {
  opacity: 0;
}

@media (max-width: 900px) {
  .tenant-aside,
  .tenant-aside.collapsed {
    position: fixed;
    top: 0;
    left: 0;
    bottom: 0;
    z-index: 60;
    width: 232px;
    height: 100vh;
    border-bottom: none;
    transform: translateX(-100%);
    transition: transform 0.22s ease;
    box-shadow: 0 16px 40px rgb(15 23 42 / 14%);
  }

  .tenant-aside .aside-collapse {
    display: none;
  }

  .nav-open .tenant-aside {
    transform: translateX(0);
  }

  .nav-mask {
    display: block;
    position: fixed;
    inset: 0;
    z-index: 55;
    background: rgb(15 23 42 / 38%);
  }

  .menu-scroll {
    max-height: none;
  }

  .nav-toggle {
    display: inline-flex;
  }

  .tenant-topbar {
    gap: 10px;
    padding: 0 14px;
  }

  .user-name {
    display: none;
  }

  .tenant-main {
    padding: 12px;
  }
}
</style>
