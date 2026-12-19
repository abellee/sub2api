<template>
  <section class="card space-y-3 p-5" data-testid="mcp-stats" :aria-busy="loading">
    <div class="flex items-center justify-between gap-3">
      <div class="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('mediaService.mcpStats.title') }}</h2>
        <span v-if="stats" class="text-xs text-gray-500 dark:text-gray-400">{{ stats.date }} · {{ stats.timezone }}</span>
      </div>
      <button type="button" class="btn btn-secondary btn-sm shrink-0" :disabled="loading" @click="refresh">{{ t('mediaService.refresh') }}</button>
    </div>
    <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ t('mediaService.mcpStats.unavailable') }}</p>
    <template v-else>
      <dl class="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6">
        <div v-for="metric in metrics" :key="metric.key" class="rounded-lg bg-gray-50 px-3 py-2 dark:bg-dark-900">
          <dt class="text-sm text-gray-600 dark:text-gray-400">{{ t(`mediaService.mcpStats.${metric.key}`) }}</dt>
          <dd class="mt-1 text-xl font-semibold tabular-nums" :class="metric.color">{{ stats ? stats[metric.key].toLocaleString() : '—' }}</dd>
        </div>
      </dl>
      <p class="text-xs text-gray-500 dark:text-gray-400">
        {{ t('mediaService.mcpStats.hint') }}
        <span v-if="stats?.unclassified" class="text-amber-700 dark:text-amber-300">{{ t('mediaService.mcpStats.unclassified', { count: stats.unclassified }) }}</span>
      </p>
    </template>
  </section>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { mediaServiceAPI, type CreativeDailyStats } from '@/api/admin/mediaService'

const { t } = useI18n()
const metrics = [
  { key: 'total', color: 'text-primary-600 dark:text-primary-400' },
  { key: 'succeeded', color: 'text-green-600 dark:text-green-400' },
  { key: 'failed', color: 'text-red-600 dark:text-red-400' },
  { key: 'pending', color: 'text-amber-700 dark:text-amber-400' },
  { key: 'images', color: 'text-gray-900 dark:text-white' },
  { key: 'videos', color: 'text-gray-900 dark:text-white' },
] as const
const stats = ref<CreativeDailyStats>()
const loading = ref(false)
const error = ref(false)
let timer: number

async function refresh() {
  if (loading.value) return
  loading.value = true
  try {
    stats.value = await mediaServiceAPI.creativeStats()
    error.value = false
  } catch {
    stats.value = undefined
    error.value = true
  } finally {
    loading.value = false
  }
}

function refreshWhenVisible() {
  if (!document.hidden) void refresh()
}

onMounted(() => {
  void refresh()
  timer = window.setInterval(refreshWhenVisible, 60_000)
  document.addEventListener('visibilitychange', refreshWhenVisible)
})
onUnmounted(() => {
  window.clearInterval(timer)
  document.removeEventListener('visibilitychange', refreshWhenVisible)
})
</script>
