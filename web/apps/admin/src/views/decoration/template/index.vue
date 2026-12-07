<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { decorationApi, type TemplateView } from '@cs/api-sdk'

const router = useRouter()
const loading = ref(false)
const keyword = ref('')
const templates = ref<TemplateView[]>([])
const terminal = ref<'all' | 'pc' | 'wap'>('all')

const currentTemplates = computed(() => {
  if (terminal.value === 'all') return templates.value
  return templates.value.filter((item) => (item.terminal || 'pc') === terminal.value)
})

const decorating = ref(false)

function formatTime(value: string) {
  return value ? new Date(value).toLocaleString('zh-CN') : '—'
}

// 进入装修前先把该模板应用到首页，避免 PC/WAP 模板共用首页导致装修内容串端。
// 已经是当前模板时直接进入装修，避免重复应用覆盖已有装修内容。
async function goDecorate(row: TemplateView) {
  if (decorating.value) return
  decorating.value = true
  try {
    if (!row.isDefault) {
      await decorationApi.setTenantDefaultTemplate(row.id)
      ElMessage.success('已应用该模板到站点装修')
      await load()
    }
    const pages = await decorationApi.pages()
    const terminal = row.terminal === 'pc' ? 'pc' : 'wap'
    const scoped = pages.filter((item) => (item.terminal || 'wap') === terminal)
    const target = scoped.find((item) => item.key === 'home') || scoped[0]
    if (!target) {
      ElMessage.warning('暂无可装修的页面')
      return
    }
    router.push({ name: 'TenantPageEditor', params: { id: target.id } })
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '打开装修页面失败')
  } finally {
    decorating.value = false
  }
}

async function load() {
  loading.value = true
  try {
    templates.value = await decorationApi.tenantTemplates({ keyword: keyword.value.trim() || undefined })
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载模板失败')
  } finally {
    loading.value = false
  }
}

async function useDefault(row: TemplateView) {
  try {
    await decorationApi.setTenantDefaultTemplate(row.id)
    ElMessage.success('已设为当前模板，模板内容已应用到站点装修')
    await load()
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '设置当前模板失败')
  }
}

onMounted(load)
</script>

<template>
  <div class="page-container">
    <section class="page-head">
      <div>
        <h2>模版列表</h2>
        <p>PC 端与 WAP 端各只能选择一个为当前使用模板，选择后可从卡片直接进入装修。</p>
      </div>
      <div class="actions">
        <el-input v-model="keyword" placeholder="搜索模板名称/分类" clearable style="width: 220px" @keyup.enter="load" @clear="load" />
        <el-button @click="load">刷新</el-button>
      </div>
    </section>

    <el-radio-group v-model="terminal" class="terminal-switch">
      <el-radio-button value="all">全部模板</el-radio-button>
      <el-radio-button value="pc">PC 模板</el-radio-button>
      <el-radio-button value="wap">WAP 模板</el-radio-button>
    </el-radio-group>

    <div v-loading="loading">
      <el-empty v-if="!currentTemplates.length && !loading" description="暂无已上架的平台模板" />

      <div v-else class="template-grid">
        <div v-for="item in currentTemplates" :key="item.id" class="template-card">
          <div class="cover">
            <span class="cover-tag" :class="{ wap: item.terminal === 'wap' }">
              {{ item.terminal === 'wap' ? 'WAP 模板' : 'PC 模板' }}
            </span>
            <el-image
              v-if="item.cover"
              :src="item.cover"
              :alt="item.name"
              fit="cover"
              :preview-src-list="[item.cover]"
              :initial-index="0"
              preview-teleported
              hide-on-click-modal
            />
            <div v-else class="cover-placeholder">{{ item.category || '通用' }}</div>
          </div>
          <div class="card-body">
            <div class="card-head">
              <strong>{{ item.name }}</strong>
              <div class="head-tags">
                <el-tag v-if="item.isDefault" size="small" type="success" effect="plain">当前模板</el-tag>
              </div>
            </div>
            <p class="desc">{{ item.description || '暂无描述' }}</p>
            <div class="card-foot">
              <span class="muted">{{ item.category || '通用' }} · {{ formatTime(item.updatedAt) }}</span>
              <div class="card-actions">
                <template v-if="item.isDefault">
                  <el-button link type="primary" @click="goDecorate(item)">装修</el-button>
                </template>
                <el-button v-else link type="primary" @click="useDefault(item)">使用</el-button>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.page-head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  margin-bottom: 8px;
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
  align-items: center;
}

.terminal-switch {
  margin-bottom: 14px;
}

.template-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: 14px;
}

.template-card {
  border: 1px solid #e9edf3;
  border-radius: 12px;
  background: #fff;
  overflow: hidden;
}

.cover {
  position: relative;
  width: 100%;
  aspect-ratio: 1 / 1;
  overflow: hidden;
  background: #f4f6fb;
}

.cover img,
.cover :deep(.el-image) {
  position: absolute;
  inset: 0;
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
  cursor: zoom-in;
}

.cover-tag {
  position: absolute;
  top: 8px;
  left: 8px;
  z-index: 2;
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 12px;
  line-height: 18px;
  color: #fff;
  background: rgba(64, 158, 255, 0.92);
}

.cover-tag.wap {
  background: rgba(103, 194, 58, 0.92);
}

.cover-placeholder {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  color: #94a3b8;
  font-size: 14px;
  background: linear-gradient(135deg, #eef3ff, #f7f9fc);
}

.card-body {
  padding: 12px 14px 14px;
}

.card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.head-tags {
  display: flex;
  align-items: center;
  gap: 4px;
}

.desc {
  margin: 6px 0 10px;
  color: #6b7788;
  font-size: 12.5px;
  min-height: 18px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.card-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: nowrap;
}

.card-foot .muted {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.card-actions {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
  flex-wrap: nowrap;
  justify-content: flex-end;
}

.muted {
  color: #8a95a5;
  font-size: 12px;
}
</style>
