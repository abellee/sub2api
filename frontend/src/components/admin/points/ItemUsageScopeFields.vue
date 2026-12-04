<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { fetchItemUsageOptions, type ItemUsageScope } from '@/api/pointsShop'
import { usageRequestTypes, usageBillingModes, usageRequestTypeLabel, usageBillingModeLabel } from '@/utils/usageFilterOptions'

const props = defineProps<{ modelValue: ItemUsageScope; disabled?: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: ItemUsageScope] }>()
const { t } = useI18n()
const models = ref<string[]>([]), groups = ref<{ id: number; name: string }[]>([])
const modelSearch = ref(''), groupSearch = ref(''), loading = ref(false), failed = ref(false)
const modelOptions = computed(() => [...new Set([...models.value, ...(props.modelValue.models || [])])].filter(model => model.toLowerCase().includes(modelSearch.value.toLowerCase())))
const groupOptions = computed(() => {
  const available = [...groups.value]
  for (const id of props.modelValue.group_ids || []) if (!available.some(group => group.id === id)) available.push({ id, name: `#${id}` })
  return available.filter(group => group.name.toLowerCase().includes(groupSearch.value.toLowerCase()))
})
function toggle(field: keyof ItemUsageScope, value: string | number, checked: boolean) {
  const selected: (string | number)[] = [...(props.modelValue[field] || [])]
  emit('update:modelValue', { ...props.modelValue, [field]: checked ? [...selected, value] : selected.filter(item => item !== value) })
}
async function load() {
  loading.value = true; failed.value = false
  try { const result = await fetchItemUsageOptions(); models.value = result.models; groups.value = result.groups }
  catch { failed.value = true }
  finally { loading.value = false }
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
      <fieldset><legend class="input-label">{{ t('usage.model') }}</legend><input v-model="modelSearch" class="input mb-2" :aria-label="t('common.inventory.searchModels')" :placeholder="t('common.searchPlaceholder')" /><div class="max-h-36 space-y-2 overflow-auto"><label v-for="model in modelOptions" :key="model" class="flex items-center gap-2 text-sm"><input type="checkbox" data-scope="models" :value="model" :checked="modelValue.models?.includes(model)" :disabled="disabled" @change="toggle('models', model, ($event.target as HTMLInputElement).checked)" /><span class="break-all">{{ model }}</span></label></div></fieldset>
      <fieldset><legend class="input-label">{{ t('admin.usage.group') }}</legend><input v-model="groupSearch" class="input mb-2" :aria-label="t('common.inventory.searchGroups')" :placeholder="t('common.searchPlaceholder')" /><div class="max-h-36 space-y-2 overflow-auto"><label v-for="group in groupOptions" :key="group.id" class="flex items-center gap-2 text-sm"><input type="checkbox" data-scope="group_ids" :value="group.id" :checked="modelValue.group_ids?.includes(group.id)" :disabled="disabled" @change="toggle('group_ids', group.id, ($event.target as HTMLInputElement).checked)" /><span>{{ group.name }}</span></label></div></fieldset>
      <fieldset><legend class="input-label">{{ t('usage.type') }}</legend><div class="space-y-2"><label v-for="value in usageRequestTypes" :key="value" class="flex items-center gap-2 text-sm"><input type="checkbox" data-scope="request_types" :value="value" :checked="modelValue.request_types?.includes(value)" :disabled="disabled" @change="toggle('request_types', value, ($event.target as HTMLInputElement).checked)" />{{ usageRequestTypeLabel(value, t) }}</label></div></fieldset>
      <fieldset><legend class="input-label">{{ t('admin.usage.billingMode') }}</legend><div class="space-y-2"><label v-for="value in usageBillingModes" :key="value" class="flex items-center gap-2 text-sm"><input type="checkbox" data-scope="billing_modes" :value="value" :checked="modelValue.billing_modes?.includes(value)" :disabled="disabled" @change="toggle('billing_modes', value, ($event.target as HTMLInputElement).checked)" />{{ usageBillingModeLabel(value, t) }}</label></div></fieldset>
    </div>
  </section>
</template>
