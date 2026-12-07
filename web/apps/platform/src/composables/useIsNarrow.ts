import { onMounted, onUnmounted, ref } from 'vue'

// 判断当前视口是否为小屏（与全局 900px 断点一致）
export function useIsNarrow(breakpoint = 900) {
  const media = window.matchMedia(`(max-width: ${breakpoint}px)`)
  const isNarrow = ref(media.matches)
  const sync = () => {
    isNarrow.value = media.matches
  }
  onMounted(() => {
    sync()
    media.addEventListener('change', sync)
  })
  onUnmounted(() => {
    media.removeEventListener('change', sync)
  })
  return { isNarrow }
}
