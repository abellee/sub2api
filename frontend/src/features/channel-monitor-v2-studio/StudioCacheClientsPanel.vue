<template>
  <section v-if="group?.groupId" class="cache-clients-panel" :aria-label="`${group.label} · ${t('channelMonitorV2.cacheClients.title')}`">
    <div class="client-panel-heading"><strong>{{ group.label }}</strong><span>{{ t('channelMonitorV2.cacheClients.title') }}</span></div>
    <div v-if="loading" class="client-panel-skeleton" role="status" aria-busy="true" :aria-label="t('common.loading')"><Skeleton v-for="row in 3" :key="row" :height="32" /></div>
    <div v-else-if="failed" class="client-panel-empty" role="alert"><p>{{ t('channelMonitorV2.cacheClients.failed') }}</p><button type="button" @click="load">{{ t('channelMonitorV2.cacheClients.retry') }}</button></div>
    <div v-else-if="clients.length" class="client-rates-chart" role="list" tabindex="0" :aria-label="t('channelMonitorV2.cacheClients.title')">
      <div v-for="client in clients" :key="client.name" class="client-rate-group" role="listitem">
        <div class="client-bars">
          <div v-for="mode in modes" :key="mode" class="client-bar-column" :title="client[mode] ? `${t('channelMonitorV2.cacheClients.requestShare')} ${formatStudioSplitCacheRate(client[mode]?.request_share)}` : ''">
            <div class="client-bar-plot" role="img" :aria-label="`${clientLabel(client.name)} · ${t(mode === 'sync' ? 'channelMonitorV2.metrics.syncCacheRate' : 'channelMonitorV2.metrics.streamCacheRate')} ${formatStudioSplitCacheRate(client[mode]?.cache_rate)}`">
              <div class="client-rate-bar" :class="`tone-${cacheTone(client[mode]?.cache_rate, thresholds)}`" :style="{ height: barPercent(client[mode]?.cache_rate) + '%' }"></div>
              <strong :class="metricTextClass(cacheTone(client[mode]?.cache_rate, thresholds))" :style="{ bottom: `calc(${barPercent(client[mode]?.cache_rate)}% + 4px)` }">{{ formatStudioSplitCacheRate(client[mode]?.cache_rate) }}</strong>
            </div>
            <small>{{ t(mode === 'sync' ? 'channelMonitorV2.cacheClients.sync' : 'channelMonitorV2.cacheClients.stream') }}</small>
          </div>
        </div>
        <span class="client-bar-name">{{ clientLabel(client.name) }}</span>
      </div>
    </div>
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
const barPercent = (rate?: number) => rate != null && Number.isFinite(rate) ? Math.min(100, Math.max(0, rate * 100)) : 0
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
.cache-clients-panel{padding:14px 16px 10px;color:var(--scene-ink);min-width:0;border-radius:14px;background:color-mix(in srgb,var(--scene-bg) 90%,transparent);backdrop-filter:blur(16px)}.client-panel-heading{display:flex;align-items:baseline;gap:10px;margin-bottom:10px;font-size:10px}.client-panel-heading strong{font-size:11px;overflow-wrap:anywhere}.client-panel-heading span{color:var(--scene-muted);font-weight:400;white-space:nowrap}.client-panel-skeleton{display:grid;gap:10px}.client-rates-chart{display:flex;align-items:flex-end;gap:18px;overflow-x:auto;overflow-y:hidden;padding-top:24px;scroll-snap-type:x proximity;scrollbar-width:thin;scrollbar-color:#8797b555 transparent}.client-rate-group{flex:0 0 max(102px,calc((100% - 54px)/4));min-width:0;text-align:center;scroll-snap-align:start}.client-bars{display:flex;justify-content:center;gap:12px}.client-bar-column{width:39px;flex:none}.client-bar-plot{height:84px;position:relative}.client-rate-bar{position:absolute;bottom:0;left:8px;right:8px;border-radius:4px 4px 0 0}.tone-healthy{background:#22d3ee}.tone-warning{background:#fbbf24}.tone-critical{background:#f87171}.tone-unknown{background:#94a3b8}.client-bar-plot strong{position:absolute;left:50%;transform:translateX(-50%);font-size:11px;font-weight:600;font-variant-numeric:tabular-nums;white-space:nowrap}.client-bar-column small{display:block;margin-top:5px;font-size:9px;color:var(--scene-muted)}.client-bar-name{display:block;margin:8px 0 3px;font-size:10px;font-weight:500;overflow-wrap:anywhere}.client-panel-empty,.client-panel-note{padding:10px 0;font-size:10px;line-height:1.7;color:var(--scene-muted)}.client-panel-empty button{margin-top:6px;color:#4d7bfa}.client-panel-note{padding-bottom:0;color:#c89035}
</style>
