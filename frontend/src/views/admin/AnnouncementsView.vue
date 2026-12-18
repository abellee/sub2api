<template>
  <AppLayout>
    <TablePageLayout>
      <template #filters>
        <div class="flex flex-wrap items-center gap-3">
          <!-- Left: Search + Filters -->
          <div class="flex-1 sm:max-w-64">
            <input
              v-model="searchQuery"
              type="text"
              :placeholder="t('admin.announcements.searchAnnouncements')"
              class="input"
              @input="handleSearch"
            />
          </div>
          <Select
            v-model="filters.status"
            :options="statusFilterOptions"
            class="w-40"
            @change="handleStatusChange"
          />

          <!-- Right: Action buttons -->
          <div class="flex flex-1 flex-wrap items-center justify-end gap-2">
            <button
              @click="loadAnnouncements"
              :disabled="loading"
              class="btn btn-secondary"
              :title="t('common.refresh')"
            >
              <Icon name="refresh" size="md" :class="loading ? 'animate-spin' : ''" />
            </button>
            <button @click="openCreateDialog" class="btn btn-primary">
              <Icon name="plus" size="md" class="mr-1" />
              {{ t('admin.announcements.createAnnouncement') }}
            </button>
          </div>
        </div>
      </template>

      <template #table>
        <DataTable
          :columns="columns"
          :data="announcements"
          :loading="loading"
          :server-side-sort="true"
          default-sort-key="created_at"
          default-sort-order="desc"
          @sort="handleSort"
        >
          <template #cell-title="{ value, row }">
            <div class="min-w-0">
              <div class="flex items-center gap-2">
                <span v-if="row.is_pinned" class="badge badge-primary shrink-0">{{ t('admin.announcements.form.pinned') }}</span>
                <span v-if="row.icon" aria-hidden="true">{{ row.icon }}</span>
                <span class="truncate font-medium text-gray-900 dark:text-white">{{ value }}</span>
              </div>
              <div class="mt-1 flex items-center gap-2 text-xs text-gray-500 dark:text-dark-400">
                <span>#{{ row.id }}</span>
                <span class="text-gray-300 dark:text-dark-700">·</span>
                <span>{{ formatDateTime(row.created_at) }}</span>
              </div>
            </div>
          </template>

          <template #cell-status="{ value }">
            <span
              :class="[
                'badge',
                value === 'active'
                  ? 'badge-success'
                  : value === 'draft'
                    ? 'badge-gray'
                    : 'badge-warning'
              ]"
            >
              {{ statusLabel(value) }}
            </span>
          </template>

          <template #cell-notify_mode="{ row }">
            <span
              :class="[
                'badge',
                row.notify_mode === 'popup'
                  ? 'badge-warning'
                  : 'badge-gray'
              ]"
            >
              {{ row.notify_mode === 'popup' ? t('admin.announcements.notifyModeLabels.popup') : t('admin.announcements.notifyModeLabels.silent') }}
            </span>
          </template>

          <template #cell-targeting="{ row }">
            <span class="text-sm text-gray-600 dark:text-gray-300">
              {{ targetingSummary(row.targeting) }}
            </span>
          </template>

          <template #cell-timeRange="{ row }">
            <div class="text-sm text-gray-600 dark:text-gray-300">
              <div>
                <span class="font-medium">{{ t('admin.announcements.form.startsAt') }}:</span>
                <span class="ml-1">{{ row.starts_at ? formatDateTime(row.starts_at) : t('admin.announcements.timeImmediate') }}</span>
              </div>
              <div class="mt-0.5">
                <span class="font-medium">{{ t('admin.announcements.form.endsAt') }}:</span>
                <span class="ml-1">{{ row.ends_at ? formatDateTime(row.ends_at) : t('admin.announcements.timeNever') }}</span>
              </div>
            </div>
          </template>

          <template #cell-created_at="{ value }">
            <span class="text-sm text-gray-500 dark:text-dark-400">{{ formatDateTime(value) }}</span>
          </template>

          <template #cell-actions="{ row }">
            <div class="flex items-center space-x-1">
              <button
                @click="openPreview(row)"
                class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-blue-50 hover:text-blue-600 dark:hover:bg-blue-900/20 dark:hover:text-blue-400"
                :title="t('admin.announcements.preview')"
              >
                <Icon name="eye" size="sm" />
              </button>
              <button
                @click="openReadStatus(row)"
                class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-blue-50 hover:text-blue-600 dark:hover:bg-blue-900/20 dark:hover:text-blue-400"
                :title="t('admin.announcements.readStatus')"
              >
                <Icon name="chartBar" size="sm" />
              </button>
              <button
                v-if="row.status === 'active'"
                type="button"
                @click="openResend(row)"
                class="rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-blue-50 hover:text-blue-600 dark:hover:bg-blue-900/20 dark:hover:text-blue-400"
                :title="t('admin.announcements.groupNotifyAgain')"
                :aria-label="t('admin.announcements.groupNotifyAgain')"
              >
                <Icon name="bell" size="sm" />
              </button>
              <button
                @click="openEditDialog(row)"
                class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-gray-100 hover:text-gray-700 dark:hover:bg-dark-600 dark:hover:text-gray-300"
                :title="t('common.edit')"
              >
                <Icon name="edit" size="sm" />
              </button>
              <button
                @click="handleDelete(row)"
                class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/20 dark:hover:text-red-400"
                :title="t('common.delete')"
              >
                <Icon name="trash" size="sm" />
              </button>
            </div>
          </template>

          <template #empty>
            <EmptyState
              :title="t('empty.noData')"
              :description="t('admin.announcements.createFirstAnnouncement')"
              :action-text="t('admin.announcements.createAnnouncement')"
              @action="openCreateDialog"
            />
          </template>
        </DataTable>
      </template>

      <template #pagination>
        <Pagination
          v-if="pagination.total > 0"
          :page="pagination.page"
          :total="pagination.total"
          :page-size="pagination.page_size"
          @update:page="handlePageChange"
          @update:pageSize="handlePageSizeChange"
        />
      </template>
    </TablePageLayout>

    <!-- Create/Edit Dialog -->
    <BaseDialog
      :show="showEditDialog"
      :title="isEditing ? t('admin.announcements.editAnnouncement') : t('admin.announcements.createAnnouncement')"
      width="wide"
      @close="closeEdit"
    >
      <form id="announcement-form" @submit.prevent="handleSave">
        <p v-if="pendingGroupAnnouncement" role="alert" class="mb-4 text-sm text-amber-600 dark:text-amber-400">{{ t('admin.announcements.groupNotifyPending') }}</p>
        <fieldset :disabled="saving || uploadingImage || !!pendingGroupAnnouncement" class="space-y-4">
          <div>
            <label for="announcement-title" class="input-label">{{ t('admin.announcements.form.title') }}</label>
            <div class="relative">
              <span v-if="form.icon" aria-hidden="true" class="pointer-events-none absolute inset-y-0 left-4 flex items-center">{{ form.icon }}</span>
              <input id="announcement-title" v-model="form.title" type="text" class="input" :class="{ 'pl-11': form.icon }" required />
            </div>
            <div class="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1">
              <label class="flex cursor-pointer items-center gap-2 text-sm">
                <input id="announcement-pinned" v-model="form.is_pinned" type="checkbox" class="accent-primary-600" />
                {{ t('admin.announcements.form.pinned') }}
              </label>
              <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('admin.announcements.form.pinnedHint') }}</p>
            </div>
            <fieldset class="mt-3">
              <legend class="input-label">{{ t('admin.announcements.form.icon') }}</legend>
              <div class="flex flex-wrap gap-1.5">
                <label v-for="icon in titleIcons" :key="icon" class="relative cursor-pointer">
                  <input v-model="form.icon" type="radio" name="announcement-icon" :value="icon" class="peer sr-only" />
                  <span
                    class="flex h-9 min-w-9 items-center justify-center rounded-lg border border-gray-200 px-1.5 transition-colors hover:bg-gray-50 peer-checked:border-primary-500 peer-checked:bg-primary-50 peer-focus-visible:ring-2 peer-focus-visible:ring-primary-500 dark:border-dark-600 dark:hover:bg-dark-700 dark:peer-checked:border-primary-400 dark:peer-checked:bg-primary-900/40"
                    :class="icon ? 'text-lg' : 'text-xs'"
                  >{{ icon || t('admin.announcements.form.noIcon') }}</span>
                </label>
              </div>
            </fieldset>
          </div>

          <div>
            <label class="input-label">{{ t('admin.announcements.form.content') }}</label>
            <textarea ref="contentInput" v-model="form.content" rows="6" class="input" required></textarea>
            <div class="mt-2 flex flex-wrap items-center gap-2">
              <input ref="imageInput" type="file" accept="image/jpeg,image/png,image/gif,image/webp" class="hidden" @change="insertImage" />
              <button type="button" class="btn btn-secondary" @click="imageInput?.click()">
                {{ uploadingImage ? t('admin.announcements.uploadingImage') : t('admin.announcements.uploadImage') }}
              </button>
              <p class="input-hint">{{ t('admin.announcements.imageHint') }}</p>
            </div>
          </div>

          <div v-if="!isEditing">
            <label class="flex items-center gap-2 text-sm">
              <input id="announcement-group-notify" v-model="form.group_notify" type="checkbox" :disabled="form.status !== 'active'" class="checkbox" />
              {{ t('admin.announcements.groupNotify') }}
            </label>
            <p class="input-hint">{{ t('admin.announcements.groupNotifyHint') }}</p>
          </div>

          <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
            <div>
              <label class="input-label">{{ t('admin.announcements.form.status') }}</label>
              <Select v-model="form.status" :options="statusOptions" />
            </div>
            <div>
              <label class="input-label">{{ t('admin.announcements.form.notifyMode') }}</label>
              <Select v-model="form.notify_mode" :options="notifyModeOptions" />
              <p class="input-hint">{{ t('admin.announcements.form.notifyModeHint') }}</p>
            </div>
          </div>

          <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
            <div>
              <label class="input-label">{{ t('admin.announcements.form.startsAt') }}</label>
              <input v-model="form.starts_at_str" type="datetime-local" max="9999-12-31T23:59" class="input" />
              <p class="input-hint">{{ t('admin.announcements.form.startsAtHint') }}</p>
            </div>
            <div>
              <label class="input-label">{{ t('admin.announcements.form.endsAt') }}</label>
              <input v-model="form.ends_at_str" type="datetime-local" max="9999-12-31T23:59" class="input" />
              <p class="input-hint">{{ t('admin.announcements.form.endsAtHint') }}</p>
            </div>
          </div>

          <AnnouncementTargetingEditor
            v-model="form.targeting"
            :groups="subscriptionGroups"
          />
        </fieldset>
      </form>

      <template #footer>
        <div class="flex justify-end gap-3">
          <button type="button" @click="closeEdit" :disabled="saving || uploadingImage" class="btn btn-secondary">
            {{ t('common.cancel') }}
          </button>
          <button type="submit" form="announcement-form" :disabled="saving || uploadingImage" class="btn btn-primary">
            {{ saving ? t('common.saving') : pendingGroupAnnouncement ? t('admin.announcements.groupNotifyRetry') : t('common.save') }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <BaseDialog
      :show="!!resend"
      :title="t('admin.announcements.groupNotifyAgain')"
      width="narrow"
      @close="cancelResend"
    >
      <div v-if="resend" class="key-dialog break-words text-sm leading-6">
        {{ t('admin.announcements.groupNotifyConfirm', { title: resend.row.title }) }}
        <p v-if="resend.error" role="alert" class="mt-3 text-red-500">{{ resend.error }}</p>
      </div>
      <template #footer>
        <button type="button" class="key-dialog-button key-dialog-cancel" :disabled="sending" @click="cancelResend">
          {{ t('common.cancel') }}
        </button>
        <button type="button" class="key-dialog-button key-dialog-primary" :disabled="sending" @click="requestResendConfirmation">
          {{ sending ? t('admin.announcements.groupNotifySending') : resend?.error ? t('admin.announcements.groupNotifyRetry') : t('admin.announcements.groupNotifyContinue') }}
        </button>
      </template>
    </BaseDialog>

    <ConfirmDialog
      :show="showResendConfirmation"
      :title="t('admin.announcements.groupNotifyAgain')"
      :message="t('admin.announcements.groupNotifyConfirmAgain', { title: resend?.row.title ?? '' })"
      :confirm-text="t('admin.announcements.groupNotifySubmit')"
      :cancel-text="t('common.cancel')"
      studio
      @confirm="confirmResend"
      @cancel="showResendConfirmation = false"
    />

    <!-- Delete Confirmation -->
    <ConfirmDialog
      :show="showDeleteDialog"
      :title="t('admin.announcements.deleteAnnouncement')"
      :message="t('admin.announcements.deleteConfirm')"
      :confirm-text="t('common.delete')"
      :cancel-text="t('common.cancel')"
      danger
      @confirm="confirmDelete"
      @cancel="showDeleteDialog = false"
    />

    <!-- Read Status Dialog -->
    <AnnouncementReadStatusDialog
      :show="showReadStatusDialog"
      :announcement-id="readStatusAnnouncementId"
      @close="showReadStatusDialog = false"
    />

    <AnnouncementPopup
      :announcement="previewAnnouncement"
      preview
      @close="previewAnnouncement = null"
    />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import { adminAPI } from '@/api/admin'
import { sendGroupNotification, uploadPushImage } from '@/api/pushNotifications'
import { formatDateTime, formatDateTimeLocalInput, parseDateTimeLocalInput } from '@/utils/format'
import type { AdminGroup, Announcement, AnnouncementTargeting, CreateAnnouncementRequest, UpdateAnnouncementRequest } from '@/types'
import type { Column } from '@/components/common/types'

import AppLayout from '@/components/layout/AppLayout.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import DataTable from '@/components/common/DataTable.vue'
import Pagination from '@/components/common/Pagination.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Select from '@/components/common/Select.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import Icon from '@/components/icons/Icon.vue'

import AnnouncementTargetingEditor from '@/components/admin/announcements/AnnouncementTargetingEditor.vue'
import AnnouncementReadStatusDialog from '@/components/admin/announcements/AnnouncementReadStatusDialog.vue'
import AnnouncementPopup from '@/components/common/AnnouncementPopup.vue'

const { t } = useI18n()
const appStore = useAppStore()

const announcements = ref<Announcement[]>([])
const loading = ref(false)

const filters = reactive({
  status: '',
})
const searchQuery = ref('')

const pagination = reactive({
  page: 1,
  page_size: getPersistedPageSize(),
  total: 0,
  pages: 0
})

const sortState = reactive({
  sort_by: 'created_at',
  sort_order: 'desc' as 'asc' | 'desc'
})

const statusOptions = computed(() => [
  { value: 'draft', label: t('admin.announcements.statusLabels.draft') },
  { value: 'active', label: t('admin.announcements.statusLabels.active') },
  { value: 'archived', label: t('admin.announcements.statusLabels.archived') }
])

const statusFilterOptions = computed(() => [
  { value: '', label: t('admin.announcements.allStatus') },
  { value: 'pinned', label: t('admin.announcements.form.pinned') },
  ...statusOptions.value
])

const notifyModeOptions = computed(() => [
  { value: 'silent', label: t('admin.announcements.notifyModeLabels.silent') },
  { value: 'popup', label: t('admin.announcements.notifyModeLabels.popup') }
])

const columns = computed<Column[]>(() => [
  { key: 'title', label: t('admin.announcements.columns.title'), sortable: true },
  { key: 'status', label: t('admin.announcements.columns.status'), sortable: true },
  { key: 'notify_mode', label: t('admin.announcements.columns.notifyMode'), sortable: true },
  { key: 'targeting', label: t('admin.announcements.columns.targeting') },
  { key: 'timeRange', label: t('admin.announcements.columns.timeRange') },
  { key: 'created_at', label: t('admin.announcements.columns.createdAt'), sortable: true },
  { key: 'actions', label: t('admin.announcements.columns.actions') }
])

const statusLabel = (status: string) => {
  if (status === 'draft') return t('admin.announcements.statusLabels.draft')
  if (status === 'active') return t('admin.announcements.statusLabels.active')
  if (status === 'archived') return t('admin.announcements.statusLabels.archived')
  return status
}

const targetingSummary = (targeting: AnnouncementTargeting) => {
  const anyOf = targeting?.any_of ?? []
  if (!anyOf || anyOf.length === 0) return t('admin.announcements.targetingSummaryAll')
  return t('admin.announcements.targetingSummaryCustom', { groups: anyOf.length })
}

// ===== CRUD / list =====
let currentController: AbortController | null = null

async function loadAnnouncements() {
  currentController?.abort()
  const requestController = new AbortController()
  currentController = requestController
  const { signal } = requestController

  try {
    loading.value = true
    const res = await adminAPI.announcements.list(pagination.page, pagination.page_size, {
      ...(filters.status === 'pinned' ? { pinned_only: true } : { status: filters.status || undefined }),
      search: searchQuery.value || undefined,
      sort_by: sortState.sort_by,
      sort_order: sortState.sort_order
    }, { signal })

    if (signal.aborted || currentController !== requestController) return

    announcements.value = res.items
    pagination.total = res.total
    pagination.pages = res.pages
    pagination.page = res.page
    pagination.page_size = res.page_size
  } catch (error: any) {
    if (
      signal.aborted ||
      currentController !== requestController ||
      error?.name === 'AbortError' ||
      error?.code === 'ERR_CANCELED'
    ) {
      return
    }
    console.error('Error loading announcements:', error)
    appStore.showError(error.response?.data?.detail || t('admin.announcements.failedToLoad'))
  } finally {
    if (currentController === requestController) {
      loading.value = false
      currentController = null
    }
  }
}

function handlePageChange(page: number) {
  pagination.page = page
  loadAnnouncements()
}

function handlePageSizeChange(pageSize: number) {
  pagination.page_size = pageSize
  pagination.page = 1
  loadAnnouncements()
}

function handleStatusChange() {
  pagination.page = 1
  loadAnnouncements()
}

function handleSort(key: string, order: 'asc' | 'desc') {
  sortState.sort_by = key
  sortState.sort_order = order
  pagination.page = 1
  loadAnnouncements()
}

let searchDebounceTimer: number | null = null
function handleSearch() {
  if (searchDebounceTimer) window.clearTimeout(searchDebounceTimer)
  searchDebounceTimer = window.setTimeout(() => {
    pagination.page = 1
    loadAnnouncements()
  }, 300)
}

// ===== Create/Edit dialog =====
const showEditDialog = ref(false)
const saving = ref(false)
const uploadingImage = ref(false)
const contentInput = ref<HTMLTextAreaElement>()
const imageInput = ref<HTMLInputElement>()
let disposed = false
const editingAnnouncement = ref<Announcement | null>(null)
const pendingGroupAnnouncement = ref<Announcement | null>(null)

const isEditing = computed(() => !!editingAnnouncement.value)
const titleIcons = ['', '📢', '📌', '🔔', '⚠️', '🔥', '✨', '🎉', '🎁', '🚀', '💡', '🛠️', '✅', '💬', '📅', '⭐', '❤️']

const form = reactive({
  title: '',
  is_pinned: false,
  icon: '',
  content: '',
  status: 'draft' as Announcement['status'],
  notify_mode: 'silent' as Announcement['notify_mode'],
  group_notify: false,
  starts_at_str: '',
  ends_at_str: '',
  targeting: { any_of: [] } as AnnouncementTargeting
})

async function insertImage(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || uploadingImage.value || saving.value || pendingGroupAnnouncement.value) return
  if (!['image/jpeg', 'image/png', 'image/gif', 'image/webp'].includes(file.type)) {
    appStore.showError(t('admin.pushNotifications.form.imageInvalid'))
    return
  }
  if (file.size > 2 * 1024 * 1024) {
    appStore.showError(t('admin.pushNotifications.form.imageTooLarge'))
    return
  }
  const start = contentInput.value?.selectionStart ?? form.content.length
  const end = contentInput.value?.selectionEnd ?? start
  uploadingImage.value = true
  try {
    const url = new URL(await uploadPushImage(file)).pathname
    if (disposed) return
    const image = `\n\n![](${url})\n\n`
    form.content = form.content.slice(0, start) + image + form.content.slice(end)
    uploadingImage.value = false
    await nextTick()
    contentInput.value?.focus()
    contentInput.value?.setSelectionRange(start + image.length, start + image.length)
  } catch (error: any) {
    if (!disposed) appStore.showError(error?.message || t('admin.announcements.imageUploadFailed'))
  } finally {
    uploadingImage.value = false
  }
}

