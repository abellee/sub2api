<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Decimal from 'decimal.js'
import type { ItemGrant } from '@/api/inventory'
import LotteryWinModal from '@/components/lottery/LotteryWinModal.vue'
import PointsAssetPreview from './PointsAssetPreview.vue'
import ItemUsageScopeSummary from './ItemUsageScopeSummary.vue'

defineProps<{ grant: ItemGrant | null; preview?: boolean }>()
const emit = defineEmits<{ close: []; view: [] }>()
const { t } = useI18n()
function money(value?: string) {
  try { const amount = new Decimal(value || '0'); return amount.toFixed(Math.max(2, amount.decimalPlaces())) } catch { return value }
}
</script>

<template>
  <LotteryWinModal :key="grant?.id" :win="null" :show="!!grant" :on-lottery-page="false" :title="t('common.inventory.receivedTitle')">
    <template #art>
      <div v-if="grant" class="grant-art" data-testid="item-grant-animation">
        <PointsAssetPreview :asset="grant.general_animation_asset || grant.cover_asset" :animation="!!grant.general_animation_asset" :fallback-asset="grant.cover_asset" />
      </div>
    </template>
    <template #content>
      <div v-if="grant" data-testid="item-grant-result">
        <p class="mt-2 text-lg font-semibold text-primary-600 dark:text-primary-300">{{ grant.name }} <span class="tabular-nums">×{{ grant.quantity }}</span></p>
        <p v-if="grant.description" class="mt-2 break-words text-sm text-gray-500 dark:text-dark-400">{{ grant.description }}</p>
        <dl class="mt-4 space-y-2 rounded-xl border border-gray-200 p-4 text-left text-sm dark:border-dark-700" data-testid="item-grant-properties">
          <div class="flex justify-between gap-4"><dt class="text-gray-500">{{ t('common.events.itemEffect') }}</dt><dd class="text-right font-medium">{{ grant.effect?.kind && grant.effect.kind !== 'none' ? t(grant.effect.kind === 'usage_credit' ? 'common.events.usageCredit' : 'common.events.actions.' + grant.effect.kind) : t('common.events.noEffect') }}</dd></div>
          <template v-if="grant.effect?.kind === 'usage_credit'">
            <div class="flex justify-between gap-4"><dt class="text-gray-500">{{ t('common.events.creditAmount') }}</dt><dd class="font-medium tabular-nums">${{ money(grant.effect.credit) }}</dd></div>
            <div class="flex justify-between gap-4"><dt class="text-gray-500">{{ t('common.events.creditMinPercent') }}</dt><dd class="font-medium">{{ grant.effect.min_percent }}%</dd></div>
            <div class="flex justify-between gap-4"><dt class="text-gray-500">{{ t('common.events.creditExhaustPercent') }}</dt><dd class="font-medium">{{ grant.effect.exhaust_percent }}%</dd></div>
          </template>
          <div v-else-if="grant.effect?.kind === 'grant_points'" class="flex justify-between gap-4"><dt class="text-gray-500">{{ t('common.events.effectPoints') }}</dt><dd class="font-medium">+{{ grant.effect.points }}</dd></div>
          <div v-else-if="grant.effect?.kind === 'grant_item'" class="flex justify-between gap-4"><dt class="text-gray-500">{{ t('common.events.effectItem') }}</dt><dd class="text-right font-medium">{{ grant.effect.item_name }} ×{{ grant.effect.quantity }}</dd></div>
          <div class="flex justify-between gap-4"><dt class="text-gray-500">{{ t('common.inventory.expiryTime') }}</dt><dd class="text-right font-medium">{{ grant.expires_at ? new Date(grant.expires_at).toLocaleString() : t('common.inventory.permanent') }}</dd></div>
        </dl>
        <div class="mt-3 text-left"><ItemUsageScopeSummary :scope="grant.usage_scope" /></div>
        <div class="mt-4 rounded-xl bg-primary-50 px-4 py-3 text-sm text-primary-800 dark:bg-primary-900/30 dark:text-primary-200">
          <p>{{ t(preview ? 'common.inventory.receivedPreviewHint' : 'common.inventory.receivedHint') }}</p>
        </div>
      </div>
    </template>
    <template #actions>
      <button type="button" class="btn btn-secondary flex-1" data-testid="item-grant-close" @click="emit('close')">{{ t('common.close') }}</button>
      <button v-if="!preview" type="button" class="btn btn-primary flex-1" data-testid="item-grant-view" @click="emit('view')">{{ t('common.inventory.viewItems') }}</button>
    </template>
  </LotteryWinModal>
</template>

<style scoped>
.grant-art { position: relative; width: 100%; height: 100%; padding: 6px; filter: drop-shadow(0 12px 16px rgba(217,119,6,.2)); }
</style>
