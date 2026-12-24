<template>
  <div class="flex flex-wrap gap-4">
    <label class="flex items-center gap-2 text-sm">
      <input type="radio" :name="`${idPrefix}-scope`" :checked="allModels" @change="emit('update:allModels', true)" />
      {{ t('admin.groups.compatScope.allModels') }}
    </label>
    <label class="flex items-center gap-2 text-sm">
      <input type="radio" :name="`${idPrefix}-scope`" :checked="!allModels" @change="emit('update:allModels', false)" />
      {{ t('admin.groups.compatScope.selectedModels') }}
    </label>
  </div>
  <div v-if="!allModels">
    <label :for="`${idPrefix}-models`" class="input-label">{{ t('admin.groups.compatScope.models') }}</label>
    <textarea :id="`${idPrefix}-models`" v-model="modelText" class="input font-mono" rows="3" :placeholder="'claude-sonnet-5-5\nclaude-opus-5-5'" :aria-invalid="invalid || undefined" :aria-describedby="invalid ? `${idPrefix}-error` : undefined" />
    <p class="input-hint">{{ t('admin.groups.compatScope.modelsHint') }}</p>
    <p v-if="invalid" :id="`${idPrefix}-error`" class="text-sm text-red-600" role="alert">{{ t('admin.groups.compatScope.selectAtLeastOne') }}</p>
  </div>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

const props = defineProps<{ idPrefix: string; allModels: boolean; models?: string[]; invalid: boolean }>()
const emit = defineEmits<{ 'update:allModels': [value: boolean]; 'update:models': [value: string[]] }>()
const { t } = useI18n()
const parseModels = (text: string) => [...new Set(text.split(/[\s,，]+/).filter(Boolean))]
const modelText = ref((props.models ?? []).join('\n'))
watch(modelText, text => emit('update:models', parseModels(text)))
watch(() => props.models, models => {
  if (JSON.stringify(parseModels(modelText.value)) !== JSON.stringify(models ?? [])) {
    modelText.value = (models ?? []).join('\n')
  }
}, { deep: true })
</script>
