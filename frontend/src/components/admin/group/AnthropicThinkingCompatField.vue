<template>
  <div class="space-y-3 border-t border-gray-200 pt-4 dark:border-dark-600">
    <div class="flex items-center justify-between gap-3">
      <div>
        <label :id="`${idPrefix}-label`" class="input-label mb-0">{{ t('admin.groups.thinkingCompat.title') }}</label>
        <p class="input-hint">{{ t('admin.groups.thinkingCompat.hint') }}</p>
      </div>
      <Toggle :model-value="modelValue.enabled" :aria-labelledby="`${idPrefix}-label`" @update:model-value="update({ enabled: $event })" />
    </div>
    <div v-if="modelValue.enabled" class="space-y-3">
      <AnthropicCompatModelScope
        :id-prefix="idPrefix"
        :all-models="!!modelValue.all_models"
        :models="modelValue.models"
        :invalid="invalid"
        @update:all-models="update({ all_models: $event })"
        @update:models="update({ models: $event })"
      />
      <p class="input-hint">{{ t('admin.groups.thinkingCompat.limitHint') }}</p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AnthropicCompatModelScope from './AnthropicCompatModelScope.vue'
import Toggle from '@/components/common/Toggle.vue'
import type { AnthropicThinkingCompat } from '@/types'

const props = defineProps<{ modelValue: AnthropicThinkingCompat; idPrefix: string }>()
const emit = defineEmits<{ 'update:modelValue': [value: AnthropicThinkingCompat] }>()
const { t } = useI18n()
const showValidation = ref(false)
const invalid = computed(() => showValidation.value && props.modelValue.enabled && !props.modelValue.all_models && !(props.modelValue.models ?? []).length)
const update = (patch: Partial<AnthropicThinkingCompat>) => emit('update:modelValue', { ...props.modelValue, ...patch })
defineExpose({
  validate: () => { showValidation.value = true; return !invalid.value },
  resetValidation: () => { showValidation.value = false },
})
</script>
