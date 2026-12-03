<template>
  <StudioLayout class="channel-scene-page">
    <template #filters>
      <StudioMonitorToolbar
        v-model:range="range"
        :updated-at="snapshot?.coverage.data_through"
        :bootstrap-active="bootstrapActive"
        :bootstrap-percent="bootstrapPercent"
        :busy="loading || refreshing"
        @refresh="reload(false)"
      />
    </template>
    <StudioCandleScene :cards="groupCards" :coverage="coverage" :loading="loading && !groupCards.length" :range="range" :thresholds="healthThresholds">
      <template #summary><StudioMonitorSummary :metrics="snapshot?.metrics" :loading="loading && !snapshot" :thresholds="healthThresholds" /></template>
    </StudioCandleScene>
  </StudioLayout>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import type { MonitorRange } from '@/api/channelMonitorV2'
import StudioLayout from '@/components/user/dashboard/studio/DashboardStudioLayout.vue'
import StudioCandleScene from './StudioCandleScene.vue'
import StudioMonitorToolbar from './StudioMonitorToolbar.vue'
import StudioMonitorSummary from './StudioMonitorSummary.vue'
import { useStudioGroupCards } from './useStudioGroupCards'

const route = useRoute()
const router = useRouter()
const parseRange = (value: unknown): MonitorRange => ['90m', '24h', '7d', '30d'].includes(String(value)) ? value as MonitorRange : '90m'
const range = ref<MonitorRange>(parseRange(route.query.range))
const { loading, refreshing, snapshot, groupCards, coverage, bootstrapActive, bootstrapPercent, healthThresholds, reload } = useStudioGroupCards({ range, candles: true })
watch(range, value => {
  void router.replace({ query: { ...route.query, range: value } })
})
watch(() => route.query.range, value => { range.value = parseRange(value) })
</script>

<style scoped>
.channel-scene-page :deep(main){padding:0 24px 20px}.channel-scene-page :deep(.studio-navigation){min-height:86px}.channel-scene-page :deep(.studio-page-title){min-width:0}
@media(max-width:1023px){.channel-scene-page :deep(main){padding:0 16px 16px}}
@media(max-width:640px){.channel-scene-page :deep(.studio-navigation){flex-wrap:wrap;gap:8px;padding:10px 12px;min-height:94px}.channel-scene-page :deep(main){padding:0 8px 8px}}
</style>
