<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  aiApi,
  type AIModerationRule,
  type AIPromptTemplate,
  type SaveModerationPayload,
  type SavePromptPayload,
} from '@cs/api-sdk'
import RowActions from '@/components/RowActions.vue'
import { useIsNarrow } from '@/composables/useIsNarrow'

const { isNarrow } = useIsNarrow()

const tab = ref('prompt')
const loading = ref(false)
const prompts = ref<AIPromptTemplate[]>([])
const rules = ref<AIModerationRule[]>([])

const promptDialog = ref(false)
const promptForm = reactive<SavePromptPayload>({ key: '', name: '', content: '', variables: [], enabled: true })
const ruleDialog = ref(false)
const ruleForm = reactive<SaveModerationPayload>({ keyword: '', scene: '' })

async function loadPrompts() {
  loading.value = true
  try {
    prompts.value = await aiApi.prompts()
  } finally {
    loading.value = false
  }
}

async function loadRules() {
  loading.value = true
  try {
    rules.value = await aiApi.moderationRules()
  } finally {
    loading.value = false
  }
}

function openPrompt(row?: AIPromptTemplate) {
  promptForm.id = row?.id
  promptForm.key = row?.key ?? ''
  promptForm.name = row?.name ?? ''
  promptForm.content = row?.content ?? ''
  promptForm.variables = row?.variables ?? []
  promptForm.enabled = row?.enabled ?? true
  promptDialog.value = true
}

async function submitPrompt() {
  if (!promptForm.key.trim() || !promptForm.name.trim() || !promptForm.content.trim()) {
    ElMessage.warning('标识、名称与内容均不能为空')
    return
  }
  await aiApi.savePrompt({ ...promptForm, key: promptForm.key.trim(), name: promptForm.name.trim() })
  ElMessage.success('模板已保存')
  promptDialog.value = false
  await loadPrompts()
}

async function removePrompt(row: AIPromptTemplate) {
  await ElMessageBox.confirm(`确认删除模板「${row.name}」？`, '删除确认', { type: 'warning' })
  await aiApi.deletePrompt(row.id)
  ElMessage.success('已删除')
  await loadPrompts()
}

function openRule() {
  ruleForm.id = undefined
  ruleForm.keyword = ''
  ruleForm.scene = ''
  ruleForm.enabled = true
  ruleDialog.value = true
}

async function submitRule() {
  if (!ruleForm.keyword.trim()) {
    ElMessage.warning('请输入关键词')
    return
  }
  await aiApi.saveModerationRule({ ...ruleForm, keyword: ruleForm.keyword.trim() })
  ElMessage.success('规则已保存')
  ruleDialog.value = false
  await loadRules()
}

async function toggleRule(row: AIModerationRule) {
  await aiApi.saveModerationRule({ id: row.id, keyword: row.keyword, scene: row.scene, enabled: !row.enabled })
  await loadRules()
}

async function removeRule(row: AIModerationRule) {
  await ElMessageBox.confirm(`确认删除关键词「${row.keyword}」？`, '删除确认', { type: 'warning' })
  await aiApi.deleteModerationRule(row.id)
  ElMessage.success('已删除')
  await loadRules()
}

function switchTab(name: string) {
  if (name === 'rule' && !rules.value.length) {
    void loadRules()
  }
}

function formatTime(value: string) {
  return value ? new Date(value).toLocaleString('zh-CN', { hour12: false }) : '—'
}

onMounted(loadPrompts)
</script>

