<template>
  <AppLayout>
    <div class="mx-auto max-w-4xl space-y-5">
      <header class="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 class="text-2xl font-semibold text-gray-900 dark:text-white">{{ label('title') }}</h1>
          <p class="mt-2 text-sm text-gray-500">{{ label('description') }}</p>
        </div>
        <button class="btn btn-secondary" :disabled="saving" @click="refresh">{{ label('refresh') }}</button>
      </header>
      <div v-if="error" role="alert" class="rounded-lg bg-red-50 p-4 text-red-700">{{ error }}</div>
      <section class="card space-y-5 p-6">
        <div class="flex flex-wrap items-center justify-between gap-4">
          <div>
            <p class="text-sm text-gray-500">{{ label('mode') }}</p>
            <p class="mt-1 text-xl font-semibold" data-test="current-mode" aria-live="polite">{{ currentMode }}</p>
            <p v-if="status && (status.mode === 'users' || status.mode === 'canary')" class="mt-1 break-all text-sm text-gray-500">
              {{ label('standalone') }} · {{ summary(status) }}
            </p>
          </div>
          <button class="btn btn-danger" data-test="rollback" :disabled="saving" @click="apply({ mode: 'builtin' })">{{ label('rollback') }}</button>
        </div>
        <div v-if="status" class="flex flex-wrap items-center gap-5 border-t border-gray-200 pt-4 text-sm dark:border-dark-700">
          <span class="badge" :class="status.ready ? 'badge-success' : 'badge-gray'">{{ label(status.ready ? 'ready' : 'offline') }}</span>
          <span>{{ label('active') }} <strong>{{ status.ready ? status.active : '—' }}</strong></span>
          <span>{{ label('total') }} <strong>{{ status.ready ? status.total : '—' }}</strong></span>
        </div>
        <div v-if="status?.mode === 'builtin' && status.reason" role="alert" class="space-y-3 rounded-xl border border-amber-200 bg-amber-50 p-4 text-sm dark:border-amber-800 dark:bg-amber-900/10">
          <div class="flex flex-wrap items-baseline justify-between gap-2">
            <h2 class="font-semibold text-amber-900 dark:text-amber-200">{{ label('reason') }}</h2>
            <time v-if="status.rolled_back_at" class="text-xs text-gray-500">{{ formatTime(status.rolled_back_at) }}</time>
          </div>
          <p>{{ label(status.reason) }}</p>
          <details v-for="(failure, index) in failures" :key="failure.request_id + '-' + failure.at" :open="index === 0"
            class="min-w-0 rounded-lg border border-amber-200 bg-white p-3 dark:border-dark-600 dark:bg-dark-800">
            <summary class="cursor-pointer break-words">
              <span v-if="index === 0" class="mr-2 font-semibold text-red-600 dark:text-red-400">{{ label('trigger') }}</span>
              <time class="mr-2 text-xs text-gray-500">{{ formatTime(failure.at) }}</time>
              <strong v-if="failure.status" class="mr-2">HTTP {{ failure.status }}</strong>
              <code class="break-all">{{ failure.request_id || '—' }}</code>
            </summary>
            <dl class="mt-3 grid grid-cols-1 gap-1 sm:grid-cols-[auto_1fr] sm:gap-x-4 sm:gap-y-2">
              <dt class="text-gray-500">{{ label('requestID') }}</dt>
              <dd class="break-all font-mono select-all">{{ failure.request_id || '—' }}</dd>
              <template v-if="failure.client_request_id">
                <dt class="text-gray-500">{{ label('clientID') }}</dt>
                <dd class="break-all font-mono select-all">{{ failure.client_request_id }}</dd>
              </template>
              <dt class="text-gray-500">{{ label('code') }}</dt>
              <dd class="break-all font-mono">{{ failure.code || failure.status || '—' }}</dd>
            </dl>
            <p class="mt-3 text-gray-500">{{ label('raw') }} <span v-if="failure.truncated">· {{ label('truncated') }}</span></p>
            <pre class="mt-1 max-h-72 overflow-auto whitespace-pre-wrap break-all rounded-lg bg-gray-100 p-3 text-xs leading-5 dark:bg-dark-900">{{ failure.raw_error || label('empty') }}</pre>
            <template v-if="failure.response_body">
              <p class="mt-3 text-gray-500">{{ label('response') }}</p>
              <pre class="mt-1 max-h-72 overflow-auto whitespace-pre-wrap break-all rounded-lg bg-gray-100 p-3 text-xs leading-5 dark:bg-dark-900">{{ failure.response_body }}</pre>
            </template>
          </details>
          <p v-if="failures.length" class="text-xs text-gray-500">{{ label('privacy') }}</p>
        </div>
      </section>
      <form v-if="status" class="card space-y-4 p-6" @submit.prevent="activate">
        <h2 class="font-semibold">{{ label('configure') }}</h2>
        <p v-if="status.restricted" class="rounded-lg bg-primary-50 p-3 text-sm text-primary-800 dark:bg-primary-900/20 dark:text-primary-200">{{ label('restricted') }}</p>
        <div class="grid gap-3 sm:grid-cols-3">
          <label v-for="item in modes" :key="item" class="flex cursor-pointer items-center gap-2 rounded-xl border p-4" :class="mode === item ? 'border-primary-500' : 'border-gray-200 dark:border-dark-600'">
            <input v-model="mode" type="radio" name="mode" :value="item" />{{ label(item) }}
          </label>
        </div>
        <label v-if="mode === 'users'" class="block text-sm">{{ label('ids') }}
          <input v-model="ids" class="input mt-2" :disabled="status.restricted" required />
        </label>
        <label v-if="mode === 'canary'" class="block text-sm">{{ label('percent') }}
          <input v-model.number="percent" class="input mt-2" type="number" min="1" max="99" required />
        </label>
        <p class="text-sm text-gray-500">{{ label('scope') }} {{ label('route') }}</p>
        <button class="btn btn-primary" type="submit" :disabled="saving || !status.ready || !!error || !valid">{{ label('apply') }}</button>
      </form>
      <TotpStepUpDialog :controller="stepUp" />
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiClient } from '@/api/client'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import { isStepUpBlocked, isStepUpCancelled, stepUpBlockReason, useStepUp } from '@/composables/useStepUp'
import AppLayout from '@/components/layout/AppLayout.vue'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'

