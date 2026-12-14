<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { getIdleTrialBalances, recoverIdleTrials, type IdleTrialBalances } from '@/api/admin/users'
import { formatBeijingDateTime } from '@/utils/beijingTime'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Pagination from '@/components/common/Pagination.vue'

const confirming = ref(false)
const recovering = ref(false)
const recoveryError = ref('')
const result = ref<IdleTrialBalances>()
const page = ref(0)
const loading = ref(true)
const failed = ref(false)
let request: AbortController | undefined

function money(value: string) {
  const [units, fraction = ''] = value.split('.')
  return `$${units.replace(/\B(?=(\d{3})+(?!\d))/g, ',')}.${fraction.replace(/0+$/, '').padEnd(2, '0')}`
}

function lastUse(user: IdleTrialBalances['items'][number]) {
  if (user.last_used_precision === 'none') return '暂无使用记录'
  if (!user.last_used_at) return '本批未记录'
  const time = formatBeijingDateTime(user.last_used_at)
  if (user.last_used_precision === 'day') return time.slice(0, 10)
  if (user.last_used_precision === 'hour') return `${time.slice(0, 13)} 时段`
  return time
}

function cutoff(countedAt: string) {
  return formatBeijingDateTime(new Date(Date.parse(countedAt) - 15 * 86400000).toISOString())
}

async function load(next = 0) {
  request?.abort()
  request = new AbortController()
  const { signal } = request
  page.value = next
  loading.value = true
  failed.value = false
  try {
    const data = await getIdleTrialBalances(next || undefined, signal)
    if (!signal.aborted) result.value = data
  } catch {
    if (!signal.aborted) { failed.value = true; if (!next) result.value = undefined }
  } finally {
    if (!signal.aborted) loading.value = false
  }
}

async function recover() {
  if (!result.value || recovering.value) return
  recovering.value = true
  recoveryError.value = ''
  try {
    await recoverIdleTrials(result.value.day)
  } catch {
    recoveryError.value = '回收未确认，请核对最新统计和入池记录。'
  } finally {
    confirming.value = false
    await load()
    recovering.value = false
  }
}

function close() {
  request?.abort()
  page.value = 0
  failed.value = loading.value = false
  if (result.value) result.value.items = []
}

onMounted(() => load())
onBeforeUnmount(() => request?.abort())
</script>

