<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'
import { createReusableTemplate, useMediaQuery, useResizeObserver } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { useClipboard } from '@/composables/useClipboard'
import type { CustomEndpoint } from '@/types'
import { useThreeNetworkEndpointStore } from '@/stores/threeNetworkEndpoint'
import { formatBytes } from '@/utils/format'
import { networkRecoveryCountdown } from '@/utils/threeNetworkEndpoint'

const props = defineProps<{
  apiBaseUrl: string
  customEndpoints: CustomEndpoint[]
}>()

const { t } = useI18n()
const { copyToClipboard } = useClipboard()
const copiedEndpoint = ref<string | null>(null)
const network = useThreeNetworkEndpointStore()
const clock = ref(Date.now())
const hasOptimizedEndpoint = computed(() => props.customEndpoints.some(item => item.three_network_optimization))
const networkNow = computed(() => network.status ? Date.parse(network.status.server_time) + clock.value - network.receivedAt : clock.value)
const recovery = computed(() => networkRecoveryCountdown(network.status?.resumes_at || null, networkNow.value))
const [DefineNetworkStatus, NetworkStatus] = createReusableTemplate()
let statusTimer: ReturnType<typeof setInterval> | undefined

let copiedResetTimer: number | undefined

const allEndpoints = computed(() => {
  const items: Array<CustomEndpoint & { isDefault: boolean }> = []
  if (props.apiBaseUrl) {
    items.push({
      name: t('keys.endpoints.title'),
      endpoint: props.apiBaseUrl,
      description: '',
      isDefault: true,
    })
  }
  for (const ep of props.customEndpoints) {
    items.push({ ...ep, isDefault: false })
  }
  return items
})

const desktop = useMediaQuery('(min-width: 1024px)')
const list = ref<HTMLElement>()
const container = computed(() => list.value?.parentElement)
const availableWidth = ref(0)
const inlineWidth = ref(0)
const multiple = computed(() => allEndpoints.value.length > 1)
const tabbed = computed(() => multiple.value && (!desktop.value || inlineWidth.value > availableWidth.value))

// Keep the full row width while tabs are visible so switching layouts cannot change the threshold.
let resizeFrame = 0
useResizeObserver([container, list], () => {
  if (!desktop.value || !multiple.value) return
  cancelAnimationFrame(resizeFrame)
  resizeFrame = requestAnimationFrame(() => {
    if (!list.value || !container.value) return
    if (!tabbed.value) inlineWidth.value = list.value.getBoundingClientRect().width
    availableWidth.value = container.value.getBoundingClientRect().width
  })
})
watch([desktop, allEndpoints, () => network.status?.mode, () => !!network.status?.quota], () => {
  inlineWidth.value = 0
})

const traffic = computed(() => {
  const quota = network.status?.quota
  if (network.status?.mode !== 'optimized' || !quota) return null
  const bytes = Math.max(0, tabbed.value ? quota.used_bytes : quota.remaining_bytes)
  const remaining = formatBytes(Math.max(0, quota.remaining_bytes))
  return {
    label: tabbed.value ? t('keys.endpoints.usedTraffic', { amount: formatBytes(bytes) }) : remaining,
    title: t('keys.endpoints.remainingTraffic') + ' · ' + remaining,
    percent: Math.min(100, bytes / (quota.total_bytes || 1) * 100),
  }
})

const tabId = useId()
const selected = ref(0)
const activeIndex = computed(() => allEndpoints.value[selected.value] ? selected.value : 0)
const visibleEndpoints = computed(() =>
  tabbed.value ? allEndpoints.value.slice(activeIndex.value, activeIndex.value + 1) : allEndpoints.value
)

function endpointName(item: CustomEndpoint) {
  return item.three_network_optimization && network.status?.mode === 'direct'
    ? t('keys.endpoints.direct')
    : item.name
}

function selectTab(index: number, tab: HTMLElement) {
  selected.value = index
  const strip = tab.parentElement!
  const left = tab.offsetLeft
  if (left < strip.scrollLeft) strip.scrollLeft = left
  else if (left + tab.offsetWidth > strip.scrollLeft + strip.clientWidth) {
    strip.scrollLeft = left + tab.offsetWidth - strip.clientWidth
  }
}