const subscriptionGroups = ref<AdminGroup[]>([])

async function loadSubscriptionGroups() {
  try {
    const all = await adminAPI.groups.getAll()
    subscriptionGroups.value = (all || []).filter((g) => g.subscription_type === 'subscription')
  } catch (error: any) {
    console.error('Error loading groups:', error)
    // not fatal
  }
}

function resetForm() {
  form.title = ''
  form.is_pinned = false
  form.icon = ''
  form.content = ''
  form.status = 'draft'
  form.notify_mode = 'silent'
  form.group_notify = false
  pendingGroupAnnouncement.value = null
  form.starts_at_str = ''
  form.ends_at_str = ''
  form.targeting = { any_of: [] }
}

function fillFormFromAnnouncement(a: Announcement) {
  form.title = a.title
  form.is_pinned = a.is_pinned ?? false
  form.icon = a.icon ?? ''
  form.content = a.content
  form.status = a.status
  form.notify_mode = a.notify_mode || 'silent'

  // Backend returns RFC3339 strings
  form.starts_at_str = a.starts_at ? formatDateTimeLocalInput(Math.floor(new Date(a.starts_at).getTime() / 1000)) : ''
  form.ends_at_str = a.ends_at ? formatDateTimeLocalInput(Math.floor(new Date(a.ends_at).getTime() / 1000)) : ''

  form.targeting = a.targeting ?? { any_of: [] }
}

