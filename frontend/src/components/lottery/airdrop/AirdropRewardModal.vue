<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { ItemGrant, InventoryItem, InventoryPage } from '@/api/inventory'
import type { AirdropClaim } from '@/api/airdrop'
import type { ManagedItem } from '@/api/pointsShop'
import { unwrap, type LotteryClient } from '@/api/lotteryClient'
import { openUserResource } from '@/composables/userResourceEvents'
import ItemGrantModal from '@/components/user/ItemGrantModal.vue'
const props = withDefaults(defineProps<{ reward: Pick<AirdropClaim, 'name' | 'quantity' | 'item_id'> & { item?: ManagedItem } | null; client?: LotteryClient; preview?: boolean; show?: boolean }>(), { show: true })
const emit = defineEmits<{ close: [] }>()
const item = ref<InventoryItem | ManagedItem | null>(null)
watch(() => props.reward, async (reward, _, onCleanup) => {
  let stopped = false
  onCleanup(() => { stopped = true })
  item.value = reward?.item || null
  if (!reward?.item_id || !props.client || props.preview || reward.item) return
  try {
    for (let page = 1; !stopped; page++) {
      const data = await unwrap<InventoryPage>(props.client.http.get('/v1/me/items', { params: { page, page_size: 100 } }))
      if (stopped) return
      const found = data.items.find(entry => entry.id === reward.item_id && !entry.expired && !entry.expires_at)
      if (found) { item.value = found; return }
      if (!data.items.length || page * 100 >= data.total) return
    }
  } catch { /* Keep the confirmed item name and quantity if its artwork is unavailable. */ }
}, { immediate: true })
const grant = computed<ItemGrant | null>(() => props.reward ? {
  id: props.reward.item_id || 0, user_id: 0, item_id: props.reward.item_id || 0,
  name: props.reward.name || item.value?.name || '空投物资', quantity: props.reward.quantity || 1,
  description: item.value?.description || '', cover_asset: item.value?.cover_asset || '',
  general_animation_asset: item.value?.general_animation_asset || '', created_at: '',
  expires_at: item.value && 'expires_at' in item.value ? item.value.expires_at : undefined,
  use_mode: item.value?.use_mode, usage_scope: item.value?.usage_scope, effect: item.value?.effect
} : null)
function view() { emit('close'); openUserResource('items') }
</script>
<template>
  <ItemGrantModal v-if="grant && show !== false" :grant="grant" :preview="preview" :z-index="2500" @close="emit('close')" @view="view" />
</template>
