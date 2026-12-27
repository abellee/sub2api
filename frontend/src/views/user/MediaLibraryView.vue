<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import { useI18n } from 'vue-i18n'
import StudioLayout from '@/components/user/dashboard/studio/DashboardStudioLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import MediaCallbackDialog from '@/components/media/MediaCallbackDialog.vue'
import MediaLibraryCard from '@/components/media/MediaLibraryCard.vue'
import MediaLightbox from '@/components/media/MediaLightbox.vue'
import { mediaLibraryAPI, type MediaFile, type MediaTask } from '@/api/mediaLibrary'
import { formatDateTime } from '@/utils/format'
import { useClipboard } from '@/composables/useClipboard'

const { t } = useI18n()
const { copyToClipboard } = useClipboard()
const callbackOpen = ref(false)
const files = ref<MediaFile[]>([])
const tasks = ref<MediaTask[]>([])
const updateError = ref(false)
const watchError = ref(false)
let watchCursor = ''
let subscription: AbortController | undefined
let polling = false
let revision = 0
let pollTimer: ReturnType<typeof setInterval>
const loading = ref(false)
const loadError = ref(false)
const retentionMinutes = ref<number | null>(null)
const diskUsageThreshold = ref(0)
const nextCursor = ref('')
const hasMore = ref(true)
const sentinel = ref<HTMLElement>()
const filter = ref('all')
const now = ref(Date.now())
const selectedID = ref<string | null>(null)
const confirmation = ref<MediaFile[] | null>(null)
const clearing = ref(false)
const deleting = ref(false)
const progressOpen = ref(false)
const total = ref(0)
const processed = ref(0)
const deleted = ref(0)
const failedIDs = ref<string[]>([])
const busyIDs = ref<string[]>([])
const actionError = ref(false)
const collecting = ref(false)
const clearLoadError = ref(false)
const controller = new AbortController()
let timer: ReturnType<typeof setInterval>
let observer: IntersectionObserver | undefined
const rows = computed(() => {
  const grouped = new Map<string, MediaFile[]>()
  for (const file of files.value) {
    if (filter.value !== 'all' && !file.content_type.startsWith(`${filter.value}/`)) continue
    const group = grouped.get(file.task_id) || []
    group.push(file)
    grouped.set(file.task_id, group)
  }
  const result = tasks.value.map(task => {
    const outputs = grouped.get(task.task_id) || []
    grouped.delete(task.task_id)
    return { ...task, outputs }
  }).filter(row => row.status !== 'succeeded' || row.outputs.length)
  // File-only responses from older servers do not carry the task completion time.
  for (const outputs of grouped.values()) {
    const file = outputs[0]
    result.push({ task_id: file.task_id, model: file.model, kind: file.content_type.split('/')[0], status: 'succeeded',
      progress: 100, created_at: file.created_at, completed_at: null, outputs })
  }
  return result.map(row => ({
    ...row,
    dates: [
      { label: 'createdAt', value: row.created_at, text: formatDateTime(row.created_at) },
      { label: 'completedAt', value: row.completed_at, text: formatDateTime(row.completed_at) }
    ]
  }))
})
const visible = computed(() => rows.value.flatMap(row => row.outputs))
const selected = computed(() => visible.value.find(file => file.id === selectedID.value))
const selectedIndex = computed(() => visible.value.findIndex(file => file.id === selectedID.value))
const percent = computed(() => total.value ? Math.round(processed.value / total.value * 100) : deleting.value || clearLoadError.value ? 0 : 100)
const retentionHint = computed(() => {
  if (files.value.length && files.value.every(file => file.remote)) return t('mediaLibrary.upstreamRetentionHint')
  const hint = retentionMinutes.value === null
    ? t('mediaLibrary.retentionHint')
    : retentionMinutes.value === 0
      ? t(diskUsageThreshold.value ? 'mediaLibrary.retentionNoExpiry' : 'mediaLibrary.retentionForever')
      : t('mediaLibrary.retentionDurationHint', { minutes: retentionMinutes.value })
  const localHint = diskUsageThreshold.value
    ? `${hint}；${t('mediaLibrary.diskPressureHint', { percent: diskUsageThreshold.value })}`
    : hint
  return files.value.some(file => file.remote) ? `${t('mediaLibrary.upstreamRetentionHint')} ${localHint}` : localHint
})