function navigateTabs(event: KeyboardEvent) {
  const count = allEndpoints.value.length
  let index = activeIndex.value
  switch (event.key) {
    case 'ArrowLeft': index = (index + count - 1) % count; break
    case 'ArrowRight': index = (index + 1) % count; break
    case 'Home': index = 0; break
    case 'End': index = count - 1; break
    default: return
  }
  event.preventDefault()
  const tabs = event.currentTarget as HTMLElement
  const tab = tabs.querySelectorAll('button')[index]
  selectTab(index, tab)
  tab.focus({ preventScroll: true })
}

async function copy(url: string) {
  const success = await copyToClipboard(url, t('keys.endpoints.copied'))
  if (!success) return

  copiedEndpoint.value = url
  if (copiedResetTimer !== undefined) {
    window.clearTimeout(copiedResetTimer)
  }
  copiedResetTimer = window.setTimeout(() => {
    if (copiedEndpoint.value === url) {
      copiedEndpoint.value = null
    }
  }, 1800)
}

function tooltipHint(endpoint: string): string {
  return copiedEndpoint.value === endpoint
    ? t('keys.endpoints.copiedHint')
    : t('keys.endpoints.clickToCopy')
}

function speedTestUrl(endpoint: string): string {
  return `https://www.tcptest.cn/http/${encodeURIComponent(endpoint)}`
}

function refreshNetwork() {
  if (document.hidden || !hasOptimizedEndpoint.value) return
  clock.value = Date.now()
  void network.refresh()
}
watch(hasOptimizedEndpoint, refreshNetwork, { immediate: true })
onMounted(() => {
  statusTimer = setInterval(refreshNetwork, 60_000)
  document.addEventListener('visibilitychange', refreshNetwork)
})

onBeforeUnmount(() => {
  cancelAnimationFrame(resizeFrame)
  clearInterval(statusTimer)
  document.removeEventListener('visibilitychange', refreshNetwork)
  if (copiedResetTimer !== undefined) {
    window.clearTimeout(copiedResetTimer)
  }
})
</script>

