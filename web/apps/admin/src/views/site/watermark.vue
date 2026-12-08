<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Warning } from '@element-plus/icons-vue'
import { siteApi, type SiteWatermarkConfig } from '@cs/api-sdk'

// AI 合规水印：显示水印绘制到图片/视频/音频，隐式水印按国标写入文件元数据。
const loading = ref(false)
const saving = ref(false)

const DEFAULT_CONFIG: SiteWatermarkConfig = {
  explicitEnabled: true,
  explicitText: 'AI生成',
  implicitEnabled: true,
  memberShow: true,
  closeScope: 'member',
}

const form = reactive<SiteWatermarkConfig>({ ...DEFAULT_CONFIG })

// 国标隐式标识字段，仅用于页面展示。
const implicitFields = [
  'Label',
  'ContentProducer',
  'ProduceID',
  'ContentPropagator',
  'PropagateID',
  'ReservedCode1',
  'ReservedCode2',
]

// 预览仅替换占位符，实际生成时由服务端按站点名称与日期填充。
const previewText = computed(() => {
  const text = form.explicitText.trim() || DEFAULT_CONFIG.explicitText
  return text
    .replace(/\{site\}/g, '示例站点')
    .replace(/\{date\}/g, new Date().toLocaleDateString('zh-CN'))
})

