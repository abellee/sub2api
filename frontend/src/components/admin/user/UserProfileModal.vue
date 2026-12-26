<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { useAppStore } from '@/stores/app'
import type { AdminUser } from '@/types'
import { formatDateTime } from '@/utils/format'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'

const props = defineProps<{ user: AdminUser }>()
const emit = defineEmits<{ close: []; updated: [] }>()
const { t } = useI18n(), appStore = useAppStore()
const detail = ref(props.user), loading = ref(true), clearing = ref(false), loadFailed = ref(false), error = ref('')
const binding = ref(false), confirmUnbind = ref(false)
const bound = computed(() => !!detail.value.chat_group_bound_at && !detail.value.chat_group_left_at)
const busy = computed(() => clearing.value || binding.value)
let stopped = false
const rows = computed(() => [
  { key: 'id', label: t('admin.users.profileUserId'), value: detail.value.id },
  { key: 'email', label: t('admin.users.email'), value: detail.value.email },
  { key: 'username', label: t('admin.users.username'), value: detail.value.username || '-' },
  { key: 'role', label: t('admin.users.form.roleLabel'), value: t(`admin.users.roles.${detail.value.role}`) },
  { key: 'status', label: t('common.status'), value: t(detail.value.status === 'active' ? 'common.active' : 'admin.users.disabled') },
  { key: 'balance', label: t('admin.users.currentBalance'), value: `$${(detail.value.balance || 0).toFixed(2)}` },
  { key: 'concurrency', label: t(detail.value.adaptive_concurrency ? 'profile.adaptiveConcurrencyLimit' : 'admin.users.columns.concurrency'),
    value: detail.value.adaptive_concurrency
      ? detail.value.concurrency + ' (' + detail.value.adaptive_concurrency.min + '–' + detail.value.adaptive_concurrency.max + ')'
      : detail.value.concurrency },
  { key: 'created_at', label: t('admin.users.createdAt'), value: formatDateTime(detail.value.created_at) },
  { key: 'notes', label: t('admin.users.notes'), value: detail.value.notes || '-' },
  { key: 'chat_group_user_id', label: t('admin.users.chatGroupUserId'), value: detail.value.chat_group_user_id || '-' },
  { key: 'chat_group_joined_at', label: t('admin.users.chatGroupJoinedAt'), value: formatDateTime(detail.value.chat_group_joined_at) },
  { key: 'chat_group_left_at', label: t('admin.users.chatGroupLeftAt'), value: formatDateTime(detail.value.chat_group_left_at) },
  { key: 'chat_group_bound_at', label: t('admin.users.chatGroupBoundAt'), value: formatDateTime(detail.value.chat_group_bound_at) },
])
async function load() {
  loading.value = true; error.value = ''; loadFailed.value = false
  try {
    const user = await adminAPI.users.getById(props.user.id)
    if (!stopped) detail.value = user
  } catch {
    if (!stopped) { loadFailed.value = true; error.value = t('admin.users.profileLoadFailed') }
  } finally { if (!stopped) loading.value = false }
}
async function clearLeftAt() {
  if (loading.value || busy.value || loadFailed.value || !detail.value.chat_group_left_at) return
  clearing.value = true; error.value = ''
  try {
    const user = await adminAPI.users.update(props.user.id, { chat_group_left_at: null })
    if (stopped) return
    detail.value = user
    appStore.showSuccess(t('admin.users.chatGroupLeftAtCleared'))
    emit('updated')
  } catch {
    if (!stopped) error.value = t('admin.users.clearLeftAtFailed')
  } finally { if (!stopped) clearing.value = false }
}
function toggleBinding() {
  if (loading.value || busy.value || loadFailed.value) return
  if (bound.value) confirmUnbind.value = true
  else void setBinding(true)
}
async function setBinding(value: boolean) {
  if (loading.value || busy.value || loadFailed.value || (!value && !confirmUnbind.value)) return
  confirmUnbind.value = false
  binding.value = true; error.value = ''
  try {
    const user = await adminAPI.users.setChatGroupBinding(props.user.id, value)
    if (stopped) return
    detail.value = user
    appStore.showSuccess(t(value ? 'admin.users.chatGroupBound' : 'admin.users.chatGroupUnbound'))
    emit('updated')
  } catch {
    if (!stopped) error.value = t('admin.users.chatGroupBindingFailed')
  } finally { if (!stopped) binding.value = false }
}
onMounted(() => { void load() })
onBeforeUnmount(() => { stopped = true })
</script>

<template>
  <BaseDialog show :title="t('admin.users.profileTitle')" :show-close-button="!busy" :close-on-escape="!busy && !confirmUnbind" @close="!busy && !confirmUnbind && emit('close')">
    <div data-test="user-profile">
      <p v-if="loading" role="status" class="mb-4 text-sm text-gray-500">{{ t('common.loading') }}</p>
      <p v-if="error" role="alert" class="mb-4 text-sm text-red-600">{{ error }}</p>
      <button v-if="loadFailed" type="button" class="btn btn-secondary mb-4" @click="load">{{ t('common.tryAgain') }}</button>
      <dl class="divide-y divide-gray-100 dark:divide-dark-700">
        <div v-for="row in rows" :key="row.key" class="flex items-start justify-between gap-4 py-3 text-sm" :data-test="`profile-${row.key}`">
          <dt class="shrink-0 text-gray-500 dark:text-dark-400">{{ row.label }}</dt>
          <dd class="flex min-w-0 items-center justify-end gap-3 text-right text-gray-900 dark:text-white">
            <span class="whitespace-pre-wrap [overflow-wrap:anywhere]">{{ row.value }}</span>
            <button v-if="row.key === 'chat_group_left_at'" type="button" class="btn btn-secondary btn-sm shrink-0" :disabled="loading || busy || loadFailed || !detail.chat_group_left_at" data-test="clear-chat-group-left-at" @click="clearLeftAt">{{ clearing ? t('common.loading') : t('common.clear') }}</button>
            <button v-if="row.key === 'chat_group_bound_at'" type="button" class="btn btn-secondary btn-sm shrink-0" :disabled="loading || busy || loadFailed" data-test="toggle-chat-group-binding" @click="toggleBinding">{{ binding ? t('common.loading') : t(bound ? 'admin.users.unbindChatGroup' : 'admin.users.bindChatGroup') }}</button>
          </dd>
        </div>
      </dl>
    </div>
  </BaseDialog>
  <ConfirmDialog :show="confirmUnbind" :title="t('admin.users.unbindChatGroup')" :message="t('admin.users.unbindChatGroupConfirm', { email: detail.email })" danger @confirm="setBinding(false)" @cancel="confirmUnbind = false" />
</template>
