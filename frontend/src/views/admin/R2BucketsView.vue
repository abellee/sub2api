<template>
  <AppLayout>
    <div class="space-y-6">
      <header class="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 class="text-2xl font-semibold text-gray-900 dark:text-white">{{ t('admin.r2.title') }}</h1>
          <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('admin.r2.description') }}</p>
        </div>
        <div class="flex flex-wrap gap-2">
        <button class="btn btn-secondary" :disabled="loading || loadFailed" data-test="settings" @click="openSettings"><Icon name="cog" size="sm" />{{ t('admin.r2.settings') }}</button>
        <button class="btn btn-primary" :disabled="loading || loadFailed" @click="openForm()">
          <Icon name="plus" size="sm" />{{ t('admin.r2.add') }}
        </button>
        </div>
      </header>

      <div v-if="loading" class="card p-8 text-center">{{ t('common.loading') }}</div>
      <div v-else-if="loadFailed" class="card space-y-3 p-6" role="alert">
        <p>{{ t('admin.r2.failed') }}</p>
        <button class="btn btn-secondary" @click="load">{{ t('common.refresh') }}</button>
      </div>
      <div v-else-if="!accounts.length" class="card flex flex-col items-center gap-3 px-5 py-16 text-center">
        <div class="rounded-2xl bg-primary-50 p-4 text-primary-600 dark:bg-primary-500/10 dark:text-primary-400"><Icon name="database" size="xl" /></div>
        <h2 class="font-semibold">{{ t('admin.r2.empty') }}</h2>
        <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('admin.r2.hint') }}</p>
      </div>

      <section v-for="account in accounts" :key="account.account_id" class="card space-y-5 p-5">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="min-w-0">
            <h2 class="break-all text-lg font-semibold">{{ account.name || account.account_id }}</h2>
            <p v-if="account.name" class="break-all font-mono text-xs text-gray-500">{{ account.account_id }}</p>
          </div>
          <div class="flex items-center gap-2">
            <button class="btn btn-secondary btn-sm" :disabled="account.loading" @click="refresh(account, true)">
              <Icon name="refresh" size="sm" :class="{ 'animate-spin': account.loading }" />{{ t('common.refresh') }}
            </button>
            <button class="btn btn-secondary btn-sm" :disabled="account.loading" @click="openForm(account)">{{ t('admin.r2.edit') }}</button>
            <button class="rounded-lg p-2 text-gray-500 hover:text-red-500" :aria-label="t('admin.r2.remove')" :title="t('admin.r2.remove')" @click="openRemove(account)"><Icon name="trash" size="sm" /></button>
          </div>
        </div>
        <p v-if="account.error" role="alert" class="text-sm text-red-500">{{ account.error }}</p>
        <p v-else-if="account.loading" class="text-sm text-gray-500">{{ t('common.loading') }}</p>
        <template v-else>
          <div class="flex flex-wrap items-center gap-x-8 gap-y-2 border-t border-gray-100 pt-4 text-sm text-gray-500 dark:border-dark-700 dark:text-gray-400">
            <span class="badge badge-primary">{{ t('admin.r2.count', { count: account.buckets.length }) }}</span>
            <span>{{ t('admin.r2.total') }} <b class="ml-1 text-gray-900 dark:text-white">{{ bytes(account.capacity) }}</b></span>
            <span v-if="account.accountOnly && account.total !== null" class="relative grid h-12 w-12 place-items-center text-xs font-medium text-primary-600 dark:text-primary-400">
              <svg viewBox="0 0 48 48" class="absolute inset-0 -rotate-90" aria-hidden="true" fill="none" stroke-width="4">
                <circle cx="24" cy="24" r="21" class="stroke-gray-100 dark:stroke-dark-700" />
                <circle cx="24" cy="24" r="21" class="stroke-primary-500" pathLength="100" :stroke-dasharray="Math.min(account.total / account.capacity * 100, 100) + ' 100'" />
              </svg>
              {{ percentage(account.total / account.capacity * 100) }}
            </span>
            <span>{{ t('admin.r2.used') }} <b class="ml-1 text-lg tabular-nums text-gray-900 dark:text-white">{{ bytes(account.total) }}</b></span>
            <span>{{ t('admin.r2.free') }} <b class="ml-1 text-emerald-600">{{ bytes(account.free) }}</b></span>
            <span class="text-xs">{{ t('admin.r2.checked') }} {{ formatDateTime(account.checked, undefined, locale) }}</span>
          </div>
          <p v-if="!account.buckets.length" class="text-sm text-gray-500">{{ t('admin.r2.noBuckets') }}</p>
          <template v-else>
            <p class="text-xs text-gray-500 dark:text-gray-400">{{ t(account.accountOnly ? 'admin.r2.accountOnly' : account.total === null ? 'admin.r2.partial' : 'admin.r2.legend') }}</p>
            <div class="grid gap-3 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4">
              <button v-for="item in account.buckets" :key="item.bucket.jurisdiction + '/' + item.bucket.name"
                class="flex items-center gap-4 rounded-xl border border-gray-200 p-4 text-left transition-colors hover:border-primary-400 hover:bg-primary-50/50 focus-visible:ring-2 focus-visible:ring-primary-500 dark:border-dark-700 dark:hover:border-primary-500 dark:hover:bg-primary-500/5"
                @click="tab = 'details'; detail = { account, ...item }">
                <span class="relative grid h-20 w-20 shrink-0 place-items-center">
                  <svg viewBox="0 0 80 80" class="absolute inset-0 -rotate-90" aria-hidden="true" fill="none" stroke-width="7">
                    <circle cx="40" cy="40" r="35" class="stroke-gray-100 dark:stroke-dark-700" />
                    <circle v-if="item.share" cx="40" cy="40" r="35" class="stroke-primary-500" pathLength="100" :stroke-dasharray="Math.min(item.share, 100) + ' 100'" />
                  </svg>
                  <span class="text-sm font-semibold tabular-nums">{{ percentage(item.share) }}</span>
                </span>
                <span class="min-w-0 flex-1">
                  <span class="block break-all font-medium">{{ item.bucket.name }}</span>
                  <span class="mt-1 block text-lg font-semibold tabular-nums text-primary-600 dark:text-primary-400">{{ bytes(item.used) }}</span>
                  <span class="text-xs text-gray-500 dark:text-gray-400">{{ item.bucket.location || item.bucket.jurisdiction }} · {{ item.bucket.storage_class || '—' }}</span>
                </span>
                <Icon name="chevronRight" size="sm" class="shrink-0 text-gray-400" />
              </button>
            </div>
          </template>
        </template>
      </section>
    </div>

    <BaseDialog :show="dialog !== null" :title="t('admin.r2.' + (dialog || 'add'))" :show-close-button="!busy" :close-on-escape="!busy" @close="close">
      <form id="r2-account" class="space-y-4 text-sm" @submit.prevent="submit">
        <p v-if="dialog === 'remove'" class="break-words">{{ t('admin.r2.confirmRemove', { name: draft.name || draft.account_id }) }}</p>
        <fieldset v-else-if="dialog === 'settings'" class="space-y-4" :disabled="busy">
          <label class="block">{{ t('admin.r2.minutes') }}<input v-model.number="draftSettings.minutes" type="number" required min="1" max="1440" class="input mt-1" /></label>
          <label class="block">{{ t('admin.r2.cleanupMinutes') }}<input v-model.number="draftSettings.cleanup_minutes" type="number" required min="1" max="1440" class="input mt-1" /></label>
          <label class="block">{{ t('admin.r2.retentionMinutes') }}<input v-model.number="draftSettings.retention_minutes" type="number" required min="0" max="525600" class="input mt-1" /></label>
          <p class="text-xs leading-relaxed text-gray-500 dark:text-gray-400">{{ t('admin.r2.retentionHint') }}</p>
          <div class="space-y-3 border-t pt-4 dark:border-dark-700">
            <label class="flex items-center gap-2 font-medium">
              <input v-model="draftSettings.api_upload.enabled" type="checkbox" name="api-upload" />
              {{ t('admin.r2.apiEnabled') }}
            </label>
            <p class="text-xs leading-relaxed text-gray-500 dark:text-gray-400">{{ t('admin.r2.apiHint') }}</p>
            <div v-if="draftSettings.api_upload.enabled" class="grid gap-3 sm:grid-cols-2">
              <label v-for="field in apiFields" :key="field.key">{{ t('admin.r2.' + field.label) }}
                <input v-model.number="draftSettings.api_upload[field.key]" :name="field.key" class="input mt-1 w-full" type="number" required
                  :min="field.min" :max="field.max" :step="field.step" />
              </label>
            </div>
          </div>
        </fieldset>
        <fieldset v-else :disabled="busy" class="space-y-4">
          <div class="grid gap-4 sm:grid-cols-2">
            <label>{{ t('admin.r2.name') }}
              <input v-model.trim="draft.name" class="input mt-1 w-full" maxlength="80" />
            </label>
            <label>{{ t('admin.r2.total') }} (GB)
              <input v-model.number="draft.capacityGB" name="capacity" type="number" required min="0.01" step="0.01" :max="Number.MAX_SAFE_INTEGER / GB" class="input mt-1 w-full" />
            </label>
          </div>
          <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.r2.capacityHint') }}</p>
          <label class="block">Account ID
            <input v-model.trim="draft.account_id" @input="fillEndpoint" class="input mt-1 w-full font-mono" :placeholder="t('admin.r2.idHint')" required pattern="[a-fA-F0-9]{32}" :readonly="dialog === 'edit'" />
          </label>
          <label class="block">API Token
            <input v-model.trim="keys.api_token" class="input mt-1 w-full" type="password" :required="dialog === 'add'" maxlength="2048" autocomplete="new-password" />
          </label>
          <div class="grid gap-4 sm:grid-cols-2">
            <label>App Key<input v-model.trim="keys.app_key" type="password" autocomplete="new-password" class="input mt-1 w-full" :required="!draft.configured || !!keys.secret_app_key" /></label>
            <label>Secret App Key<input v-model.trim="keys.secret_app_key" type="password" autocomplete="new-password" class="input mt-1 w-full" :required="!draft.configured || !!keys.app_key" /></label>
          </div>
          <p v-if="dialog === 'edit'" class="text-xs text-gray-500">{{ t('admin.r2.keep') }}</p>
          <label class="block">S3 API<input v-model.trim="draft.s3_api" type="url" required class="input mt-1 w-full" placeholder="https://…r2.cloudflarestorage.com" /></label>
          <label class="block">Endpoints<input v-model.trim="draft.endpoint" type="url" class="input mt-1 w-full" placeholder="https://cdn.example.com" /></label>
          <p class="text-xs text-gray-500">{{ t('admin.r2.endpointHint', { bucket: '{bucket}' }) }}</p>
          <p class="leading-relaxed text-gray-500 dark:text-gray-400">{{ t('admin.r2.permissions') }}</p>
        </fieldset>
        <p v-if="formError" role="alert" class="text-red-500">{{ formError }}</p>
      </form>
      <template #footer>
        <button class="btn btn-secondary" :disabled="busy" @click="close">{{ t('common.cancel') }}</button>
        <button class="btn" :class="dialog === 'remove' ? 'btn-danger' : 'btn-primary'" form="r2-account" type="submit" :disabled="busy">
          {{ t(dialog === 'remove' ? 'common.remove' : dialog === 'settings' ? 'common.save' : busy ? 'admin.r2.verifying' : 'admin.r2.verify') }}
        </button>
      </template>
    </BaseDialog>

    <BaseDialog :show="!!detail" :title="detail?.bucket.name || ''" :show-close-button="!uploading" :close-on-escape="!uploading" @close="detail = null">
      <template #title><span class="break-all">{{ detail?.bucket.name }}</span></template>
      <div class="mb-5 flex gap-4 border-b dark:border-dark-700">
        <button v-for="key in tabs" :key="key" class="border-b-2 px-2 pb-3 text-sm font-medium" :disabled="uploading" :class="key === tab ? 'border-primary-500 text-primary-600' : 'border-transparent text-gray-500'" @click="tab = key">{{ t('admin.r2.' + key) }}</button>
      </div>
      <R2Upload v-if="detail" v-show="tab === 'upload'" :account="detail.account" :bucket="detail.bucket" :free="detail.account.free" :retention="settings.retention_minutes" @active="uploading = $event" @done="uploaded" />
      <dl v-if="detail && tab === 'details'" class="grid grid-cols-2 gap-5 text-sm">
        <div class="col-span-2"><dt>Account ID</dt><dd class="break-all font-mono">{{ detail.account.account_id }}</dd></div>
        <div v-for="[key, value] in fields" :key="key"><dt>{{ t('admin.r2.' + key) }}</dt><dd>{{ value || '—' }}</dd></div>
      </dl>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { r2BucketsAPI, type R2Account, type R2Settings, type R2Snapshot } from '@/api/admin/r2Buckets'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import R2Upload from './R2Upload.vue'