<template>
  <div
    v-if="allEndpoints.length"
    ref="list"
    class="endpoint-list"
    :class="{ 'endpoint-tabbed': tabbed, 'endpoint-inline': multiple && !tabbed }"
  >
    <DefineNetworkStatus>
      <span
        v-if="network.status?.mode === 'direct'"
        class="endpoint-recovery"
        :title="t('keys.endpoints.recoversAt', { time: network.status.resumes_at ? new Date(network.status.resumes_at).toLocaleString() : '—' })"
        data-testid="network-recovery"
      >{{ recovery }}</span>
      <span
        v-else-if="traffic"
        class="endpoint-quota"
        role="progressbar"
        :aria-label="tabbed ? traffic.label : t('keys.endpoints.remainingTraffic')"
        :aria-valuenow="Math.round(traffic.percent)"
        :aria-valuemin="0"
        :aria-valuemax="100"
        :aria-valuetext="traffic.label"
        :title="traffic.title"
        data-testid="network-quota"
      >
        <span class="endpoint-quota-fill" :style="{ width: `${traffic.percent}%` }" aria-hidden="true"></span>
        <span class="endpoint-quota-value">{{ traffic.label }}</span>
      </span>
    </DefineNetworkStatus>
    <div v-if="tabbed" class="endpoint-header">
      <span class="endpoint-name">{{ t('keys.endpoints.title') }}</span>
      <div role="tablist" class="endpoint-tabs" :aria-label="t('keys.endpoints.title')" @keydown="navigateTabs">
        <button
          v-for="(item, index) in allEndpoints"
          :id="`${tabId}-tab-${index}`"
          :key="index"
          type="button"
          role="tab"
          :aria-controls="`${tabId}-panel`"
          :aria-selected="activeIndex === index"
          :title="item.description || undefined"
          :tabindex="activeIndex === index ? 0 : -1"
          @click="selectTab(index, $event.currentTarget as HTMLElement)"
        >
          {{ item.isDefault ? t('keys.endpoints.default') : endpointName(item) }}
          <NetworkStatus v-if="item.three_network_optimization" />
        </button>
      </div>
    </div>
    <div
      v-for="(item, index) in visibleEndpoints"
      :id="tabbed ? `${tabId}-panel` : undefined"
      :key="index"
      class="endpoint-item"
      :role="tabbed ? 'tabpanel' : undefined"
      :aria-labelledby="tabbed ? `${tabId}-tab-${activeIndex}` : undefined"
    >
      <span v-if="!tabbed" class="endpoint-name">{{ endpointName(item) }}</span>
      <NetworkStatus v-if="!tabbed && item.three_network_optimization" />
      <span
        v-if="!tabbed && item.isDefault"
        class="endpoint-default"
      >{{ t('keys.endpoints.default') }}</span>

      <span v-if="!tabbed" class="endpoint-divider" aria-hidden="true"></span>

      <div class="group/endpoint endpoint-address relative flex items-center gap-1.5">
        <div
          class="pointer-events-none absolute top-full left-1/2 z-20 mt-2 w-max max-w-[24rem] -translate-x-1/2 translate-y-1 rounded-xl border border-slate-200 bg-white px-3 py-2.5 text-left opacity-0 shadow-[0_14px_36px_-20px_rgba(15,23,42,0.35)] ring-1 ring-slate-200/80 transition-all duration-150 group-hover/endpoint:translate-y-0 group-hover/endpoint:opacity-100 group-focus-within/endpoint:translate-y-0 group-focus-within/endpoint:opacity-100 dark:border-slate-700 dark:bg-slate-900 dark:ring-slate-700/70"
        >
          <p
            v-if="item.description"
            class="max-w-[24rem] break-words text-xs leading-5 text-slate-600 dark:text-slate-200"
          >
            {{ item.description }}
          </p>
          <p
            class="flex items-center gap-1.5 text-[11px] leading-4 text-primary-600 dark:text-primary-300"
            :class="item.description ? 'mt-1.5' : ''"
          >
            <span class="h-1.5 w-1.5 rounded-full bg-primary-500 dark:bg-primary-300"></span>
            {{ tooltipHint(item.endpoint) }}
          </p>
          <div class="absolute left-1/2 bottom-full h-3 w-3 -translate-x-1/2 translate-y-1/2 rotate-45 border-t border-l border-slate-200 bg-white dark:border-slate-700 dark:bg-slate-900"></div>
        </div>

        <code
          class="endpoint-url"
          role="button"
          tabindex="0"
          @click="copy(item.endpoint)"
          @keydown.enter.prevent="copy(item.endpoint)"
          @keydown.space.prevent="copy(item.endpoint)"
        >{{ item.endpoint }}</code>

        <button
          type="button"
          class="rounded p-0.5 transition-colors"
          :class="copiedEndpoint === item.endpoint
            ? 'text-emerald-500 dark:text-emerald-400'
            : 'text-gray-400 hover:text-primary-500 dark:text-gray-500 dark:hover:text-primary-400'"
          :aria-label="tooltipHint(item.endpoint)"
          @click="copy(item.endpoint)"
        >
          <svg v-if="copiedEndpoint === item.endpoint" class="h-3 w-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.2">
            <path stroke-linecap="round" stroke-linejoin="round" d="M5 13l4 4L19 7" />
          </svg>
          <svg v-else class="h-3 w-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
            <path stroke-linecap="round" stroke-linejoin="round" d="M8 16H6a2 2 0 01-2-2V6a2 2 0 012-2h8a2 2 0 012 2v2m-6 12h8a2 2 0 002-2v-8a2 2 0 00-2-2h-8a2 2 0 00-2 2v8a2 2 0 002 2z" />
          </svg>
        </button>

        <a
          :href="speedTestUrl(item.endpoint)"
          target="_blank"
          rel="noopener noreferrer"
          class="rounded p-0.5 text-gray-400 transition-colors hover:text-amber-500 dark:text-gray-500 dark:hover:text-amber-400"
          :title="t('keys.endpoints.speedTest')"
        >
          <svg class="h-3 w-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
            <path stroke-linecap="round" stroke-linejoin="round" d="M13 10V3L4 14h7v7l9-11h-7z" />
          </svg>
        </a>
      </div>
    </div>
  </div>
</template>

