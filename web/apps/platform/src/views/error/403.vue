<script setup lang="ts">
import { useRouter } from 'vue-router'

const router = useRouter()
</script>

<template>
  <div class="error-page">
    <div class="code">403</div>
    <h2>暂无访问权限</h2>
    <p>当前账号缺少该页面的操作权限，请联系租户管理员分配角色。</p>
    <div class="actions">
      <el-button @click="router.back()">返回上一页</el-button>
      <el-button type="primary" @click="router.replace('/dashboard')">回到工作台</el-button>
    </div>
  </div>
</template>

<style scoped>
.error-page {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  min-height: calc(100vh - 66px);
  padding: 40px;
  text-align: center;
}

.code {
  font-size: 92px;
  font-weight: 800;
  line-height: 1;
  letter-spacing: -4px;
  background: linear-gradient(135deg, #2f6bff, #9ab6ff);
  -webkit-background-clip: text;
  background-clip: text;
  color: transparent;
}

h2 {
  margin: 18px 0 0;
  font-size: 20px;
}

p {
  margin: 10px 0 0;
  font-size: 13px;
  color: var(--cs-muted);
}

.actions {
  display: flex;
  gap: 10px;
  margin-top: 26px;
}
</style>