async function loadRetention() {
  try {
    const { file_retention_minutes, disk_usage_threshold_percent = 0 } = await mediaLibraryAPI.retention(controller.signal)
    retentionMinutes.value = Number.isInteger(file_retention_minutes) && file_retention_minutes >= 0 ? file_retention_minutes : null
    diskUsageThreshold.value = Number.isInteger(disk_usage_threshold_percent) && disk_usage_threshold_percent > 0 && disk_usage_threshold_percent <= 100 ? disk_usage_threshold_percent : 0
  } catch { retentionMinutes.value = null; diskUsageThreshold.value = 0 }
}

async function loadMore() {
  if (loading.value || deleting.value || !hasMore.value) return
  loading.value = true
  loadError.value = false
  try {
    const page = await mediaLibraryAPI.list(nextCursor.value, controller.signal, filter.value)
    if (!nextCursor.value) watchCursor = page.watch_cursor || ''
    if (page.tasks) {
      const known = new Set(tasks.value.map(task => task.task_id))
      tasks.value.push(...page.tasks.filter(task => !known.has(task.task_id)))
    }
    const existing = new Set(files.value.map(file => file.id))
    files.value.push(...page.items.filter(file => !existing.has(file.id)))
    nextCursor.value = page.next_cursor
    hasMore.value = !!page.next_cursor
  } catch {
    if (!controller.signal.aborted) loadError.value = true
  } finally {
    loading.value = false
    void watchCreations()
  }
}

function stopWatching() {
  subscription?.abort()
  subscription = undefined
}

async function watchCreations() {
  if (!watchCursor || subscription || document.hidden || deleting.value || loading.value) return
  const request = new AbortController()
  subscription = request
  try {
    while (!request.signal.aborted) {
      const page = await mediaLibraryAPI.list('', request.signal, filter.value, undefined, watchCursor)
      if (request.signal.aborted) return
      watchError.value = false
      if (!page.watch_cursor) {
        // The server no longer has our position. Rebuild from the newest page.
        refresh()
        return
      }
      watchCursor = page.watch_cursor
      if (page.tasks?.length) {
        const known = new Set(tasks.value.map(task => task.task_id))
        tasks.value.unshift(...page.tasks.filter(task => !known.has(task.task_id)))
        files.value.unshift(...page.items.filter(file => !known.has(file.task_id)))
      }
    }
  } catch {
    if (!request.signal.aborted) watchError.value = true
  } finally {
    if (subscription === request) subscription = undefined
  }
}

function syncLibrary() {
  if (document.hidden) {
    stopWatching()
    return
  }
  void watchCreations()
  void updateProgress()
}

async function updateProgress() {
  if (polling || document.hidden || deleting.value || loading.value) return
  const ids = tasks.value.filter(task => !['succeeded', 'failed', 'interrupted'].includes(task.status)).map(task => task.task_id)
  if (!ids.length) return
  const version = revision
  polling = true
  try {
    for (let i = 0; i < ids.length; i += 50) {
      const batch = ids.slice(i, i + 50)
      const page = await mediaLibraryAPI.list('', controller.signal, filter.value, batch)
      if (version !== revision || !page.tasks) return
      const updates = new Map(page.tasks.map(task => [task.task_id, task]))
      const selected = new Set(batch)
      tasks.value = tasks.value.flatMap(task => selected.has(task.task_id) ? updates.get(task.task_id) || [] : task)
      files.value.push(...page.items)
    }
    updateError.value = false
  } catch {
    if (version === revision) updateError.value = true
  } finally { polling = false }
}

function refresh(kind = filter.value) {
  if (loading.value || deleting.value) return
  stopWatching()
  watchCursor = ''
  watchError.value = false
  revision++
  updateError.value = false
  tasks.value = []
  filter.value = kind
  files.value = []
  selectedID.value = null
  nextCursor.value = ''
  hasMore.value = true
  void loadRetention()
  void loadMore()
}

function askDelete(items: MediaFile[], all = false) {
  if (deleting.value || loading.value) return
  clearing.value = all
  actionError.value = false
  confirmation.value = [...items]
}

