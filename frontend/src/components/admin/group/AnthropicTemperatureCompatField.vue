<template>
  <div class="space-y-3 border-t border-gray-200 pt-4 dark:border-dark-600">
    <div class="flex items-center justify-between gap-3">
      <div>
        <label :id="`${idPrefix}-label`" class="input-label mb-0">{{ t('admin.groups.temperatureCompat.title') }}</label>
        <p class="input-hint">{{ t('admin.groups.temperatureCompat.hint') }}</p>
      </div>
      <Toggle :model-value="modelValue.enabled" :aria-labelledby="`${idPrefix}-label`" @update:model-value="update({ enabled: $event })" />
    </div>
    <div v-if="modelValue.enabled" class="space-y-3">
      <div>
        <label :for="`${idPrefix}-mode`" class="input-label">{{ t('admin.groups.temperatureCompat.action') }}</label>
        <select :id="`${idPrefix}-mode`" v-model="action" class="input">
          <option value="replace">{{ t('admin.groups.temperatureCompat.replace') }}</option>
          <option value="remove">{{ t('admin.groups.temperatureCompat.remove') }}</option>
        </select>
      </div>
      <AnthropicCompatModelScope
        v-if="modelValue.remove"
        :id-prefix="idPrefix"
        :all-models="!!modelValue.all_models"
        :models="modelValue.models"
        :invalid="invalid"
        @update:all-models="update({ all_models: $event })"
        @update:models="update({ models: $event })"
      />
      <div v-else>
        <label :for="`${idPrefix}-value`" class="input-label">{{ t('admin.groups.temperatureCompat.value') }}</label>
        <input :id="`${idPrefix}-value`" v-model.number="temperature" type="number" min="0" max="1" step="any" class="input" :aria-invalid="invalid || undefined" :aria-describedby="invalid ? `${idPrefix}-error` : `${idPrefix}-hint`" />
        <p :id="`${idPrefix}-hint`" class="input-hint">{{ t('admin.groups.temperatureCompat.valueHint') }}</p>
        <p v-if="invalid" :id="`${idPrefix}-error`" class="text-sm text-red-600" role="alert">{{ t('admin.groups.temperatureCompat.invalidValue') }}</p>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AnthropicCompatModelScope from './AnthropicCompatModelScope.vue'
import Toggle from '@/components/common/Toggle.vue'
import type { AnthropicTemperatureCompat } from '@/types'

const props = defineProps<{ modelValue: AnthropicTemperatureCompat; idPrefix: string }>()
const emit = defineEmits<{ 'update:modelValue': [value: AnthropicTemperatureCompat] }>()
const { t } = useI18n()
const showValidation = ref(false)
const update = (patch: Partial<AnthropicTemperatureCompat>) => emit('update:modelValue', { ...props.modelValue, ...patch })
const action = computed({
  get: () => props.modelValue.remove ? 'remove' : 'replace',
  set: (mode: string) => {
    const { enabled, temperature } = props.modelValue
    if (mode === 'remove') {
      const valid = Number.isFinite(temperature) && temperature >= 0 && temperature <= 1
      update({ remove: true, all_models: true, temperature: valid ? temperature : 1 })
    } else {
      emit('update:modelValue', { enabled, temperature })
    }
  },
})
const temperature = computed({
  get: () => props.modelValue.temperature,
  set: (value: number | string) => update({ temperature: typeof value === 'number' ? value : Number.NaN }),
})
const invalid = computed(() => {
  const cfg = props.modelValue
  if (!showValidation.value || !cfg.enabled) return false
  if (cfg.remove) return !cfg.all_models && !cfg.models?.length
  return !Number.isFinite(cfg.temperature) || cfg.temperature < 0 || cfg.temperature > 1
})

defineExpose({
  validate: () => { showValidation.value = true; return !invalid.value },
  resetValidation: () => { showValidation.value = false },
})
</script>
