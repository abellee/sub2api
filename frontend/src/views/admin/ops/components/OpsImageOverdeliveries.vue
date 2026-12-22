<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Pagination from '@/components/common/Pagination.vue'
import { opsAPI, type ImageOverdeliveryList } from '@/api/admin/ops'
import { buildOpsErrorTimeParams } from '../utils/opsErrorParams'
import { formatDateTime } from '../utils/opsFormatters'

const props = defineProps<{
  timeRange: string
  customStartTime?: string | null
  customEndTime?: string | null
  platform?: string
  groupId?: number | null
}>()
const { t } = useI18n()
const result = ref<ImageOverdeliveryList>({ accounts: [], items: [] })
const account = ref<number | null>(null)
const page = ref(1)
const pageSize = ref(10)
const loading = ref(false)
const failed = ref(false)
const scope = computed(() => ({
  ...buildOpsErrorTimeParams(props.timeRange, props.customStartTime, props.customEndTime),
  platform: props.platform || undefined,
  group_id: props.groupId || undefined
}))
const accounts = computed(() => new Map(result.value.accounts.map(a => [a.account_id, a])))
const totals = computed(() => {
  const rows = result.value.accounts.filter(a => account.value === null || a.account_id === account.value)
  return {
    requests: rows.reduce((n, a) => n + a.requests, 0),
    excess: rows.reduce((n, a) => n + a.excess, 0),
    cost: rows.some(a => a.estimated_cost === null) ? null : rows.reduce((n, a) => n + (a.estimated_cost ?? 0), 0)
  }
})
function money(value: number | null) {
  return value === null ? '—' : '$' + value.toFixed(6)
}
let sequence = 0
async function load() {
  const id = ++sequence
  loading.value = true
  failed.value = false
  try {
    const data = await opsAPI.listImageOverdeliveries({
      ...scope.value, account_id: account.value ?? undefined, page: page.value, page_size: pageSize.value
    })
    if (id === sequence) result.value = data
  } catch {
    if (id === sequence) failed.value = true
  } finally {
    if (id === sequence) loading.value = false
  }
}
watch(scope, () => { account.value = null })
watch([scope, account, pageSize], () => { page.value = 1 })
watch([scope, account, page, pageSize], load, { immediate: true })
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col gap-3 text-sm text-gray-700 dark:text-gray-200">
    <div class="flex flex-wrap items-center gap-3">
      <select v-model="account" class="max-w-full rounded-lg border-gray-200 text-sm dark:border-dark-600 dark:bg-dark-800" :aria-label="t('admin.ops.imageOverdelivery.account')">
        <option :value="null">{{ t('admin.ops.imageOverdelivery.all') }}</option>
        <option v-for="a in result.accounts" :key="a.account_id" :value="a.account_id">
          #{{ a.account_id }} {{ a.name }} · {{ t('admin.ops.imageOverdelivery.summary', { requests: a.requests, excess: a.excess }) }}
        </option>
      </select>
      <template v-if="!loading && !failed">
        <strong class="font-medium text-amber-700 dark:text-amber-300">{{ t('admin.ops.imageOverdelivery.summary', totals) }}</strong>
        <span>{{ t('admin.ops.imageOverdelivery.cost') }} {{ money(totals.cost) }}</span>
      </template>
    </div>
    <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.ops.imageOverdelivery.hint') }}</p>
    <div v-if="loading" class="py-10 text-center">{{ t('common.loading') }}</div>
    <div v-else-if="failed" class="py-10 text-center" role="alert">
      {{ t('admin.ops.imageOverdelivery.failed') }}
      <button type="button" class="ml-2 underline" @click="load">{{ t('admin.ops.imageOverdelivery.retry') }}</button>
    </div>
    <div v-else-if="!totals.requests" class="py-10 text-center">{{ t('admin.ops.imageOverdelivery.empty') }}</div>
    <template v-else>
      <div class="min-h-0 overflow-auto rounded-lg border border-gray-200 dark:border-dark-700">
        <table class="w-full whitespace-nowrap text-left text-xs tabular-nums">
          <thead class="sticky top-0 bg-gray-50 text-gray-500 dark:bg-dark-800 dark:text-gray-300">
            <tr>
              <th v-for="key in ['time', 'account', 'user', 'model', 'requested', 'returned', 'billed', 'excess', 'cost', 'requestId']" :key="key" class="px-3 py-3 font-medium">
                {{ t('admin.ops.imageOverdelivery.' + key) }}
              </th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
            <tr v-for="row in result.items" :key="row.id" class="hover:bg-gray-50 dark:hover:bg-dark-800">
              <td>{{ formatDateTime(row.created_at) }}</td>
              <td>#{{ row.account_id }} {{ accounts.get(row.account_id)?.name }}</td>
              <td>{{ row.user_id }} / {{ row.group_id ?? '—' }}</td>
              <td>{{ row.model }}</td>
              <td>{{ row.requested }}</td>
              <td>{{ row.returned }}</td>
              <td>{{ row.billed ?? '—' }}</td>
              <td class="font-semibold text-amber-700 dark:text-amber-300">+{{ row.excess }}</td>
              <td>{{ money(row.estimated_cost) }}</td>
              <td class="select-all font-mono">{{ row.request_id.replace(/^media_task_settle:/, '') || row.id }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <Pagination v-model:page="page" v-model:page-size="pageSize" :total="totals.requests" />
    </template>
  </div>
</template>

<style scoped>
td { @apply px-3 py-3; }
</style>
