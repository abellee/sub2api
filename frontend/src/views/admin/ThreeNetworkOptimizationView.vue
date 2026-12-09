<template>
  <AppLayout>
    <div class="space-y-6">
      <header class="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 class="text-2xl font-semibold text-gray-900 dark:text-white">{{ t('admin.threeNetwork.title') }}</h1>
          <a class="mt-1 inline-block text-sm text-primary-600 dark:text-primary-400" href="https://cn.dontblockme.men" target="_blank" rel="noopener noreferrer">cn.dontblockme.men</a>
        </div>
        <button class="btn btn-secondary" data-test="settings" :disabled="!status" @click="openSettings">
          <Icon name="cog" size="sm" />{{ t('common.settings') }}
        </button>
      </header>

      <div v-if="loading" class="card p-8 text-center text-gray-500">{{ t('common.loading') }}</div>
      <div v-else-if="loadError" class="card space-y-3 p-6" role="alert">
        <p>{{ t('admin.threeNetwork.loadFailed') }}</p>
        <button class="btn btn-secondary" @click="load">{{ t('admin.threeNetwork.retry') }}</button>
      </div>
      <template v-else-if="status">
        <div class="card space-y-3 p-5">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <p class="font-medium">{{ t('admin.threeNetwork.currentRoute') }}</p>
            <span class="badge" :class="status.mode === 'optimized' ? 'badge-success' : status.mode === 'direct' ? 'badge-primary' : 'badge-gray'" data-test="mode">{{ routeLabel }}</span>
          </div>
          <p v-if="!status.api_key_configured" class="text-sm text-gray-500">{{ t('admin.threeNetwork.configureKey') }}</p>
          <p v-if="!status.dns_configured" class="text-sm text-amber-600 dark:text-amber-400">{{ t('admin.threeNetwork.configureDNS') }}</p>
          <p v-if="status.waiting_for_reset" class="text-sm text-primary-600 dark:text-primary-400" data-test="waiting">{{ t('admin.threeNetwork.waitingReset') }}</p>
          <p v-if="status.last_error" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ status.last_error }}</p>
          <p v-if="status.notification_error" class="text-sm text-amber-600 dark:text-amber-400" role="alert">{{ status.notification_error }}</p>
          <p v-if="pollError" class="text-sm text-amber-600 dark:text-amber-400" role="alert">{{ t('admin.threeNetwork.pollFailed') }}</p>
        </div>

        <div class="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
          <article v-for="card in quotaCards" :key="card.label" class="card p-5">
            <p class="text-sm text-gray-500 dark:text-gray-400">{{ card.label }}</p>
            <p class="mt-3 break-words text-2xl font-semibold tabular-nums text-gray-900 dark:text-white">{{ card.value }}</p>
          </article>
        </div>

        <div class="card space-y-4 p-5">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h2 class="font-medium">{{ t('admin.threeNetwork.threshold') }}</h2>
              <p class="mt-1 text-sm text-gray-500">{{ t('admin.threeNetwork.thresholdHint') }}</p>
            </div>
            <p class="text-xl font-semibold tabular-nums" data-test="threshold">{{ status.direct_threshold_gib }} GiB</p>
          </div>
          <p class="text-sm text-gray-500">{{ t('admin.threeNetwork.resetRule') }}</p>
          <dl class="grid gap-4 border-t border-gray-100 pt-4 text-sm dark:border-dark-700 sm:grid-cols-3">
            <div><dt class="text-gray-500">{{ t('admin.threeNetwork.interval') }}</dt><dd class="mt-1">{{ t('admin.threeNetwork.minutes', { count: status.interval_minutes }) }}</dd></div>
            <div><dt class="text-gray-500">{{ t('admin.threeNetwork.lastChecked') }}</dt><dd class="mt-1">{{ formatTime(status.last_checked_at) }}</dd></div>
            <div><dt class="text-gray-500">{{ t('admin.threeNetwork.nextCheck') }}</dt><dd class="mt-1">{{ formatTime(status.next_check_at) }}</dd></div>
          </dl>
          <p class="text-xs text-gray-400">{{ t('admin.threeNetwork.dnsDelay') }}</p>
        </div>
      </template>
    </div>

    <BaseDialog :show="showSettings" :title="t('admin.threeNetwork.settingsTitle')" :show-close-button="!saving" :close-on-escape="!saving" @close="closeSettings">
      <form id="three-network-settings" class="space-y-4" @submit.prevent="save">
        <fieldset :disabled="saving" class="space-y-4">
          <label class="block text-sm font-medium">
            {{ t('admin.threeNetwork.apiKey') }}
            <input v-model="draft.api_key" class="input mt-1 w-full" type="password" autocomplete="new-password" :required="!status?.api_key_configured" :placeholder="status?.api_key_configured ? t('admin.threeNetwork.keyConfigured') : ''" />
          </label>
          <label class="block text-sm font-medium">
            {{ t('admin.threeNetwork.interval') }}
            <input v-model.number="draft.interval_minutes" class="input mt-1 w-full" type="number" min="1" max="1440" step="1" required />
          </label>
          <label class="block text-sm font-medium">
            {{ t('admin.threeNetwork.threshold') }} (GiB)
            <input v-model.number="draft.direct_threshold_gib" class="input mt-1 w-full" type="number" min="0.01" max="1000000" step="0.01" required />
          </label>
          <p class="text-sm text-gray-500">{{ t('admin.threeNetwork.notificationHint') }}</p>
          <p v-if="!status?.notifications_configured" class="text-sm text-amber-600 dark:text-amber-400">{{ t('admin.threeNetwork.configureNotifications') }}</p>
          <fieldset v-for="direction in directions" :key="direction" class="space-y-3 rounded-lg border border-gray-200 p-3 dark:border-dark-700">
            <legend class="px-1 text-sm font-medium">{{ t(`admin.threeNetwork.notify${direction === 'direct' ? 'Direct' : 'Optimized'}`) }}</legend>
            <label v-if="direction === 'direct'" class="block text-sm">
              {{ t('admin.threeNetwork.warningThreshold') }} (GiB)
              <input v-model.number="draft.notifications.warning_threshold_gib" data-test="warning-threshold" class="input mt-1 w-full" type="number" :min="draft.notifications.direct.warning.browser || draft.notifications.direct.warning.group ? draft.direct_threshold_gib + 0.01 : 0.01" max="2000000" step="0.01" required />
            </label>
            <div v-for="stage in stages(direction)" :key="stage" class="space-y-2">
              <p class="text-sm font-medium">{{ t(`admin.threeNetwork.${stage}`) }}</p>
              <div class="flex gap-4 text-sm">
                <label class="flex items-center gap-2"><input v-model="draft.notifications[direction][stage].browser" type="checkbox" :data-test="`${direction}-${stage}-browser`" />{{ t('admin.threeNetwork.browser') }}</label>
                <label class="flex items-center gap-2"><input v-model="draft.notifications[direction][stage].group" type="checkbox" :data-test="`${direction}-${stage}-group`" />{{ t('admin.threeNetwork.group') }}</label>
              </div>
              <label class="block text-sm">
                <span class="sr-only">{{ t('admin.threeNetwork.content') }}</span>
                <textarea v-model="draft.notifications[direction][stage].body" :data-test="`${direction}-${stage}-body`" class="input w-full" rows="2" maxlength="350" :placeholder="t('admin.threeNetwork.contentPlaceholder')" />
              </label>
            </div>
          </fieldset>
        </fieldset>
      </form>
      <template #footer>
        <button class="btn btn-secondary" :disabled="saving" @click="closeSettings">{{ t('common.cancel') }}</button>
        <button class="btn btn-primary" type="submit" form="three-network-settings" :disabled="saving">{{ saving ? t('common.saving') : t('common.save') }}</button>
      </template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { defaultThreeNetworkNotifications, threeNetworkOptimizationAPI, type ThreeNetworkSettingsUpdate, type ThreeNetworkStatus } from '@/api/admin/threeNetworkOptimization'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'

