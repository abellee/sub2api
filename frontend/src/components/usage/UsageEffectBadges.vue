<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Decimal from 'decimal.js'
import pointsIcon from '@/assets/icons/points-image-color.svg'
import { pointsAssetURL } from '@/api/pointsShop'
import type { UsageEffect, UsageItemMetadata } from '@/api/usageEffects'

defineProps<{ effects: UsageEffect[]; items: Record<number, UsageItemMetadata> }>()
const { t } = useI18n()

function itemAsset(effect: UsageEffect, items: Record<number, UsageItemMetadata>) {
  const item = effect.item_id ? items[effect.item_id] : undefined
  if (effect.kind === 'cost' && effect.remaining_credit !== undefined) {
    try {
      if (new Decimal(effect.remaining_credit).isZero()) return item?.expired_asset || item?.active_asset || item?.cover_asset
    } catch { /* Older receipts may not contain a valid remaining amount. */ }
  }
  return item?.active_asset || item?.cover_asset
}
</script>

<template>
  <div v-if="effects.length" class="usage-effect-badges">
    <span v-for="effect in effects" :key="effect.effect_id" class="usage-effect-badge"
      :title="effect.kind === 'points' ? t('usage.effectPoints') : items[effect.item_id || 0]?.name || t('usage.effectItemFallback', { id: effect.item_id })">
      <img v-if="effect.kind === 'points'" :src="pointsIcon" :alt="t('usage.effectPoints')" />
      <img v-else-if="itemAsset(effect, items)" :src="pointsAssetURL(itemAsset(effect, items)!)" :alt="items[effect.item_id || 0]?.name || ''" />
      <span v-else class="usage-effect-missing">{{ t('usage.effectItemFallback', { id: effect.item_id }) }}</span>
      <span>{{ effect.kind === 'points' ? `+${effect.value}` : effect.kind === 'item' ? `×${effect.value}` : effect.value }}</span>
    </span>
  </div>
</template>

<style scoped>
.usage-effect-badges{display:flex;flex-wrap:wrap;align-items:center;gap:4px 8px;margin-top:4px}
.usage-effect-badge{display:inline-flex;align-items:center;gap:4px;white-space:nowrap;font-size:11px;color:inherit;font-variant-numeric:tabular-nums}
.usage-effect-badge img{width:18px;height:18px;object-fit:contain;flex-shrink:0}
.usage-effect-missing{color:var(--studio-muted,#69748d)}
</style>