import { formatDateTime } from '@/utils/format'

const { t, locale, te } = useI18n()
const loading = ref(true)
const loadFailed = ref(false)
const GB = 1_000_000_000
const defaultCapacityGB = ref(10)
const settings = ref<R2Settings>({
  minutes: 5, cleanup_minutes: 1, retention_minutes: 0,
  api_upload: { enabled: false, max_mib: 100, concurrency: 3, per_minute: 10, quota_mib: 1024, upload_minutes: 5, retention_minutes: 60, min_balance: 0 }
})
const draftSettings = ref({ ...settings.value })
const apiFields = computed(() => [
  { key: 'max_mib', label: 'apiFile', min: 1, max: 100, step: 1 },
  { key: 'quota_mib', label: 'apiQuota', min: draftSettings.value.api_upload.max_mib, max: 1073741824, step: 1 },
  { key: 'concurrency', label: 'apiConcurrency', min: 1, max: undefined, step: 1 },
  { key: 'per_minute', label: 'apiRate', min: 1, max: undefined, step: 1 },
  { key: 'upload_minutes', label: 'apiUploadTime', min: 1, max: 60, step: 1 },
  { key: 'retention_minutes', label: 'apiRetention', min: draftSettings.value.api_upload.upload_minutes, max: 10080, step: 1 },
  { key: 'min_balance', label: 'apiBalance', min: 0, max: undefined, step: 'any' }
] as const)
const tabs = ['details', 'upload'] as const
const tab = ref<typeof tabs[number]>('details')
const uploading = ref(false)
const dialog = ref<'settings' | 'add' | 'edit' | 'remove' | null>(null)
const blank = () => ({ name: '', account_id: '', endpoint: '', s3_api: '', configured: false, capacityGB: defaultCapacityGB.value })
const draft = ref(blank())
const emptyKeys = () => ({ api_token: '', app_key: '', secret_app_key: '' })
const keys = ref(emptyKeys())
function fillEndpoint(event: Event) {
  const id = (event.target as HTMLInputElement).value.trim().toLowerCase()
  draft.value.s3_api = id.length === 32 ? 'https://' + id + '.r2.cloudflarestorage.com' : ''
}
const busy = ref(false)
const formError = ref('')

