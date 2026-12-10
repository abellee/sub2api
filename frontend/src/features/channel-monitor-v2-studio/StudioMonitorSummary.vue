<template>
  <div class="monitor-global-summary" :aria-label="t('channelMonitorV2.global.title')" :aria-busy="loading">
    <div class="global-metric">
      <span>{{ t('channelMonitorV2.global.successRate') }}</span>
      <Skeleton v-if="loading" :width="64" :height="24" />
      <strong v-else :class="metricTextClass(errorRateTone(success == null ? null : 1 - success, thresholds))">{{ success == null ? '—' : formatMonitorPercent(success) }}</strong>
    </div>
    <div class="global-metric">
      <span>{{ t('channelMonitorV2.global.cacheRate') }}</span>
      <div class="global-cache-rates">
        <div v-for="mode in modes" :key="mode">
          <small>{{ t(`channelMonitorV2.cacheClients.${mode}`) }}</small>
          <Skeleton v-if="loading" :width="64" :height="24" />
          <strong v-else :class="metricTextClass(splitCacheTone(mode, metrics?.[`${mode}_cache_rate`], thresholds))">{{ formatStudioSplitCacheRate(metrics?.[`${mode}_cache_rate`]) }}</strong>
        </div>
      </div>
    </div>
    <div class="global-metric">
      <span>{{ t('channelMonitorV2.global.avgTtft') }}</span>
      <Skeleton v-if="loading" :width="64" :height="24" />
      <strong v-else :class="metricTextClass(ttftTone(metrics?.ttft.avg_ms, thresholds))">{{ metrics?.ttft.avg_ms == null ? '—' : formatMonitorMs(metrics.ttft.avg_ms) }}</strong>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { MonitorMetric } from '@/api/channelMonitorV2'
import Skeleton from '@/components/common/Skeleton.vue'
import { formatMonitorMs, formatMonitorPercent } from '@/features/channel-monitor-v2/monitorFormat'
import { studioMetricsHaveActivity } from './studioBuckets'
import { splitCacheTone, errorRateTone, formatStudioSplitCacheRate, metricTextClass, ttftTone, type StudioThresholds } from './studioFormat'

const props = defineProps<{ metrics?: MonitorMetric | null; loading: boolean; thresholds?: StudioThresholds | null }>()
const { t } = useI18n()
const modes = ['stream', 'sync'] as const
const success = computed(() => props.metrics && studioMetricsHaveActivity(props.metrics) ? props.metrics.success_rate ?? 1 - props.metrics.error_rate : null)
</script>

<style scoped>
.monitor-global-summary{display:flex;align-items:center;justify-content:flex-start;flex-wrap:wrap;gap:12px 28px;min-width:0}.global-metric{display:grid;gap:5px;text-align:left}.global-metric>span{font-size:10px;color:var(--tf-console-text-muted);white-space:nowrap}.global-metric strong{font-size:22px;line-height:1.15;font-weight:650;font-variant-numeric:tabular-nums;letter-spacing:-.6px;white-space:nowrap}.global-cache-rates{display:flex;gap:16px}.global-cache-rates>div{display:flex;align-items:baseline;gap:5px}.global-cache-rates small{font-size:9px;color:var(--tf-console-text-muted)}
@media(max-width:640px){.monitor-global-summary{gap:16px}.global-metric strong{font-size:18px}.global-cache-rates{gap:10px}.global-cache-rates>div{gap:3px}.global-metric>span{font-size:9px}}
</style>
