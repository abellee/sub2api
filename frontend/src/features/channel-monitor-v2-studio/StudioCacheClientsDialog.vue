<template>
  <BaseDialog :show="true" :title="`${groupName} · ${t('channelMonitorV2.cacheClients.title')}`" @close="emit('close')">
    <p class="mb-3 text-xs leading-5 text-gray-500 dark:text-dark-300">{{ t('channelMonitorV2.cacheClients.description') }}</p>
    <p v-if="data?.coverage.coverage_complete === false" class="mb-3 text-xs leading-5 text-amber-600 dark:text-amber-400">{{ t('channelMonitorV2.cacheClients.partial') }}</p>
    <div class="mb-4 flex justify-center gap-1" role="group" :aria-label="t('channelMonitorV2.cacheClients.title')">
      <button v-for="item in modes" :key="item.key" type="button" :aria-pressed="mode === item.key"
        class="rounded-lg px-3 py-1.5 text-xs font-semibold focus-visible:outline focus-visible:outline-2"
        :class="mode === item.key ? 'bg-primary-500/10 text-primary-600 dark:text-primary-400' : 'text-gray-500 dark:text-dark-300'"
        @click="mode = item.key">{{ item.label }}</button>
    </div>
    <div v-if="loading" class="space-y-3" role="status" :aria-label="t('common.loading')" aria-busy="true">
      <Skeleton v-for="row in 4" :key="row" :height="36" />
    </div>
    <div v-else-if="failed" class="py-6 text-center text-sm text-gray-500 dark:text-dark-300" role="alert">
      <p>{{ t('channelMonitorV2.cacheClients.failed') }}</p>
      <button type="button" class="mt-3 text-primary-500 underline" @click="load">{{ t('channelMonitorV2.cacheClients.retry') }}</button>
    </div>
    <table v-else-if="clients.length" class="w-full text-xs">
      <thead><tr class="border-b border-gray-200 text-gray-500 dark:border-dark-600 dark:text-dark-300">
        <th class="pb-2 text-left font-medium">{{ t('channelMonitorV2.cacheClients.client') }}</th>
        <th class="pb-2 text-right font-medium">{{ t('channelMonitorV2.cacheClients.requestShare') }}</th>
        <th class="pb-2 text-right font-medium">{{ t('channelMonitorV2.cacheClients.tokenShare') }}</th>
      </tr></thead>
      <tbody><tr v-for="client in clients" :key="client.client" class="border-b border-gray-100 dark:border-dark-700">
        <td class="py-3 pr-3 font-semibold text-gray-800 dark:text-dark-100">{{ clientLabel(client.client) }}</td>
        <td class="py-3 pl-2 text-right tabular-nums text-gray-600 dark:text-dark-200">{{ formatStudioSplitCacheRate(client.request_share) }}</td>
        <td class="py-3 pl-2 text-right tabular-nums text-gray-600 dark:text-dark-200">{{ formatStudioSplitCacheRate(client.input_token_share) }}</td>
      </tr></tbody>
    </table>
    <p v-else class="py-8 text-center text-sm text-gray-500 dark:text-dark-300">{{ t('channelMonitorV2.cacheClients.empty') }}</p>
    <p class="mt-4 text-[11px] leading-5 text-gray-400 dark:text-dark-400">{{ t('channelMonitorV2.ranges.' + range) }} · {{ t('channelMonitorV2.cacheClients.identification') }}</p>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Skeleton from '@/components/common/Skeleton.vue'
import { getCacheClients, type MonitorCacheClients, type MonitorRange } from '@/api/channelMonitorV2'
import { useAuthStore } from '@/stores/auth'
import { formatStudioSplitCacheRate } from './studioFormat'

const props = defineProps<{ groupId: number; groupName: string; platform: string; range: MonitorRange; initialMode: 'sync' | 'stream' }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const auth = useAuthStore()
const mode = ref(props.initialMode)
const modes = computed(() => [
  { key: 'sync', label: t('channelMonitorV2.metrics.syncCacheRate') },
  { key: 'stream', label: t('channelMonitorV2.metrics.streamCacheRate') },
] as const)
const data = ref<MonitorCacheClients | null>(null)
const loading = ref(false)
const failed = ref(false)
const clients = computed(() => (data.value?.items || []).filter(client => client.request_type === mode.value))
const clientLabel = (label: string) => ['other', 'unknown'].includes(label) ? t(`channelMonitorV2.cacheClients.${label}`) : label
let controller: AbortController | null = null

async function load() {
  controller?.abort()
  const request = new AbortController()
  controller = request
  loading.value = true
  failed.value = false
  data.value = null
  try {
    const result = await getCacheClients({ range: props.range, groupIds: [props.groupId], platforms: [props.platform], models: [] }, auth.isAdmin, request.signal)
    if (!request.signal.aborted) data.value = result
  } catch {
    if (!request.signal.aborted) failed.value = true
  } finally {
    if (!request.signal.aborted) loading.value = false
  }
}
watch(() => [props.groupId, props.platform, props.range], () => { void load() }, { immediate: true })
onBeforeUnmount(() => controller?.abort())
</script>
