<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { brandName } from '@cs/shared'
import { authApi, type MenuItem } from '@cs/api-sdk'
import { useMenuStore } from '@/stores/menu'
import { useUserStore } from '@/stores/user'
import BrandLogo from '@/components/BrandLogo.vue'

const route = useRoute()
const router = useRouter()
const userStore = useUserStore()
const menuStore = useMenuStore()

const collapsed = ref(window.innerWidth < 1240)
// 小屏侧栏使用抽屉形式，避免挤压主内容。
const mobileOpen = ref(false)
const pageTitle = computed(() => (route.meta.title as string) || '仪表盘')
const initials = computed(() => userStore.displayName.slice(0, 1).toUpperCase())

let wasNarrow = window.innerWidth < 1240

function openMobileMenu() {
  collapsed.value = false
  mobileOpen.value = true
}

function handleResize() {
  if (window.innerWidth >= 900) {
    mobileOpen.value = false
  }
  const narrow = window.innerWidth < 1240
  if (narrow !== wasNarrow) {
    collapsed.value = narrow
    wasNarrow = narrow
  }
}

onMounted(() => window.addEventListener('resize', handleResize))
onBeforeUnmount(() => window.removeEventListener('resize', handleResize))

// 二级导航以页面 tab 展示，取当前路由所属的一级菜单。
const activeGroup = computed(() =>
  menuStore.menus.find((item) => item.children?.some((child) => matchPath(child.path, route.path))),
)

function matchPath(path: string, current: string) {
  return current === path || current.startsWith(`${path}/`)
}

function isMenuActive(item: MenuItem) {
  if (item.children?.length) {
    return item.children.some((child) => matchPath(child.path, route.path))
  }
  return matchPath(item.path, route.path)
}

function go(item: MenuItem) {
  const target = item.children?.length ? item.children[0].path : item.path
  mobileOpen.value = false
  if (route.path !== target) {
    void router.push(target)
  }
}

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
</script>

<template>
  <div class="platform-layout">
    <div v-if="mobileOpen" class="aside-mask" @click="mobileOpen = false" />

    <aside class="platform-aside" :class="{ collapsed, 'mobile-open': mobileOpen }">
      <div class="aside-brand">
        <BrandLogo compact />
        <span v-if="!collapsed" class="aside-brand__name">{{ brandName }}</span>
      </div>

      <el-scrollbar class="aside-menu">
        <nav class="aside-nav">
          <button
            v-for="item in menuStore.menus"
            :key="item.key"
            type="button"
            class="nav-item"
            :class="{ active: isMenuActive(item) }"
            :title="collapsed ? item.title : undefined"
            @click="go(item)"
          >
            <span class="nav-icon">
              <el-icon :size="22"><component :is="item.icon || 'Menu'" /></el-icon>
            </span>
            <span v-if="!collapsed" class="nav-label">{{ item.title }}</span>
          </button>
        </nav>
      </el-scrollbar>

      <button class="aside-collapse" type="button" @click="collapsed = !collapsed">
        <el-icon :size="16">
          <Expand v-if="collapsed" />
          <Fold v-else />
        </el-icon>
      </button>
    </aside>

    <div class="platform-body">
      <header class="platform-header">
        <div class="header-left">
          <button class="mobile-menu" type="button" aria-label="打开菜单" @click="openMobileMenu">
            <el-icon :size="18"><Expand /></el-icon>
          </button>
          <div class="header-title">
            <h1>{{ pageTitle }}</h1>
            <span>平台控制台</span>
          </div>
        </div>

        <div class="header-right">
          <el-tag class="env-tag" effect="dark" round>总后台</el-tag>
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

      <main class="platform-main">
        <nav v-if="activeGroup?.children?.length" class="subnav">
          <button
            v-for="child in activeGroup.children"
            :key="child.key"
            type="button"
            class="subnav-item"
            :class="{ active: matchPath(child.path, route.path) }"
            @click="router.push(child.path)"
          >
            {{ child.title }}
          </button>
        </nav>

        <router-view v-slot="{ Component }">
          <transition name="fade-slide" mode="out-in">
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
.platform-layout {
  display: flex;
  height: 100vh;
  overflow: hidden;
  background: #f2f5fa;
}

