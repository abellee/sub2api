<template>
  <ul v-if="errors?.length" class="space-y-1.5 text-xs leading-5 [overflow-wrap:anywhere]" data-testid="media-upstream-errors">
    <li v-for="error in errors" :key="error.phase" class="rounded-md bg-red-50 px-2.5 py-1.5 text-red-900 dark:bg-red-950/40 dark:text-red-200">
      <div class="flex flex-wrap items-baseline gap-x-2">
        <span class="font-medium">{{ t('mediaService.upstreamErrors.' + error.phase) }}</span>
        <span v-if="error.http_status" class="tabular-nums">HTTP {{ error.http_status }}</span>
        <code v-if="error.code" class="select-all">{{ error.code }}</code>
      </div>
      <p v-if="error.message">{{ error.message }}</p>
    </li>
  </ul>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { MediaUpstreamError } from '@/api/admin/mediaService'

defineProps<{ errors?: MediaUpstreamError[] }>()
const { t } = useI18n()
</script>
