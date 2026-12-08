<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useAuthStore } from '@/stores/auth'
import { fetchItemEffects, type ItemEffectReceipt } from '@/api/inventory'
import { refreshUserItems } from '@/composables/useUserItems'
import { refreshUserPoints } from '@/composables/useUserPoints'
import { CLOSE_USER_ITEMS_EVENT, ITEM_EFFECT_COMPLETED_EVENT, itemAnimationTargets, takeItemAnimationOrigin, type AnimationPoint } from '@/utils/itemAnimation'
import ItemUseAnimation from './ItemUseAnimation.vue'

const auth = useAuthStore()
const queue = ref<ItemEffectReceipt[]>([])
const current = ref<{ receipt: ItemEffectReceipt; origin?: AnimationPoint } | null>(null)
const visible = ref(!document.hidden)
const acknowledged = new Set<string>()
const maxAnimationAge = 10_000
let visibleSince = Date.now()
let generation = 0, pending = false
let timer: ReturnType<typeof setInterval> | undefined
const storageKey = () => `item_effect_animation_${auth.user?.id}`
function seen(): string[] {
  try { const ids: unknown = JSON.parse(localStorage.getItem(storageKey()) || '[]'); return Array.isArray(ids) ? ids.filter((id): id is string => typeof id === 'string') : [] } catch { return [] }
}
function acknowledge(receipt: ItemEffectReceipt) {
  acknowledged.add(receipt.id)
  try { localStorage.setItem(storageKey(), JSON.stringify([...new Set([...seen(), receipt.id])].slice(-2000))) } catch { /* Session dedup still applies. */ }
}
function enqueue(receipt: ItemEffectReceipt) {
  if (!receipt || receipt.user_id !== auth.user?.id || typeof receipt.id !== 'string' || !receipt.id || !Number.isSafeInteger(receipt.item_id) || receipt.item_id <= 0 || (receipt.target !== 'none' && !receipt.animation_asset) || !itemAnimationTargets.includes(receipt.target)) return
  const completedAt = Date.parse(receipt.completed_at)
  if (document.hidden || !Number.isFinite(completedAt) || completedAt < visibleSince || Date.now() - completedAt > maxAnimationAge) return
  if (acknowledged.has(receipt.id) || seen().includes(receipt.id) || current.value?.receipt.id === receipt.id || queue.value.some(item => item.id === receipt.id)) return
  if (receipt.target === 'none') {
    acknowledge(receipt)
    arrived()
    return
  }
  // Animations are transient: keep only the latest waiting effect, never a backlog.
  queue.value.forEach(acknowledge)
  queue.value = [receipt]
}
async function poll() {
  if (pending || !auth.user || document.hidden) return
  const version = generation
  pending = true
  try { const receipts = await fetchItemEffects(); if (version === generation) receipts.forEach(enqueue) } catch { /* The socket and next poll retry the same durable receipts. */ }
  finally { if (version === generation) pending = false }
}
watch(() => auth.user?.id, () => {
  generation++; pending = false; visibleSince = Date.now(); queue.value = []; current.value = null; acknowledged.clear()
  if (auth.user) void poll()
}, { immediate: true })
watch([() => queue.value.length, visible, () => current.value?.receipt.id], () => {
  if (!visible.value || current.value || !queue.value.length) return
  const receipt = queue.value.shift()!
  // A socket replay or refresh never replays an animation already started in this browser.
  acknowledge(receipt)
  if (Date.now() - Date.parse(receipt.completed_at) > maxAnimationAge) return
  if (receipt.target !== 'bottom_right') window.dispatchEvent(new Event(CLOSE_USER_ITEMS_EVENT))
  current.value = { receipt, origin: takeItemAnimationOrigin(receipt.user_id, receipt.item_id) }
})
function arrived() {
  void auth.refreshUser().catch(() => {})
  void refreshUserItems(true)
  void refreshUserPoints(true)
}
function receive(event: Event) { enqueue((event as CustomEvent<ItemEffectReceipt>).detail) }
function resume() {
  const wasVisible = visible.value
  visible.value = !document.hidden
  if (!visible.value) { queue.value = []; current.value = null; return }
  if (!wasVisible) visibleSince = Date.now()
  void poll()
}
onMounted(() => {
  window.addEventListener(ITEM_EFFECT_COMPLETED_EVENT, receive)
  window.addEventListener('focus', resume)
  document.addEventListener('visibilitychange', resume)
  timer = setInterval(() => void poll(), 30_000)
})
onBeforeUnmount(() => {
  generation++; clearInterval(timer)
  window.removeEventListener(ITEM_EFFECT_COMPLETED_EVENT, receive)
  window.removeEventListener('focus', resume)
  document.removeEventListener('visibilitychange', resume)
})
</script>

<template>
  <ItemUseAnimation v-if="current" :key="current.receipt.id" :cover="current.receipt.cover_asset" :asset="current.receipt.animation_asset" :target="current.receipt.target" :kind="current.receipt.kind" :origin="current.origin" @arrived="arrived" @complete="current = null" />
</template>
