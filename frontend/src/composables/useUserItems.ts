import { computed, readonly, ref } from 'vue'
import { fetchInventory } from '@/api/inventory'

const totalQuantity = ref<number | null>(null)
let userId: number | null = null
let generation = 0
let pending: Promise<number | null> | null = null
let loadedAt = 0

export function setUserItemsIdentity(id: number | null) {
  if (id === userId) return
  userId = id
  generation++
  pending = null
  totalQuantity.value = null
  loadedAt = 0
  if (id) void refreshUserItems()
}

export function updateUserItems(count: number, id: number) {
  if (id !== userId) return
  generation++
  pending = null
  totalQuantity.value = count
  loadedAt = Date.now()
}

export function refreshUserItems(force = false): Promise<number | null> {
  if (!userId) return Promise.resolve(null)
  if (pending) return pending
  if (!force && totalQuantity.value !== null && Date.now() - loadedAt < 5000) return Promise.resolve(totalQuantity.value)
  const version = generation
  const request = fetchInventory(userId, false, 1, 1).then(value => {
    if (version !== generation) return null
    totalQuantity.value = value.total_quantity
    loadedAt = Date.now()
    return value.total_quantity
  }).catch(() => {
    if (version === generation) totalQuantity.value = null
    return null
  }).finally(() => {
    if (pending === request) pending = null
  })
  pending = request
  return request
}

export function useUserItems() {
  return { totalQuantity: readonly(totalQuantity), count: computed(() => totalQuantity.value ?? '—') }
}