.platform-aside {
  display: flex;
  flex-direction: column;
  width: 100px;
  padding: 22px 10px 14px;
  background: linear-gradient(180deg, #1b1b2e 0%, #141422 100%);
  transition: width 0.2s ease;
  flex-shrink: 0;
}

.platform-aside.collapsed {
  width: 84px;
}

.aside-brand {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
  padding: 2px 0 22px;
}

.aside-brand__name {
  font-size: 13px;
  font-weight: 600;
  letter-spacing: 0.4px;
  color: #fff;
  text-align: center;
  line-height: 1.3;
}

.aside-menu {
  flex: 1;
  margin-top: 10px;
}

.aside-nav {
  display: flex;
  flex-direction: column;
  gap: 15px;
  padding: 4px 2px;
}

.nav-item {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 7px;
  width: 100%;
  padding: 10px 4px;
  border: 0;
  border-radius: 10px;
  background: transparent;
  color: #8e93a8;
  cursor: pointer;
  transition: background 0.18s ease, color 0.18s ease;
}

.nav-item:hover {
  background: rgb(255 255 255 / 5%);
  color: #d7d9e6;
}

.nav-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.nav-item.active {
  color: #fff;
  background: linear-gradient(135deg, #2f6bff, #6a8dff);
}

.nav-item.active .nav-icon {
  background: transparent;
}

.nav-label {
  font-size: 12px;
  line-height: 1.2;
  white-space: nowrap;
}

.aside-collapse {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  margin: 12px auto 2px;
  border: 0;
  border-radius: 8px;
  background: transparent;
  color: #6d7288;
  cursor: pointer;
}

.aside-collapse:hover {
  background: rgb(255 255 255 / 6%);
  color: #c9ccda;
}

.platform-body {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-width: 0;
  height: 100vh;
  overflow: hidden;
}

.platform-header {
  display: flex;
  flex: none;
  align-items: center;
  justify-content: space-between;
  height: 66px;
  padding: 0 26px;
  background: rgb(255 255 255 / 92%);
  border-bottom: 1px solid #e3e9f2;
  backdrop-filter: blur(10px);
  z-index: 10;
}

.mobile-menu {
  display: none;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  border: 1px solid #e3e9f2;
  border-radius: 8px;
  background: #fff;
  color: #41506a;
  cursor: pointer;
}

.aside-mask {
  position: fixed;
  inset: 0;
  z-index: 55;
  background: rgb(10 18 32 / 45%);
}

.header-left {
  display: flex;
  align-items: center;
  gap: 14px;
}

.header-title {
  display: flex;
  align-items: baseline;
  gap: 10px;
}

.header-title h1 {
  margin: 0;
  font-size: 16px;
  font-weight: 650;
}

.header-title span {
  font-size: 12px;
  color: #8695a8;
}

.header-right {
  display: flex;
  align-items: center;
  gap: 14px;
}

.env-tag {
  background: #14233a;
  border-color: #14233a;
  font-size: 11px;
}

.user-entry {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 5px 8px 5px 5px;
  border-radius: 999px;
  cursor: pointer;
}

.user-entry:hover {
  background: #f2f5fb;
}

.avatar {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border-radius: 50%;
  background: linear-gradient(135deg, #2f6bff, #7aa0ff);
  color: #fff;
  font-size: 13px;
  font-weight: 600;
}

.user-name {
  font-size: 13px;
  color: #2b3a4d;
  max-width: 120px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.arrow {
  color: #9aa7b6;
  font-size: 12px;
}

.platform-main {
  flex: 1;
  min-width: 0;
  min-height: 0;
  padding: 16px;
  overflow-y: auto;
  overscroll-behavior: contain;
}

.subnav {
  display: flex;
  gap: 26px;
  margin: 2px 0 14px;
  padding: 0 2px;
  border-bottom: 1px solid #e3e9f2;
}

.subnav-item {
  position: relative;
  padding: 6px 2px 12px;
  border: 0;
  background: transparent;
  font-size: 13.5px;
  color: #64748b;
  cursor: pointer;
}

.subnav-item:hover {
  color: #2f6bff;
}

.subnav-item.active {
  color: #2f6bff;
  font-weight: 600;
}

.subnav-item.active::after {
  content: '';
  position: absolute;
  left: 0;
  right: 0;
  bottom: -1px;
  height: 2px;
  border-radius: 2px;
  background: #2f6bff;
}

.fade-slide-enter-active,
.fade-slide-leave-active {
  transition: all 0.18s ease;
}

.fade-slide-enter-from {
  opacity: 0;
  transform: translateY(6px);
}

.fade-slide-leave-to {
  opacity: 0;
  transform: translateY(-4px);
}

/* 笔记本小屏：压缩侧栏、头部与内容间距，侧栏菜单收紧到一屏内不出现滚动条。 */
@media (min-width: 901px) and (max-width: 1560px), (min-width: 901px) and (max-height: 900px) {
  .platform-aside {
    width: 88px;
    padding: 12px 8px 10px;
  }

  .platform-aside.collapsed {
    width: 68px;
  }

  .aside-brand {
    gap: 5px;
    padding: 0 0 10px;
  }

  .aside-brand :deep(.brand__mark) {
    width: 32px;
    height: 32px;
    padding: 6px;
    border-radius: 9px;
  }

  .aside-brand__name {
    font-size: 12px;
    line-height: 1.2;
  }

  .aside-menu {
    margin-top: 10px;
  }

  /* 菜单收紧后隐藏滚动条；极端矮屏仍支持滚轮滚动。 */
  .aside-menu :deep(.el-scrollbar__bar) {
    display: none;
  }

  .aside-nav {
    gap: 12px;
    padding: 4px 2px;
  }

  .nav-item {
    gap: 5px;
    padding: 10px 4px;
    border-radius: 10px;
  }

  .nav-icon .el-icon {
    font-size: 18px !important;
  }

  .nav-label {
    font-size: 12px;
    line-height: 1.2;
  }

  .aside-collapse {
    width: 28px;
    height: 28px;
    margin: 8px auto 0;
  }

  .platform-header {
    height: 54px;
    padding: 0 18px;
  }

  .header-title h1 {
    font-size: 15px;
  }

  .header-title span {
    font-size: 11.5px;
  }

  .platform-main {
    padding: 12px 14px;
  }

  .subnav {
    gap: 20px;
    margin: 0 0 10px;
  }

  .subnav-item {
    padding: 5px 2px 9px;
    font-size: 13px;
  }
}

/* 小屏：侧栏改为抽屉，主内容独占整宽；仅 platform-main 内部滚动。 */
@media (max-width: 900px) {
  .platform-aside {
    position: fixed;
    top: 0;
    bottom: 0;
    left: 0;
    z-index: 60;
    width: 220px;
    transform: translateX(-100%);
    transition: transform 0.22s ease;
  }

  .platform-aside.collapsed {
    width: 220px;
  }

  .platform-aside.mobile-open {
    transform: translateX(0);
  }

  .aside-collapse {
    display: none;
  }

  .aside-brand {
    flex-direction: row;
    justify-content: flex-start;
    gap: 12px;
    padding: 2px 8px 20px;
  }

  .aside-brand__name {
    text-align: left;
  }

  .aside-nav {
    gap: 6px;
  }

  .nav-item {
    flex-direction: row;
    justify-content: flex-start;
    gap: 12px;
    padding: 11px 14px;
  }

  .nav-label {
    font-size: 13.5px;
  }

  .mobile-menu {
    display: inline-flex;
  }
}

@media (max-width: 700px) {
  .platform-header {
    height: 58px;
    padding: 0 12px;
  }

  .platform-main {
    padding: 12px;
  }

  .header-title h1 {
    font-size: 15px;
  }

  .header-title span,
  .env-tag,
  .user-name,
  .arrow {
    display: none;
  }

  .subnav {
    gap: 18px;
    overflow-x: auto;
    white-space: nowrap;
    scrollbar-width: none;
  }

  .subnav::-webkit-scrollbar {
    display: none;
  }
}
</style>