async function load() {
  loading.value = true
  try {
    Object.assign(form, await siteApi.watermarkConfig())
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

function resetDefault() {
  Object.assign(form, DEFAULT_CONFIG)
  ElMessage.info('已恢复默认配置，保存后生效')
}

async function save() {
  saving.value = true
  try {
    Object.assign(form, await siteApi.saveWatermarkConfig({ ...form }))
    ElMessage.success('水印配置已保存，新生成的图片、视频、音频立即生效')
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<template>
  <div v-loading="loading" class="watermark-page">
    <section class="page-head">
      <div class="page-title">
        <h2>AI合规水印</h2>
        <p>
          对 AI 生成的图片、视频、音频添加合规标识。显示水印用于直观提示，隐式水印按
          GB 45438-2025 写入文件元数据，用于内容溯源与监管核验。
        </p>
      </div>
      <div class="head-actions">
        <el-tag :type="form.explicitEnabled ? 'success' : 'info'" effect="light" round>
          显示水印{{ form.explicitEnabled ? '已开启' : '已关闭' }}
        </el-tag>
        <el-tag :type="form.implicitEnabled ? 'success' : 'info'" effect="light" round>
          隐式水印{{ form.implicitEnabled ? '已开启' : '已关闭' }}
        </el-tag>
      </div>
    </section>

    <section class="cs-card panel">
      <el-alert type="info" :closable="false" show-icon class="compliance-tip">
        <template #title>合规提示</template>
        依据《人工智能生成合成内容标识办法》与 GB 45438-2025，AI 生成内容应同时提供显式标识与隐式标识。
        建议保持两项水印开启；配置保存后对新生成的内容立即生效，历史内容不变。
      </el-alert>

      <div class="block">
        <header class="block-head">
          <div>
            <h3 class="block-title">显示水印</h3>
            <p class="block-desc">图片与视频全程在右下角显示文字水印，音频在结尾混入提示音。</p>
          </div>
          <el-switch v-model="form.explicitEnabled" size="large" />
        </header>

        <el-form label-width="120px" label-position="right" :disabled="!form.explicitEnabled">
          <el-form-item label="水印内容">
            <el-input
              v-model="form.explicitText"
              maxlength="100"
              show-word-limit
              placeholder="AI生成"
            />
            <div class="field-hint">
              支持占位符：{site} 站点名称、{date} 生成日期，最多 100 个字符；留空时使用默认「AI生成」。
            </div>
          </el-form-item>

          <el-form-item label="效果预览">
            <div class="preview">
              <div class="preview-canvas">
                <span v-if="form.explicitEnabled" class="preview-mark">{{ previewText }}</span>
                <span v-else class="preview-off">显示水印已关闭</span>
              </div>
              <ul class="preview-list">
                <li>图片：右下角文字水印</li>
                <li>视频：全程右下角文字水印</li>
                <li>音频：结尾提示音标识</li>
              </ul>
            </div>
          </el-form-item>

          <el-form-item label="会员默认显示">
            <el-switch v-model="form.memberShow" />
            <span class="inline-hint">关闭后会员默认不显示水印，可自行开启。</span>
          </el-form-item>

          <el-form-item label="C端用户可关闭">
            <el-radio-group v-model="form.closeScope">
              <el-radio-button value="all">所有用户</el-radio-button>
              <el-radio-button value="member">会员用户</el-radio-button>
            </el-radio-group>
            <div class="field-hint">
              选择「会员用户」时非会员强制显示水印；选择「所有用户」时非会员也可关闭，关闭前需勾选合规提示。
            </div>
          </el-form-item>
        </el-form>
      </div>

      <el-divider class="block-divider" />

      <div class="block">
        <header class="block-head">
          <div>
            <h3 class="block-title">隐式水印</h3>
            <p class="block-desc">写入文件元数据，不改变画面与音质，用于溯源核验。</p>
          </div>
          <el-switch v-model="form.implicitEnabled" size="large" />
        </header>

        <div class="implicit-body">
          <p class="implicit-text">
            按 GB 45438-2025 在图片（XMP / iTXt）、视频与音频（容器元数据）中写入以下标识字段，
            同时记录到作品元数据中：
          </p>
          <div class="field-tags">
            <span v-for="field in implicitFields" :key="field" class="field-tag">{{ field }}</span>
          </div>
          <div class="implicit-tip">
            <el-icon><Warning /></el-icon>
            <span>关闭后生成内容将不包含隐式标识，可能不符合监管要求，请谨慎关闭。</span>
          </div>
        </div>
      </div>

      <div class="card-actions">
        <el-button @click="resetDefault">恢复默认</el-button>
        <el-button v-perm="'admin:site:update'" type="primary" :loading="saving" @click="save">
          保存配置
        </el-button>
      </div>
    </section>
  </div>
</template>

<style scoped>
.page-head {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
  align-items: flex-start;
  justify-content: space-between;
  margin-bottom: 16px;
}

.page-head h2 {
  margin: 0;
  font-size: 18px;
}

.page-head p {
  max-width: 720px;
  margin: 6px 0 0;
  font-size: 12.5px;
  line-height: 1.7;
  color: var(--el-text-color-secondary);
}

.head-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}

.panel {
  padding: 20px;
}

.compliance-tip {
  margin-bottom: 20px;
}

.block-head {
  display: flex;
  gap: 16px;
  align-items: flex-start;
  justify-content: space-between;
  margin-bottom: 18px;
}

.block-title {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
}

.block-desc {
  margin: 6px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--el-text-color-secondary);
}

.block-divider {
  margin: 22px 0;
}

.card-actions {
  display: flex;
  justify-content: flex-end;
  gap: 12px;
  margin-top: 24px;
  padding-top: 18px;
  border-top: 1px solid var(--el-border-color-lighter);
}

.field-hint {
  display: block;
  margin-top: 6px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--el-text-color-secondary);
  margin-left: 10px;
}

.inline-hint {
  margin-left: 12px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.preview {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
  align-items: center;
  width: 100%;
}

.preview-canvas {
  display: flex;
  align-items: flex-end;
  justify-content: flex-end;
  box-sizing: border-box;
  width: 300px;
  height: 160px;
  padding: 14px;
  border-radius: 10px;
  background:
    radial-gradient(circle at 24% 28%, rgb(255 255 255 / 24%), transparent 42%),
    linear-gradient(135deg, #22304a, #47637f 55%, #9ab0c4);
}

.preview-mark {
  padding: 4px 8px;
  border-radius: 4px;
  background: rgb(0 0 0 / 36%);
  font-size: 12px;
  line-height: 1.4;
  color: rgb(255 255 255 / 92%);
  word-break: break-all;
}

.preview-off {
  margin: auto;
  font-size: 12px;
  color: rgb(255 255 255 / 70%);
}

.preview-list {
  flex: 1;
  min-width: 180px;
  margin: 0;
  padding-left: 18px;
  font-size: 12px;
  line-height: 2;
  color: var(--el-text-color-secondary);
}

.implicit-body {
  font-size: 12.5px;
  color: var(--el-text-color-secondary);
}

.implicit-text {
  margin: 0;
  line-height: 1.8;
}

.field-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin: 14px 0;
}

.field-tag {
  padding: 4px 8px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
  background: var(--el-fill-color-lighter);
  font-family: ui-monospace, SFMono-Regular, Consolas, monospace;
  font-size: 11.5px;
  color: var(--el-text-color-regular);
}

.implicit-tip {
  display: flex;
  gap: 8px;
  align-items: flex-start;
  padding: 10px 12px;
  border-radius: 8px;
  background: var(--el-color-warning-light-9);
  font-size: 12px;
  line-height: 1.7;
  color: var(--el-color-warning-dark-2);
}

.deploy-list {
  margin: 16px 0 0;
}

.deploy-list div {
  margin-bottom: 10px;
}

.deploy-list dt {
  margin-bottom: 2px;
  font-size: 12px;
  font-weight: 600;
  color: var(--el-text-color-regular);
}

.deploy-list dd {
  margin: 0;
  font-size: 12px;
  line-height: 1.7;
}
</style>
