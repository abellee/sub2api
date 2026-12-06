<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { itemDeductionLimits } from '@/utils/itemTimeWindow'
import type { ItemUsageScope } from '@/api/pointsShop'
import { usageRequestTypeLabel, usageBillingModeLabel } from '@/utils/usageFilterOptions'
defineProps<{ scope?: ItemUsageScope }>()
const { t } = useI18n()
</script>

<template>
  <div class="space-y-1 break-words text-xs text-gray-500" data-testid="item-scope-summary">
    <p>{{ t('usage.model') }}：{{ scope?.models?.length ? scope.models.join('、') : t('common.all') }}</p>
    <p>{{ t('usage.type') }}：{{ scope?.request_types?.length ? scope.request_types.map(value => usageRequestTypeLabel(value, t)).join('、') : t('common.all') }}</p>
    <p>{{ t('admin.usage.billingMode') }}：{{ scope?.billing_modes?.length ? scope.billing_modes.map(value => usageBillingModeLabel(value, t)).join('、') : t('common.all') }}</p>
    <p>{{ t('admin.usage.group') }}：{{ scope?.group_ids?.length ? scope.group_ids.map(id => '#' + id).join('、') : t('common.all') }}</p>
    <p v-if="scope?.time_window" data-testid="item-time-summary">{{ t('common.inventory.availableTime') }}：{{ t('common.inventory.timeModes.' + scope.time_window.mode) }} <template v-if="scope.time_window.mode !== 'daily'">{{ scope.time_window.start_date }}<template v-if="scope.time_window.mode === 'date_range'"> ~ {{ scope.time_window.end_date }}</template> · </template>{{ scope.time_window.start_time }}–{{ scope.time_window.end_time }}（{{ t('common.inventory.beijingTime') }}）</p>
    <p v-else>{{ t('common.inventory.availableTime') }}：{{ t('common.inventory.anyTime') }}</p>
    <p v-if="scope?.long_context_only">{{ t('common.inventory.longContextOnly') }}</p>
    <p v-if="scope?.cache_rate_below !== undefined">{{ t('common.inventory.cacheRateBelow') }}：{{ scope.cache_rate_below }}%</p>
    <p v-if="scope?.first_token_above_ms !== undefined">{{ t('common.inventory.firstTokenAbove') }}：{{ scope.first_token_above_ms / 1000 }}</p>
    <p v-for="(limit, index) in itemDeductionLimits(scope)" :key="index" data-testid="item-limit-summary">{{ t('common.inventory.deductionLimitSummary', { duration: limit.duration, unit: t('common.inventory.limitUnits.' + limit.unit), amount: limit.amount }) }}</p>
  </div>
</template>
