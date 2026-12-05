<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { ItemGrant } from '@/api/inventory'
import LotteryWinModal from '@/components/lottery/LotteryWinModal.vue'
import PointsAssetPreview from './PointsAssetPreview.vue'
import ItemDetailsTabs from './ItemDetailsTabs.vue'

defineProps<{ grant: ItemGrant | null; preview?: boolean; zIndex?: number }>()
const emit = defineEmits<{ close: []; view: [] }>()
const { t } = useI18n()
</script>

<template>
  <LotteryWinModal :key="grant?.id" :win="null" :show="!!grant" :on-lottery-page="false" :title="t('common.inventory.receivedTitle')" :z-index="zIndex" anchor-top>
    <template #art>
      <div v-if="grant" class="grant-art" data-testid="item-grant-animation">
        <PointsAssetPreview :asset="grant.general_animation_asset || grant.cover_asset" :animation="!!grant.general_animation_asset" :fallback-asset="grant.cover_asset" />
      </div>
    </template>
    <template #content>
      <div v-if="grant" data-testid="item-grant-result">
        <p class="mt-2 text-lg font-semibold text-primary-600 dark:text-primary-300">{{ grant.name }} <span class="tabular-nums">×{{ grant.quantity }}</span></p>
        <ItemDetailsTabs class="mt-3" data-testid="item-grant-properties" :item="grant" />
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
