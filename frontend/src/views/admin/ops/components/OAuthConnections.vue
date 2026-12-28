<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { AccountConcurrencyInfo, OAuthConnectionStats } from '@/api/admin/ops'
import { formatDateTime } from '../utils/opsFormatters'

type Row = AccountConcurrencyInfo & { oauth: OAuthConnectionStats }
defineProps<{ rows: Row[] }>()
const { t } = useI18n()
</script>

<template>
  <div class="max-h-[360px] flex-1 space-y-2 overflow-y-auto p-3 text-xs text-gray-600 dark:text-gray-300">
    <p class="text-[11px] leading-4 text-gray-500 dark:text-gray-400">{{ t('admin.ops.concurrency.oauth.hint') }}</p>
    <article v-for="row in rows" :key="row.account_id" class="space-y-1.5 rounded-lg bg-gray-50 p-3 dark:bg-dark-900">
      <strong class="block truncate text-gray-900 dark:text-white">#{{ row.account_id }} · {{ row.account_name }}</strong>
      <div class="flex flex-wrap gap-x-3 gap-y-1 tabular-nums">
        <span>{{ t('admin.accounts.concurrency') }} {{ row.current_in_use }}/{{ row.max_capacity }}</span>
        <span>{{ t('admin.ops.concurrency.queued', { count: row.waiting_in_queue }) }}</span>
        <span>HTTP {{ row.oauth.http }}</span>
        <span>WS {{ row.oauth.websockets }}</span>
      </div>
      <div class="break-all">
        {{ t('admin.ops.concurrency.oauth.local') }} <code>{{ row.oauth.local_ip || '—' }}</code>
      </div>
      <div class="flex flex-wrap justify-between gap-1 text-[11px]">
        <span>{{ t('admin.ops.concurrency.oauth.last') }} {{ row.oauth.last_attempt ? formatDateTime(row.oauth.last_attempt) : '—' }}</span>
        <span :class="{ 'font-semibold text-red-600 dark:text-red-400': row.oauth.failures > 0 }">
          {{ t('admin.ops.concurrency.oauth.failures', { count: row.oauth.failures }) }}
        </span>
      </div>
      <p v-if="row.oauth.last_failure && row.oauth.last_failure_at" class="text-[11px]">
        {{ t('admin.ops.concurrency.oauth.recent') }} {{ t('admin.ops.concurrency.oauth.' + row.oauth.last_failure) }}
        · {{ formatDateTime(row.oauth.last_failure_at) }}
      </p>
    </article>
  </div>
</template>
