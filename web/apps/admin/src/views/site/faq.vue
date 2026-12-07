<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { siteApi, type SiteFaq } from '@cs/api-sdk'

// 常见问题配置：C 端帮助中心页面展示这里的问答。
const loading = ref(false)
const saving = ref(false)
const faqs = ref<SiteFaq[]>([])

async function load() {
  loading.value = true
  try {
    const site = await siteApi.get()
    faqs.value = (site.faqs || []).map((item) => ({ ...item }))
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

function addFaq() {
  faqs.value.push({ question: '', answer: '' })
}

function removeFaq(index: number) {
  faqs.value.splice(index, 1)
}

function move(index: number, direction: -1 | 1) {
  const target = index + direction
  if (target < 0 || target >= faqs.value.length) return
  const list = faqs.value
  ;[list[index], list[target]] = [list[target], list[index]]
}

async function save() {
  const list = faqs.value.filter((item) => item.question.trim() || item.answer.trim())
  if (list.some((item) => !item.question.trim())) {
    ElMessage.warning('请填写问题')
    return
  }
  saving.value = true
  try {
    const site = await siteApi.update({
      faqs: list.map((item) => ({ question: item.question.trim(), answer: item.answer })),
    })
    faqs.value = (site.faqs || []).map((item) => ({ ...item }))
    ElMessage.success('常见问题已保存')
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
        <h2>常见问题</h2>
        <p>配置 C 端「常见问题」页面的问答内容，支持新增、修改、删除和调整顺序，用户端按此顺序展示。</p>
      </div>
      <el-button v-perm="'admin:site:update'" type="primary" :loading="saving" @click="save">保存配置</el-button>
    </section>

    <section class="cs-card panel">
      <div class="faq-list">
        <article v-for="(item, index) in faqs" :key="index" class="faq-item">
          <div class="faq-index">{{ index + 1 }}</div>
          <div class="faq-body">
            <el-input v-model="item.question" maxlength="200" show-word-limit placeholder="问题，如：如何充值积分？" />
            <el-input
              v-model="item.answer"
              type="textarea"
              :autosize="{ minRows: 3, maxRows: 10 }"
              maxlength="5000"
              show-word-limit
              placeholder="答案，如：进入「充值中心」选择金额和付款方式后下单……"
            />
          </div>
          <div class="faq-actions">
            <el-button text :disabled="index === 0" @click="move(index, -1)">上移</el-button>
            <el-button text :disabled="index === faqs.length - 1" @click="move(index, 1)">下移</el-button>
            <el-button text type="danger" @click="removeFaq(index)">删除</el-button>
          </div>
        </article>

        <el-empty v-if="!faqs.length" description="还没有配置常见问题，点击下方按钮新增" :image-size="80" />

        <div class="faq-footer">
          <el-button v-perm="'admin:site:update'" @click="addFaq">新增问题</el-button>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.page-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 16px;
}

.page-head h2 {
  margin: 0 0 6px;
}

.page-head p {
  margin: 0;
  color: var(--el-text-color-secondary);
  font-size: 13px;
}

.panel {
  padding: 18px;
}

.faq-list {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.faq-item {
  display: flex;
  gap: 12px;
  padding: 14px;
  border-radius: 10px;
  border: 1px solid var(--el-border-color-lighter);
}

.faq-index {
  width: 26px;
  height: 26px;
  flex: none;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 50%;
  font-size: 12px;
  color: #fff;
  background: var(--el-color-primary);
}

.faq-body {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.faq-actions {
  flex: none;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.faq-footer {
  padding-top: 4px;
}
</style>
