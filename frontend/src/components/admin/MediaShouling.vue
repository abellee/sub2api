<template>
  <section class="card space-y-5 p-5">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <h2 class="text-lg font-medium">{{ t('mediaService.tabs.shouling') }}</h2>
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="refresh()">{{ t('mediaService.refresh') }}</button>
    </header>
    <p class="text-sm text-gray-500">{{ tr('hint') }}</p>
    <form class="flex flex-wrap items-end gap-2" @submit.prevent="refresh('check')">
      <label class="text-sm">{{ tr('account') }}
        <input v-model.number="account" type="number" min="1" required class="input mt-1 block w-40" />
      </label>
      <button class="btn btn-secondary" :disabled="busy">{{ tr('check') }}</button>
      <button type="button" class="btn btn-primary" :disabled="busy || !valid" @click="refresh('enable')">{{ tr('enable') }}</button>
      <button type="button" class="btn btn-secondary" :disabled="busy || !valid" @click="refresh('disable')">{{ tr('disable') }}</button>
    </form>
    <p v-if="message" role="alert" class="text-sm text-red-600">{{ message }}</p>
    <template v-if="report">
      <div v-if="report.accounts?.length" class="divide-y dark:divide-dark-700">
        <div v-for="a in report.accounts" :key="a.account_id + a.checked" class="flex flex-wrap items-center gap-3 py-3 text-sm">
          <button class="font-medium text-blue-600" @click="account = a.account_id">#{{ a.account_id }}</button>
          <span :class="a.healthy ? 'text-emerald-600' : 'text-amber-600'">{{ tr(a.healthy ? 'on' : a.enabled ? 'fallback' : 'off') }}</span>
          <span>{{ tr('last') }} {{ stamp(a.last_event) }}</span>
          <span>{{ tr('checked') }} {{ stamp(a.checked) }}</span>
          <span v-if="a.error" class="text-red-600">{{ errorText(a.error) }}</span>
        </div>
      </div>
      <p v-else class="text-sm text-gray-500">{{ tr('empty') }}</p>
      <div class="grid grid-cols-2 gap-3 md:grid-cols-4">
        <div v-for="stat in stats" :key="stat.label" class="rounded-lg bg-gray-50 p-3 dark:bg-dark-800">
          <div class="text-xs text-gray-500">{{ stat.label }}</div>
          <div class="mt-1 text-xl font-semibold tabular-nums">{{ stat.value }}</div>
        </div>
      </div>
      <p class="text-xs text-gray-500">{{ tr('scope') }}</p>
      <form class="flex gap-2" @submit.prevent="refresh()">
        <input v-model.trim="query" class="input min-w-0 flex-1" :aria-label="tr('find')" :placeholder="tr('find')" />
        <button class="btn btn-secondary" :disabled="busy">{{ tr('search') }}</button>
      </form>
      <div class="overflow-auto">
        <table class="w-full text-left text-sm">
          <thead><tr><th v-for="col in columns" :key="col" class="whitespace-nowrap p-2">{{ tr(col) }}</th></tr></thead>
          <tbody>
            <template v-for="row in report.tasks" :key="row.task_id">
              <tr class="border-t dark:border-dark-700">
                <td class="p-2 text-xs"><code>{{ row.task_id }}</code><br /><code class="text-gray-500">{{ row.upstream_task_id || '—' }}</code><br />#{{ row.account_id }} · {{ stamp(row.created_at) }}</td>
                <td class="p-2">{{ state(row.state) }}<div v-if="row.late" class="text-amber-600">{{ tr('late') }}</div></td>
                <td class="p-2">{{ state(row.source) }}</td>
                <td class="whitespace-nowrap p-2 tabular-nums">{{ row.state === 'untracked' ? '—' : `${row.queries} / ${row.events}` }}</td>
                <td class="whitespace-nowrap p-2 tabular-nums">
                  <div v-if="row.requested_seconds && row.duration_source !== 'request'" class="text-xs text-gray-500">{{ tr('requested') }} {{ row.requested_seconds }}s</div>
                  <div v-if="row.usage_seconds">{{ tr(row.duration_source || 'usage') }} {{ row.usage_seconds }}s</div>
                  <span v-if="!row.requested_seconds && !row.usage_seconds">—</span>
                </td>
                <td class="p-2 tabular-nums">{{ row.seconds }}s</td>
                <td class="p-2">{{ state(row.generation) }}<div v-if="row.reason" class="text-xs text-red-600">{{ row.reason }}</div></td>
                <td class="p-2">{{ state(row.callback_state) }}</td>
              </tr>
              <tr v-if="row.upstream_errors?.length">
                <td :colspan="columns.length" class="px-2 pb-3">
                  <MediaUpstreamErrors :errors="row.upstream_errors" />
                </td>
              </tr>
            </template>
          </tbody>
        </table>
        <p v-if="!report.tasks.length" class="py-4 text-sm text-gray-500">{{ t('mediaService.noTasks') }}</p>
      </div>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { mediaServiceAPI as api, type MediaUpstreamError } from '@/api/admin/mediaService'
import MediaUpstreamErrors from './MediaUpstreamErrors.vue'

interface Subscription {
  account_id: number
  enabled: boolean
  healthy: boolean
  checked: string
  last_event: string
  error: string
}
interface Video {
  upstream_errors?: MediaUpstreamError[]
  account_id: number
  task_id: string
  upstream_task_id: string
  state: string
  created_at: string
  source: string
  queries: number
  events: number
  requested_seconds?: number
  usage_seconds?: number
  duration_source?: 'request' | 'upstream' | 'manual' | 'bill'
  seconds: number
  late: boolean
  generation: string
  callback_state: string
  reason: string
}
interface Report {
  accounts: Subscription[] | null
  tasks: Video[]
  notified: number
  polled: number
  late: number
  unknown: number
}
const { t, te } = useI18n()
const tr = (key: string) => t('mediaService.shouling.' + key)
const state = (key: string) => key && te('mediaService.shouling.' + key) ? tr(key) : key || '—'
const errorText = (key: string) => key.startsWith('HTTP ') ? key : state(key)
const stamp = (value: string) => value && !value.startsWith('0001') ? new Date(value).toLocaleString() : '—'
const columns = ['task', 'received', 'source', 'counts', 'duration', 'elapsed', 'result', 'settlement']
const report = ref<Report>()
const account = ref<number>()
const valid = computed(() => Number.isSafeInteger(account.value) && Number(account.value) > 0)
const busy = ref(false)
const message = ref('')
const query = ref('')
const stats = computed(() => {
  const r = report.value
  if (!r) return []
  const total = r.notified + r.polled
  return [
    { label: tr('rate'), value: total ? (100 * r.notified / total).toFixed(1) + '%' : '—' },
    { label: tr('polled'), value: r.polled },
    { label: tr('late'), value: r.late },
    { label: tr('submit_unknown'), value: r.unknown },
  ]
})
async function refresh(action?: 'check' | 'enable' | 'disable') {
  if (busy.value || (action && !valid.value)) return
  if (action === 'disable' && !window.confirm(tr('confirm'))) return
  busy.value = true
  message.value = ''
  try {
    if (action) {
      const response = await api.shouling(Number(account.value), action)
      if (response.error) message.value = errorText(response.error)
    }
    report.value = await api.agent<Report>('GET', '/shouling?q=' + encodeURIComponent(query.value))
  } catch {
    message.value = tr('unavailable')
  } finally {
    busy.value = false
  }
}
onMounted(() => refresh())
</script>