function openCreateDialog() {
  editingAnnouncement.value = null
  resetForm()
  showEditDialog.value = true
}

function openEditDialog(row: Announcement) {
  pendingGroupAnnouncement.value = null
  editingAnnouncement.value = row
  fillFormFromAnnouncement(row)
  showEditDialog.value = true
}

function closeEdit() {
  if (saving.value || uploadingImage.value) return
  showEditDialog.value = false
  editingAnnouncement.value = null
  pendingGroupAnnouncement.value = null
}

function buildCreatePayload(): CreateAnnouncementRequest {
  const startsAt = parseDateTimeLocalInput(form.starts_at_str)
  const endsAt = parseDateTimeLocalInput(form.ends_at_str)

  return {
    title: form.title,
    is_pinned: form.is_pinned,
    icon: form.icon,
    content: form.content,
    status: form.status,
    notify_mode: form.notify_mode,
    targeting: form.targeting,
    starts_at: startsAt ?? undefined,
    ends_at: endsAt ?? undefined
  }
}

function buildUpdatePayload(original: Announcement) {
  const payload: UpdateAnnouncementRequest = {}

  if (form.title !== original.title) payload.title = form.title
  if (form.is_pinned !== (original.is_pinned ?? false)) payload.is_pinned = form.is_pinned
  if (form.icon !== (original.icon ?? '')) payload.icon = form.icon
  if (form.content !== original.content) payload.content = form.content
  if (form.status !== original.status) payload.status = form.status
  if (form.notify_mode !== (original.notify_mode || 'silent')) payload.notify_mode = form.notify_mode

  // starts_at / ends_at: distinguish unchanged vs clear(0) vs set
  const originalStarts = original.starts_at ? Math.floor(new Date(original.starts_at).getTime() / 1000) : null
  const originalEnds = original.ends_at ? Math.floor(new Date(original.ends_at).getTime() / 1000) : null

  const newStarts = parseDateTimeLocalInput(form.starts_at_str)
  const newEnds = parseDateTimeLocalInput(form.ends_at_str)

  if (newStarts !== originalStarts) {
    payload.starts_at = newStarts === null ? 0 : newStarts
  }
  if (newEnds !== originalEnds) {
    payload.ends_at = newEnds === null ? 0 : newEnds
  }

  // targeting: do shallow compare by JSON
  if (JSON.stringify(form.targeting ?? {}) !== JSON.stringify(original.targeting ?? {})) {
    payload.targeting = form.targeting
  }

  return payload
}

