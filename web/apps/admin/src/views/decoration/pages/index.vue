<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { decorationApi, type PageAccess } from '@cs/api-sdk'
import { defaultAppPageBlocks } from '@cs/page-schema'
import { getTenantCode } from '@cs/shared'
import RowActions from '@/components/RowActions.vue'
import { useIsNarrow } from '@/composables/useIsNarrow'

const router = useRouter()
const { isNarrow } = useIsNarrow()
const loading = ref(false)
const channel = ref<'pc' | 'wap'>('pc')
const accessVisible = ref(false)
const accessList = ref<PageAccess[]>([])
const accessKey = ref('')
const accessChannel = ref('h5')
const h5Image = ref('')
const h5Error = ref('')
const h5Loading = ref(false)
const miniImage = ref('')
const miniError = ref('')
const accessCurrent = ref<PageAccess | null>(null)

const createVisible = ref(false)
const creating = ref(false)
const createForm = reactive({ key: '', title: '' })

const statusText: Record<string, string> = { draft: '草稿', published: '已发布' }

// C 端访问域名优先级：环境变量 > 租户已配置域名（后端返回的 h5Url）> 当前访问域名。
// 共用域名访问时需带 ?site=租户编码，避免落到默认站点。
const configuredSiteBase = (import.meta.env.VITE_SITE_BASE_URL || '').trim()
const tenantCode = getTenantCode()

function withTenantCode(base: string, path: string) {
  try {
    const url = new URL(path, base.endsWith('/') ? base : `${base}/`)
    if (tenantCode && !url.searchParams.has('site')) url.searchParams.set('site', tenantCode)
    return url.toString()
  } catch {
    return `${base.replace(/\/+$/, '')}${path}`
  }
}

function pageUrl(row: PageAccess) {
  if (!row.h5Path) return ''
  if (configuredSiteBase) return withTenantCode(configuredSiteBase, row.h5Path)
  if (row.h5Url) return row.h5Url
  return withTenantCode(window.location.origin, row.h5Path)
}

const accessUrl = computed(() => (accessCurrent.value ? pageUrl(accessCurrent.value) : ''))

const page = ref(1)
const pageSize = 12

const total = computed(() => accessList.value.length)
const pagedList = computed(() => {
  const start = (page.value - 1) * pageSize
  return accessList.value.slice(start, start + pageSize)
})

watch(channel, () => {
  page.value = 1
  void load()
})

async function load() {
  loading.value = true
  try {
    const list = await decorationApi.pageAccess({ terminal: channel.value })
    // 全局组件页（导航/侧栏/页脚/悬浮按钮「应用到所有页面」）属于内部数据，不在页面列表展示。
    // 系统页面在前、应用页面（app-<编码>）在后，便于区分两类页面的物料范围。
    accessList.value = list
      .filter((item) => item.key !== '__global__')
      .sort((a, b) => Number(isAppPage(a)) - Number(isAppPage(b)))
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载页面失败')
  } finally {
    loading.value = false
  }
}

function isAppPage(row: PageAccess): boolean {
  return row.key.startsWith('app-')
}

function decoratPage(row: PageAccess) {
  if (!row.decoratable || !row.id) {
    ElMessage.warning('该页面不支持装修，仅内置页面与自定义页面可装修')
    return
  }
  router.push({ name: 'TenantPageEditor', params: { id: row.id } })
}

function openCreate() {
  createForm.key = ''
  createForm.title = ''
  createVisible.value = true
}

async function submitCreate() {
  const key = createForm.key.trim()
  if (!/^[a-z0-9_-]+$/.test(key)) {
    ElMessage.warning('页面标识需为小写字母、数字、下划线或中划线')
    return
  }
  creating.value = true
  try {
    // 应用装修页自动套默认模板（应用容器 + 该应用推荐物料），避免新建后空白。
    const blocks = key.startsWith('app-') ? defaultAppPageBlocks(key.slice(4), channel.value) : undefined
    const page = await decorationApi.create({
      key,
      title: createForm.title.trim() || key,
      terminal: channel.value,
      ...(blocks ? { blocks } : {}),
    })
    createVisible.value = false
    ElMessage.success('页面已创建')
    router.push({ name: 'TenantPageEditor', params: { id: page.id } })
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '创建失败')
  } finally {
    creating.value = false
  }
}

async function setAsHome(row: PageAccess) {
  if (!row.id) return
  try {
    await ElMessageBox.confirm(
      `确认将「${row.title}」设为首页？每个端只能有一个首页。`,
      '设为首页',
      { type: 'warning' },
    )
  } catch {
    return
  }
  try {
    await decorationApi.setHome(row.id)
    ElMessage.success('已设为首页')
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '设置首页失败')
  }
}

async function removePage(row: PageAccess) {
  if (!row.id || row.builtin) return
  try {
    await ElMessageBox.confirm(`确认删除页面「${row.title}」？删除后不可恢复。`, '删除页面', { type: 'warning' })
  } catch {
    return
  }
  try {
    await decorationApi.remove(row.id)
    ElMessage.success('页面已删除')
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '删除失败')
  }
}

