<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { IPv6Address, IPv6PoolStatus } from '@/api/admin/settings'

const { t } = useI18n()
const label = (key: string) => t('admin.accounts.ipv6.pool.' + key)
const pool = shallowRef<IPv6PoolStatus>()
const loading = ref(false)
const failed = ref(false)
const clock = ref(0)
const search = ref('')
const filter = ref('all')
const page = ref(1)
const size = ref(10)
const states = ['active', 'bound', 'held', 'free', 'retiring'] as const
const colors = {
  active: 'bg-emerald-500', bound: 'bg-blue-500', held: 'bg-amber-500',
  free: 'bg-gray-300 dark:bg-dark-500', retiring: 'bg-orange-500'
}
const muted = 'text-xs text-gray-500 dark:text-gray-400'
const stale = computed(() => pool.value && clock.value - pool.value.synced > 60)
let received = 0
let tick: ReturnType<typeof setInterval>
let poll: ReturnType<typeof setInterval>

async function refresh() {
  if (loading.value) return
  loading.value = true
  try {
    const data = await adminAPI.settings.getOAuthIPv6PoolStatus()
    pool.value = data
    received = Date.now()
    clock.value = data.at
    failed.value = false
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}
function visibleRefresh() {
  if (!document.hidden) void refresh()
}
onMounted(() => {
  void refresh()
  tick = setInterval(() => {
    if (pool.value && !failed.value && !stale.value) {
      clock.value = pool.value.at + Math.floor((Date.now() - received) / 1000)
    }
  }, 1000)
  poll = setInterval(visibleRefresh, 15000)
  document.addEventListener('visibilitychange', visibleRefresh)
})
onUnmounted(() => {
  clearInterval(tick)
  clearInterval(poll)
  document.removeEventListener('visibilitychange', visibleRefresh)
})

function state(row: IPv6Address): typeof states[number] {
  if (row.retiring) return 'retiring'
  if (row.requests) return 'active'
  if (row.strategy) return 'bound'
  return row.busy ? 'held' : 'free'
}
const rows = computed(() => (pool.value?.addresses ?? []).map(row => ({
  ...row, state: state(row),
  clients: row.clients?.slice().sort((a, b) => a.since - b.since || a.session.localeCompare(b.session))
})).sort((a, b) => states.indexOf(a.state) - states.indexOf(b.state) || a.due - b.due || a.ip.localeCompare(b.ip)))
const counts = computed(() => {
  const n = {active: 0, bound: 0, held: 0, free: 0, retiring: 0, requests: 0}
  for (const row of rows.value) {
    n[row.state]++
    n.requests += row.requests
  }
  return n
})
const filtered = computed(() => {
  const q = search.value.trim().toLowerCase()
  return rows.value.filter(r => (filter.value === 'all' || r.state === filter.value) &&
    (!q || [r.ip, r.interface, r.cidr, r.session, r.account, r.key,
      ...(r.clients ?? []).flatMap(c => [c.account, c.session, c.key])]
      .some(x => x && String(x).toLowerCase().includes(q))))
})
const pages = computed(() => Math.max(1, Math.ceil(filtered.value.length / size.value)))
watch([filter, search, size], () => { page.value = 1 })
watch(pages, n => { page.value = Math.min(page.value, n) })
const visible = computed(() => filtered.value.slice((page.value - 1) * size.value, page.value * size.value))
const stamp = (unix: number) => new Date(unix * 1000).toLocaleString()
function duration(seconds: number) {
  const s = Math.max(0, seconds)
  return [Math.floor(s / 3600), Math.floor(s / 60) % 60, s % 60].map(n => String(n).padStart(2, '0')).join(':')
}
</script>

<template>
  <section class="card min-w-0 space-y-4 p-4 sm:p-6">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h2 class="text-lg font-semibold">{{ label('title') }}</h2>
        <p v-if="pool" :class="muted" class="mt-1 break-all">
          {{ pool.limits.cidr }} · {{ pool.limits.interface }} · {{ label('max') }} {{ pool.limits.max_size }}
          · {{ label('synced') }} {{ stamp(pool.synced) }}
        </p>
      </div>
      <div class="flex flex-wrap items-center gap-3">
        <span :class="muted">{{ label('refresh') }}<template v-if="pool"> · {{ label('snapshot') }} {{ new Date(pool.at * 1000).toLocaleTimeString() }}</template></span>
        <button name="ipv6-refresh" type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="refresh">{{ t('common.refresh') }}</button>
      </div>
    </header>
    <p v-if="failed || stale" role="alert" class="rounded-lg bg-amber-50 p-3 text-sm text-amber-800 dark:bg-amber-900/30 dark:text-amber-200">
      {{ failed ? label('failed') : '' }} {{ pool ? label('stale') : '' }}
    </p>
    <p v-if="loading && !pool">{{ t('common.loading') }}</p>
    <template v-if="pool">
      <div class="grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-6">
        <div class="rounded-xl bg-gray-50 px-4 py-3 dark:bg-dark-800">
          <p :class="muted">{{ label('total') }}</p>
          <p class="mt-1 text-xl font-semibold tabular-nums">{{ rows.length - counts.retiring }}</p>
        </div>
        <button v-for="key in states" :key="key" type="button" :aria-pressed="filter === key"
          class="rounded-xl border px-4 py-3 text-left hover:border-primary-400"
          :class="filter === key ? 'border-primary-500 bg-primary-50 dark:bg-primary-900/20' : 'border-gray-200 dark:border-dark-700'"
          @click="filter = filter === key ? 'all' : key">
          <span class="flex items-center gap-2" :class="muted"><i class="h-2 w-2 rounded-full" :class="colors[key]" />{{ label(key) }}</span>
          <span class="mt-1 block text-xl font-semibold tabular-nums">{{ counts[key] }}</span>
        </button>
      </div>
      <div v-if="rows.length" class="flex flex-wrap items-center gap-3">
        <input v-model="search" name="ipv6-search" type="search" class="input min-w-0 flex-1 basis-72" :placeholder="label('search')" :aria-label="label('search')" />
        <select v-model="filter" class="input !w-auto" :aria-label="label('all')">
          <option value="all">{{ label('all') }}</option>
          <option v-for="key in states" :key="key" :value="key">{{ label(key) }}</option>
        </select>
        <span class="text-sm tabular-nums">{{ label('requests') }} · {{ counts.requests }}</span>
      </div>
      <div v-if="visible.length" class="overflow-hidden rounded-xl border border-gray-200 dark:border-dark-700">
        <div class="pool-grid hidden bg-gray-50 px-4 py-3 dark:bg-dark-800 lg:grid" :class="muted">
          <span v-for="key in ['address','binding','time','next']" :key="key">{{ label(key) }}</span>
        </div>
        <article v-for="r in visible" :key="r.ip" class="border-t border-gray-100 p-4 text-sm first-of-type:border-t-0 dark:border-dark-700">
          <div class="pool-grid grid grid-cols-2 gap-y-3">
            <div class="col-span-2 min-w-0 lg:col-span-1">
              <div class="flex items-center gap-2" :class="muted"><i class="h-2 w-2 rounded-full" :class="colors[r.state]" />{{ label(r.state) }} · {{ r.interface }} {{ r.cidr }}</div>
              <code class="mt-1 block break-all select-all">{{ r.ip }}</code>
            </div>
            <div class="col-span-2 min-w-0 lg:col-span-1">
              <div v-if="r.strategy || r.requests" class="flex flex-wrap gap-x-2">
                <b class="font-medium">{{ label(r.strategy || 'temp') }}</b>
                <span v-if="r.account">{{ label('account') }} #{{ r.account }}</span><span v-if="r.key">Key #{{ r.key }}</span>
              </div>
              <code v-if="r.session" class="break-all select-all text-primary-600 dark:text-primary-400">{{ r.session }}</code>
              <span v-if="r.requests" :class="muted" class="block">{{ label('requests') }} × {{ r.requests }}</span>
            </div>
            <div v-if="r.strategy" class="tabular-nums">
              <span class="block lg:hidden" :class="muted">{{ label('time') }}</span>
              <span :title="r.since ? stamp(r.since) : ''">{{ r.since ? duration(clock - r.since) : label('unknown') }}</span>
              <span v-if="(r.last && !r.requests) || r.since" class="block" :class="muted">{{ r.last && !r.requests ? label('last') + ' ' + stamp(r.last) : label('start') + ' ' + stamp(r.since) }}</span>
            </div>
            <div v-if="r.due" class="tabular-nums">
              <span class="block" :class="muted">{{ label(r.strategy === 'shared' ? 'rotate' : 'reclaim') }}</span>
              <span :title="stamp(r.due)" :class="r.due - clock <= 60 ? 'text-amber-600 dark:text-amber-400' : ''">{{ r.due > clock ? duration(r.due - clock) : label('wait') }}</span>
            </div>
            <span v-else-if="r.strategy && r.requests" :class="muted">{{ label('end') }}</span>
          </div>
          <div v-if="r.clients?.length" class="mt-2 max-h-48 overflow-auto rounded-lg bg-gray-50 px-3 py-1 dark:bg-dark-800">
            <div v-for="c in r.clients" :key="[c.account,c.key,c.session].join('-')" class="flex flex-wrap items-center gap-x-4 gap-y-1 py-1 text-xs">
              <span :class="muted">{{ label('clients') }}</span>
              <code class="break-all select-all">{{ c.session || label('anon') }}</code>
              <span>{{ label('account') }} #{{ c.account }}</span><span v-if="c.key">Key #{{ c.key }}</span>
              <span class="ml-auto tabular-nums">{{ label('inUse') }} {{ duration(clock - c.since) }} · × {{ c.requests }}</span>
            </div>
          </div>
        </article>
      </div>
      <p v-else class="py-6 text-center text-sm text-gray-500">{{ label(rows.length ? 'none' : 'empty') }}</p>
      <footer v-if="filtered.length" class="flex flex-wrap items-center justify-end gap-3 text-sm">
        <span class="mr-auto tabular-nums">{{ (page - 1) * size + 1 }}–{{ Math.min(page * size, filtered.length) }} / {{ filtered.length }}</span>
        <select v-model.number="size" :aria-label="label('perPage')" class="input !w-auto">
          <option v-for="n in [10,25,50,100]" :key="n" :value="n">{{ label('perPage') }} {{ n }}</option>
        </select>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="page === 1" @click="page--">{{ label('prev') }}</button>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="page === pages" @click="page++">{{ label('nextPage') }}</button>
      </footer>
      <p :class="muted">{{ label('help') }}</p>
    </template>
  </section>
</template>

<style scoped>
.pool-grid { column-gap: 1rem; }
@media (min-width: 1024px) {
  .pool-grid { grid-template-columns: minmax(0, 1.7fr) minmax(0, 1.2fr) 1fr 1fr; }
}
</style>