function groupNotificationTime(value: string) {
  return new Date(value).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false }) + '（北京时间）'
}

async function notifyGroups(row: Announcement, requestID: string) {
  const { group } = await sendGroupNotification({
    title: t('admin.announcements.groupNotify'),
    body: JSON.stringify({
      类型: '公告', 标题: row.title, 内容: row.content,
      生效时间: row.starts_at ? groupNotificationTime(row.starts_at) : '立即生效',
      结束时间: row.ends_at ? groupNotificationTime(row.ends_at) : '不设结束时间',
      通知方式: '现在发送；生效时间晚于当前时间时作为预告，不要说已经生效',
      当前时间: groupNotificationTime(new Date().toISOString()),
      适用范围: targetingSummary(row.targeting),
    }),
    requestID,
  })
  if (!group.queued && group.failed) throw new Error(t('admin.pushNotifications.sentResult', group))
  return group
}

const resend = ref<{ row: Announcement; requestID: string; error: string } | null>(null)
const sending = ref(false)
const showResendConfirmation = ref(false)

function openResend(row: Announcement) {
  // 主动重发用新编号，同一次提交失败后重试沿用该编号。
  resend.value = { row, requestID: `announcement-${row.id}-${crypto.randomUUID()}`, error: '' }
}

function cancelResend() {
  if (!sending.value) {
    showResendConfirmation.value = false
    resend.value = null
  }
}

