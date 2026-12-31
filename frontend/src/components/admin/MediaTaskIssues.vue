<template>
  <section class="card space-y-4 p-5" data-testid="media-issues">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 class="text-lg font-medium">{{ t('mediaService.tabs.issues') }}</h2>
      <button class="btn btn-secondary" :disabled="loading" @click="load()">{{ t('mediaService.refresh') }}</button>
    </div>
    <p class="text-sm text-gray-500">{{ tr('hint') }}</p>
    <div class="flex flex-wrap gap-2">
      <button v-for="key in categories" :key="key" class="btn btn-sm" :class="filter === key ? 'btn-primary' : 'btn-secondary'"
              :aria-pressed="filter === key" :disabled="loading" @click="filter = key; load(1)">
        {{ tr(key) }} · {{ key === 'all' ? total : data.counts[key] || 0 }}
      </button>
    </div>
    <form class="flex gap-2" @submit.prevent="search = input.trim(); load(1)">
      <input v-model="input" type="search" class="input min-w-0 flex-1" :placeholder="tr('placeholder')" :aria-label="tr('placeholder')" maxlength="128" :disabled="loading" />
      <button class="btn btn-secondary" :disabled="loading">{{ tr('search') }}</button>
    </form>
    <p v-if="notice" role="status" class="rounded-lg bg-blue-50 p-3 text-sm text-blue-800 dark:bg-blue-950 dark:text-blue-200">{{ notice }}</p>
    <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
    <div :aria-busy="loading" class="divide-y divide-gray-200 dark:divide-dark-700">
      <article v-for="item in data.tasks" :key="item.task_id" class="grid gap-3 py-4 text-sm md:grid-cols-[minmax(0,1.3fr)_minmax(0,1fr)_auto] md:items-center">
        <div class="min-w-0 space-y-1">
          <div class="flex flex-wrap items-center gap-2">
            <span class="break-all font-medium">{{ item.model }}</span>
            <span class="text-xs text-gray-500">{{ formatDateTime(item.created_at) }}</span>
          </div>
          <p>{{ t('mediaService.userId') }} {{ item.user_id }} · {{ tr('group') }} {{ item.group_id }}</p>
          <p class="select-all break-all font-mono text-xs text-gray-500">{{ item.task_id }}</p>
          <p v-if="item.upstream_task_id" class="break-all text-xs text-gray-500">{{ tr('provider') }} <span class="select-all font-mono">{{ item.upstream_task_id }}</span></p>
          <MediaVideoLinks v-for="(video, index) in item.videos" :key="index" :source="video.upstream_url" :r2="video.r2_url" />
        </div>
        <div class="min-w-0 space-y-1">
          <span class="rounded px-2 py-1 text-xs font-medium" :class="item.kind === 'failed' ? 'bg-red-50 text-red-800 dark:bg-red-950 dark:text-red-200' : 'bg-amber-50 text-amber-900 dark:bg-amber-950 dark:text-amber-200'">{{ tr(item.kind) }}</span>
          <p>{{ reason(item) }}</p>
          <MediaUpstreamErrors :errors="item.upstream_errors" />
          <p v-if="item.archive_error" class="text-red-600">{{ tr(item.archive_error) }}</p>
          <p v-else-if="item.busy && item.videos?.some(video => !video.r2_url)" class="text-xs text-gray-500">{{ tr('savingVideo') }}</p>
          <p v-if="item.kind === 'settlement'" class="text-xs text-gray-500">
            <span v-if="item.seconds">{{ tr('seconds') }} {{ item.seconds }} · </span>
            {{ t('mediaService.issues.attempts', { n: item.attempts }) }}
          </p>
        </div>
        <button class="btn btn-secondary btn-sm" :disabled="loading || item.busy" data-testid="settle" @click="open(item)">{{ actionLabel(item) }}</button>
      </article>
      <p v-if="!data.tasks.length && !error" class="py-6 text-center text-sm text-gray-500">{{ loading ? t('common.loading') : tr('empty') }}</p>
    </div>
    <div v-if="data.total" class="flex items-center justify-end gap-3 text-sm">
      <button class="btn btn-secondary btn-sm" :disabled="loading || data.page === 1" @click="load(data.page - 1)">{{ tr('prev') }}</button>
      {{ data.page }} / {{ Math.ceil(data.total / data.page_size) }}
      <button class="btn btn-secondary btn-sm" :disabled="loading || data.page * data.page_size >= data.total" @click="load(data.page + 1)">{{ tr('next') }}</button>
    </div>
    <BaseDialog :show="!!selected" :title="tr('confirm')" :show-close-button="!saving" @close="close">
      <form v-if="selected" class="space-y-4 text-sm" data-testid="issue-form" @submit.prevent="settle">
        <div class="space-y-1 rounded-lg bg-gray-50 p-3 dark:bg-dark-900">
          <p class="break-all font-medium">{{ selected.model }} · {{ t('mediaService.userId') }} {{ selected.user_id }} · {{ tr('group') }} {{ selected.group_id }}</p>
          <p class="break-all font-mono text-xs">{{ selected.task_id }}</p>
          <p>{{ reason(selected) }}</p>
        </div>
        <p>{{ tr('confirmHint') }}</p>
        <label v-if="selected.needs_seconds" class="block font-medium">{{ tr('seconds') }}
          <input v-model.number="seconds" class="input mt-2 w-full" type="number" min="1" max="2147483647" step="1" required :disabled="saving" />
          <span class="mt-1 block font-normal text-amber-700 dark:text-amber-300">{{ tr('secondsHint') }}</span>
        </label>
        <p v-else-if="selected.seconds">{{ tr('seconds') }} · {{ selected.seconds }}</p>
        <p v-if="problem" role="alert" class="text-red-600">{{ problem }}</p>
        <div class="flex justify-end gap-2">
          <button type="button" class="btn btn-secondary" :disabled="saving" @click="close">{{ t('common.cancel') }}</button>
          <button class="btn btn-primary" :disabled="saving || !valid">{{ tr(saving ? 'busy' : 'confirm') }}</button>
        </div>
      </form>
    </BaseDialog>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import MediaUpstreamErrors from './MediaUpstreamErrors.vue'