function summarize({ buckets, checked_at, account_usage }: R2Snapshot, capacity: number) {
  const items = buckets.map(bucket => ({ bucket, used: bucket.usage ? bucket.usage.payload_bytes + bucket.usage.metadata_bytes : null }))
  const total = account_usage
    ? account_usage.payload_bytes + account_usage.metadata_bytes
    : items.some(item => item.used === null) ? null : items.reduce((sum, item) => sum + (item.used ?? 0), 0)
  return {
    total, checked: checked_at, accountOnly: !!account_usage,
    free: total === null ? null : Math.max(0, capacity - total - buckets.reduce((sum, b) => sum + b.reserved_bytes, 0)),
    buckets: items.map(item => ({ ...item, share: item.used === null ? null : item.used / capacity * 100 }))
  }
}

type Panel = R2Account & ReturnType<typeof summarize> & { loading: boolean; error: string }
const accounts = ref<Panel[]>([])
const detail = ref<({ account: Panel } & Panel['buckets'][number]) | null>(null)
function bytes(value: number | null) {
  if (value === null) return t('admin.r2.noData')
  const unit = value ? Math.min(4, Math.floor(Math.log10(value) / 3)) : 0
  return Number((value / 1000 ** unit).toFixed(2)) + ' ' + ['B', 'KB', 'MB', 'GB', 'TB'][unit]
}
const percentage = (value: number | null) => value === null ? '—' : value > 0 && value < 0.1 ? '<0.1%' : Number(value.toFixed(1)) + '%'
const fields = computed<[string, string | null | undefined][]>(() => {
  if (!detail.value) return []
  const { bucket, used } = detail.value
  const u = bucket.usage
  return [
    ['total', bytes(detail.value.account.capacity)], ['free', bytes(detail.value.account.free)], ['used', bytes(used)],
    ['payload', u && bytes(u.payload_bytes)], ['metadata', u && bytes(u.metadata_bytes)],
    ['objects', u?.objects.toLocaleString(locale.value)], ['uploads', u?.uploads.toLocaleString(locale.value)],
    ['region', bucket.location], ['jurisdiction', bucket.jurisdiction], ['storage', bucket.storage_class],
    ['created', formatDateTime(bucket.creation_date, undefined, locale.value)], ['measured', formatDateTime(u?.measured_at, undefined, locale.value)]
  ]
})

