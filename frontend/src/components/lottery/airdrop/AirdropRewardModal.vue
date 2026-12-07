<script setup lang="ts">
import { computed } from 'vue'
import type { ItemGrant } from '@/api/inventory'
import type { AirdropClaim, AirdropEntryCost } from '@/api/airdrop'
import type { ManagedItem } from '@/api/pointsShop'
import type { LotteryClient } from '@/api/lotteryClient'
import { openUserResource } from '@/composables/userResourceEvents'
import ItemGrantModal from '@/components/user/ItemGrantModal.vue'
import AirdropBattleDialog from './AirdropBattleDialog.vue'
const props = withDefaults(defineProps<{ reward: Pick<AirdropClaim, 'name' | 'quantity' | 'item_id'> & { item?: ManagedItem | ItemGrant } | null; client?: LotteryClient; preview?: boolean; show?: boolean; presentation?: 'airdrop' | 'lottery'; canRetry?: boolean; retryDisabledReason?: string; retryCost?: AirdropEntryCost; busy?: boolean; error?: string }>(), { show: true, presentation: 'airdrop' })
const emit = defineEmits<{ close: []; retry: [] }>()
const item = computed(() => props.reward?.item)
const grant = computed<ItemGrant | null>(() => props.reward ? {
  id: props.reward.item_id || 0, user_id: 0, item_id: props.reward.item_id || 0,
  name: props.reward.name || item.value?.name || '空投物资', quantity: props.reward.quantity || 1,
  description: item.value?.description || '', cover_asset: item.value?.cover_asset || '',
  general_animation_asset: item.value?.general_animation_asset || '', created_at: '',
  expires_at: item.value && 'expires_at' in item.value ? item.value.expires_at : undefined,
  use_mode: item.value?.use_mode, requires_event: item.value?.requires_event, usage_scope: item.value?.usage_scope, effect: item.value?.effect
} : null)
function view() { emit('close'); openUserResource('items') }
</script>
<template>
  <AirdropBattleDialog v-if="grant && show !== false && presentation === 'airdrop'" mode="found" :reward="grant" :preview="preview" :can-retry="canRetry" :retry-cost="retryCost" :retry-disabled-reason="retryDisabledReason" :busy="busy" :error="error" @retry="emit('retry')" @close="emit('close')" @view="view" />
  <ItemGrantModal v-else-if="grant && show !== false" :grant="grant" :preview="preview" :z-index="2500" @close="emit('close')" @view="view" />
</template>
