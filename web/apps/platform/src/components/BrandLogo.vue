<script setup lang="ts">
import { computed } from 'vue'
import { brandName, isPlatform, portalName } from '@cs/shared'

withDefaults(
  defineProps<{
    compact?: boolean
    light?: boolean
  }>(),
  { compact: false, light: false },
)

const markText = computed(() => (isPlatform ? '平台版' : '租户版'))
</script>

<template>
  <div class="brand" :class="{ compact, light }">
    <span class="brand__mark">
      <svg viewBox="0 0 32 32" aria-hidden="true">
        <path
          d="M16 3.5 27 9.8v12.4L16 28.5 5 22.2V9.8L16 3.5Z"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
        />
        <path d="m10.5 16.2 3.6 3.5 7.4-7.6" fill="none" stroke="currentColor" stroke-width="2.4" />
      </svg>
    </span>
    <span v-if="!compact" class="brand__text">
      <strong>{{ brandName }}</strong>
      <small>{{ markText }} · {{ portalName }}</small>
    </span>
  </div>
</template>

<style scoped>
.brand {
  display: flex;
  align-items: center;
  gap: 12px;
  color: #fff;
}

.brand.light {
  color: #16233a;
}

.brand__mark {
  display: inline-flex;
  width: 38px;
  height: 38px;
  padding: 7px;
  border-radius: 12px;
  background: linear-gradient(135deg, #2f6bff, #6a8dff);
  color: #fff;
  box-shadow: 0 8px 18px rgb(47 107 255 / 30%);
}

.brand__mark svg {
  width: 100%;
  height: 100%;
}

.brand__text {
  display: flex;
  flex-direction: column;
  line-height: 1.15;
}

.brand__text strong {
  font-size: 16px;
  letter-spacing: 0.2px;
}

.brand__text small {
  margin-top: 4px;
  font-size: 11px;
  opacity: 0.6;
}

.brand.compact {
  justify-content: center;
}
</style>