function requestResendConfirmation() {
  if (resend.value && !sending.value) showResendConfirmation.value = true
}

async function confirmResend() {
  const attempt = resend.value
  if (!attempt || sending.value) return
  showResendConfirmation.value = false
  sending.value = true
  try {
    const group = await notifyGroups(attempt.row, attempt.requestID)
    appStore.showSuccess(group.queued ? t('admin.announcements.groupNotifyQueued') : t('admin.pushNotifications.sentResult', group))
    resend.value = null
  } catch (error) {
    attempt.error = t('admin.announcements.groupNotifyResendError', {
      error: error instanceof Error ? error.message : t('admin.pushNotifications.sendFailed')
    })
  } finally {
    sending.value = false
  }
}

async function handleSave() {
  if (saving.value || uploadingImage.value) return
  // Frontend validation for targeting (to avoid ANNOUNCEMENT_INVALID_TARGET)
  const anyOf = form.targeting?.any_of ?? []
  if (anyOf.length > 50) {
    appStore.showError(t('admin.announcements.failedToCreate'))
    return
  }
  for (const g of anyOf) {
    const allOf = g?.all_of ?? []
    if (allOf.length > 50) {
      appStore.showError(t('admin.announcements.failedToCreate'))
      return
    }
  }

  saving.value = true
  try {
    if (!editingAnnouncement.value) {
      const created = pendingGroupAnnouncement.value || await adminAPI.announcements.create(buildCreatePayload())
      if (form.group_notify && created.status === 'active') {
        pendingGroupAnnouncement.value = created
        try {
          await notifyGroups(created, `announcement-${created.id}`)
          pendingGroupAnnouncement.value = null
        } catch (error: any) {
          appStore.showError(t('admin.announcements.groupNotifyFailed', { error: error?.message || t('admin.pushNotifications.sendFailed') }))
          await loadAnnouncements()
          return
        }
      }
      appStore.showSuccess(t('common.success'))
      showEditDialog.value = false
      await loadAnnouncements()
      return
    }

    const original = editingAnnouncement.value
    const payload = buildUpdatePayload(original)
    await adminAPI.announcements.update(original.id, payload)
    appStore.showSuccess(t('common.success'))
    showEditDialog.value = false
    editingAnnouncement.value = null
    await loadAnnouncements()
  } catch (error: any) {
    console.error('Failed to save announcement:', error)
    appStore.showError(error.response?.data?.detail || (editingAnnouncement.value ? t('admin.announcements.failedToUpdate') : t('admin.announcements.failedToCreate')))
  } finally {
    saving.value = false
  }
}

