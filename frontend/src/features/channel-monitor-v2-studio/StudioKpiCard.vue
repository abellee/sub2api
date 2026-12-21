<template>
  <div
    class="stat-card studio-kpi !min-h-[11.5rem] !flex-col !gap-2.5 !rounded-3xl !border-0 !p-4 shadow-sm ring-1 ring-gray-900/5 dark:ring-dark-700"
    :class="[accentClass, joined ? 'studio-kpi--joined' : '']"
    :title="title || undefined"
  >
    <div class="studio-kpi-head flex w-full items-start">
      <div class="studio-kpi-identity flex min-w-0 flex-1 items-start gap-2">
        <span
          class="mt-0.5 inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-white/80 ring-1 ring-gray-900/5 dark:bg-dark-700"
        >
          <StudioBrandIcon :platform="platform" size="md" />
        </span>
        <div class="studio-kpi-copy min-w-0 flex-1">
          <div class="studio-kpi-name-row flex min-w-0 items-start gap-2">
            <span
              class="studio-kpi-name stat-label block min-w-0 text-[13px] font-black tracking-tight text-gray-900 dark:text-white"
              :title="label"
            >
              {{ label }}
            </span>
            <span class="studio-kpi-status-wrap ml-auto shrink-0 text-center whitespace-nowrap">
              <span
                class="studio-kpi-status ml-auto block text-right"
                :class="statusClass"
                :aria-label="`${statusHeading} ${statusLabel}`"
              >{{ statusLabel }}</span>
            </span>
          </div>
          <div class="studio-kpi-brand-row mt-1 flex min-w-0 items-center gap-1">
            <span
              v-if="brandLabel"
              class="studio-kpi-brand"
              :class="inkBrand ? 'studio-kpi-brand--ink dark:invert' : ''"
              :style="{ '--studio-brand-color': brandColor }"
            >{{ brandLabel }}</span>
            <span
              v-if="rateLabel"
              class="studio-kpi-rate"
              :title="rateLabel"
            >{{ rateLabel }}</span>
          </div>
        </div>
      </div>
    </div>

    <dl class="studio-kpi-metrics grid w-full" :class="{ 'studio-kpi-metrics--overall': cacheMetrics && cacheRate != null }">
      <div>
        <dt class="studio-kpi-metric-label text-[10px] font-semibold text-gray-400">{{ successLabel }}</dt>
        <dd
          class="stat-value mt-0.5 block overflow-visible text-[13px] tabular-nums leading-tight !text-clip !whitespace-normal"
          :class="successClass"
        >{{ successRate }}</dd>
      </div>
      <div>
        <dt class="studio-kpi-metric-label text-[10px] font-semibold text-gray-400">{{ ttftLabel }}</dt>
        <dd class="mt-0.5 text-[13px] font-semibold tabular-nums leading-tight" :class="ttftClass">
          {{ ttft }}
        </dd>
      </div>
      <div v-if="cacheMetrics" :class="cacheRate == null ? 'space-y-1.5' : 'contents'">
        <div v-for="mode in cacheModes" :key="mode.key">
          <dt class="studio-kpi-metric-label text-[10px] font-semibold text-gray-400">{{ mode.label }}</dt>
          <dd class="mt-0.5 text-[13px] font-semibold tabular-nums leading-tight" :class="metricTextClass(splitCacheTone(mode.key, mode.rate, cacheThresholds))">
            {{ formatStudioSplitCacheRate(mode.rate) }}
            <button
              v-if="showCacheClients"
              type="button"
              class="ml-1 rounded px-1 text-[10px] font-medium text-gray-500 underline decoration-dotted underline-offset-2 hover:text-primary-500 focus-visible:outline focus-visible:outline-2 dark:text-dark-300"
              :aria-label="`${mode.label} · ${t('channelMonitorV2.cacheClients.title')}`"
              @click="emit('cache-clients', mode.key)"
            >{{ t('channelMonitorV2.cacheClients.entry') }}</button>
          </dd>
        </div>
      </div>
      <div v-if="cacheRate != null">
        <dt class="studio-kpi-metric-label text-[10px] font-semibold text-gray-400">{{ cacheMetrics ? t('channelMonitorV2.metrics.overallCacheRate') : cacheLabel }}</dt>
        <dd class="mt-0.5 text-[13px] font-semibold tabular-nums leading-tight" :class="cacheClass">
          {{ cacheRate }}
        </dd>
      </div>
    </dl>

    <StudioSparkChart
      v-if="coverage || buckets.length"
      class="studio-kpi-spark"
      :buckets="buckets"
      :coverage="coverage"
      :show-throughput="showThroughput"
      :show-overall-cache="cacheRate != null"
      :label="label"
      :accent="accent"
    />
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { MonitorCoverage, MonitorMetric } from '@/api/channelMonitorV2'
import type { GroupPlatform } from '@/types'
import StudioBrandIcon from './StudioBrandIcon.vue'
import StudioSparkChart from './StudioSparkChart.vue'
import { studioBrandFill, studioBrandIsInk } from './studioBrand'
import type { StudioBucketPoint } from './studioBuckets'
import { splitCacheTone, formatStudioSplitCacheRate, metricTextClass, type StudioAccent, type StudioTone, type StudioThresholds } from './studioFormat'