function openAccess(row: PageAccess) {
  if (channel.value === 'pc') {
    const url = pageUrl(row)
    if (!url) {
      ElMessage.warning('该页面暂无可访问的地址')
      return
    }
    window.open(url, '_blank', 'noopener')
    return
  }
  accessCurrent.value = row
  accessKey.value = row.key
  accessChannel.value = 'h5'
  h5Image.value = ''
  h5Error.value = ''
  miniImage.value = ''
  miniError.value = ''
  accessVisible.value = true
  void loadH5Code()
  void loadMiniCode()
}

// H5 二维码按实际访问链接生成：未绑定独立域名时也能用当前域名访问。
async function loadH5Code() {
  if (accessChannel.value !== 'h5' || !accessCurrent.value) return
  if (h5Image.value) return
  const url = pageUrl(accessCurrent.value)
  if (!url) {
    h5Error.value = '该页面暂无可访问的地址'
    return
  }
  h5Loading.value = true
  h5Error.value = ''
  try {
    const res = await decorationApi.qrCode(url)
    h5Image.value = res.image
  } catch (err) {
    h5Error.value = err instanceof Error ? err.message : '二维码生成失败'
  } finally {
    h5Loading.value = false
  }
}

function onAccessTabChange() {
  void loadH5Code()
  void loadMiniCode()
}

async function loadMiniCode() {
  if (accessChannel.value !== 'miniapp' || !accessCurrent.value) return
  if (miniImage.value) return
  miniError.value = ''
  try {
    const res = await decorationApi.pageMiniAppCode(accessCurrent.value.key)
    miniImage.value = res.image
  } catch (err) {
    miniError.value = err instanceof Error ? err.message : '小程序码生成失败'
  }
}

// 非 HTTPS / 非 localhost 环境没有 Clipboard API，降级为临时文本框复制。
function legacyCopy(text: string) {
  const textarea = document.createElement('textarea')
  textarea.value = text
  textarea.setAttribute('readonly', '')
  textarea.style.position = 'fixed'
  textarea.style.top = '-1000px'
  textarea.style.opacity = '0'
  document.body.appendChild(textarea)
  textarea.select()
  textarea.setSelectionRange(0, text.length)
  const ok = document.execCommand('copy')
  document.body.removeChild(textarea)
  if (!ok) throw new Error('copy failed')
}

async function copyText(value: string) {
  const text = value.trim()
  if (!text) {
    ElMessage.warning('暂无可复制的内容')
    return
  }
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text)
    } else {
      legacyCopy(text)
    }
    ElMessage.success('已复制')
  } catch {
    try {
      legacyCopy(text)
      ElMessage.success('已复制')
    } catch {
      ElMessage.warning('复制失败，请手动选择复制')
    }
  }
}

onMounted(load)
</script>

