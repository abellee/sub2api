import { computed, ref, watch } from 'vue'
import { useAuthStore } from '@/stores/auth'
import type { ItemGrant } from '@/api/inventory'

export function useItemGrantPrompt() {
  const auth = useAuthStore()
  const queue = ref<ItemGrant[]>([])
  const key = () => `item_grant_popup_${auth.user?.id}`
  function seen(): number[] {
    try {
      const value: unknown = JSON.parse(localStorage.getItem(key()) || '[]')
      return Array.isArray(value) ? value.filter(Number.isSafeInteger) : []
    } catch { return [] }
  }
  function enqueue(grant: ItemGrant) {
    if (!grant || grant.user_id !== auth.user?.id || !Number.isSafeInteger(grant.id) || grant.id <= 0 || !Number.isSafeInteger(grant.quantity) || grant.quantity <= 0 || !grant.name) return false
    if (seen().includes(grant.id) || queue.value.some(item => item.id === grant.id)) return false
    queue.value = [...queue.value, grant]
    return true
  }
  function acknowledge() {
    const grant = queue.value.shift()
    if (!grant) return
    try { localStorage.setItem(key(), JSON.stringify([...seen(), grant.id].slice(-2000))) } catch { /* The current session still dismisses the popup if storage is unavailable. */ }
  }
  watch(() => auth.user?.id, () => { queue.value = [] })
  return { current: computed(() => queue.value[0] ?? null), enqueue, acknowledge }
}