async function remove(ids: string[], showProgress: boolean, all = false) {
  if (deleting.value || (!ids.length && !all)) return
  stopWatching()
  revision++
  confirmation.value = null
  selectedID.value = null
  deleting.value = true
  progressOpen.value = showProgress
  total.value = ids.length
  processed.value = deleted.value = 0
  failedIDs.value = []
  busyIDs.value = []
  actionError.value = false
  clearLoadError.value = false
  let allFiles: MediaFile[] = []
  try {
    // Unmount previews before deleting so this page stops holding open media transfers.
    await nextTick()
    if (all) {
      collecting.value = true
      try {
        let after = ''
        do {
          const page = await mediaLibraryAPI.list(after, controller.signal)
          allFiles.push(...page.items)
          after = page.next_cursor
        } while (after)
        allFiles = [...new Map(allFiles.map(file => [file.id, file])).values()]
        ids = allFiles.map(file => file.id)
        total.value = ids.length
      } catch {
        clearLoadError.value = true
        return
      } finally { collecting.value = false }
    }
    for (let offset = 0; offset < ids.length; offset += 10) {
      const batch = ids.slice(offset, offset + 10)
      try {
        const result = await mediaLibraryAPI.delete(batch)
        const removed = new Set(result.deleted_ids.filter(id => batch.includes(id)))
        files.value = files.value.filter(file => !removed.has(file.id))
        deleted.value += removed.size
        failedIDs.value.push(...batch.filter(id => !removed.has(id)))
        busyIDs.value.push(...(result.busy_ids || []).filter(id => batch.includes(id) && !removed.has(id)))
      } catch { failedIDs.value.push(...batch) }
      processed.value += batch.length
    }
    actionError.value = failedIDs.value.length > 0
    if (all) {
      const failed = new Set(failedIDs.value)
      files.value = allFiles.filter(file => failed.has(file.id))
    }
  } finally {
    deleting.value = false
    void watchCreations()
  }
}

function confirmDelete() {
  if (confirmation.value) void remove(confirmation.value.map(file => file.id), clearing.value, clearing.value)
}

function movePreview(direction: number) {
  const file = visible.value[selectedIndex.value + direction]
  if (file) selectedID.value = file.id
}

onBeforeRouteLeave(() => !deleting.value)
watch([sentinel, loading, hasMore, loadError, deleting, confirmation, progressOpen, selectedID], () => {
  observer?.disconnect()
  if (sentinel.value && !loading.value && hasMore.value && !loadError.value && !deleting.value && !confirmation.value && !progressOpen.value && !selectedID.value) observer?.observe(sentinel.value)
}, { flush: 'post' })
onMounted(() => {
  observer = new IntersectionObserver(entries => { if (entries.some(entry => entry.isIntersecting)) void loadMore() }, { rootMargin: '400px' })
  refresh()
  timer = setInterval(() => { now.value = Date.now() }, 1000)
  document.addEventListener('visibilitychange', syncLibrary)
  pollTimer = setInterval(syncLibrary, 5000)
})
onUnmounted(() => {
  revision++
  document.removeEventListener('visibilitychange', syncLibrary)
  stopWatching()
  watchCursor = ''
  controller.abort()
  observer?.disconnect()
  clearInterval(timer)
  clearInterval(pollTimer)
})
</script>