<template>
  <section class="card p-5" aria-label="闲置试用余额">
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
      <h3 class="font-medium">闲置试用余额{{ result?.recovered_at ? '（本批统计）' : '' }}</h3>
      <template v-if="result">
        <strong class="text-xl font-semibold tabular-nums">{{ money(result.total_balance) }}</strong>
        <button type="button" class="text-sm font-medium text-primary-600 hover:underline dark:text-primary-400"
          aria-haspopup="dialog" :disabled="recovering" @click="load(1)">明细</button>
        <button type="button" class="btn btn-secondary btn-sm" aria-haspopup="dialog"
          :disabled="loading || recovering || !result.total || !!result.recovered_at || !result.day" @click="confirming = true">
          {{ result.recovered_at ? '已回收' : '回收' }}
        </button>
        <span class="text-sm text-gray-500">共 {{ result.total }} 人</span>
        <div v-if="result.pool_balance != null" class="flex items-center gap-2 sm:ml-auto">
          <h3 class="font-medium">奖池总额</h3>
          <strong class="text-xl font-semibold tabular-nums text-primary-600 dark:text-primary-400">{{ money(result.pool_balance) }}</strong>
        </div>
      </template>
      <span v-else-if="failed" role="alert" class="text-sm text-red-600">余额统计加载失败，<button type="button" class="underline" @click="load()">重试</button></span>
      <span v-else class="text-sm text-gray-500">统计中…</span>
    </div>
    <p v-if="result" class="mt-2 text-xs text-gray-500 dark:text-gray-400">每天北京时间 00:10 统计 · {{ result.counted_at ? `最近统计 ${formatBeijingDateTime(result.counted_at)}` : '等待统计' }}
      <button type="button" class="ml-1 underline" :disabled="loading || recovering" @click="load()">刷新</button>
    </p>
    <p v-if="result?.recovered_at" role="status" class="mt-2 text-sm text-primary-600 dark:text-primary-400">
      本批已入池 {{ money(result.recovered_amount) }}，回收 {{ result.recovered_count }} 人，跳过 {{ result.total - result.recovered_count }} 人。
    </p>
    <p v-else-if="recoveryError" role="alert" class="mt-2 text-sm text-red-600">{{ recoveryError }}</p>
    <p class="mt-2 text-sm text-gray-500 dark:text-gray-400">统计系统启用以来发放的注册礼和手动试用金。仅计入从未充值、满 15 天未使用且无新入账的剩余试用余额。</p>
    <BaseDialog v-if="result" :show="confirming" title="确认回收闲置试用余额？" width="narrow"
      :show-close-button="!recovering" :close-on-escape="!recovering" @close="confirming = false">
      <p class="text-sm leading-6">将从 {{ result.day }} 统计的 {{ result.total }} 位用户余额中扣除最多 <strong>{{ money(result.total_balance) }}</strong>，转入余烬回响奖池。</p>
      <p class="mt-3 text-sm leading-6 text-gray-500">已使用、已充值、冻结或余额变化的账户会跳过。操作完成后无法直接撤销。</p>
      <template #footer>
        <button type="button" class="btn btn-secondary" :disabled="recovering" @click="confirming = false">取消</button>
        <button type="button" class="btn btn-danger" :disabled="recovering" @click="recover">{{ recovering ? '回收中…' : '确认回收' }}</button>
      </template>
    </BaseDialog>
    <BaseDialog :show="page > 0" title="闲置试用余额明细" width="wide" @close="close">
      <p v-if="loading" class="py-8 text-center text-sm text-gray-500">加载中…</p>
      <p v-else-if="failed" role="alert" class="py-8 text-center text-sm text-red-600">明细加载失败，<button type="button" class="underline" @click="load(page)">重试</button></p>
      <template v-else-if="result">
        <p class="text-sm text-gray-500">共 {{ result.total }} 人，合计 {{ money(result.total_balance) }}。混有其他赠金且无法区分剩余金额的账户未计入。</p>
        <p v-if="result.counted_at" class="mb-3 mt-1 text-xs text-gray-500">统计范围为系统启用至 {{ cutoff(result.counted_at) }}（北京时间）。最近使用时间包含已删除密钥的调用记录。</p>
        <p v-if="!result.items.length" class="py-8 text-center text-sm text-gray-500">暂无符合条件的用户</p>
        <table v-else class="w-full text-left text-sm">
          <thead class="text-gray-500 dark:text-gray-400">
            <tr><th class="py-2 font-medium">用户</th><th class="hidden font-medium sm:table-cell">最近使用时间</th><th class="text-right font-medium">统计金额</th><th v-if="result.recovered_at" class="text-right font-medium">结果</th></tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
            <tr v-for="user in result.items" :key="user.user_id">
              <td class="break-all py-3 pr-3">{{ user.email }}
                <div class="mt-0.5 text-xs text-gray-500">#{{ user.user_id }} {{ user.username }}</div>
                <div class="mt-1 text-xs text-gray-500 sm:hidden">最近使用时间<br>{{ lastUse(user) }}</div>
              </td>
              <td class="hidden whitespace-nowrap pr-3 tabular-nums sm:table-cell">{{ lastUse(user) }}</td>
              <td class="whitespace-nowrap text-right font-medium tabular-nums">{{ money(user.balance) }}</td>
              <td v-if="result.recovered_at" class="whitespace-nowrap text-right">{{ user.recovered ? '已回收' : '已跳过' }}</td>
            </tr>
          </tbody>
        </table>
      </template>
      <template v-if="result && result.total > result.page_size && !loading && !failed" #footer>
        <Pagination class="w-full" :page="page" :total="result.total" :page-size="result.page_size"
          :show-page-size-selector="false" @update:page="load" />
      </template>
    </BaseDialog>
  </section>
</template>