// ===== Delete =====
const showDeleteDialog = ref(false)
const deletingAnnouncement = ref<Announcement | null>(null)

function handleDelete(row: Announcement) {
  deletingAnnouncement.value = row
  showDeleteDialog.value = true
}

async function confirmDelete() {
  if (!deletingAnnouncement.value) return

  try {
    await adminAPI.announcements.delete(deletingAnnouncement.value.id)
    appStore.showSuccess(t('common.success'))
    showDeleteDialog.value = false
    deletingAnnouncement.value = null
    await loadAnnouncements()
  } catch (error: any) {
    console.error('Failed to delete announcement:', error)
    appStore.showError(error.response?.data?.detail || t('admin.announcements.failedToDelete'))
  }
}

// ===== Read status =====
const showReadStatusDialog = ref(false)
const readStatusAnnouncementId = ref<number | null>(null)
const previewAnnouncement = ref<Announcement | null>(null)

function openPreview(row: Announcement) {
  previewAnnouncement.value = row
}

function openReadStatus(row: Announcement) {
  readStatusAnnouncementId.value = row.id
  showReadStatusDialog.value = true
}

onMounted(async () => {
  await loadSubscriptionGroups()
  await loadAnnouncements()
})

onUnmounted(() => {
  disposed = true
  if (searchDebounceTimer) window.clearTimeout(searchDebounceTimer)
  currentController?.abort()
})
</script>
