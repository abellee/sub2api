<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { opsAPI, type OAuthRequestLatency } from '@/api/admin/ops'
import { formatDateTime } from '../utils/opsFormatters'

const props = defineProps<{ accountId: number }>()
const { t } = useI18n()
const rows = ref<OAuthRequestLatency[]>([])
const state = ref<'loading' | 'disabledHint' | 'loadFailed' | 'empty' | 'ready'>('loading')
let timeout: ReturnType<typeof setTimeout> | undefined
let controller: AbortController | undefined

function stop() {
  clearTimeout(timeout)
  controller?.abort()
}

async function refresh() {
  stop()
  if (document.hidden) {
    state.value = 'loading'
    return
  }
  controller = new AbortController()
  const { signal } = controller
  try {
    const data = await opsAPI.getOAuthRequests(props.accountId, signal)
    if (signal.aborted) return
    rows.value = data.requests ?? []
    state.value = !data.enabled ? 'disabledHint' : rows.value.length ? 'ready' : 'empty'
  } catch {
    if (!signal.aborted) state.value = 'loadFailed'
  }
  if (!signal.aborted && state.value !== 'disabledHint') {
    timeout = setTimeout(refresh, state.value === 'loadFailed' ? 5000 : 1000)
  }
}

onMounted(() => {
  document.addEventListener('visibilitychange', refresh)
  void refresh()
})
onUnmounted(() => {
  document.removeEventListener('visibilitychange', refresh)
  stop()
})
</script>

<template>
  <section class="space-y-1 border-t border-gray-200 pt-2 text-[11px] dark:border-dark-700">
    <p class="text-gray-500 dark:text-gray-400">{{ t('admin.ops.concurrency.oauth.timingHint') }}</p>
    <p v-if="state !== 'ready'" class="py-1" :class="{ 'text-red-600 dark:text-red-400': state === 'loadFailed' }">
      {{ t(state === 'loading' ? 'common.loading' : 'admin.ops.concurrency.' + state) }}
    </p>
    <ul v-else class="divide-y divide-gray-100 rounded-lg bg-white px-2 dark:divide-dark-700 dark:bg-dark-800">
      <li v-for="item in rows" :key="item.sequence" class="space-y-1 py-2 tabular-nums">
        <div class="flex items-center gap-2">
          <span class="shrink-0 font-medium">{{ item.transport }} #{{ item.sequence }}</span>
          <code v-if="item.request_id" class="min-w-0 truncate select-all" :title="item.request_id">{{ item.request_id }}</code>
          <time :datetime="item.started_at" class="ml-auto shrink-0 text-gray-500 dark:text-gray-400">{{ formatDateTime(item.started_at) }}</time>
        </div>
        <div class="flex flex-wrap justify-between gap-x-2 gap-y-1">
          <span>
            {{ t('admin.ops.concurrency.oauth.firstResponse') }}
            <strong>{{ item.first_response_ms == null ? '—' : item.first_response_ms + ' ms' }}</strong>
          </span>
          <span :class="{ 'text-primary-700 dark:text-primary-300': item.active }">
            {{ t(item.active ? 'admin.ops.concurrency.oauth.elapsed' : 'admin.ops.concurrency.oauth.duration') }}
            <strong>{{ item.elapsed_ms }} ms</strong>
          </span>
        </div>
      </li>
    </ul>
  </section>
</template>