const props = withDefaults(
  defineProps<{
    label: string
    platform?: GroupPlatform
    brandLabel?: string
    successLabel: string
    successRate: string
    ttftLabel: string
    ttft: string
    cacheLabel: string
    cacheRate?: string
    cacheMetrics?: MonitorMetric
    cacheThresholds?: StudioThresholds | null
    showCacheClients?: boolean
    statusHeading: string
    statusLabel: string
    state?: StudioTone
    successState?: StudioTone
    ttftState?: StudioTone
    cacheState?: StudioTone
    title?: string
    rateLabel?: string
    joined?: boolean
    accent?: StudioAccent
    buckets?: StudioBucketPoint[]
    coverage?: MonitorCoverage | null
    showThroughput?: boolean
  }>(),
  {
    accent: 'teal',
    buckets: () => [],
    coverage: null,
    showThroughput: true,
    joined: false,
  },
)

const { t } = useI18n()
const emit = defineEmits<{ 'cache-clients': [mode: 'sync' | 'stream'] }>()
const cacheModes = computed(() => [
  { key: 'stream', label: t('channelMonitorV2.metrics.streamCacheRate'), rate: props.cacheMetrics?.stream_cache_rate },
  { key: 'sync', label: t('channelMonitorV2.metrics.syncCacheRate'), rate: props.cacheMetrics?.sync_cache_rate },
] as const)

const brandColor = computed(() => studioBrandFill(props.platform))
const inkBrand = computed(() => studioBrandIsInk(props.platform))

const accentClass = computed(() => {
  if (props.accent === 'coral') return 'studio-kpi--coral'
  if (props.accent === 'indigo') return 'studio-kpi--indigo'
  if (props.accent === 'amber') return 'studio-kpi--amber'
  if (props.accent === 'sky') return 'studio-kpi--sky'
  if (props.accent === 'slate') return 'studio-kpi--slate'
  return 'studio-kpi--teal'
})

const successClass = computed(() => metricTextClass(props.successState))
const ttftClass = computed(() => metricTextClass(props.ttftState))
const cacheClass = computed(() => metricTextClass(props.cacheState))

const statusClass = computed(() => {
  if (props.state === 'healthy') return 'studio-kpi-status--healthy'
  if (props.state === 'warning') return 'studio-kpi-status--warning'
  if (props.state === 'critical') return 'studio-kpi-status--critical'
  return 'studio-kpi-status--unknown'
})
</script>

