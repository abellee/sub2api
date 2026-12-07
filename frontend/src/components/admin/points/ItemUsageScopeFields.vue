<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { fetchItemUsageOptions, type ItemUsageScope, type ItemDeductionLimit } from '@/api/pointsShop'
import { isItemDeductionLimitValid, itemDeductionLimits } from '@/utils/itemTimeWindow'
import { usageRequestTypes, usageBillingModes, usageRequestTypeLabel, usageBillingModeLabel } from '@/utils/usageFilterOptions'
import ItemTimeWindowFields from './ItemTimeWindowFields.vue'
import { itemScopeModelName } from '@/api/itemUsageNames'

const props = defineProps<{ modelValue: ItemUsageScope; disabled?: boolean; credit?: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: ItemUsageScope] }>()
const { t } = useI18n()
const models = ref<string[]>([]), groups = ref<{ id: number; name: string }[]>([])
const modelSearch = ref(''), groupSearch = ref(''), loading = ref(false), failed = ref(false)
const modelOptions = computed(() => [...new Set([...models.value, ...(props.modelValue.models || [])])].filter(model => (itemScopeModelName(model) || t('common.inventory.modelNameUnavailable')).toLowerCase().includes(modelSearch.value.toLowerCase())))
const groupOptions = computed(() => groups.value.filter(group => group.name.toLowerCase().includes(groupSearch.value.toLowerCase())))
function toggle(field: 'models' | 'request_types' | 'billing_modes' | 'group_ids', value: string | number, checked: boolean) {
  const selected: (string | number)[] = [...(props.modelValue[field] || [])]
  emit('update:modelValue', { ...props.modelValue, [field]: checked ? [...selected, value] : selected.filter(item => item !== value) })
}
async function load() {
  loading.value = true; failed.value = false
  try { const result = await fetchItemUsageOptions(); models.value = result.models; groups.value = result.groups }
  catch { failed.value = true }
  finally { loading.value = false }
}
function setMetric(field: 'cache_rate_below' | 'first_token_above_ms', value?: number) {
  const scope = { ...props.modelValue }
  if (value === undefined) delete scope[field]
  else scope[field] = value
  emit('update:modelValue', scope)
}
const limits = computed(() => itemDeductionLimits(props.modelValue))
function setLimits(value: ItemDeductionLimit[]) {
  const scope = { ...props.modelValue }
  delete scope.deduction_limit
  if (value.length) scope.deduction_limits = value
  else delete scope.deduction_limits
  emit('update:modelValue', scope)
}
function addLimit() { if (limits.value.length < 20) setLimits([...limits.value, { duration: 1, unit: 'hour', amount: '1' }]) }
function updateLimit(index: number, value: Partial<ItemDeductionLimit>) {
  setLimits(limits.value.map((limit, i) => i === index ? { ...limit, ...value } : limit))
}
onMounted(load)
</script>

