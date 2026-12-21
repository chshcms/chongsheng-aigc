<script setup lang="ts">
import { computed } from 'vue'
import { useUserStore } from '@/stores/user'
import { useIsMobile } from '@/composables/useResponsive'

interface TableAction {
  key: string
  label: string
  type?: 'primary' | 'success' | 'warning' | 'danger' | 'info'
  perm?: string
  hidden?: boolean
  disabled?: boolean
  loading?: boolean
  onClick: () => void | Promise<void>
}

const props = defineProps<{ actions: TableAction[] }>()

const userStore = useUserStore()
const isMobile = useIsMobile()

// 桌面端展开为多个文字按钮；小屏聚合为一个「操作」下拉，避免固定列占满屏幕。
const visible = computed(() =>
  props.actions.filter((action) => !action.hidden && (!action.perm || userStore.hasPermission(action.perm))),
)

function run(action: TableAction) {
  void action.onClick()
}
</script>

<template>
  <span v-if="!visible.length" class="muted">—</span>
  <el-dropdown v-else-if="isMobile" trigger="click" @command="run">
    <el-button link type="primary">
      操作
      <el-icon class="el-icon--right"><ArrowDown /></el-icon>
    </el-button>
    <template #dropdown>
      <el-dropdown-menu>
        <el-dropdown-item
          v-for="action in visible"
          :key="action.key"
          :command="action"
          :disabled="action.disabled || action.loading"
        >
          {{ action.label }}
        </el-dropdown-item>
      </el-dropdown-menu>
    </template>
  </el-dropdown>
  <template v-else>
    <el-button
      v-for="action in visible"
      :key="action.key"
      link
      :type="action.type || 'primary'"
      :disabled="action.disabled"
      :loading="action.loading"
      @click="action.onClick"
    >
      {{ action.label }}
    </el-button>
  </template>
</template>

<style scoped>
.muted {
  color: var(--cs-muted);
  font-size: 12px;
}
</style>
