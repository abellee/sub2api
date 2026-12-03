<template>
  <div class="monitor-scene-toolbar">
    <span v-if="updatedAt" class="monitor-scene-updated">{{ t('channelMonitorV2.updatedTo', { time: formattedTime }) }}</span>
    <div class="monitor-scene-ranges" role="group" :aria-label="t('channelMonitorV2.timeRange')">
      <button v-for="value in ranges" :key="value" type="button" :aria-pressed="range === value" :class="{ active: range === value }" @click="emit('update:range', value)">{{ t(`channelMonitorV2.ranges.${value}`) }}</button>
    </div>
    <HelpTooltip v-if="bootstrapActive" width-class="w-72">
      <template #trigger>
        <span class="monitor-bootstrap" tabindex="0" role="progressbar" :aria-label="t('channelMonitorV2.bootstrap.working')" :aria-valuenow="progress" :aria-valuemin="0" :aria-valuemax="100">
          <svg viewBox="0 0 36 36" aria-hidden="true"><circle class="progress-track" cx="18" cy="18" r="15" /><circle class="progress-value" cx="18" cy="18" r="15" pathLength="100" :stroke-dasharray="`${progress} 100`" /></svg>
          <LoadingSpinner size="sm" />
        </span>
      </template>
      <p class="mb-1 font-semibold">{{ t('channelMonitorV2.bootstrap.progress', { percent: progress }) }}</p>
      <p>{{ t('channelMonitorV2.bootstrap.description') }}</p>
    </HelpTooltip>
    <button v-else class="monitor-scene-refresh" type="button" :disabled="busy" :aria-label="t('common.refresh')" :title="t('common.refresh')" @click="emit('refresh')"><Icon name="refresh" size="sm" :class="{ 'animate-spin': busy }" /></button>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { MonitorRange } from '@/api/channelMonitorV2'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
const props = defineProps<{ range: MonitorRange; updatedAt?: string; bootstrapActive: boolean; bootstrapPercent: number; busy: boolean }>()
const emit = defineEmits<{ 'update:range': [value: MonitorRange]; refresh: [] }>()
const { t, locale } = useI18n()
const ranges: MonitorRange[] = ['90m', '24h', '7d', '30d']
const progress = computed(() => Math.min(100, Math.max(0, Math.round(Number.isFinite(props.bootstrapPercent) ? props.bootstrapPercent : 0))))
const formattedTime = computed(() => {
  const time = new Date(props.updatedAt || '')
  return Number.isFinite(time.getTime()) ? new Intl.DateTimeFormat(locale.value || undefined, { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' }).format(time) : '—'
})
</script>

<style scoped>
.monitor-scene-toolbar{margin-left:auto;display:flex;align-items:center;justify-content:flex-end;gap:16px;min-width:0;color:var(--tf-console-text-muted)}
.monitor-scene-updated{font-size:11px;font-variant-numeric:tabular-nums;white-space:nowrap}
.monitor-scene-ranges{display:flex;gap:4px;padding:4px;border-radius:12px;background:var(--tf-console-hover)}
.monitor-scene-ranges button{padding:6px 10px;border-radius:8px;font-size:12px;white-space:nowrap}.monitor-scene-ranges button.active{background:var(--tf-console-surface);color:var(--tf-console-active-ink);box-shadow:0 1px 4px #0001}
.monitor-scene-refresh,.monitor-bootstrap{display:inline-grid;place-items:center;position:relative;width:36px;height:36px;flex:none;border-radius:50%;color:#4d7bfa}.monitor-scene-refresh:hover{background:var(--tf-console-hover)}.monitor-scene-refresh:disabled{opacity:.5}
.monitor-bootstrap svg{position:absolute;inset:0;width:36px;height:36px;transform:rotate(-90deg);fill:none;stroke-width:2}.progress-track{stroke:currentColor;opacity:.15}.progress-value{stroke:currentColor;stroke-linecap:round;transition:stroke-dasharray .5s}
button:focus-visible,.monitor-bootstrap:focus-visible{outline:2px solid #4d7bfa;outline-offset:3px}
@media(max-width:640px){.monitor-scene-toolbar{gap:8px;flex-wrap:wrap}.monitor-scene-updated{font-size:10px}.monitor-scene-ranges button{padding:5px 6px;font-size:11px}}
</style>