type Target = 'users' | 'canary' | 'standalone'
type Policy = { mode: Target | 'builtin'; users?: number[]; percent?: number }
type Failure = {
  request_id: string
  client_request_id?: string
  status?: number
  code?: string
  raw_error: string
  response_body?: string
  at: number
  truncated?: boolean
}
type Status = Policy & {
  ready: boolean
  restricted: boolean
  active: number
  total: number
  reason?: string
  rolled_back_at?: number
  failures?: Failure[]
}
const path = '/admin/gateway-trial'
const { t } = useI18n()
const app = useAppStore()
const stepUp = useStepUp()
const label = (key: string) => t('admin.gatewayTrial.' + key)
const status = ref<Status>()
const currentMode = computed(() => {
  const active = status.value?.mode
  if (!active) return '—'
  return label(active === 'users' || active === 'canary' ? 'mixed' : active)
})
const failures = computed(() => status.value?.failures?.slice().reverse() ?? [])
const formatTime = (at: number) => new Date(at).toLocaleString()
const error = ref('')
const saving = ref(false)
const ids = ref('2')
const percent = ref(5)
const mode = ref<Target>('users')
const modes = computed<Target[]>(() => status.value?.restricted ? ['users'] : ['users', 'canary', 'standalone'])
const users = computed(() => ids.value.split(/[,，]/).map(Number))
const valid = computed(() => mode.value !== 'users' || (users.value.length <= 100 && users.value.every(id => Number.isSafeInteger(id) && id > 0)))
function summary(p: Policy) {
  const detail = p.mode === 'users' ? p.users?.join(', ') : p.mode === 'canary' ? p.percent + '%' : ''
  return [label(p.mode), detail].join(' ').trim()
}
let version = 0
let timer: ReturnType<typeof setInterval>
async function refresh() {
  if (saving.value) return
  const seq = ++version
  try {
    const { data } = await apiClient.get<Status>(path, { timeout: 4000 })
    if (seq !== version) return
    if (data.restricted) {
      mode.value = 'users'
      ids.value = '2'
    }
    status.value = data
    error.value = ''
  } catch (e) {
    if (seq === version) {
      status.value = undefined
      error.value = extractApiErrorMessage(e, label('failed'))
    }
  }
}
function activate() {
  const policy: Policy = { mode: mode.value }
  if (mode.value === 'users') policy.users = users.value
  if (mode.value === 'canary') policy.percent = percent.value
  if (valid.value && window.confirm(label('confirm') + ' ' + summary(policy))) void apply(policy)
}
async function apply(policy: Policy) {
  saving.value = true
  version++
  try {
    await stepUp.run(() => apiClient.put(path, policy))
    app.showSuccess(label('saved'))
  } catch (e) {
    if (isStepUpCancelled(e)) return
    if (isStepUpBlocked(e)) {
      app.showError(t(stepUpBlockReason(e) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN' ? 'stepUp.adminApiKeyForbidden' : 'stepUp.notEnabled'))
    } else {
      app.showError(extractApiErrorMessage(e, label('failed')))
    }
  } finally {
    saving.value = false
    await refresh()
  }
}
onMounted(() => {
  void refresh()
  timer = setInterval(refresh, 5000)
})
onUnmounted(() => { clearInterval(timer) })
</script>
