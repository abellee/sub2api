import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'

export function useArrivalPosition(belowNavigation: () => boolean | undefined) {
  const navigationBottom = ref(0)
  let observer: ResizeObserver | undefined
  async function measureNavigation() {
    observer?.disconnect()
    await nextTick()
    if (!belowNavigation()) { navigationBottom.value = 0; return }
    const navigation = document.querySelector('.tf-nav-bar')
    if (!navigation) return
    const measure = () => { navigationBottom.value = Math.max(0, navigation.getBoundingClientRect().bottom) }
    measure()
    observer = new ResizeObserver(measure)
    observer.observe(navigation)
  }
  watch(belowNavigation, measureNavigation, { flush: 'post' })
  onMounted(measureNavigation)
  onBeforeUnmount(() => observer?.disconnect())
  return navigationBottom
}
