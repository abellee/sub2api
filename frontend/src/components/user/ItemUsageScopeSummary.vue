<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { ItemUsageScope } from '@/api/pointsShop'
import { usageRequestTypeLabel, usageBillingModeLabel } from '@/utils/usageFilterOptions'
defineProps<{ scope?: ItemUsageScope }>()
const { t } = useI18n()
</script>

<template>
  <div class="space-y-1 break-words text-xs text-gray-500" data-testid="item-scope-summary">
    <p v-if="scope?.models?.length">{{ t('usage.model') }}：{{ scope.models.join('、') }}</p>
    <p v-if="scope?.request_types?.length">{{ t('usage.type') }}：{{ scope.request_types.map(value => usageRequestTypeLabel(value, t)).join('、') }}</p>
    <p v-if="scope?.billing_modes?.length">{{ t('admin.usage.billingMode') }}：{{ scope.billing_modes.map(value => usageBillingModeLabel(value, t)).join('、') }}</p>
    <p v-if="scope?.group_ids?.length">{{ t('admin.usage.group') }}：{{ scope.group_ids.map(id => '#' + id).join('、') }}</p>
    <p v-if="!scope?.models?.length && !scope?.request_types?.length && !scope?.billing_modes?.length && !scope?.group_ids?.length">{{ t('common.inventory.unrestrictedScope') }}</p>
  </div>
</template>