function message(error: unknown) {
  const key = 'admin.r2.' + (error as { reason?: string })?.reason
  return te(key) ? t(key) : t('admin.r2.failed')
}

async function load() {
  loading.value = true
  loadFailed.value = false
  try {
    const result = await r2BucketsAPI.accounts()
    defaultCapacityGB.value = result.capacity / GB
    const { minutes, cleanup_minutes, retention_minutes } = result
    settings.value = { minutes, cleanup_minutes, retention_minutes, api_upload: result.api_upload ?? settings.value.api_upload }
    accounts.value = result.accounts.map(a => ({ ...a, ...summarize({ buckets: [], checked_at: '' }, a.capacity), loading: true, error: '' }))
    accounts.value.forEach(a => refresh(a))
    schedule()
  } catch {
    loadFailed.value = true
  } finally {
    loading.value = false
  }
}

let timer: ReturnType<typeof setInterval>
function schedule() {
  clearInterval(timer)
  timer = setInterval(() => accounts.value.forEach(a => { if (!a.loading) void refresh(a) }), settings.value.minutes * 60_000)
}
onBeforeUnmount(() => clearInterval(timer))
async function uploaded() {
  if (!detail.value) return
  const { account, bucket } = detail.value
  await refresh(account)
  const updated = account.buckets.find(b => b.bucket.name === bucket.name && b.bucket.jurisdiction === bucket.jurisdiction)
  if (detail.value?.bucket === bucket && updated) Object.assign(detail.value, updated)
}
async function refresh(account: Panel, force = false) {
  account.loading = true
  account.error = ''
  try {
    Object.assign(account, summarize(await r2BucketsAPI.buckets(account.account_id, force), account.capacity))
  } catch (error) {
    account.error = message(error)
  } finally {
    account.loading = false
  }
}