<template>
  <section class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700" data-testid="item-usage-scope">
    <h4 class="font-medium">{{ t('common.inventory.usageScope') }}</h4>
    <p class="text-xs text-gray-500">{{ t('common.inventory.scopeHint') }}</p>
    <p v-if="loading" role="status" class="text-xs">{{ t('common.loading') }}</p>
    <p v-if="failed" role="alert" class="text-xs text-amber-600">{{ t('common.pointsCatalog.loadError') }} <button type="button" class="underline" @click="load">{{ t('common.tryAgain') }}</button></p>
    <div class="grid gap-4 sm:grid-cols-2">
      <fieldset><legend class="input-label">{{ t('usage.model') }}</legend><label class="mb-2 flex items-center gap-2 text-sm"><input type="checkbox" data-scope-all="models" :checked="!modelValue.models?.length" :disabled="disabled" @change="emit('update:modelValue', { ...modelValue, models: [] })" />{{ t('common.all') }}</label><input v-model="modelSearch" class="input mb-2" :aria-label="t('common.inventory.searchModels')" :placeholder="t('common.searchPlaceholder')" /><div class="max-h-36 space-y-2 overflow-auto"><label v-for="model in modelOptions" :key="model" class="flex items-center gap-2 text-sm"><input type="checkbox" data-scope="models" :value="model" :checked="modelValue.models?.includes(model)" :disabled="disabled" @change="toggle('models', model, ($event.target as HTMLInputElement).checked)" /><span class="break-words">{{ itemScopeModelName(model) || t('common.inventory.modelNameUnavailable') }}</span></label></div></fieldset>
      <fieldset><legend class="input-label">{{ t('admin.usage.group') }}</legend><label class="mb-2 flex items-center gap-2 text-sm"><input type="checkbox" data-scope-all="group_ids" :checked="!modelValue.group_ids?.length" :disabled="disabled" @change="emit('update:modelValue', { ...modelValue, group_ids: [] })" />{{ t('common.all') }}</label><input v-model="groupSearch" class="input mb-2" :aria-label="t('common.inventory.searchGroups')" :placeholder="t('common.searchPlaceholder')" /><div class="max-h-36 space-y-2 overflow-auto"><label v-for="group in groupOptions" :key="group.id" class="flex items-center gap-2 text-sm"><input type="checkbox" data-scope="group_ids" :value="group.id" :checked="modelValue.group_ids?.includes(group.id)" :disabled="disabled" @change="toggle('group_ids', group.id, ($event.target as HTMLInputElement).checked)" /><span>{{ group.name }}</span></label></div></fieldset>
      <fieldset><legend class="input-label">{{ t('usage.type') }}</legend><label class="mb-2 flex items-center gap-2 text-sm"><input type="checkbox" data-scope-all="request_types" :checked="!modelValue.request_types?.length" :disabled="disabled" @change="emit('update:modelValue', { ...modelValue, request_types: [] })" />{{ t('common.all') }}</label><div class="space-y-2"><label v-for="value in usageRequestTypes" :key="value" class="flex items-center gap-2 text-sm"><input type="checkbox" data-scope="request_types" :value="value" :checked="modelValue.request_types?.includes(value)" :disabled="disabled" @change="toggle('request_types', value, ($event.target as HTMLInputElement).checked)" />{{ usageRequestTypeLabel(value, t) }}</label></div></fieldset>
      <fieldset><legend class="input-label">{{ t('admin.usage.billingMode') }}</legend><label class="mb-2 flex items-center gap-2 text-sm"><input type="checkbox" data-scope-all="billing_modes" :checked="!modelValue.billing_modes?.length" :disabled="disabled" @change="emit('update:modelValue', { ...modelValue, billing_modes: [] })" />{{ t('common.all') }}</label><div class="space-y-2"><label v-for="value in usageBillingModes" :key="value" class="flex items-center gap-2 text-sm"><input type="checkbox" data-scope="billing_modes" :value="value" :checked="modelValue.billing_modes?.includes(value)" :disabled="disabled" @change="toggle('billing_modes', value, ($event.target as HTMLInputElement).checked)" />{{ usageBillingModeLabel(value, t) }}</label></div></fieldset>
    </div>
    <div class="grid gap-3 border-t border-gray-200 pt-4 dark:border-dark-700 sm:grid-cols-2">
      <div><label class="flex items-center gap-2 text-sm"><input type="checkbox" data-testid="enable-cache-rate" :checked="modelValue.cache_rate_below !== undefined" :disabled="disabled" @change="setMetric('cache_rate_below', ($event.target as HTMLInputElement).checked ? 50 : undefined)" />{{ t('common.inventory.cacheRateBelow') }}</label><input v-if="modelValue.cache_rate_below !== undefined" class="input mt-2" data-testid="cache-rate-below" type="number" min="0" max="100" step="0.01" :value="modelValue.cache_rate_below" :disabled="disabled" :aria-label="t('common.inventory.cacheRateBelow')" @input="setMetric('cache_rate_below', ($event.target as HTMLInputElement).value === '' ? NaN : Number(($event.target as HTMLInputElement).value))" /></div>
      <div><label class="flex items-center gap-2 text-sm"><input type="checkbox" data-testid="enable-first-token" :checked="modelValue.first_token_above_ms !== undefined" :disabled="disabled" @change="setMetric('first_token_above_ms', ($event.target as HTMLInputElement).checked ? 1000 : undefined)" />{{ t('common.inventory.firstTokenAbove') }}</label><input v-if="modelValue.first_token_above_ms !== undefined" class="input mt-2" data-testid="first-token-above" type="number" min="0" max="2147483.647" step="0.001" :value="modelValue.first_token_above_ms / 1000" :disabled="disabled" :aria-label="t('common.inventory.firstTokenAbove')" @input="setMetric('first_token_above_ms', ($event.target as HTMLInputElement).value === '' ? NaN : Math.round(Number(($event.target as HTMLInputElement).value) * 1000))" /></div>
    </div>
    <label class="flex items-center gap-2 text-sm"><input type="checkbox" data-testid="item-long-context-only" :checked="!!modelValue.long_context_only" :disabled="disabled" @change="emit('update:modelValue', { ...modelValue, long_context_only: ($event.target as HTMLInputElement).checked })" />{{ t('common.inventory.longContextOnly') }}</label>
    <p class="text-xs text-gray-500">{{ t('common.inventory.longContextHint') }}</p>
    <p class="text-xs text-gray-500">{{ t('common.inventory.metricHint') }}</p>
    <section v-if="credit || limits.length" class="space-y-3 border-t border-gray-200 pt-4 dark:border-dark-700" data-testid="item-deduction-limit">
      <label class="flex items-center gap-2 text-sm"><input type="checkbox" data-testid="enable-deduction-limit" :checked="!!limits.length" :disabled="disabled" @change="($event.target as HTMLInputElement).checked ? addLimit() : setLimits([])" />{{ t('common.inventory.deductionLimit') }}</label>
      <div v-for="(limit, index) in limits" :key="index" class="space-y-2 rounded-lg border border-gray-200 p-3 dark:border-dark-700" data-testid="deduction-limit-row"><div class="grid gap-3 sm:grid-cols-3">
        <label><span class="input-label">{{ t('common.inventory.limitDuration') }}</span><input class="input" data-testid="deduction-limit-duration" type="number" min="1" :max="limit.unit === 'hour' ? 87600 : 3650" step="1" :value="limit.duration" :disabled="disabled" @input="updateLimit(index, { duration: Number(($event.target as HTMLInputElement).value) })" /></label>
        <label><span class="input-label">{{ t('common.inventory.limitUnit') }}</span><select class="input" data-testid="deduction-limit-unit" :value="limit.unit" :disabled="disabled" @change="updateLimit(index, { unit: ($event.target as HTMLSelectElement).value as 'hour' | 'day' })"><option value="hour">{{ t('common.inventory.limitUnits.hour') }}</option><option value="day">{{ t('common.inventory.limitUnits.day') }}</option></select></label>
        <label><span class="input-label">{{ t('common.inventory.limitAmount') }}</span><input class="input" data-testid="deduction-limit-amount" type="text" inputmode="decimal" :value="limit.amount" :disabled="disabled" @input="updateLimit(index, { amount: ($event.target as HTMLInputElement).value })" /></label>
      </div>
        <button type="button" class="text-xs text-red-600" data-testid="remove-deduction-limit" :disabled="disabled" @click="setLimits(limits.filter((_, i) => i !== index))">{{ t('common.delete') }}</button>
      </div>
      <button v-if="limits.length" type="button" class="btn btn-secondary btn-sm" data-testid="add-deduction-limit" :disabled="disabled || limits.length >= 20" @click="addLimit">{{ t('common.inventory.addDeductionLimit') }}</button>
      <p class="text-xs text-gray-500">{{ t('common.inventory.deductionLimitHint') }}</p>
      <p v-if="!limits.every(isItemDeductionLimitValid)" role="alert" class="text-xs text-red-600">{{ t('common.inventory.invalidDeductionLimit') }}</p>
    </section>
    <ItemTimeWindowFields :model-value="modelValue.time_window" :disabled="disabled" @update:model-value="emit('update:modelValue', { ...modelValue, time_window: $event })" />
  </section>
</template>
