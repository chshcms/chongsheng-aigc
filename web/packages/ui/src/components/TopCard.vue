<script setup lang="ts">
withDefaults(
  defineProps<{
    title: string
    value: string | number
    unit?: string
    hint?: string
    icon?: string
    tone?: 'brand' | 'green' | 'amber' | 'violet'
    loading?: boolean
  }>(),
  {
    unit: '',
    hint: '',
    icon: 'DataLine',
    tone: 'brand',
    loading: false,
  },
)
</script>

<template>
  <section class="top-card" :class="`tone-${tone}`">
    <div class="top-card__head">
      <span class="top-card__title">{{ title }}</span>
      <span class="top-card__icon">
        <el-icon><component :is="icon" /></el-icon>
      </span>
    </div>
    <div class="top-card__value" v-loading="loading">
      <span class="num">{{ value }}</span>
      <span v-if="unit" class="unit">{{ unit }}</span>
    </div>
    <p v-if="hint" class="top-card__hint">{{ hint }}</p>
  </section>
</template>

<style scoped>
.top-card {
  position: relative;
  padding: 20px 22px;
  border-radius: 14px;
  background: #fff;
  border: 1px solid #ebeef5;
  box-shadow: 0 8px 24px rgb(31 45 61 / 4%);
  overflow: hidden;
}

.top-card::after {
  content: '';
  position: absolute;
  right: -40px;
  top: -40px;
  width: 120px;
  height: 120px;
  border-radius: 50%;
  opacity: 0.12;
  background: var(--tone-color);
}

.top-card__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.top-card__title {
  font-size: 13px;
  color: #6b7785;
}

.top-card__icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border-radius: 10px;
  color: var(--tone-color);
  background: var(--tone-bg);
  font-size: 18px;
}

.top-card__value {
  display: flex;
  align-items: baseline;
  gap: 6px;
  margin-top: 14px;
  min-height: 42px;
}

.top-card__value .num {
  font-size: 30px;
  font-weight: 700;
  line-height: 1;
  color: #1f2d3d;
  letter-spacing: -0.5px;
}

.top-card__value .unit {
  font-size: 13px;
  color: #97a1ad;
}

.top-card__hint {
  margin: 10px 0 0;
  font-size: 12px;
  color: #97a1ad;
}

.tone-brand {
  --tone-color: #2f6bff;
  --tone-bg: #eef3ff;
}

.tone-green {
  --tone-color: #12a37a;
  --tone-bg: #e8f8f2;
}

.tone-amber {
  --tone-color: #e39b18;
  --tone-bg: #fdf5e5;
}

.tone-violet {
  --tone-color: #7a5af8;
  --tone-bg: #f1eeff;
}
</style>
