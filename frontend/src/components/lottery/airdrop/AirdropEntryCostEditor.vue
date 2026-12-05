<script setup lang="ts">
import type { AirdropEntryCost } from '@/api/airdrop'
import type { ManagedItem } from '@/api/pointsShop'
const cost = defineModel<AirdropEntryCost>({ required: true })
const props = defineProps<{ label: string; items: ManagedItem[] }>()
function changeKind(event: Event) {
  const kind = (event.target as HTMLSelectElement).value as AirdropEntryCost['kind']
  cost.value = kind === 'none' ? { kind } : { kind, quantity: 1, ...(kind === 'item' ? { item_id: props.items[0]?.id || 0 } : {}) }
}
</script>
<template>
  <fieldset class="entry-cost-editor">
    <legend>{{ label }}</legend>
    <label><span class="input-label">消耗类型</span><select class="input" :aria-label="label + '类型'" :value="cost.kind" @change="changeKind"><option value="none">免费</option><option value="points">积分</option><option value="item">道具</option></select></label>
    <label v-if="cost.kind === 'item'"><span class="input-label">所需道具</span><select v-model.number="cost.item_id" class="input" :aria-label="label + '道具'"><option :value="0" disabled>请选择道具</option><option v-for="item in items" :key="item.id" :value="item.id">{{ item.name }}</option></select></label>
    <label v-if="cost.kind !== 'none'"><span class="input-label">{{ cost.kind === 'points' ? '积分数量' : '道具数量' }}</span><input v-model.number="cost.quantity" type="number" min="1" :max="cost.kind === 'points' ? 1e12 : 1e6" step="1" class="input" :aria-label="label + '数量'" /></label>
  </fieldset>
</template>
<style scoped>
.entry-cost-editor{display:grid;gap:12px;padding:14px;border:1px solid #88956655;border-radius:8px}.entry-cost-editor legend{padding:0 5px;font-size:13px;font-weight:600}
</style>
