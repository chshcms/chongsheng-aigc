<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { billingApi, type PaymentIntent } from '@cs/api-sdk'

const visible = defineModel<boolean>({ default: false })
const props = defineProps<{ intent: PaymentIntent | null }>()
const emit = defineEmits<{ paid: [] }>()

const checking = ref(false)
let timer: number | undefined

const channelLabel = computed(() => (props.intent?.channel === 'wechat' ? '微信支付' : '支付宝'))
const isRedirect = computed(() => /^https?:\/\//.test(props.intent?.payUrl || ''))

function stopPolling() {
  if (timer) {
    window.clearInterval(timer)
    timer = undefined
  }
}

async function checkPaid() {
  if (!props.intent?.orderId || checking.value) return
  checking.value = true
  try {
    const order = await billingApi.orderDetail(props.intent.orderId)
    if (order.status === 'paid') {
      ElMessage.success('支付成功，已自动到账')
      stopPolling()
      visible.value = false
      emit('paid')
    }
  } catch {
    // 轮询失败不打断支付流程，下一轮重试
  } finally {
    checking.value = false
  }
}

function openPay() {
  if (props.intent?.payUrl) window.open(props.intent.payUrl, '_blank', 'noopener')
}

watch(
  visible,
  (open) => {
    stopPolling()
    if (open && props.intent?.enabled) {
      void checkPaid()
      timer = window.setInterval(checkPaid, 3000)
    }
  },
  { immediate: true },
)

onBeforeUnmount(stopPolling)
</script>

<template>
  <el-dialog v-model="visible" title="支付订单" width="420px" destroy-on-close>
    <div v-if="intent" class="pay-dialog">
      <div class="pay-row">
        <span>支付方式</span>
        <strong>{{ channelLabel }}</strong>
      </div>
      <div class="pay-row">
        <span>应付金额</span>
        <strong class="amount">¥{{ intent.amount.toFixed(2) }}</strong>
      </div>
      <div class="pay-row">
        <span>订单号</span>
        <span class="muted">{{ intent.orderNo }}</span>
      </div>

      <div v-if="intent.qrCode" class="qr-box">
        <img :src="intent.qrCode" alt="支付二维码" />
        <p>请使用{{ intent.channel === 'wechat' ? '微信' : '支付宝' }}扫码支付</p>
      </div>
      <div v-else-if="isRedirect" class="redirect-box">
        <el-button type="primary" @click="openPay">前往{{ channelLabel }}支付</el-button>
        <p>若未自动打开，请点击按钮完成支付</p>
      </div>

      <p class="tip">{{ intent.remark || '支付完成后自动到账' }}，请勿关闭此窗口。</p>
    </div>
  </el-dialog>
</template>

<style scoped>
.pay-dialog {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.pay-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 13px;
}

.pay-row > span:first-child {
  color: var(--cs-muted);
}

.amount {
  font-size: 18px;
  color: var(--el-color-primary);
}

.muted {
  color: var(--cs-muted);
  font-size: 12px;
}

.qr-box {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding: 12px 0;
}

.qr-box img {
  width: 220px;
  height: 220px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 8px;
}

.qr-box p,
.redirect-box p {
  margin: 0;
  font-size: 12.5px;
  color: var(--cs-muted);
}

.redirect-box {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding: 16px 0;
}

.tip {
  margin: 4px 0 0;
  font-size: 12px;
  color: #98a3b2;
  text-align: center;
}
</style>
