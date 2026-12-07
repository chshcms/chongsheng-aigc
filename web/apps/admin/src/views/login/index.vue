<script setup lang="ts">
import { Lock, OfficeBuilding, User } from '@element-plus/icons-vue'
import { brandName } from '@cs/shared'
import { useLogin } from './useLogin'

const { formRef, loading, detecting, detectedSite, form, rules, showDemo, submit } = useLogin()
const year = new Date().getFullYear()
const logoChar = brandName.trim().charAt(0) || 'A'
</script>

<template>
  <div class="tenant-login">
    <section class="login-shell">
      <aside class="brand-panel">
        <div class="brand">
          <div class="logo">{{ logoChar }}</div>
          <div class="brand-text">
            <strong>{{ brandName }}</strong>
            <span>AIGC管理控制台</span>
          </div>
        </div>
        <ul class="highlights">
          <li>AI 创作、智能体与知识库一体化</li>
          <li>多租户隔离，权限与计费独立</li>
          <li>应用市场与页面装修开箱即用</li>
          <li>会员套餐、钱包与兑换码灵活运营</li>
          <li>模型接入可继承平台或自配厂商</li>
          <li>用量账单实时可查，成本清晰可控</li>
        </ul>
        <div class="flow"><i></i>接入 → 创作 → 编排 → 发布 → 变现</div>
      </aside>

      <div class="form-panel">
        <div class="brand-mobile">
          <div class="logo">{{ logoChar }}</div>
          <strong>{{ brandName }}</strong>
        </div>
        <h1>登录控制台</h1>

        <el-form
          ref="formRef"
          :model="form"
          :rules="rules"
          label-position="top"
          size="large"
          @keyup.enter="submit"
        >
          <el-form-item v-if="detectedSite" label="当前站点">
            <div class="detected-site">{{ detectedSite.name }}（{{ detectedSite.code }}）</div>
          </el-form-item>
          <el-form-item v-else label="站点编码" prop="tenantCode">
            <el-input
              v-model="form.tenantCode"
              :prefix-icon="OfficeBuilding"
              :placeholder="detecting ? '正在识别当前站点…' : '请输入站点编码'"
              autocomplete="organization"
            />
          </el-form-item>
          <el-form-item label="账号" prop="identifier">
            <el-input v-model="form.identifier" :prefix-icon="User" placeholder="管理员账号" />
          </el-form-item>
          <el-form-item label="密码" prop="password">
            <el-input
              v-model="form.password"
              type="password"
              :prefix-icon="Lock"
              placeholder="登录密码"
              show-password
            />
          </el-form-item>
          <el-button class="submit-btn" type="primary" :loading="loading" @click="submit">登录</el-button>
        </el-form>

        <p v-if="showDemo" class="demo">演示账号：demo / 13800000000 / Admin@123456</p>
      </div>
    </section>
    <footer class="login-foot">© {{ year }} {{ brandName }} · 多租户 AI 平台</footer>
  </div>
</template>

<style scoped>
.tenant-login {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  min-height: 100vh;
  padding: 32px 24px;
  background:
    radial-gradient(1100px 520px at 12% -10%, #e3ebfb 0%, rgba(227, 235, 251, 0) 60%),
    #eef2f8;
}

.login-shell {
  display: grid;
  grid-template-columns: 372px minmax(0, 1fr);
  width: 100%;
  max-width: 860px;
  min-height: 440px;
  border-radius: 18px;
  overflow: hidden;
  background: #fff;
  box-shadow: 0 24px 60px rgba(30, 45, 90, 0.14);
}

.brand-panel {
  display: flex;
  flex-direction: column;
  padding: 38px 34px 30px;
  background: #1e2430;
  color: #fff;
}

.brand {
  display: flex;
  align-items: center;
  gap: 12px;
}

.logo {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 42px;
  height: 42px;
  flex: none;
  border-radius: 12px;
  background: linear-gradient(140deg, #6d8cff, #3f5bf6);
  font-size: 20px;
  font-weight: 700;
  color: #fff;
}

.brand-text {
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.brand-text strong {
  font-size: 18px;
  font-weight: 650;
  letter-spacing: 0.2px;
}

.brand-text span {
  font-size: 12px;
  color: #9aa5b8;
}

.highlights {
  display: flex;
  flex-direction: column;
  gap: 14px;
  margin: 46px 0 0;
  padding: 0;
  list-style: none;
  font-size: 13px;
  line-height: 1.5;
  color: #c7cfdd;
}

.highlights li {
  display: flex;
  align-items: flex-start;
  gap: 10px;
}

.highlights li::before {
  content: '';
  width: 6px;
  height: 6px;
  flex: none;
  margin-top: 7px;
  border-radius: 50%;
  background: #5b7cfa;
}

.flow {
  display: flex;
  align-items: center;
  gap: 9px;
  margin-top: auto;
  padding-top: 32px;
  font-size: 12px;
  color: #8b96a8;
}

.flow i {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #34d399;
  box-shadow: 0 0 0 3px rgba(52, 211, 153, 0.16);
}

.form-panel {
  display: flex;
  flex-direction: column;
  padding: 46px 56px 34px;
}

.brand-mobile {
  display: none;
  align-items: center;
  gap: 10px;
  margin-bottom: 18px;
  font-size: 16px;
  font-weight: 650;
  color: #1c2333;
}

.form-panel h1 {
  margin: 0 0 22px;
  font-size: 24px;
  font-weight: 700;
  color: #1c2333;
}

.form-panel :deep(.el-form-item) {
  margin-bottom: 18px;
}

.form-panel :deep(.el-form-item__label) {
  padding-bottom: 6px;
  font-size: 13px;
  line-height: 1.2;
  color: #5b6472;
}

.form-panel :deep(.el-input__wrapper) {
  height: 44px;
  border-radius: 8px;
  box-shadow: 0 0 0 1px #dfe5ef inset;
}

.form-panel :deep(.el-input__wrapper.is-focus) {
  box-shadow: 0 0 0 1px #3f5bf6 inset;
}

.form-panel :deep(.el-input__inner) {
  font-size: 14px;
}

.detected-site {
  display: flex;
  align-items: center;
  width: 100%;
  height: 44px;
  padding: 0 12px;
  border-radius: 8px;
  background: #f4f7ff;
  box-shadow: 0 0 0 1px #dfe5ef inset;
  font-size: 14px;
  color: #1c2333;
}

.submit-btn {
  width: 100%;
  height: 44px;
  margin-top: 8px;
  border-radius: 8px;
  border-color: #2f6bff;
  background: #2f6bff;
  font-size: 15px;
  letter-spacing: 1px;
}

.submit-btn:hover,
.submit-btn:focus {
  border-color: #245cf0;
  background: #245cf0;
}

.demo {
  margin: 18px 0 0;
  font-size: 12px;
  color: #98a3b2;
}

.login-foot {
  margin-top: 18px;
  font-size: 12px;
  color: #a3abb8;
}

@media (max-width: 820px) {
  .login-shell {
    grid-template-columns: 1fr;
    min-height: 0;
  }

  .brand-panel {
    display: none;
  }

  .form-panel {
    padding: 32px 24px 28px;
  }

  .brand-mobile {
    display: flex;
  }
}
</style>
