<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Decimal from 'decimal.js'
import type { InventoryItem } from '@/api/inventory'

defineProps<{ item: Pick<InventoryItem, 'effect' | 'initial_credit' | 'remaining_credit' | 'expires_at' | 'expired' | 'use_mode' | 'requires_event' | 'using'> }>()
const { t } = useI18n()
function money(value?: string) {
  try { const amount = new Decimal(value || '0'); return amount.toFixed(Math.max(2, amount.decimalPlaces())) } catch { return value }
}
</script>

<template>
  <dl class="space-y-2 rounded-xl border border-gray-200 p-4 text-left text-sm dark:border-dark-700" data-testid="item-properties">
    <div class="flex justify-between gap-4"><dt class="text-gray-500">{{ t('common.inventory.useMode') }}</dt><dd class="font-medium">{{ t(item.use_mode === 'active' ? 'common.inventory.activeMode' : 'common.inventory.passiveMode') }}<span v-if="item.using"> · {{ t('common.inventory.using') }}</span></dd></div>
    <div class="flex justify-between gap-4"><dt class="text-gray-500">{{ t('common.events.itemEffect') }}</dt><dd class="text-right font-medium">{{ item.effect?.kind && item.effect.kind !== 'none' ? t(item.effect.kind === 'usage_credit' ? 'common.events.usageCredit' : 'common.events.actions.' + item.effect.kind) : t('common.events.noEffect') }}</dd></div>
    <div v-if="item.use_mode === 'active'" class="flex justify-between gap-4"><dt class="text-gray-500">{{ t('common.inventory.requiresEvent') }}</dt><dd class="font-medium">{{ t(item.requires_event === false ? 'common.inventory.immediateUse' : 'common.inventory.eventUse') }}</dd></div>
    <template v-if="item.effect?.kind === 'usage_credit' || item.initial_credit !== undefined">
      <div class="flex justify-between gap-4"><dt class="text-gray-500">{{ t('common.events.creditAmount') }}</dt><dd class="font-medium tabular-nums">${{ money(item.initial_credit ?? item.effect?.credit) }}</dd></div>
      <div v-if="item.remaining_credit !== undefined" class="flex justify-between gap-4"><dt class="text-gray-500">{{ t('common.inventory.remainingCredit') }}</dt><dd class="font-medium tabular-nums">${{ money(item.remaining_credit) }}</dd></div>
      <template v-if="item.effect?.kind === 'usage_credit'">
        <div class="flex justify-between gap-4"><dt class="text-gray-500">{{ t('common.events.creditMinPercent') }}</dt><dd class="font-medium">{{ item.effect.min_percent }}%</dd></div>
        <div class="flex justify-between gap-4"><dt class="text-gray-500">{{ t('common.events.creditExhaustPercent') }}</dt><dd class="font-medium">{{ item.effect.exhaust_percent }}%</dd></div>
      </template>
    </template>
    <div v-else-if="item.effect?.kind === 'grant_balance'" class="flex justify-between gap-4"><dt class="text-gray-500">{{ t('common.events.effectBalance') }}</dt><dd class="font-medium tabular-nums">+${{ item.effect.amount }}</dd></div>
    <div v-else-if="item.effect?.kind === 'grant_points'" class="flex justify-between gap-4"><dt class="text-gray-500">{{ t('common.events.effectPoints') }}</dt><dd class="font-medium">+{{ item.effect.points }}</dd></div>
    <div v-else-if="item.effect?.kind === 'grant_item'" class="flex justify-between gap-4"><dt class="text-gray-500">{{ t('common.events.effectItem') }}</dt><dd class="text-right font-medium">{{ item.effect.item_name }} ×{{ item.effect.quantity }}</dd></div>
    <div class="flex justify-between gap-4"><dt class="text-gray-500">{{ t('common.inventory.expiryTime') }}</dt><dd class="text-right font-medium">{{ item.expires_at ? new Date(item.expires_at).toLocaleString() : t(item.expired ? 'common.inventory.expired' : 'common.inventory.permanent') }}</dd></div>
  </dl>
</template>
