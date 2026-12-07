import type { Directive } from 'vue'
import { useUserStore } from '@/stores/user'

// v-perm="'iam:member:list'"：无权限时移除元素。
export const permission: Directive<HTMLElement, string> = {
  mounted(el, binding) {
    if (!binding.value) {
      return
    }
    const userStore = useUserStore()
    if (!userStore.hasPermission(binding.value)) {
      el.parentNode?.removeChild(el)
    }
  },
}
