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
    <StudioCandleScene :cards="groupCards" :coverage="coverage" :loading="loading && !groupCards.length" @clients="clientGroup = $event" />
    <StudioCacheClientsDialog
      v-if="clientGroup?.groupId"
      :group-id="clientGroup.groupId"
      :group-name="clientGroup.label"
      :platform="clientGroup.sourcePlatform || clientGroup.platform || ''"
      :range="range"
      initial-mode="sync"
      @close="clientGroup = null"
    />
  </StudioLayout>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import type { MonitorRange } from '@/api/channelMonitorV2'
import StudioLayout from '@/components/user/dashboard/studio/DashboardStudioLayout.vue'
import StudioCandleScene from './StudioCandleScene.vue'
import StudioMonitorToolbar from './StudioMonitorToolbar.vue'
import StudioCacheClientsDialog from './StudioCacheClientsDialog.vue'
import { useStudioGroupCards, type StudioGroupCard } from './useStudioGroupCards'

const route = useRoute()
const router = useRouter()
const parseRange = (value: unknown): MonitorRange => ['90m', '24h', '7d', '30d'].includes(String(value)) ? value as MonitorRange : '90m'
const range = ref<MonitorRange>(parseRange(route.query.range))
const clientGroup = ref<StudioGroupCard | null>(null)
const { loading, refreshing, snapshot, groupCards, coverage, bootstrapActive, bootstrapPercent, reload } = useStudioGroupCards({ range, candles: true })
watch(range, value => {
  clientGroup.value = null
  void router.replace({ query: { ...route.query, range: value } })
})
watch(() => route.query.range, value => { range.value = parseRange(value) })
</script>

<style scoped>
.channel-scene-page :deep(main){padding:0 24px 20px}.channel-scene-page :deep(.studio-navigation){min-height:86px}.channel-scene-page :deep(.studio-page-title){min-width:0}
@media(max-width:1023px){.channel-scene-page :deep(main){padding:0 16px 16px}}
@media(max-width:640px){.channel-scene-page :deep(.studio-navigation){flex-wrap:wrap;gap:8px;padding:10px 12px;min-height:94px}.channel-scene-page :deep(main){padding:0 8px 8px}}
</style>