<style scoped>
.endpoint-list { display: flex; gap: 16px; min-width: 0; }
.endpoint-inline { width: max-content; }
.endpoint-item{display:flex;align-items:center;gap:8px;min-width:0;max-width:100%;padding:8px 10px;border-radius:8px;font-size:12px;color:var(--studio-muted)}
.endpoint-item, .endpoint-tabbed { background-color: var(--endpoint-surface, transparent); }
@media (prefers-reduced-motion: no-preference) {
  .endpoint-item, .endpoint-tabbed { transition: background-color .2s ease; }
}
.endpoint-name{flex-shrink:0;font-weight:500;color:var(--studio-ink)}
.endpoint-quota{position:relative;display:inline-flex;justify-content:center;min-width:76px;overflow:hidden;border-radius:5px;background:var(--studio-haze);font-size:10px;line-height:20px;color:var(--studio-ink);flex-shrink:0}
.endpoint-quota-fill{position:absolute;inset:0 auto 0 0;background:#10b98140;transition:width .2s}.endpoint-quota-value{position:relative;padding:0 6px;font-variant-numeric:tabular-nums}
.endpoint-recovery{padding:1px 6px;border-radius:5px;background:#f59e0b20;color:var(--studio-ink);font-size:11px;font-variant-numeric:tabular-nums;flex-shrink:0}
.endpoint-default{flex-shrink:0;padding:2px 6px;border-radius:5px;background:var(--studio-haze);color:var(--studio-muted);font-size:10px;line-height:16px}
.endpoint-divider{width:1px;height:12px;flex-shrink:0;background:color-mix(in srgb,var(--studio-muted) 25%,transparent)}
.endpoint-address{min-width:0}.endpoint-url{min-width:0;overflow-wrap:anywhere;font-family:var(--font-mono,monospace);cursor:pointer;text-underline-offset:3px}
.endpoint-url:hover{color:var(--tf-console-active-ink);text-decoration:underline}.endpoint-url:focus-visible{outline:2px solid var(--tf-console-active-ink);outline-offset:3px;border-radius:4px}
.endpoint-address>button,.endpoint-address>a{flex-shrink:0;border-radius:5px;padding:4px;color:var(--studio-muted)}.endpoint-address>button:hover,.endpoint-address>a:hover{background:var(--tf-console-hover);color:var(--tf-console-active-ink)}.endpoint-address>button:focus-visible,.endpoint-address>a:focus-visible{outline:2px solid var(--tf-console-active-ink);outline-offset:2px}
.endpoint-address>button.text-emerald-500{color:#10b981}
.endpoint-tabbed {
  container-type: inline-size;
  display: block;
  padding: 0 12px;
  border-radius: 10px;
  font-size: 12px;
}
.endpoint-header { display: flex; align-items: center; gap: 12px; border-bottom: 1px solid var(--studio-grid); }
.endpoint-tabs {
  position: relative;
  display: flex;
  align-items: stretch;
  gap: 12px;
  min-width: 0;
  overflow-x: auto;
  overscroll-behavior-x: contain;
  scrollbar-width: none;
}
.endpoint-tabs::-webkit-scrollbar { display: none; }
.endpoint-tabs button {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex: none;
  padding: 9px 3px 7px;
  font-weight: 500;
  border-bottom: 2px solid transparent;
  color: var(--studio-muted);
  white-space: nowrap;
}
.endpoint-tabs button[aria-selected="true"] {
  color: var(--tf-console-active-ink);
  border-color: currentColor;
}
.endpoint-tabs button:focus-visible { outline: 2px solid var(--tf-console-active-ink); outline-offset: -2px; }
.endpoint-tabbed .endpoint-item { padding: 4px 0; background: transparent; }
@media (max-width: 1023px) {
  .endpoint-item { width: 100%; flex-wrap: wrap; }
  .endpoint-address { flex: 1 1 210px; }
  .endpoint-address > button, .endpoint-address > a { padding: 8px; }
  .endpoint-address svg { width: 14px; height: 14px; }
  .endpoint-url { flex: 1; padding-block: 5px; }
  .endpoint-divider { display: none; }
  .endpoint-name { max-width: 100%; overflow-wrap: anywhere; }
}
@container (max-width: 325px) {
  .endpoint-header > .endpoint-name { display: none; }
  .endpoint-tabs { gap: 6px; }
  .endpoint-tabs button { padding-inline: 2px; }
}
@media (hover: none) {
  .endpoint-address > .pointer-events-none { display: none; }
}
</style>