function openSettings() {
  draftSettings.value = { ...settings.value, api_upload: { ...settings.value.api_upload } }
  dialog.value = 'settings'
}

function openForm(account?: R2Account) {
  draft.value = account ? {
    name: account.name, account_id: account.account_id, endpoint: account.endpoint, capacityGB: account.capacity / GB,
    s3_api: account.s3_api || 'https://' + account.account_id + '.r2.cloudflarestorage.com', configured: account.configured
  } : blank()
  dialog.value = account ? 'edit' : 'add'
}

function openRemove(account: R2Account) {
  draft.value = { ...blank(), account_id: account.account_id, name: account.name }
  dialog.value = 'remove'
}

function close() {
  dialog.value = null
  keys.value = emptyKeys()
  formError.value = ''
}

async function submit() {
  const { capacityGB, account_id, ...rest } = draft.value
  const account = { ...rest, account_id: account_id.toLowerCase(), capacity: Math.round(capacityGB * GB) }
  const index = accounts.value.findIndex(a => a.account_id === account.account_id)
  if (dialog.value === 'add' && index >= 0) {
    formError.value = t('admin.r2.duplicate')
    return
  }
  busy.value = true
  formError.value = ''
  try {
    if (dialog.value === 'settings') {
      await r2BucketsAPI.settings(draftSettings.value)
      settings.value = { ...draftSettings.value }
      schedule()
    } else if (dialog.value === 'remove') {
      await r2BucketsAPI.remove(account.account_id)
      accounts.value.splice(index, 1)
    } else {
      const result = await r2BucketsAPI.save(account, keys.value)
      const panel = { ...account, configured: true, ...summarize(result, account.capacity), loading: false, error: '' }
      if (index >= 0) accounts.value[index] = panel
      else accounts.value.unshift(panel)
    }
    close()
  } catch (error) {
    formError.value = message(error)
  } finally {
    busy.value = false
  }
}

onMounted(load)
</script>

<style scoped>
dt { @apply text-gray-500 dark:text-gray-400; }
dd { @apply mt-1 font-medium tabular-nums; }
</style>
