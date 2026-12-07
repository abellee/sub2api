<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { computed, ref, watch } from 'vue'
import { fetchItemUsageGroupNames, itemScopeModelName } from '@/api/itemUsageNames'
import { itemDeductionLimits } from '@/utils/itemTimeWindow'
import type { ItemUsageScope } from '@/api/pointsShop'
import { usageRequestTypeLabel, usageBillingModeLabel } from '@/utils/usageFilterOptions'
const props = defineProps<{ scope?: ItemUsageScope }>()
const { t } = useI18n()
const groupNames = ref(new Map<number, string>()), loading = ref(false)
const groupLoadFailed = ref(false)
const visibleGroups = computed(() => (props.scope?.group_ids || []).map(id => groupNames.value.get(id)).filter((name): name is string => !!name))
let version = 0
watch(() => props.scope?.group_ids, async ids => {
  const current = ++version
  groupNames.value = new Map()
  groupLoadFailed.value = false
  if (!ids?.length) { loading.value = false; return }
  loading.value = true
  try {
    const groups = await fetchItemUsageGroupNames()
    if (current === version) groupNames.value = new Map(groups.map(group => [group.id, group.name]))
  } catch { if (current === version) groupLoadFailed.value = true }
  finally { if (current === version) loading.value = false }
}, { immediate: true })
</script>

<template>
  <div class="space-y-1 break-words text-xs text-gray-500" data-testid="item-scope-summary">
    <p>{{ t('usage.model') }}：{{ scope?.models?.length ? scope.models.map(model => itemScopeModelName(model) || t('common.inventory.modelNameUnavailable')).join('、') : t('common.all') }}</p>
    <p>{{ t('usage.type') }}：{{ scope?.request_types?.length ? scope.request_types.map(value => usageRequestTypeLabel(value, t)).join('、') : t('common.all') }}</p>
    <p>{{ t('admin.usage.billingMode') }}：{{ scope?.billing_modes?.length ? scope.billing_modes.map(value => usageBillingModeLabel(value, t)).join('、') : t('common.all') }}</p>
    <p v-if="!scope?.group_ids?.length || loading || groupLoadFailed || visibleGroups.length">{{ t('admin.usage.group') }}：{{ !scope?.group_ids?.length ? t('common.all') : loading ? t('common.loading') : groupLoadFailed ? t('common.inventory.groupNameUnavailable') : visibleGroups.join('、') }}</p>
    <p v-if="scope?.time_window" data-testid="item-time-summary">{{ t('common.inventory.availableTime') }}：{{ t('common.inventory.timeModes.' + scope.time_window.mode) }} <template v-if="scope.time_window.mode !== 'daily'">{{ scope.time_window.start_date }}<template v-if="scope.time_window.mode === 'date_range'"> ~ {{ scope.time_window.end_date }}</template> · </template>{{ scope.time_window.start_time }}–{{ scope.time_window.end_time }}（{{ t('common.inventory.beijingTime') }}）</p>
    <p v-else>{{ t('common.inventory.availableTime') }}：{{ t('common.inventory.anyTime') }}</p>
    <p v-if="scope?.long_context_only">{{ t('common.inventory.longContextOnly') }}</p>
    <p v-if="scope?.cache_rate_below !== undefined">{{ t('common.inventory.cacheRateBelow') }}：{{ scope.cache_rate_below }}%</p>
    <p v-if="scope?.first_token_above_ms !== undefined">{{ t('common.inventory.firstTokenAbove') }}：{{ scope.first_token_above_ms / 1000 }}</p>
    <p v-for="(limit, index) in itemDeductionLimits(scope)" :key="index" data-testid="item-limit-summary">{{ t('common.inventory.deductionLimitSummary', { duration: limit.duration, unit: t('common.inventory.limitUnits.' + limit.unit), amount: limit.amount }) }}</p>
  </div>
</template>
