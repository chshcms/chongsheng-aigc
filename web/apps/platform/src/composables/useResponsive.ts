import { onBeforeUnmount, onMounted, ref } from 'vue'

// useIsMobile 监听视口宽度，供表格操作列在小屏切换为下拉菜单。
export function useIsMobile(maxWidth = 768) {
  const query = window.matchMedia(`(max-width: ${maxWidth}px)`)
  const isMobile = ref(query.matches)

  const onChange = (event: MediaQueryListEvent) => {
    isMobile.value = event.matches
  }

  onMounted(() => query.addEventListener('change', onChange))
  onBeforeUnmount(() => query.removeEventListener('change', onChange))

  return isMobile
}
