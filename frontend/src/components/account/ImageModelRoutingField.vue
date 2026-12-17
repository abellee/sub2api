<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { imageTiers, type ImageRouting } from './imageModelRouting'

const config = defineModel<ImageRouting>({ required: true })
const { t } = useI18n()
const modes = ['off', 'auto', 'custom'] as const
function addRule() {
  config.value.rules.push({ model: '', size: '4K', target: '' })
}
function changeMode(event: Event) {
  config.value.mode = (event.target as HTMLSelectElement).value as ImageRouting['mode']
  if (config.value.mode === 'custom' && !config.value.rules.length) addRule()
}
</script>

<template>
  <section class="space-y-2 rounded-lg border border-gray-200 p-4 dark:border-dark-600" data-testid="image-model-routing">
    <label class="flex flex-wrap items-center justify-between gap-2">
      <span class="input-label mb-0">{{ t('admin.accounts.imageRoute.title') }}</span>
      <select class="input w-auto" :value="config.mode" @change="changeMode">
        <option v-for="mode in modes" :key="mode" :value="mode">{{ t('admin.accounts.imageRoute.' + mode) }}</option>
      </select>
    </label>
    <p class="input-hint">{{ t('admin.accounts.imageRoute.' + config.mode + 'Hint') }}</p>
    <template v-if="config.mode === 'custom'">
      <div v-for="(rule, index) in config.rules" :key="index" class="grid grid-cols-2 items-center gap-2 sm:grid-cols-[1fr_5rem_1fr_auto]">
        <input v-model="rule.model" class="input min-w-0" :placeholder="t('admin.accounts.imageRoute.model')" :aria-label="t('admin.accounts.imageRoute.model')" />
        <select v-model="rule.size" class="input" :aria-label="t('admin.accounts.imageRoute.size')">
          <option v-for="tier in imageTiers" :key="tier" :value="tier">{{ tier }}</option>
        </select>
        <input v-model="rule.target" class="input min-w-0" :placeholder="t('admin.accounts.imageRoute.target')" :aria-label="t('admin.accounts.imageRoute.target')" />
        <button type="button" class="text-sm text-red-500" @click="config.rules.splice(index, 1)">{{ t('admin.accounts.imageRoute.remove') }}</button>
      </div>
      <button type="button" class="btn btn-secondary text-sm" @click="addRule">{{ t('admin.accounts.imageRoute.add') }}</button>
    </template>
    <p v-if="config.mode !== 'off'" class="input-hint">{{ t('admin.accounts.imageRoute.fallback') }}</p>
  </section>
</template>
