<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { ConfigProvider as AConfigProvider, Select as ASelect, DatePicker as ADatePicker, TimePicker as ATimePicker, theme } from 'ant-design-vue'
import zhCN from 'ant-design-vue/es/locale/zh_CN'
import enUS from 'ant-design-vue/es/locale/en_US'
import 'dayjs/locale/zh-cn'
import { useTheme } from '@/composables/useTheme'
import type { ItemTimeWindow } from '@/api/pointsShop'
import { isItemTimeWindowValid } from '@/utils/itemTimeWindow'

const props = defineProps<{ modelValue?: ItemTimeWindow | null; disabled?: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: ItemTimeWindow | null] }>()
const { t, locale } = useI18n()
const { isDark } = useTheme()
const ARangePicker = ADatePicker.RangePicker
const antTheme = computed(() => ({ algorithm: isDark.value ? theme.darkAlgorithm : theme.defaultAlgorithm, token: { colorPrimary: '#7c6fff', zIndexPopupBase: 2300 } }))
const modeOptions = computed(() => [{ value: '', label: t('common.inventory.anyTime') }, ...(['daily', 'date', 'date_range'] as const).map(value => ({ value, label: t('common.inventory.timeModes.' + value) }))])
function changeMode(value: string) {
  if (!value) { emit('update:modelValue', null); return }
  if (!['daily', 'date', 'date_range'].includes(value)) return
  const window: ItemTimeWindow = { mode: value as ItemTimeWindow['mode'], start_time: props.modelValue?.start_time || '09:00', end_time: props.modelValue?.end_time || '18:00' }
  if (value !== 'daily') window.start_date = props.modelValue?.start_date || ''
  if (value === 'date_range') window.end_date = props.modelValue?.end_date || window.start_date
  emit('update:modelValue', window)
}
function update(field: keyof ItemTimeWindow, value: string) {
  if (props.modelValue) emit('update:modelValue', { ...props.modelValue, [field]: value })
}
function updateDates(_value: unknown, dateString: [string, string]) {
  if (props.modelValue) emit('update:modelValue', { ...props.modelValue, start_date: dateString?.[0] || '', end_date: dateString?.[1] || '' })
}
</script>

<template>
  <AConfigProvider :locale="locale === 'zh' ? zhCN : enUS" :theme="antTheme">
    <section class="space-y-3 border-t border-gray-200 pt-4 dark:border-dark-700" data-testid="item-time-window">
      <div><span class="input-label">{{ t('common.inventory.availableTime') }}</span><ASelect class="w-full" data-testid="item-time-mode" :value="modelValue?.mode || ''" :options="modeOptions" :disabled="disabled" :aria-label="t('common.inventory.availableTime')" @change="changeMode(String($event ?? ''))" /></div>
      <div v-if="modelValue" class="grid gap-3 sm:grid-cols-2">
        <div v-if="modelValue.mode !== 'daily'" class="sm:col-span-2"><span class="input-label">{{ t(modelValue.mode === 'date' ? 'common.inventory.onDate' : 'common.inventory.timeModes.date_range') }}</span>
          <ADatePicker v-if="modelValue.mode === 'date'" class="w-full" data-testid="item-time-date" :value="modelValue.start_date || undefined" value-format="YYYY-MM-DD" format="YYYY-MM-DD" :disabled="disabled" :allow-clear="false" @change="update('start_date', String($event || ''))" />
          <ARangePicker v-else class="w-full" data-testid="item-time-dates" :value="modelValue.start_date && modelValue.end_date ? [modelValue.start_date, modelValue.end_date] : undefined" value-format="YYYY-MM-DD" format="YYYY-MM-DD" :disabled="disabled" :allow-clear="false" @change="updateDates" />
        </div>
        <div><span class="input-label">{{ t('common.inventory.startTime') }}</span><ATimePicker class="w-full" data-testid="item-time-start" :value="modelValue.start_time" value-format="HH:mm" format="HH:mm" :disabled="disabled" :allow-clear="false" :aria-label="t('common.inventory.startTime')" @change="update('start_time', String($event || ''))" /></div>
        <div><span class="input-label">{{ t('common.inventory.endTime') }}</span><ATimePicker class="w-full" data-testid="item-time-end" :value="modelValue.end_time" value-format="HH:mm" format="HH:mm" :disabled="disabled" :allow-clear="false" :aria-label="t('common.inventory.endTime')" @change="update('end_time', String($event || ''))" /></div>
      </div>
      <p class="text-xs text-gray-500">{{ t('common.inventory.timeWindowHint') }}</p>
      <p v-if="modelValue && !isItemTimeWindowValid(modelValue)" role="alert" class="text-xs text-red-600">{{ t('common.inventory.invalidTimeWindow') }}</p>
    </section>
  </AConfigProvider>
</template>