import MediaVideoLinks from './MediaVideoLinks.vue'
import { formatDateTime } from '@/utils/format'
import { mediaServiceAPI as api, type IssuePage, type MediaIssue } from '@/api/admin/mediaService'

const { t } = useI18n()
const tr = (key: string) => t('mediaService.issues.' + key)
const reason = (item: MediaIssue) => tr(item.reason) + (item.http_status ? ' · HTTP ' + item.http_status : '')
function actionLabel(item: MediaIssue) {
  if (!item.busy) return tr('settle')
  return tr(item.kind === 'settlement' && item.attempts > 0 && !item.archive_error ? 'retrying' : 'busy')
}
const categories = ['all', 'settlement', 'timeout', 'failed', 'retrieval', 'unknown']
const filter = ref('all'), input = ref(''), search = ref('')
const loading = ref(false), saving = ref(false), error = ref(''), problem = ref(''), notice = ref('')
let startedTask = ''
const data = ref<IssuePage>({ page: 1, total: 0, page_size: 25, tasks: [], counts: {} })
const total = computed(() => Object.values(data.value.counts).reduce((a, b) => a + b, 0))
const selected = ref<MediaIssue>(), seconds = ref<number | ''>('')
const valid = computed(() => !selected.value?.needs_seconds || (typeof seconds.value === 'number' && Number.isInteger(seconds.value) && seconds.value > 0 && seconds.value <= 2147483647))
let timer: ReturnType<typeof setTimeout> | undefined
let disposed = false
function message(e: unknown) { return (e as { message?: string })?.message || t('mediaService.failed') }
async function load(page = data.value.page) {
  if (loading.value || disposed) return
  clearTimeout(timer)
  loading.value = true
  error.value = ''
  try {
    const params = new URLSearchParams({ page: String(page), q: search.value, kind: filter.value === 'all' ? '' : filter.value })
    data.value = await api.agent<IssuePage>('GET', '/tasks/issues?' + params)
    if (startedTask && data.value.tasks.some(row => row.task_id === startedTask && !row.busy)) notice.value = ''
  } catch (e) { error.value = message(e) } finally {
    loading.value = false
    scheduleRefresh()
  }
}
function scheduleRefresh() {
  if (!disposed && data.value.tasks.some(row => row.busy)) timer = setTimeout(() => load(), 5000)
}
function open(item: MediaIssue) {
  clearTimeout(timer)
  selected.value = { ...item }
  seconds.value = ''
  problem.value = notice.value = ''
}
function close() {
  if (saving.value) return
  selected.value = undefined
  scheduleRefresh()
}
async function settle() {
  const item = selected.value
  if (!item || saving.value || !valid.value) return
  saving.value = true
  problem.value = ''
  try {
    const { outcome } = await api.settleTask(item.task_id, item.needs_seconds ? Number(seconds.value) : undefined)
    if (outcome === 'started' || outcome === 'resolved') {
      startedTask = outcome === 'started' ? item.task_id : ''
      notice.value = tr(outcome)
      selected.value = undefined
      await load()
    } else {
      if (outcome === 'duration') {
        item.needs_seconds = true
        await load()
      }
      problem.value = tr(outcome)
    }
  } catch (e) { problem.value = message(e) } finally { saving.value = false }
}
onMounted(() => load())
onUnmounted(() => { disposed = true; clearTimeout(timer) })
</script>
