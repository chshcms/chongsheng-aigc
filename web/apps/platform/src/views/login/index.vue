<script setup lang="ts">
import { Lock, User } from '@element-plus/icons-vue'
import { brandName } from '@cs/shared'
import BrandLogo from '@/components/BrandLogo.vue'
import { useLogin } from './useLogin'

const { formRef, loading, form, rules, showDemo, submit } = useLogin()
</script>

<template>
  <div class="platform-login">
    <div class="grid-bg" />
    <header class="top">
      <BrandLogo />
      <span class="top-badge">PLATFORM CONSOLE</span>
    </header>

    <main class="center">
      <section class="card">
        <div class="card-head">
          <span class="eyebrow">总后台</span>
          <h1>平台管理员登录</h1>
          <p>管理所有站点、域名分配、平台模型与全局计费策略。</p>
        </div>

        <el-form
          ref="formRef"
          :model="form"
          :rules="rules"
          label-position="top"
          size="large"
          @keyup.enter="submit"
        >
          <el-form-item label="管理员账号" prop="identifier">
            <el-input v-model="form.identifier" :prefix-icon="User" placeholder="请输入平台管理员账号" />
          </el-form-item>
          <el-form-item label="密码" prop="password">
            <el-input
              v-model="form.password"
              type="password"
              :prefix-icon="Lock"
              placeholder="请输入登录密码"
              show-password
            />
          </el-form-item>
          <el-button class="submit-btn" type="primary" :loading="loading" @click="submit">
            登录平台
          </el-button>
        </el-form>

        <div v-if="showDemo" class="demo">
          <span>演示账号</span>
          <code>admin / Admin@123456</code>
        </div>
      </section>
    </main>

    <footer class="foot">© 2026 {{ brandName }} · 平台控制台</footer>
  </div>
</template>

<style scoped>
.platform-login {
  position: relative;
  min-height: 100vh;
  display: flex;
  flex-direction: column;
  background: #0a1424;
  color: #e9eefb;
  overflow: hidden;
}

.grid-bg {
  position: absolute;
  inset: 0;
  background-image:
    linear-gradient(rgb(120 155 255 / 7%) 1px, transparent 1px),
    linear-gradient(90deg, rgb(120 155 255 / 7%) 1px, transparent 1px);
  background-size: 46px 46px;
  mask-image: radial-gradient(70% 60% at 50% 40%, #000 0%, transparent 100%);
}

.top {
  position: relative;
  z-index: 1;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 28px 40px;
}

.top-badge {
  font-size: 10.5px;
  letter-spacing: 2.4px;
  color: #7ea2ff;
  padding: 6px 12px;
  border: 1px solid rgb(126 162 255 / 30%);
  border-radius: 999px;
}

.center {
  position: relative;
  z-index: 1;
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
}

.card {
  width: 100%;
  max-width: 420px;
  padding: 36px 34px 30px;
  border-radius: 20px;
  background: rgb(255 255 255 / 97%);
  color: #17253a;
  box-shadow: 0 30px 80px rgb(0 0 0 / 45%);
}

.eyebrow {
  font-size: 11px;
  letter-spacing: 2.6px;
  color: #2f6bff;
  font-weight: 600;
}

.card-head h1 {
  margin: 12px 0 0;
  font-size: 26px;
  letter-spacing: -0.4px;
}

.card-head p {
  margin: 10px 0 0;
  font-size: 13px;
  line-height: 1.7;
  color: #7a8796;
}

.card :deep(.el-form) {
  margin-top: 26px;
}

.card :deep(.el-form-item__label) {
  font-size: 13px;
  color: #3c4a5c;
  padding-bottom: 6px;
}

.card :deep(.el-input__wrapper) {
  border-radius: 10px;
  box-shadow: 0 0 0 1px #e3e8f0 inset;
  padding: 2px 12px;
}

.submit-btn {
  width: 100%;
  height: 46px;
  margin-top: 6px;
  border: none;
  border-radius: 10px;
  font-size: 15px;
  font-weight: 600;
  background: linear-gradient(90deg, #2f6bff 0%, #4a7dff 100%);
  box-shadow: 0 10px 22px rgb(47 107 255 / 26%);
}

.demo {
  display: flex;
  justify-content: space-between;
  margin-top: 22px;
  padding: 12px 14px;
  border-radius: 10px;
  border: 1px dashed #d9e3f8;
  background: #f7faff;
  font-size: 11.5px;
  color: #7a90b4;
}

.demo code {
  color: #33507c;
}

.foot {
  position: relative;
  z-index: 1;
  padding: 22px;
  text-align: center;
  font-size: 11.5px;
  color: #5f6f8a;
}
</style>
