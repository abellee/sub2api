<template>
  <section v-if="group?.groupId" class="cache-clients-panel" :aria-label="`${group.label} · ${t('channelMonitorV2.cacheClients.title')}`">
    <div class="client-panel-heading"><strong>{{ group.label }}</strong><span>{{ t('channelMonitorV2.cacheClients.title') }}</span></div>
    <div v-if="loading" class="client-panel-skeleton" role="status" aria-busy="true" :aria-label="t('common.loading')"><Skeleton v-for="row in 3" :key="row" :height="32" /></div>
    <div v-else-if="failed" class="client-panel-empty" role="alert"><p>{{ t('channelMonitorV2.cacheClients.failed') }}</p><button type="button" @click="load">{{ t('channelMonitorV2.cacheClients.retry') }}</button></div>
    <table v-else-if="clients.length" class="client-rates-table">
      <thead><tr><th>{{ t('channelMonitorV2.cacheClients.client') }}</th><th>{{ t('channelMonitorV2.metrics.syncCacheRate') }}</th><th>{{ t('channelMonitorV2.metrics.streamCacheRate') }}</th></tr></thead>
      <tbody><tr v-for="client in clients" :key="client.name">
        <th>{{ clientLabel(client.name) }}</th>
        <td v-for="mode in modes" :key="mode"><strong :class="metricTextClass(cacheTone(client[mode]?.cache_rate, thresholds))">{{ formatStudioSplitCacheRate(client[mode]?.cache_rate) }}</strong><small v-if="client[mode]">{{ t('channelMonitorV2.cacheClients.requestShare') }} {{ formatStudioSplitCacheRate(client[mode]?.request_share) }}</small></td>
      </tr></tbody>
    </table>
    <p v-else class="client-panel-empty">{{ t('channelMonitorV2.cacheClients.empty') }}</p>
    <p v-if="data?.coverage.coverage_complete === false" class="client-panel-note">{{ t('channelMonitorV2.cacheClients.partial') }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { getCacheClients, type MonitorCacheClient, type MonitorCacheClients, type MonitorRange } from '@/api/channelMonitorV2'
import { useAuthStore } from '@/stores/auth'
import Skeleton from '@/components/common/Skeleton.vue'
import { cacheTone, formatStudioSplitCacheRate, metricTextClass, type StudioThresholds } from './studioFormat'
import type { StudioGroupCard } from './useStudioGroupCards'

const props = defineProps<{ group: StudioGroupCard | null; range: MonitorRange; thresholds?: StudioThresholds | null }>()
const { t } = useI18n()
const auth = useAuthStore()
const modes = ['sync', 'stream'] as const
const data = ref<MonitorCacheClients | null>(null)
const loading = ref(false)
const failed = ref(false)
const clients = computed(() => {
  const rows = new Map<string, { name: string; sync?: MonitorCacheClient; stream?: MonitorCacheClient }>()
  for (const item of data.value?.items || []) {
    const row = rows.get(item.client) || { name: item.client }
    row[item.request_type] = item
    rows.set(item.client, row)
  }
  return [...rows.values()]
})
const clientLabel = (label: string) => ['other', 'unknown'].includes(label) ? t(`channelMonitorV2.cacheClients.${label}`) : label
const cache = new Map<string, { at: number; data: MonitorCacheClients }>()
let controller: AbortController | null = null
let timer: ReturnType<typeof setTimeout> | undefined
function cancel() { clearTimeout(timer); controller?.abort() }
async function load() {
  cancel()
  const group = props.group
  if (!group?.groupId) { data.value = null; loading.value = false; return }
  const key = `${auth.isAdmin}:${group.sourcePlatform || group.platform}:${group.groupId}:${props.range}`
  const request = new AbortController()
  controller = request
  loading.value = true; failed.value = false; data.value = null
  const previous = cache.get(key)
  if (previous && Date.now() - previous.at < 30_000) { data.value = previous.data; loading.value = false; return }
  try {
    const result = await getCacheClients({ range: props.range, groupIds: [group.groupId], platforms: [group.sourcePlatform || group.platform || ''].filter(Boolean), models: [] }, auth.isAdmin, request.signal)
    if (request.signal.aborted) return
    data.value = result
    cache.set(key, { at: Date.now(), data: result })
    if (cache.size > 32) cache.delete(cache.keys().next().value!)
  } catch { if (!request.signal.aborted) failed.value = true }
  finally { if (!request.signal.aborted) loading.value = false }
}
watch(() => [props.group?.groupId, props.group?.sourcePlatform, props.group?.platform, props.range], () => {
  cancel(); data.value = null; failed.value = false
  loading.value = Boolean(props.group?.groupId)
  if (props.group?.groupId) timer = setTimeout(() => { void load() }, 180)
}, { immediate: true })
onBeforeUnmount(cancel)
</script>

<style scoped>
.cache-clients-panel{padding:16px 6px 8px;color:var(--scene-ink);min-width:0}.client-panel-heading{display:grid;gap:5px;margin-bottom:12px;font-size:11px}.client-panel-heading strong{font-size:12px;overflow-wrap:anywhere}.client-panel-heading span{color:var(--scene-muted);font-weight:400}.client-panel-skeleton{display:grid;gap:10px}.client-rates-table{width:100%;font-size:10px;table-layout:fixed}.client-rates-table th{text-align:left;font-weight:500;overflow-wrap:anywhere}.client-rates-table thead th{padding-bottom:8px;color:var(--scene-muted);font-size:9px}.client-rates-table th:first-child{width:28%}.client-rates-table th:not(:first-child),.client-rates-table td{text-align:right}.client-rates-table td,.client-rates-table tbody th{padding:9px 0;vertical-align:top}.client-rates-table strong{display:block;font-size:14px;font-weight:600;font-variant-numeric:tabular-nums}.client-rates-table small{display:block;margin-top:3px;font-size:8px;color:var(--scene-muted);font-variant-numeric:tabular-nums}.client-panel-empty,.client-panel-note{padding:10px 0;font-size:10px;line-height:1.7;color:var(--scene-muted)}.client-panel-empty button{margin-top:6px;color:#4d7bfa}.client-panel-note{color:#c89035}
</style>
