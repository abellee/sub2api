import { onMounted, onUnmounted, ref, watch } from 'vue'
import { domains } from '@/api/domains'

// Scope the answer to the current signed-in account, including account changes without a reload.
export function useDomainVisibility(auth: { user?: { id: number } | null; isAdmin: boolean }) {
  const visible = ref(false)
  let revision = 0
  async function refresh() {
    const current = ++revision
    if (auth.isAdmin || !auth.user?.id) {
      visible.value = !!auth.isAdmin
      return
    }
    const access = await domains.access().catch(() => null)
    if (current === revision) visible.value = !!access?.visible
  }
  watch(() => [auth.user?.id, auth.isAdmin], () => {
    visible.value = false
    void refresh()
  }, { immediate: true })
  onMounted(() => window.addEventListener('focus', refresh))
  onUnmounted(() => window.removeEventListener('focus', refresh))
  return visible
}
