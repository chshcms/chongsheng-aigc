<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { siteApi, type SiteInviteConfig } from '@cs/api-sdk'

// 邀请有礼：好友通过邀请链接注册后，邀请人与被邀请人各得钱包余额奖励。
const loading = ref(false)
const saving = ref(false)
const form = reactive<SiteInviteConfig>({
  enabled: false,
  inviterReward: 0,
  inviteeReward: 0,
  rule: '',
})

async function load() {
  loading.value = true
  try {
    const cfg = await siteApi.inviteConfig()
    form.enabled = cfg.enabled
    form.inviterReward = cfg.inviterReward
    form.inviteeReward = cfg.inviteeReward
    form.rule = cfg.rule || ''
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

async function save() {
  if (form.inviterReward < 0 || form.inviteeReward < 0) {
    ElMessage.warning('奖励金额不能为负数')
    return
  }
  saving.value = true
  try {
    const cfg = await siteApi.saveInviteConfig({
      enabled: form.enabled,
      inviterReward: Number(form.inviterReward) || 0,
      inviteeReward: Number(form.inviteeReward) || 0,
      rule: form.rule.trim(),
    })
    form.enabled = cfg.enabled
    form.inviterReward = cfg.inviterReward
    form.inviteeReward = cfg.inviteeReward
    form.rule = cfg.rule || ''
    ElMessage.success('邀请配置已保存')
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
        <h2>邀请有礼</h2>
        <p>
          开启后，用户可在站点邀请页复制专属邀请链接（带邀请码），好友通过链接注册成功后，
          邀请人与被邀请人分别获得设定的钱包余额奖励。
        </p>
      </div>
    </section>

    <section class="cs-card panel">
      <el-form label-width="140px" class="invite-form">
        <el-form-item label="开启邀请有礼">
          <el-switch v-model="form.enabled" />
          <span class="hint">关闭后邀请页仍可分享链接，但不发放奖励、不记录邀请关系。</span>
        </el-form-item>
        <el-form-item label="邀请人奖励（元）">
          <el-input-number v-model="form.inviterReward" :min="0" :max="100000" :precision="2" :step="1" />
          <span class="hint">好友注册成功后，邀请人钱包增加该金额。</span>
        </el-form-item>
        <el-form-item label="被邀请人奖励（元）">
          <el-input-number v-model="form.inviteeReward" :min="0" :max="100000" :precision="2" :step="1" />
          <span class="hint">好友注册成功后，其本人钱包增加该金额。填 0 表示不奖励。</span>
        </el-form-item>
        <el-form-item label="邀请规则说明">
          <el-input
            v-model="form.rule"
            type="textarea"
            :autosize="{ minRows: 3, maxRows: 8 }"
            maxlength="500"
            show-word-limit
            placeholder="展示在站点邀请页，例如：好友通过你的链接注册成功，你可得 5 元，好友可得 2 元；奖励实时到账钱包。"
          />
        </el-form-item>
        <el-form-item>
          <el-button v-perm="'admin:site:update'" type="primary" :loading="saving" @click="save">
            保存邀请配置
          </el-button>
        </el-form-item>
      </el-form>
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

.invite-form {
  max-width: 760px;
}

.hint {
  margin-left: 12px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
</style>