<template>
  <StudioLayout>
    <section class="media-library">
      <header class="library-heading">
        <p class="library-description">{{ t('mediaLibrary.description') }}</p>
        <div class="library-actions">
          <button class="btn btn-secondary" data-callback @click="callbackOpen = true"><Icon name="bell" size="sm" />{{ t('mediaLibrary.callback.title') }}</button>
          <button class="btn btn-secondary" :disabled="loading || deleting" :aria-label="t('mediaLibrary.refresh')" @click="refresh()"><Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" /></button>
          <button data-clear class="btn library-clear" :disabled="loading || deleting || (loadError && !files.length) || (!files.length && !hasMore && filter === 'all')" @click="askDelete(files, true)"><Icon name="trash" size="sm" />{{ t('mediaLibrary.clearAll') }}</button>
        </div>
      </header>

      <div class="library-toolbar">
        <div class="library-tabs" role="group" :aria-label="t('mediaLibrary.filter')">
          <button v-for="kind in ['all', 'image', 'video']" :key="kind" :aria-pressed="filter === kind" :disabled="loading || deleting" @click="refresh(kind)">{{ t(`mediaLibrary.${kind}`) }}</button>
        </div>
        <span class="library-hint"><Icon name="clock" size="sm" />{{ retentionHint }}</span>
      </div>

      <div v-if="loadError && !rows.length" class="library-state" role="alert"><Icon name="exclamationCircle" size="xl" /><p>{{ t('mediaLibrary.loadError') }}</p><button class="btn btn-secondary" @click="loadMore">{{ t('common.tryAgain') }}</button></div>
      <div v-else-if="loading && !rows.length" class="library-state" role="status"><Icon name="refresh" size="xl" class="animate-spin" /><p>{{ t('common.loading') }}</p></div>
      <template v-else>
        <p v-if="actionError && !progressOpen" class="library-error" role="alert">{{ t('mediaLibrary.deleteError') }}</p>
        <p v-if="busyIDs.length && !deleting && !progressOpen" class="library-error" role="alert">{{ t('mediaLibrary.busyCount', { count: busyIDs.length }) }}</p>
        <p v-if="updateError || watchError" class="library-error" role="alert">{{ t('mediaLibrary.updateError') }}</p>
        <div v-if="rows.length" class="task-list">
          <div class="task-grid task-head" aria-hidden="true">
            <span v-for="label in ['taskID', 'createdAt', 'completedAt', 'status', 'taskProgress', 'files']" :key="label">{{ t(`mediaLibrary.${label}`) }}</span>
          </div>
          <article v-for="row in rows" :key="row.task_id" class="task-grid task-row" :data-task-id="row.task_id" :data-state="row.status">
            <div class="task-name">
              <span><Icon :name="row.kind === 'video' ? 'play' : 'grid'" size="xs" />{{ row.model || t(`mediaLibrary.${row.kind}`) }}</span>
              <div class="task-id">
                <code>{{ row.task_id }}</code>
                <button type="button" class="copy-task" :aria-label="t('mediaLibrary.copyTaskID')" :title="t('mediaLibrary.copyTaskID')" @click="copyToClipboard(row.task_id)">
                  <Icon name="copy" size="sm" />
                </button>
              </div>
            </div>
            <div v-for="date in row.dates" :key="date.label" class="task-date">
              <span class="compact-label">{{ t(`mediaLibrary.${date.label}`) }}</span>
              <time v-if="date.value" :datetime="date.value">{{ date.text }}</time>
              <span v-else>—</span>
            </div>
            <span class="task-state">{{ t(`mediaLibrary.states.${row.status}`) }}</span>
            <div class="task-progress" role="progressbar" :aria-label="t('mediaLibrary.taskProgress')" :aria-valuenow="row.progress ?? undefined" aria-valuemin="0" aria-valuemax="100">
              <svg viewBox="0 0 48 48" aria-hidden="true">
                <circle cx="24" cy="24" r="21" />
                <circle v-if="row.progress" class="progress-arc" cx="24" cy="24" r="21" pathLength="100" stroke-dasharray="100" :stroke-dashoffset="100 - row.progress" />
              </svg>
              <span>{{ row.progress == null ? '—' : `${Number(row.progress.toFixed(1))}%` }}</span>
            </div>
            <div class="task-files">
              <MediaLibraryCard v-for="file in row.outputs" :key="file.id" :file="file" :now="now" :disabled="deleting || loading" :paused="deleting" @preview="selectedID = file.id" @delete="askDelete([file])" />
              <button v-if="!row.outputs.length" class="download-disabled" disabled><Icon name="download" size="sm" />{{ t('mediaLibrary.save') }}</button>
            </div>
          </article>
        </div>
        <div v-else-if="!hasMore" class="library-state"><Icon name="grid" size="xl" /><h3>{{ t('mediaLibrary.empty') }}</h3><p>{{ t('mediaLibrary.emptyHint') }}</p></div>
        <div v-show="hasMore" ref="sentinel" class="library-load-more">
          <span v-if="loading" role="status">{{ t('common.loading') }}</span>
          <div v-else-if="loadError" role="alert"><p>{{ t('mediaLibrary.loadError') }}</p><button class="btn btn-secondary" @click="loadMore">{{ t('common.tryAgain') }}</button></div>
          <button v-else class="btn btn-secondary" :disabled="deleting" @click="loadMore">{{ t('mediaLibrary.loadMore') }}</button>
        </div>
      </template>
    </section>

    <ConfirmDialog
      :show="!!confirmation"
      :title="t(clearing ? 'mediaLibrary.clearTitle' : 'mediaLibrary.deleteTitle')"
      :message="t(clearing ? 'mediaLibrary.clearConfirm' : 'mediaLibrary.deleteConfirm', { count: confirmation?.length || 0 })"
      :confirm-text="t('mediaLibrary.deleteNow')"
      studio danger
      @cancel="confirmation = null"
      @confirm="confirmDelete"
    />

    <BaseDialog :show="progressOpen" :title="t(clearLoadError ? 'mediaLibrary.clearIncomplete' : deleting ? 'mediaLibrary.clearing' : 'mediaLibrary.clearFinished')" width="narrow" :close-on-escape="!deleting" :show-close-button="!deleting" @close="progressOpen = false">
      <div class="key-dialog library-progress" role="status" aria-live="polite" tabindex="0">
        <div class="flex justify-between"><span>{{ collecting ? t('mediaLibrary.collecting') : t('mediaLibrary.progress', { done: processed, total }) }}</span><strong>{{ percent }}%</strong></div>
        <div class="library-progress-track" role="progressbar" :aria-label="t('mediaLibrary.clearing')" :aria-valuenow="processed" :aria-valuemax="Math.max(total, 1)" aria-valuemin="0"><div :style="{ width: `${percent}%` }" /></div>
        <p>{{ t('mediaLibrary.deletedCount', { count: deleted }) }}</p>
        <p v-if="deleting">{{ t('mediaLibrary.batchHint') }}</p>
        <p v-else-if="clearLoadError" class="library-error">{{ t('mediaLibrary.clearLoadError') }}</p>
        <p v-else-if="failedIDs.length" class="library-error">{{ t('mediaLibrary.failedCount', { count: failedIDs.length }) }}</p>
        <p v-if="!deleting && busyIDs.length" class="library-error">{{ t('mediaLibrary.busyCount', { count: busyIDs.length }) }}</p>
      </div>
      <template #footer>
        <div class="key-dialog-actions">
          <button v-if="!deleting && (failedIDs.length || clearLoadError)" class="key-dialog-button key-dialog-danger" @click="remove([...failedIDs], true, clearLoadError)">{{ t('common.tryAgain') }}</button>
          <button class="key-dialog-button key-dialog-cancel" :disabled="deleting" @click="progressOpen = false">{{ t('common.close') }}</button>
        </div>
      </template>
    </BaseDialog>

    <MediaCallbackDialog v-if="callbackOpen" @close="callbackOpen = false" />
    <MediaLightbox v-if="selected" :file="selected" :index="selectedIndex" :total="visible.length" @close="selectedID = null" @move="movePreview" />
  </StudioLayout>