<style scoped>
.studio-kpi {
  --studio-faces-bg: rgb(241 245 249);
  --studio-wash-from: color-mix(in oklab, #22d3ee 11%, #ffffff);
  --studio-wash-to: #ffffff;
  --studio-spark: #22d3ee;
  --studio-spark-deep: #0891b2;
  --studio-spark-fill: #22d3ee;
  position: relative;
  z-index: 2;
  contain: layout style;
  background: linear-gradient(180deg, var(--studio-wash-from) 0%, var(--studio-wash-to) 78%);
  /* .stat-card inherits transition-all; size must snap or every resize interpolates width. */
  transition: none;
}
.studio-kpi--joined {
  height: 100%;
  border-radius: 0 !important;
  box-shadow: none;
  --tw-ring-shadow: 0 0 #0000;
  --studio-wash-to: var(--studio-faces-bg);
  background: linear-gradient(180deg, var(--studio-wash-from) 0%, var(--studio-wash-to) 100%);
}
.studio-kpi--teal {
  --studio-wash-from: color-mix(in oklab, #22d3ee 11%, #ffffff);
  --studio-spark: #22d3ee;
  --studio-spark-deep: #0891b2;
  --studio-spark-fill: #22d3ee;
}
.studio-kpi--coral {
  /* 异常卡片不铺红色背景渐变，底色与卡片收尾色一致。 */
  --studio-wash-from: var(--studio-wash-to);
  --studio-spark: #e11d48;
  --studio-spark-deep: #be123c;
  --studio-spark-fill: #e11d48;
}
.studio-kpi--indigo {
  --studio-wash-from: color-mix(in oklab, #818cf8 9%, #ffffff);
  --studio-spark: #6366f1;
  --studio-spark-deep: #4338ca;
  --studio-spark-fill: #6366f1;
}
.studio-kpi--amber {
  --studio-wash-from: color-mix(in oklab, #e8b84a 12%, #ffffff);
  --studio-spark: #d97706;
  --studio-spark-deep: #b45309;
  --studio-spark-fill: #d97706;
}
.studio-kpi--sky {
  --studio-wash-from: color-mix(in oklab, #38bdf8 9%, #ffffff);
  --studio-spark: #0284c7;
  --studio-spark-deep: #0369a1;
  --studio-spark-fill: #0284c7;
}
.studio-kpi--slate {
  --studio-wash-from: color-mix(in oklab, #94a3b8 10%, #ffffff);
  --studio-spark: #64748b;
  --studio-spark-deep: #475569;
  --studio-spark-fill: #64748b;
}
.dark .studio-kpi {
  --studio-faces-bg: rgb(30 41 59);
  --studio-wash-from: color-mix(in oklab, #22d3ee 12%, rgb(15 23 42));
  --studio-wash-to: rgb(15 23 42);
}
.dark .studio-kpi--joined {
  --studio-wash-to: var(--studio-faces-bg);
}
.dark .studio-kpi--coral {
  --studio-wash-from: var(--studio-wash-to);
}
.dark .studio-kpi--indigo {
  --studio-wash-from: color-mix(in oklab, #818cf8 11%, rgb(15 23 42));
}
.dark .studio-kpi--amber {
  --studio-wash-from: color-mix(in oklab, #e8b84a 10%, rgb(15 23 42));
}
.dark .studio-kpi--sky {
  --studio-wash-from: color-mix(in oklab, #38bdf8 11%, rgb(15 23 42));
}
.dark .studio-kpi--slate {
  --studio-wash-from: color-mix(in oklab, #94a3b8 10%, rgb(15 23 42));
}

.studio-kpi-head {
  gap: 0.85rem;
}
.studio-kpi-identity {
  padding-right: 0.15rem;
}
.studio-kpi-copy {
  min-width: 0;
  max-width: 100%;
  font-size: 13px;
}
.studio-kpi-name {
  flex: 0 1 66.666%;
  max-width: 66.666%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.studio-kpi-brand-row {
  flex-wrap: nowrap;
}
.studio-kpi-brand {
  display: inline-flex;
  flex: 0 0 auto;
  min-width: 0;
  max-width: none;
  align-items: center;
  overflow: visible;
  white-space: nowrap;
  border-radius: 9999px;
  background: color-mix(in srgb, var(--studio-brand-color) 14%, transparent);
  padding: 0.05rem 0.45rem;
  font-size: 10px;
  font-weight: 700;
  line-height: 1.4;
  color: var(--studio-brand-color);
}
.studio-kpi-rate {
  display: block;
  flex: 0 1 auto;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  border-radius: 9999px;
  background: rgb(243 244 246);
  padding: 0.05rem 0.4rem;
  font-size: 10px;
  font-weight: 700;
  line-height: 1.4;
  font-variant-numeric: tabular-nums;
  color: rgb(71 85 105);
  white-space: nowrap;
}
.dark .studio-kpi-rate {
  background: rgb(30 41 59 / 0.85);
  color: rgb(203 213 225);
}

.studio-kpi-metrics {
  margin-top: 0.55rem;
  grid-template-columns: repeat(3, minmax(0, 1fr));
}
.studio-kpi-metrics > div {
  min-width: 0;
  text-align: center;
}
.studio-kpi-metrics--overall {
  grid-template-columns: repeat(6, minmax(0, 1fr));
  row-gap: 0.375rem;
}
.studio-kpi-metrics--overall > div:nth-child(-n+2) {
  grid-column: span 3;
}
.studio-kpi-metrics--overall > .contents > div,
.studio-kpi-metrics--overall > div:last-child {
  grid-column: span 2;
}
.dark .studio-kpi-metric-label {
  color: rgb(255 255 255);
}

.studio-kpi-status {
  border-radius: 9999px;
  padding: 0.2rem 0.55rem;
  font-size: 13px;
  font-weight: 800;
  line-height: 1.3;
  letter-spacing: 0.01em;
}
.studio-kpi-status--healthy {
  background: color-mix(in oklab, #22d3ee 22%, #ffffff);
  color: rgb(14 116 144);
}
.studio-kpi-status--warning {
  background: color-mix(in oklab, #e8b84a 20%, #ffffff);
  color: rgb(180 83 9);
}
.studio-kpi-status--critical {
  background: color-mix(in oklab, #fb7185 18%, #ffffff);
  color: rgb(185 28 28);
}
.studio-kpi-status--unknown {
  background: color-mix(in oklab, #94a3b8 14%, #ffffff);
  color: rgb(107 114 128);
}
.dark .studio-kpi-status--healthy {
  background: color-mix(in oklab, #22d3ee 22%, rgb(15 23 42));
  color: rgb(103 232 249);
}
.dark .studio-kpi-status--warning {
  background: color-mix(in oklab, #e8b84a 18%, rgb(15 23 42));
  color: rgb(253 186 116);
}
.dark .studio-kpi-status--critical {
  background: color-mix(in oklab, #fb7185 18%, rgb(15 23 42));
  color: rgb(252 165 165);
}
.dark .studio-kpi-status--unknown {
  background: color-mix(in oklab, #94a3b8 10%, rgb(15 23 42));
  color: rgb(148 163 184 / 0.78);
}

.studio-kpi-spark {
  color: var(--studio-spark);
  --studio-spark-fill: var(--studio-spark);
}
</style>
