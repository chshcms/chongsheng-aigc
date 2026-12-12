<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { siteApi, type SiteStorageConfig, type SiteStorageDriver } from '@cs/api-sdk'

// 附件存储方式：切换后无需重启，新上传即时生效。
const loading = ref(false)
const saving = ref(false)

const driverOptions: { value: SiteStorageDriver; label: string }[] = [
  { value: 'local', label: '本机存储' },
  { value: 'oss', label: '阿里云 OSS' },
  { value: 'cos', label: '腾讯云 COS' },
  { value: 'qiniu', label: '七牛云' },
  { value: 'ftp', label: 'FTP 存储' },
]

const form = reactive<SiteStorageConfig>({
  driver: 'local',
  endpoint: '',
  region: '',
  bucket: '',
  accessKey: '',
  hasSecret: false,
  useSSL: true,
  publicBaseURL: '',
  ftpHost: '',
  ftpPort: 21,
  ftpUser: '',
  hasFtpPass: false,
  ftpPrefix: '',
})
// 提交的明文密钥独立保存，回显时只展示「是否已配置」，不回填明文。
const secretKey = ref('')
const ftpPass = ref('')

const isOSS = computed(() => form.driver === 'oss')
const isCloud = computed(() => ['cos', 'qiniu'].includes(form.driver))
const isFtp = computed(() => form.driver === 'ftp')

async function load() {
  loading.value = true
  try {
    const cfg = await siteApi.storageConfig()
    Object.assign(form, cfg)
    secretKey.value = ''
    ftpPass.value = ''
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

async function save() {
  saving.value = true
  try {
    const cfg = await siteApi.saveStorageConfig({
      driver: form.driver,
      endpoint: form.endpoint,
      region: form.region,
      bucket: form.bucket,
      accessKey: form.accessKey,
      secretKey: secretKey.value || undefined,
      // OSS 仅按访问域名接入，未带协议时默认走 HTTPS。
      useSSL: form.driver === 'oss' ? true : form.useSSL,
      publicBaseURL: form.publicBaseURL,
      ftpHost: form.ftpHost,
      ftpPort: form.ftpPort,
      ftpUser: form.ftpUser,
      ftpPass: ftpPass.value || undefined,
      ftpPrefix: form.ftpPrefix,
    })
    Object.assign(form, cfg)
    secretKey.value = ''
    ftpPass.value = ''
    ElMessage.success('存储配置已保存，新上传立即生效')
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
        <h2>附件存储</h2>
        <p>配置站点附件（站点 Logo、用户头像、AI 生成资产、装修模板素材等）的存储位置，切换后无需重启，新上传即时生效。</p>
      </div>
      <el-button v-perm="'admin:site:update'" type="primary" :loading="saving" @click="save">保存配置</el-button>
    </section>

    <section class="cs-card panel">
      <el-form label-width="130px" label-position="right">
        <el-form-item label="存储方式">
          <el-radio-group v-model="form.driver">
            <el-radio v-for="opt in driverOptions" :key="opt.value" :value="opt.value">{{ opt.label }}</el-radio>
          </el-radio-group>
        </el-form-item>

        <template v-if="isOSS">
          <el-form-item label="OSS访问域名" required>
            <el-input v-model="form.endpoint" placeholder="如 https://oss-cn-hangzhou.aliyuncs.com" />
            <div class="field-hint">阿里云 OSS 控制台 Bucket 概览中的「访问域名」，可带 https:// 前缀。</div>
          </el-form-item>
          <el-form-item label="Bucket" required>
            <el-input v-model="form.bucket" placeholder="存储桶名称" />
          </el-form-item>
          <el-form-item label="AccessKeyId" required>
            <el-input v-model="form.accessKey" placeholder="AccessKey ID" />
          </el-form-item>
          <el-form-item label="AccessKeySecret" required>
            <el-input
              v-model="secretKey"
              type="password"
              show-password
              :placeholder="form.hasSecret ? '已配置，留空则不修改' : '请输入 AccessKeySecret'"
            />
          </el-form-item>
        </template>

        <template v-else-if="isCloud">
          <el-form-item label="Region">
            <el-input v-model="form.region" placeholder="如 cn-hangzhou / ap-guangzhou / cn-east-1" />
          </el-form-item>
          <el-form-item label="Bucket">
            <el-input v-model="form.bucket" placeholder="存储桶名称" />
          </el-form-item>
          <el-form-item label="AccessKey">
            <el-input v-model="form.accessKey" placeholder="AccessKey ID" />
          </el-form-item>
          <el-form-item label="SecretKey">
            <el-input
              v-model="secretKey"
              type="password"
              show-password
              :placeholder="form.hasSecret ? '已配置，留空则不修改' : '请输入 SecretKey'"
            />
          </el-form-item>
          <el-form-item label="Endpoint">
            <el-input v-model="form.endpoint" placeholder="可选，留空按 Region 自动推导访问地址" />
          </el-form-item>
          <el-form-item label="公网访问地址">
            <el-input v-model="form.publicBaseURL" placeholder="可选，如 https://cdn.example.com；留空则访问时实时生成临时链接" />
          </el-form-item>
          <el-form-item label="启用 HTTPS">
            <el-switch v-model="form.useSSL" />
          </el-form-item>
        </template>

        <template v-else-if="isFtp">
          <el-form-item label="主机地址">
            <el-input v-model="form.ftpHost" placeholder="如 ftp.example.com" />
          </el-form-item>
          <el-form-item label="端口">
            <el-input-number v-model="form.ftpPort" :min="0" :max="65535" />
          </el-form-item>
          <el-form-item label="账号">
            <el-input v-model="form.ftpUser" placeholder="FTP 用户名" />
          </el-form-item>
          <el-form-item label="密码">
            <el-input
              v-model="ftpPass"
              type="password"
              show-password
              :placeholder="form.hasFtpPass ? '已配置，留空则不修改' : '请输入 FTP 密码'"
            />
          </el-form-item>
          <el-form-item label="目录前缀">
            <el-input v-model="form.ftpPrefix" placeholder="可选，如 assets；文件将上传到该目录下" />
          </el-form-item>
          <el-form-item label="公网访问地址" required>
            <el-input v-model="form.publicBaseURL" placeholder="必填，指向该 FTP 目录的 Web 访问地址，如 https://files.example.com" />
          </el-form-item>
        </template>

        <template v-else>
          <el-form-item label="公网访问地址">
            <el-input v-model="form.publicBaseURL" placeholder="可选，如 https://cdn.example.com；留空使用 /storage/ 路径" />
            <div class="field-hint">配置 CDN 或反向代理域名后，本机文件的访问链接会使用该地址拼接。</div>
          </el-form-item>
          <el-form-item label="说明">
            <span class="hint">使用服务器本机磁盘存储，文件通过 <code>/storage/</code> 路径访问。未单独配置时默认使用此项。</span>
          </el-form-item>
        </template>
      </el-form>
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

.hint {
  color: var(--el-text-color-secondary);
  font-size: 13px;
}

.field-hint {
  margin-top: 4px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}

.hint code {
  padding: 1px 6px;
  border-radius: 4px;
  background: var(--el-fill-color-light);
  font-family: monospace;
}
</style>
