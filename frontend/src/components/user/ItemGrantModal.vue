<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { ItemGrant } from '@/api/inventory'
import LotteryWinModal from '@/components/lottery/LotteryWinModal.vue'
import PointsAssetPreview from './PointsAssetPreview.vue'
import ItemUsageScopeSummary from './ItemUsageScopeSummary.vue'
import ItemProperties from './ItemProperties.vue'

defineProps<{ grant: ItemGrant | null; preview?: boolean }>()
const emit = defineEmits<{ close: []; view: [] }>()
const { t } = useI18n()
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
        <div class="mt-2 max-h-[min(40dvh,20rem)] overflow-y-auto overscroll-contain pr-2" tabindex="0" role="region" :aria-label="t('common.inventory.detailsTitle')" data-testid="item-grant-attributes">
          <p v-if="grant.description" class="break-words text-sm text-gray-500 dark:text-dark-400">{{ grant.description }}</p>
          <div class="mt-4" data-testid="item-grant-properties"><ItemProperties :item="grant" /></div>
          <div class="mt-3 text-left"><ItemUsageScopeSummary :scope="grant.usage_scope" /></div>
        </div>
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