<template>
  <div class="page-container">
    <section class="page-head">
      <div>
        <h2>页面列表</h2>
        <p>PC 与 WAP 页面相互独立，各自维护路径与装修内容；系统页面使用系统基础物料，应用页面（<code>app-</code> 开头）额外提供该应用专属物料。</p>
      </div>
      <div class="actions">
        <el-button @click="load">刷新</el-button>
        <el-button type="primary" @click="openCreate">新建页面</el-button>
      </div>
    </section>

    <el-radio-group v-model="channel" class="channel-switch">
      <el-radio-button value="pc">PC 端</el-radio-button>
      <el-radio-button value="wap">WAP 端</el-radio-button>
    </el-radio-group>

    <div v-loading="loading" class="table-wrap">
      <el-table :data="pagedList" stripe>
        <el-table-column label="页面" min-width="180">
          <template #default="{ row }">
            <span>{{ row.title }}</span>
            <el-tag v-if="row.isHome" size="small" type="danger" effect="plain" class="home-tag">首页</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="归属" width="110">
          <template #default="{ row }">
            <el-tag v-if="isAppPage(row)" size="small" type="primary" effect="plain">应用页面</el-tag>
            <el-tag v-else size="small" effect="plain">系统页面</el-tag>
          </template>
        </el-table-column>
        <el-table-column v-if="channel === 'pc'" prop="h5Path" label="网页路径" min-width="140" show-overflow-tooltip />
        <el-table-column v-else label="小程序路径" min-width="200" show-overflow-tooltip>
          <template #default="{ row }">
            <span :class="{ muted: !row.miniAppPath }">{{ row.miniAppPath || '—' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="类型" width="110">
          <template #default="{ row }">
            <el-tag v-if="row.builtin" size="small" type="info" effect="plain">内置页面</el-tag>
            <el-tag v-else-if="row.decoratable" size="small" type="success" effect="plain">自定义页面</el-tag>
            <el-tag v-else size="small" type="warning" effect="plain">固定页面</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag v-if="row.status" size="small" :type="row.status === 'published' ? 'success' : 'warning'" effect="plain">
              {{ statusText[row.status] || row.status }}
            </el-tag>
            <span v-else class="muted">—</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" :width="isNarrow ? 70 : 230" fixed="right" align="right">
          <template #default="{ row }">
            <RowActions
              :actions="[
                {
                  label: '装修',
                  disabled: !row.decoratable || !row.id,
                  onClick: () => decoratPage(row),
                },
                { label: '浏览', onClick: () => openAccess(row) },
                {
                  label: '设为首页',
                  hidden: !(row.id && row.decoratable && !row.isHome && (!row.builtin || row.key === 'home')),
                  onClick: () => setAsHome(row),
                },
                {
                  label: '删除',
                  danger: true,
                  hidden: !(row.id && row.decoratable && !row.builtin && !row.isHome),
                  onClick: () => removePage(row),
                },
              ]"
            />
          </template>
        </el-table-column>
      </el-table>
    </div>

    <div v-if="total > pageSize" class="pager">
      <el-pagination
        v-model:current-page="page"
        :page-size="pageSize"
        :total="total"
        layout="prev, pager, next, total"
        background
      />
    </div>

    <el-dialog v-model="createVisible" :title="`新建页面（${channel === 'pc' ? 'PC 端' : 'WAP 端'}）`" width="440px">
      <el-form label-width="80px">
        <el-form-item label="页面标识" required>
          <el-input v-model="createForm.key" placeholder="如 activity、pricing" />
        </el-form-item>
        <el-form-item label="页面标题">
          <el-input v-model="createForm.title" placeholder="不填则使用页面标识" />
        </el-form-item>
      </el-form>
      <el-alert type="info" :closable="false" show-icon class="create-tip">
        <template #title>
          应用装修页的标识以 <code>app-</code> 开头，例如 <code>app-ai-drawing</code>；
          也可直接在「应用管理」里点应用卡片上的「装修」按钮自动创建。
        </template>
      </el-alert>
      <template #footer>
        <el-button @click="createVisible = false">取消</el-button>
        <el-button type="primary" :loading="creating" @click="submitCreate">创建并装修</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="accessVisible" :title="`扫码访问 · ${accessCurrent?.title || ''}`" width="620px">
      <el-tabs v-model="accessChannel" @tab-change="onAccessTabChange">
        <el-tab-pane label="H5 二维码" name="h5">
          <div class="qr-box" v-loading="h5Loading">
            <img v-if="h5Image" :src="h5Image" alt="H5 二维码" class="qr-image" />
            <el-empty v-else-if="h5Error" :description="h5Error" :image-size="60" />
            <el-empty v-else description="正在生成二维码…" :image-size="60" />
          </div>
          <p class="muted">{{ accessUrl || accessCurrent?.h5Path }}</p>
          <el-button v-if="accessUrl" link type="primary" @click="copyText(accessUrl)">复制链接</el-button>
        </el-tab-pane>
        <el-tab-pane label="小程序码" name="miniapp">
          <div class="qr-box">
            <img v-if="miniImage" :src="miniImage" alt="小程序码" class="qr-image" />
            <el-empty v-else-if="miniError" :description="miniError" :image-size="60" />
            <el-empty v-else description="正在生成小程序码…" :image-size="60" />
          </div>
          <p class="muted">{{ accessCurrent?.miniAppPath }}</p>
          <el-button link type="primary" @click="copyText(accessCurrent?.miniAppPath || '')">复制小程序路径</el-button>
        </el-tab-pane>
      </el-tabs>
    </el-dialog>
  </div>
</template>

<style scoped>
.page-head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  margin-bottom: 16px;
}
.page-head h2 {
  margin: 0;
  font-size: 20px;
  font-weight: 650;
}
.page-head p {
  margin: 6px 0 0;
  font-size: 12.5px;
  color: var(--cs-muted);
}
.actions {
  display: flex;
  gap: 8px;
}
.channel-switch {
  margin-bottom: 18px;
}
.table-wrap {
  min-height: 360px;
}
.table-wrap :deep(.el-table__cell) {
  height: 52px;
}
.table-wrap :deep(.el-table__body-wrapper),
.table-wrap :deep(.el-table__body),
.table-wrap :deep(.el-table__row),
.table-wrap :deep(.el-table__cell),
.table-wrap :deep(.el-tag),
.table-wrap :deep(.el-loading-mask) {
  transition: none !important;
  animation: none !important;
}
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 12px;
}
.home-tag {
  margin-left: 6px;
  vertical-align: middle;
}
.muted {
  color: #8a95a5;
  font-size: 12px;
}
.qr-box {
  width: 240px;
  height: 240px;
  margin: 0 auto;
  display: flex;
  align-items: center;
  justify-content: center;
  border: 1px dashed var(--el-border-color-lighter);
  border-radius: 10px;
}
.qr-image {
  width: 220px;
  height: 220px;
}
.create-tip {
  margin: 6px 0 10px;
  font-size: 12px;
  line-height: 1.7;
}
.create-tip code {
  padding: 0 4px;
  border-radius: 3px;
  background: var(--el-fill-color-light);
  font-size: 12px;
}
.muted + .muted,
p.muted {
  text-align: center;
  word-break: break-all;
  margin: 10px 0 6px;
}
</style>
