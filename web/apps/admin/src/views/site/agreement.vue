<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { siteApi, type SiteAgreement } from '@cs/api-sdk'

// 协议配置：一个 tab 对应一份协议，C 端登录、注册页展示；全部留空时使用系统内置协议。
const loading = ref(false)
const saving = ref(false)
const agreements = ref<SiteAgreement[]>([])
const activeTab = ref('0')

// 内置协议：用户协议、隐私政策与充值协议固定存在，C 端通过 /agreements/<key> 固定路由访问，不可删除。
const BUILTIN_KEYS = ['terms', 'privacy', 'payment']

function isBuiltin(item: SiteAgreement): boolean {
  return BUILTIN_KEYS.includes(item.key)
}

// 保证内置协议始终展示（历史数据可能还没有这些项）。
function withBuiltins(list: SiteAgreement[]): SiteAgreement[] {
  const out = list.map((item) => ({ ...item }))
  if (!out.some((item) => item.key === 'terms')) out.push({ key: 'terms', title: '用户协议', content: '' })
  if (!out.some((item) => item.key === 'privacy')) out.push({ key: 'privacy', title: '隐私政策', content: '' })
  if (!out.some((item) => item.key === 'payment')) out.push({ key: 'payment', title: '充值协议', content: '' })
  return out
}

async function load() {
  loading.value = true
  try {
    const site = await siteApi.get()
    agreements.value = withBuiltins(site.agreements || [])
    activeTab.value = '0'
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

function addAgreement() {
  agreements.value.push({ key: '', title: '', content: '' })
  activeTab.value = String(agreements.value.length - 1)
}

function removeAgreement(name: string | number) {
  const index = Number(name)
  if (!Number.isFinite(index)) return
  const target = agreements.value[index]
  if (target && isBuiltin(target)) {
    ElMessage.warning('用户协议、隐私政策与充值协议为内置协议，不可删除')
    return
  }
  agreements.value.splice(index, 1)
  // 删除后保持选中项有效。
  activeTab.value = String(Math.max(0, Math.min(index, agreements.value.length - 1)))
}

async function save() {
  const list = agreements.value.filter((item) => item.title.trim() || item.content.trim())
  if (list.some((item) => !item.title.trim())) {
    ElMessage.warning('请填写协议名称')
    return
  }
  saving.value = true
  try {
    const site = await siteApi.update({
      agreements: list.map((item) => ({ key: item.key, title: item.title.trim(), content: item.content })),
    })
    agreements.value = (site.agreements || []).map((item) => ({ ...item }))
    activeTab.value = '0'
    ElMessage.success('协议配置已保存')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<template>
  <div v-loading="loading">
    <section class="page-head">
      <div>
        <h2>协议配置</h2>
        <p>C 端登录、注册页展示的协议，用户勾选同意后方可提交；一个 tab 对应一份协议，点击 + 可新增，点击 tab 上的关闭图标可删除。用户协议、隐私政策与充值协议为内置协议，不可删除，C 端可通过 /agreements/terms、/agreements/privacy、/agreements/payment 直接访问。</p>
      </div>
    </section>

    <section class="cs-card panel">
      <el-tabs
        v-if="agreements.length"
        v-model="activeTab"
        type="card"
        addable
        class="legal-tabs"
        @tab-add="addAgreement"
        @tab-remove="removeAgreement"
      >
        <el-tab-pane
          v-for="(item, index) in agreements"
          :key="index"
          :name="String(index)"
          :label="item.title || '未命名协议'"
          :closable="!isBuiltin(item)"
        >
          <div class="legal-editor">
            <el-alert
              v-if="isBuiltin(item)"
              type="info"
              :closable="false"
              show-icon
              class="builtin-tip"
              :title="`内置协议，C 端固定地址：/agreements/${item.key}，不可删除；正文留空时展示系统默认文本。`"
            />
            <el-form label-position="top">
              <el-form-item label="协议名称" required>
                <el-input v-model="item.title" maxlength="64" placeholder="如：用户协议、隐私政策、会员服务协议" />
              </el-form-item>
              <el-form-item label="协议正文">
                <el-input
                  v-model="item.content"
                  type="textarea"
                  :autosize="{ minRows: 16, maxRows: 40 }"
                  maxlength="20000"
                  show-word-limit
                  placeholder="协议正文，每行一段，例如：&#10;一、服务内容&#10;本平台为用户提供 AI 内容生成服务……"
                />
              </el-form-item>
            </el-form>
          </div>
        </el-tab-pane>
      </el-tabs>

      <el-empty v-else description="尚未配置协议，C 端将展示系统内置的用户协议与隐私政策" :image-size="80">
        <el-button @click="addAgreement">新增协议</el-button>
      </el-empty>

      <div class="legal-actions">
        <el-button v-perm="'admin:site:update'" type="primary" :loading="saving" @click="save">保存协议配置</el-button>
      </div>
    </section>
  </div>
</template>

<style scoped>
.page-head {
  margin-bottom: 16px;
}

.page-head h2 {
  margin: 0;
  font-size: 18px;
}

.page-head p {
  margin: 6px 0 0;
  font-size: 12.5px;
  color: var(--el-text-color-secondary);
}

.panel {
  padding: 18px;
}

.legal-tabs :deep(.el-tabs__content) {
  padding-top: 6px;
}

.builtin-tip {
  margin-bottom: 14px;
}

.legal-editor {
  max-width: 980px;
}

.legal-editor :deep(textarea) {
  line-height: 1.7;
}

.legal-actions {
  display: flex;
  gap: 10px;
  margin-top: 16px;
}
</style>
