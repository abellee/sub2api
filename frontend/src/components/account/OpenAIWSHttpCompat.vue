<template>
  <label class="mt-3 flex cursor-pointer items-start gap-2">
    <input
      v-model="enabled"
      type="checkbox"
      class="mt-0.5 rounded border-gray-300 text-primary-600 dark:border-dark-500"
      data-testid="openai-ws-http-compat"
    />
    <span>
      <span class="block text-sm font-medium text-gray-800 dark:text-gray-200">
        {{ t('admin.accounts.openai.wsHttpCompat') }}
      </span>
      <span class="mt-1 block text-xs text-gray-500 dark:text-gray-400">
        {{ t('admin.accounts.openai.wsHttpCompatHint') }}
      </span>
    </span>
  </label>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'

const enabled = defineModel<boolean>({ required: true })
const { t } = useI18n()
</script>
