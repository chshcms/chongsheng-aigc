<script lang="ts">
// 表格行操作项定义，页面内联整理后传给 RowActions
export interface RowAction {
  label: string
  // 需要权限码时传入，无权限则不下发
  perm?: string
  disabled?: boolean
  // 桌面端红色文字，下拉项同步标红
  danger?: boolean
  hidden?: boolean
  // 下拉项分割线
  divided?: boolean
  onClick: () => void | Promise<void>
}
</script>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useUserStore } from '@/stores/user'

const props = defineProps<{ actions: RowAction[] }>()

const userStore = useUserStore()

// 手机 / 窄屏断点，与全局样式保持一致
const mediaQuery = '(max-width: 900px)'
const isNarrow = ref(false)
let media: MediaQueryList | null = null

function syncNarrow() {
  isNarrow.value = Boolean(media?.matches)
}

onMounted(() => {
  media = window.matchMedia(mediaQuery)
  syncNarrow()
  media.addEventListener('change', syncNarrow)
})

onUnmounted(() => {
  media?.removeEventListener('change', syncNarrow)
})

// 过滤隐藏项与无权限项
const visibleActions = computed(() =>
  props.actions.filter(
    (action) => !action.hidden && (!action.perm || userStore.hasPermission(action.perm)),
  ),
)

function run(action: RowAction) {
  if (action.disabled) return
  void action.onClick()
}
</script>

<template>
  <div v-if="visibleActions.length" class="row-actions">
    <!-- 窄屏：折叠为一个「更多」下拉 -->
    <el-dropdown v-if="isNarrow" trigger="click">
      <el-button link type="primary" size="small">更多</el-button>
      <template #dropdown>
        <el-dropdown-menu>
          <el-dropdown-item
            v-for="(action, index) in visibleActions"
            :key="index"
            :disabled="action.disabled"
            :divided="action.divided"
            :style="action.danger ? { color: 'var(--el-color-danger)' } : undefined"
            @click="run(action)"
          >
            {{ action.label }}
          </el-dropdown-item>
        </el-dropdown-menu>
      </template>
    </el-dropdown>

    <!-- 桌面端：保持原有的多个按钮 -->
    <template v-else>
      <el-button
        v-for="(action, index) in visibleActions"
        :key="index"
        link
        :type="action.danger ? 'danger' : 'primary'"
        size="small"
        :disabled="action.disabled"
        @click="run(action)"
      >
        {{ action.label }}
      </el-button>
    </template>
  </div>
</template>

<style scoped>
.row-actions {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex-wrap: nowrap;
}

.row-actions :deep(.el-button) {
  margin-left: 0;
}
</style>