const { t, locale } = useI18n()
const app = useAppStore()
const status = ref<ThreeNetworkStatus | null>(null)
const loading = ref(true)
const loadError = ref(false)
const pollError = ref(false)
const showSettings = ref(false)
const saving = ref(false)
const directions = ['direct', 'optimized'] as const
const stages = (direction: 'direct' | 'optimized') => direction === 'direct' ? ['warning', 'starting', 'completed'] as const : ['starting', 'completed'] as const
const draft = ref<ThreeNetworkSettingsUpdate>({ api_key: '', interval_minutes: 5, direct_threshold_gib: 100, notifications: defaultThreeNetworkNotifications() })
const routeLabel = computed(() => {
  if (status.value?.mode === 'optimized') return t('admin.threeNetwork.optimized')
  if (status.value?.mode === 'direct') return t('admin.threeNetwork.direct')
  return t('admin.threeNetwork.unknown')
})
const formatTime = (value?: string | null) => value ? new Date(value).toLocaleString(locale.value) : '—'
const formatBytes = (value?: number) => value == null ? '—' : `${(value / 2 ** 30).toLocaleString(locale.value, { maximumFractionDigits: 2 })} GiB`
const quotaCards = computed(() => [
  { label: t('admin.threeNetwork.total'), value: formatBytes(status.value?.quota?.total_bytes) },
  { label: t('admin.threeNetwork.used'), value: formatBytes(status.value?.quota?.used_bytes) },
  { label: t('admin.threeNetwork.remaining'), value: formatBytes(status.value?.quota?.remaining_bytes) },
  { label: t('admin.threeNetwork.nextReset'), value: formatTime(status.value?.quota?.next_reset_at) }
])

let timer: ReturnType<typeof setTimeout> | undefined
let disposed = false
let fetching = false
let settingsRevision = 0
const controller = new AbortController()
async function load() {
  if (fetching || disposed) return
  if (saving.value) { timer = setTimeout(load, 15000); return }
  fetching = true
  const revision = settingsRevision
  clearTimeout(timer)
  try {
    const result = await threeNetworkOptimizationAPI.status(controller.signal)
    if (!disposed && revision === settingsRevision) { status.value = result; loadError.value = false; pollError.value = false }
  } catch {
    if (!disposed) {
      if (status.value) pollError.value = true
      else loadError.value = true
    }
  } finally {
    fetching = false
    loading.value = false
    if (!disposed) timer = setTimeout(load, 15000)
  }
}
function openSettings() {
  if (!status.value) return
  draft.value = { api_key: '', interval_minutes: status.value.interval_minutes, direct_threshold_gib: status.value.direct_threshold_gib, notifications: JSON.parse(JSON.stringify(status.value.notifications)) }
  showSettings.value = true
}
function closeSettings() {
  if (saving.value) return
  showSettings.value = false
  draft.value.api_key = ''
}
async function save() {
  saving.value = true
  settingsRevision++
  try {
    status.value = await threeNetworkOptimizationAPI.save({ ...draft.value })
    showSettings.value = false
    draft.value.api_key = ''
    app.showSuccess(t('admin.threeNetwork.saved'))
  } catch (error) {
    app.showError(extractApiErrorMessage(error, t('admin.threeNetwork.saveFailed')))
  } finally {
    saving.value = false
  }
}
onMounted(load)
onBeforeUnmount(() => { disposed = true; controller.abort(); clearTimeout(timer); draft.value.api_key = '' })
</script>