</template>

<style scoped>
.media-library { max-width: 1600px; margin: auto; padding: 32px clamp(16px, 3vw, 40px); color: #192338; }
.library-heading { display: flex; align-items: center; justify-content: space-between; gap: 24px; flex-wrap: wrap; }
.library-description { font-size: 14px; color: #64748b; }
.library-actions { display: flex; gap: 10px; margin-left: auto; flex-wrap: wrap; justify-content: flex-end; }
@media (max-width: 480px) {
  .library-actions { gap: 6px; }
  .library-actions .btn { padding: 8px 10px; font-size: 13px; }
}
.library-clear { background: #dc3545; color: white; border: 1px solid transparent; }
.library-clear:hover { background: #be2535; }
.library-clear:disabled { opacity: .4; cursor: not-allowed; }
.library-toolbar { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 16px; margin: 32px 0 24px; }
.library-tabs { display: flex; gap: 6px; padding: 4px; border-radius: 12px; background: #e9edf3; }
.library-tabs button { padding: 8px 14px; border-radius: 9px; font-size: 13px; color: #64748b; display: flex; align-items: center; gap: 8px; }
.library-tabs button[aria-pressed=true] { background: white; color: #17233a; box-shadow: 0 1px 4px #182a4212; }
.library-tabs span { font-size: 11px; opacity: .65; }
.library-hint { display: flex; align-items: center; gap: 6px; color: #8490a2; font-size: 12px; }
.media-library { container-type: inline-size; --panel: #fff; --border: #e2e8f0; --muted: #64748b; --track: #e9eef5; --head: #f8fafc; --action: #245cc5; --action-bg: #edf4ff; }
.task-list { border: 1px solid var(--border); border-radius: 14px; overflow: hidden; background: var(--panel); }
.task-grid { display: grid; grid-template-columns: minmax(164px, 2.55fr) repeat(2, minmax(98px, 1fr)) 94px 76px 180px; gap: 16px; padding: 16px 20px; align-items: center; }
.task-head { background: var(--head); font-size: 12px; font-weight: 600; color: var(--muted); padding-block: 13px; }
.task-row { --tone: var(--action); border-top: 1px solid var(--border); font-size: 13px; font-variant-numeric: tabular-nums; }
.task-row[data-state=succeeded] { --tone: #128361; }
.task-row:is([data-state=failed],[data-state=interrupted]) { --tone: #cb384b; }
.task-row:is([data-state=queued],[data-state=recovery_required]) { --tone: #aa650f; }
.task-name { min-width: 0; }
.task-name span { display: flex; align-items: center; gap: 6px; font-weight: 600; overflow-wrap: anywhere; }
.task-id { display: flex; align-items: center; gap: 4px; margin-top: 2px; color: var(--muted); }
.task-id code { font-size: 12px; line-height: 1.5; overflow-wrap: anywhere; user-select: all; }
.copy-task { flex: none; display: grid; place-items: center; width: 28px; height: 28px; border-radius: 6px; }
.copy-task:hover, .copy-task:focus-visible { color: var(--action); background: var(--action-bg); }
.task-date { line-height: 1.65; font-size: 12px; }
.compact-label { display: none; }
.task-state { display: inline-flex; justify-self: start; gap: 6px; align-items: center; border-radius: 999px; color: var(--tone); background: color-mix(in srgb,var(--tone) 10%,transparent); padding: 4px 9px; font-weight: 600; font-size: 12px; }
.task-state::before { content: ''; width: 6px; height: 6px; background: currentColor; border-radius: 50%; }
.task-head span:nth-child(5), .task-progress { justify-self: center; }
.task-progress { display: grid; place-items: center; width: 50px; font-size: 11px; font-weight: 600; }
.task-progress > * { grid-area: 1 / 1; }
.task-progress svg { width: 100%; fill: none; stroke: var(--track); stroke-width: 3.5; transform: rotate(-90deg); }
.progress-arc { stroke: var(--tone); stroke-linecap: round; transition: stroke-dashoffset .3s; }
.task-files { display: grid; gap: 10px; }
.download-disabled { display: inline-flex; align-items: center; gap: 5px; justify-self: start; margin-left: 58px; padding: 5px 9px; color: var(--muted); background: var(--track); font-size: 12px; border-radius: 7px; opacity: .65; cursor: not-allowed; }
.library-load-more { display: flex; justify-content: center; padding: 24px 0; text-align: center; color: #8490a2; font-size: 13px; }
.library-state { min-height: 350px; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 16px; color: #8490a2; text-align: center; }
.library-state h3 { color: #475569; font-size: 18px; }
.library-error { color: #d53648; margin: 12px 0; font-size: 13px; }
.library-progress { display: grid; gap: 16px; font-size: 14px; }
.library-progress-track { height: 8px; border-radius: 10px; background: var(--key-form-line); overflow: hidden; }
.library-progress-track > div { height: 100%; background: #dc3545; transition: width .2s; }
:global(.dark .media-library) { color: #e2e8f0; --panel: #1b2433; --border: #334155; --muted: #acbbd0; --track: #344156; --head: #202c3f; --action: #93bdff; --action-bg: #233e68; }
:global(.dark .library-description), :global(.dark .library-tabs button), :global(.dark .library-hint) { color: var(--muted); }
:global(.dark .library-tabs) { background: #1b2433; }
:global(.dark .library-tabs button[aria-pressed=true]) { background: #344156; color: #f1f5f9; }
:global(.dark .task-row[data-state=succeeded]) { --tone: #56d9b2; }
:global(.dark .task-row:is([data-state=failed],[data-state=interrupted])) { --tone: #ff909a; }
:global(.dark .task-row:is([data-state=queued],[data-state=recovery_required])) { --tone: #fbc070; }
@container (max-width: 900px) {
  .task-head { display: none; }
  .task-row { grid-template-columns: 1fr 1fr 190px; gap: 12px; padding: 16px; }
  .task-row:first-of-type { border: 0; }
  .task-name { grid-column: 1 / 3; }
  .task-progress { justify-self: start; }
  .task-files { grid-column: 3; grid-row: 1 / 4; }
  .compact-label { display: block; font-size: 11px; color: var(--muted); }
}
@container (max-width: 550px) {
  .library-heading { gap: 12px; }
  .library-toolbar { margin: 16px 0; gap: 12px; }
  .library-hint { font-size: 11px; }
  .task-row { grid-template-columns: minmax(0,1fr) minmax(0,1fr); }
  .task-id code { font-size: 11px; }
  .task-files { grid-column: 1 / 3; grid-row: auto; }
  .download-disabled { margin-left: 0; }
}
</style>
