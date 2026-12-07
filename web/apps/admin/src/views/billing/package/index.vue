<script setup lang="ts">
import { ref } from 'vue'
import PlanPage from '../plan/index.vue'
import WalletPage from '../wallet/index.vue'

const tab = ref('plan')
</script>

<template>
  <div class="page-container">
    <section class="page-head">
      <div>
        <h2>财务</h2>
        <p>套餐订阅与钱包账单已合并，仅平台托管租户可见。</p>
      </div>
    </section>

    <el-tabs v-model="tab" class="billing-tabs">
      <el-tab-pane label="套餐订阅" name="plan">
        <PlanPage />
      </el-tab-pane>
      <el-tab-pane label="钱包账单" name="wallet" lazy>
        <WalletPage />
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<style scoped>
.page-head {
  margin-bottom: 12px;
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
