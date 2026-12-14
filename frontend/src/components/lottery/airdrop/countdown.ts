import { onBeforeUnmount, onMounted, ref } from 'vue'

export function formatAirdropCountdown(remaining: number): string {
  const seconds = Math.max(0, Math.floor(remaining))
  return [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60]
    .map(value => String(value).padStart(2, '0')).join(':')
}

export function useServerClock() {
  const clock = ref(0)
  let base = 0, timer = 0
  function sync(time?: string) {
    const ms = Date.parse(time || '')
    if (!Number.isFinite(ms)) return false
    base = ms - performance.now()
    clock.value = ms
    return true
  }
  onMounted(() => {
    timer = window.setInterval(() => { if (base) clock.value = base + performance.now() }, 250)
  })
  onBeforeUnmount(() => window.clearInterval(timer))
  return { clock, sync }
}