<template>
  <div class="page-container">
    <section class="page-head">
      <div>
        <h2>提示词与审核</h2>
        <p>维护租户级提示词模板（可覆盖平台默认）与内容审核关键词，命中敏感词的请求会被直接拒绝。</p>
      </div>
      <el-button
        v-if="tab === 'prompt'"
        type="primary"
        v-perm="'admin:ai:prompt:manage'"
        @click="openPrompt()"
      >
        新建模板
      </el-button>
      <el-button
        v-else
        type="primary"
        v-perm="'admin:ai:prompt:manage'"
        @click="openRule"
      >
        新增关键词
      </el-button>
    </section>

    <el-tabs v-model="tab" @tab-change="switchTab">
      <el-tab-pane label="提示词模板" name="prompt">
        <el-table v-loading="loading" :data="prompts" stripe>
          <el-table-column prop="key" label="标识" min-width="140" />
          <el-table-column prop="name" label="名称" min-width="140" />
          <el-table-column label="来源" width="110">
            <template #default="{ row }">
              <el-tag :type="row.inherited ? 'info' : 'success'" size="small">
                {{ row.inherited ? '平台默认' : '租户自定义' }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="状态" width="90">
            <template #default="{ row }">
              <el-tag :type="row.enabled ? 'success' : 'info'" size="small">{{ row.enabled ? '启用' : '停用' }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="updatedAt" label="更新时间" width="180">
            <template #default="{ row }">{{ formatTime(row.updatedAt) }}</template>
          </el-table-column>
          <el-table-column label="操作" :width="isNarrow ? 70 : 150" fixed="right">
            <template #default="{ row }">
              <RowActions
                :actions="[
                  {
                    label: row.inherited ? '创建覆盖' : '编辑',
                    perm: 'admin:ai:prompt:manage',
                    onClick: () => openPrompt(row),
                  },
                  {
                    label: '删除',
                    perm: 'admin:ai:prompt:manage',
                    danger: true,
                    hidden: row.inherited,
                    onClick: () => removePrompt(row),
                  },
                ]"
              />
            </template>
          </el-table-column>
          <template #empty>
            <el-empty description="暂无提示词模板，可点击「新建模板」创建" />
          </template>
        </el-table>
      </el-tab-pane>

      <el-tab-pane label="审核规则" name="rule">
        <el-table v-loading="loading" :data="rules" stripe>
          <el-table-column prop="keyword" label="关键词" min-width="160" />
          <el-table-column prop="scene" label="适用场景" width="140">
            <template #default="{ row }">{{ row.scene || '全部' }}</template>
          </el-table-column>
          <el-table-column label="状态" width="100">
            <template #default="{ row }">
              <el-switch :model-value="row.enabled" @change="toggleRule(row)" />
            </template>
          </el-table-column>
          <el-table-column prop="createdAt" label="创建时间" width="180">
            <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
          </el-table-column>
          <el-table-column label="操作" width="90" fixed="right">
            <template #default="{ row }">
              <el-button link type="danger" v-perm="'admin:ai:prompt:manage'" @click="removeRule(row)">删除</el-button>
            </template>
          </el-table-column>
          <template #empty>
            <el-empty description="暂无审核规则，未配置时不做关键词拦截" />
          </template>
        </el-table>
      </el-tab-pane>
    </el-tabs>

    <el-dialog v-model="promptDialog" :title="promptForm.id ? '编辑模板' : '新建模板'" width="620px">
      <el-form label-width="80px" label-position="top">
        <el-form-item label="模板标识" required>
          <el-input v-model="promptForm.key" placeholder="如 customer-support，全局唯一" />
        </el-form-item>
        <el-form-item label="名称" required>
          <el-input v-model="promptForm.name" placeholder="如 客服系统提示词" />
        </el-form-item>
        <el-form-item label="内容" required>
          <el-input v-model="promptForm.content" type="textarea" :rows="8" placeholder="支持 {{变量}} 占位" />
        </el-form-item>
        <el-form-item label="启用">
          <el-switch v-model="promptForm.enabled" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="promptDialog = false">取消</el-button>
        <el-button type="primary" @click="submitPrompt">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="ruleDialog" title="新增审核关键词" width="460px">
      <el-form label-position="top">
        <el-form-item label="关键词" required>
          <el-input v-model="ruleForm.keyword" placeholder="命中后拒绝生成" />
        </el-form-item>
        <el-form-item label="适用场景">
          <el-select v-model="ruleForm.scene" clearable placeholder="全部场景">
            <el-option label="对话" value="chat" />
            <el-option label="生图" value="image" />
            <el-option label="视频" value="video" />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="ruleDialog = false">取消</el-button>
        <el-button type="primary" @click="submitRule">保存</el-button>
      </template>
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
</style>
