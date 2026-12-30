<template>
  <AppLayout>
    <div class="mx-auto max-w-4xl space-y-5">
      <header class="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 class="text-2xl font-semibold text-gray-900 dark:text-white">{{ label('title') }}</h1>
          <p class="mt-2 text-sm text-gray-500">{{ label('description') }}</p>
        </div>
        <button class="btn btn-secondary" :disabled="saving" @click="refresh()">{{ label('refresh') }}</button>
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
          <div class="flex flex-wrap gap-2">
            <button v-if="status?.mode === 'builtin' && !status.restricted" class="btn btn-primary" data-test="switch-all"
              :disabled="saving || !status.ready" @click="confirmPolicy({ mode: 'standalone' })">{{ label('switchAll') }}</button>
            <button v-else-if="status?.mode === 'builtin'" class="btn btn-primary" data-test="trial"
              :disabled="saving || !status.ready" @click="confirmPolicy({ mode: 'users', users: [2] })">{{ label('trial') }}</button>
            <button v-else-if="status || error" class="btn btn-danger" data-test="rollback" :disabled="saving"
              @click="apply({ mode: 'builtin' })">{{ label('rollback') }}</button>
          </div>
        </div>
        <div v-if="status?.mode === 'wave' && wave?.step" data-test="wave-progress" class="space-y-3 rounded-xl bg-primary-50 p-4 text-sm dark:bg-primary-900/20">
          <div class="flex flex-wrap justify-between gap-2 font-semibold">
            <span>{{ label('wave') }} · {{ wave.step }} / {{ wave.steps.length }}</span>
            <span>{{ label('target') }} {{ status.percent }}%</span>
          </div>
          <ol class="flex gap-2 text-center tabular-nums">
            <li v-for="(value, index) in wave.steps" :key="value" class="flex-1 rounded-lg py-2"
              :aria-current="index + 1 === wave.step ? 'step' : undefined"
              :class="index + 1 === wave.step ? 'bg-primary-600 font-semibold text-white' : index < wave.step ? 'bg-primary-100 dark:bg-primary-800' : 'bg-white text-gray-500 dark:bg-dark-800 dark:text-gray-400'">
              {{ value }}%
            </li>
          </ol>
          <p v-if="wave.next_at">{{ label('nextWave') }} <time>{{ formatTime(wave.next_at) }}</time> → {{ wave.steps[wave.step] }}%</p>
          <p v-else>{{ label('waveComplete') }}</p>
        </div>
        <div v-if="status" class="space-y-4 border-t border-gray-200 pt-4 dark:border-dark-700">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h2 class="font-semibold">{{ label('traffic') }}</h2>
            <span class="badge" :class="status.ready ? 'badge-success' : 'badge-gray'">{{ label(status.ready ? 'ready' : 'offline') }}</span>
          </div>
          <div class="grid gap-3 sm:grid-cols-2">
            <div v-for="row in traffic" :key="row.name" :data-test="'traffic-' + row.name"
              class="rounded-xl p-4" :class="row.name === 'standalone' ? 'bg-primary-50 dark:bg-primary-900/20' : 'bg-gray-50 dark:bg-dark-900'">
              <h3 class="font-medium">{{ label(row.name) }}</h3>
              <p class="mt-1 break-all text-xs text-gray-500 dark:text-gray-400" :title="row.build?.commit">
                {{ label('version') }} {{ row.build?.version || '—' }}
                <code v-if="row.build?.commit">· {{ row.build.commit.slice(0, 9) }}</code>
              </p>
              <dl class="mt-3 grid grid-cols-2 gap-3 text-sm tabular-nums">
                <div v-for="metric in metrics" :key="metric">
                  <dt class="text-gray-500 dark:text-gray-400">{{ label(metric) }}</dt>
                  <dd class="mt-1 text-2xl font-semibold" :data-test="metric">{{ count(row.values?.[metric]) }}</dd>
                </div>
              </dl>
              <p class="mt-3 text-xs text-gray-500 dark:text-gray-400">{{ label('total') }} {{ count(row.values?.total) }}</p>
            </div>
          </div>
          <p v-if="buildNotice" class="text-sm text-amber-800 dark:text-amber-300" role="status">{{ label(buildNotice) }}</p>
          <div>
            <div class="flex items-center justify-between text-sm">
              <span>{{ label('share') }}</span>
              <strong class="tabular-nums" data-test="share">{{ share === null ? '—' : share.toLocaleString(undefined, { style: 'percent', maximumFractionDigits: 2 }) }}</strong>
            </div>
            <div v-if="share !== null" class="mt-2 h-2 overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600" aria-hidden="true">
              <div class="h-full rounded-full bg-primary-500" :style="{ width: share * 100 + '%' }" />
            </div>
            <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">{{ label('refreshHint') }}</p>
          </div>
        </div>
        <p v-if="status && status.mode !== 'builtin'" class="text-sm text-gray-500">{{ label('manualOnly') }}</p>
        <div v-if="status && (status.warning || status.signal || status.reason)" role="alert" class="space-y-3 rounded-xl border border-amber-200 bg-amber-50 p-4 text-sm dark:border-amber-800 dark:bg-amber-900/10">
          <template v-if="status.reason">
            <div class="flex flex-wrap items-baseline justify-between gap-2">
              <h2 class="font-semibold">{{ label('reason') }}</h2>
              <time v-if="status.rolled_back_at" class="text-xs text-gray-500">{{ formatTime(status.rolled_back_at) }}</time>
            </div>
            <p>{{ label(status.reason) }}</p>
          </template>
          <template v-if="status.warning || status.signal">
            <div class="flex flex-wrap items-baseline justify-between gap-2">
              <h2 class="font-semibold text-amber-900 dark:text-amber-200">{{ label('warning') }}</h2>
              <time v-if="status.warned_at" class="text-xs text-gray-500">{{ formatTime(status.warned_at) }}</time>
            </div>
            <p v-if="status.warning">{{ label(status.warning) }}</p>
            <p v-if="status.signal">{{ label(status.signal) }}</p>
          </template>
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
        <p v-if="status.ready && status.restricted" class="rounded-lg bg-primary-50 p-3 text-sm text-primary-800 dark:bg-primary-900/20 dark:text-primary-200">{{ label('restricted') }}</p>
        <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <label v-for="item in modes" :key="item" class="flex items-center gap-2 rounded-xl border p-4"
            :class="[mode === item ? 'border-primary-500 bg-primary-50 dark:bg-primary-900/20' : 'border-gray-200 dark:border-dark-600',
              locked(item) ? 'cursor-not-allowed opacity-50' : 'cursor-pointer']">
            <input v-model="mode" type="radio" name="mode" :value="item" :disabled="locked(item)" />{{ label(item === 'standalone' ? 'all' : item) }}
          </label>
        </div>
        <label v-if="mode === 'users'" class="block text-sm">{{ label('ids') }}
          <input v-model="ids" class="input mt-2" :disabled="status.restricted" required />
        </label>
        <label v-if="mode === 'canary'" class="block text-sm">{{ label('percent') }}
          <input v-model.number="percent" class="input mt-2" type="number" min="1" max="99" required />
        </label>
        <p v-if="mode === 'wave' && wave" class="text-sm">{{ wavePlan }} {{ label('waveHint') }}</p>
        <p v-if="mode === 'canary' || mode === 'wave'" class="text-sm text-gray-500">{{ label('canaryHint') }}</p>
        <p class="text-sm text-gray-500">{{ label('scope') }}</p>
        <button class="btn btn-primary" type="submit" :disabled="saving || !valid">{{ label(mode !== 'wave' ? 'apply' : status.mode === 'wave' ? 'waveActive' : 'startWave') }}</button>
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

type Target = 'users' | 'canary' | 'wave' | 'standalone'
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
type Traffic = { active: number; total: number; last_minute?: number }
type Build = { version: string; commit?: string }
type Status = Policy & Traffic & {
  builtin_build?: Build
  standalone_build?: Build
  ready: boolean
  restricted: boolean
  builtin?: Traffic
  wave?: { steps: number[]; minutes: number; step?: number; next_at?: number }
  warning?: string
  warned_at?: number
  signal?: string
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
const wave = computed(() => status.value?.wave)
const wavePlan = computed(() => wave.value ? t('admin.gatewayTrial.wavePlan', {
  minutes: wave.value.minutes, steps: wave.value.steps.map(value => value + '%').join(' → ')
}) : '')
const metrics = ['active', 'last_minute'] as const
const count = (value?: number) => value?.toLocaleString() ?? '—'
const traffic = computed(() => [
  { name: 'standalone', values: status.value?.ready ? status.value : undefined, build: status.value?.standalone_build },
  { name: 'builtin', values: status.value?.builtin, build: status.value?.builtin_build }
])
const buildNotice = computed(() => {
  const current = status.value
  if (!current?.ready || !current.builtin_build?.version) return ''
  const main = current.builtin_build
  const gateway = current.standalone_build
  if (!gateway?.version) return 'versionMissing'
  if (main.version !== gateway.version || (main.commit && gateway.commit && main.commit !== gateway.commit)) {
    return 'versionMismatch'
  }
  return ''
})
const share = computed(() => {
  const standalone = status.value?.ready ? status.value.last_minute : undefined
  const builtin = status.value?.builtin?.last_minute
  if (standalone == null || builtin == null || standalone + builtin === 0) return null
  return standalone / (standalone + builtin)
})
const currentMode = computed(() => {
  const active = status.value?.mode
  if (!active) return '—'
  if (active === 'wave') return label(status.value?.percent === 100 ? 'standalone' : 'mixed')
  return label(active === 'users' || active === 'canary' ? 'mixed' : active)
})
const failures = computed(() => status.value?.failures?.slice().reverse() ?? [])
const formatTime = (at: number) => new Date(at).toLocaleString()
const error = ref('')
const saving = ref(false)
const ids = ref('2')
const percent = ref(5)
const mode = ref<Target>('users')
const modes: Target[] = ['users', 'canary', 'wave', 'standalone']
const locked = (item: Target) => !status.value?.ready || (status.value.restricted && item !== 'users') || (item === 'wave' && !wave.value)
const users = computed(() => ids.value.split(/[,，]/).map(Number))
const valid = computed(() => {
  if (locked(mode.value)) return false
  if (mode.value === 'wave') return status.value?.mode !== 'wave'
  if (mode.value === 'canary') return Number.isInteger(percent.value) && percent.value >= 1 && percent.value <= 99
  return mode.value !== 'users' || (users.value.length <= 100 && users.value.every(id => Number.isSafeInteger(id) && id > 0))
})
function summary(p: Policy) {
  if (p.mode === 'wave') return wavePlan.value
  const detail = p.mode === 'users' ? p.users?.join(', ') : p.mode === 'canary' ? p.percent + '%' : ''
  return [label(p.mode === 'standalone' ? 'all' : p.mode), detail].join(' ').trim()
}
let version = 0
let timer: ReturnType<typeof setInterval>
async function refresh(syncPolicy = false) {
  if (saving.value) return
  const seq = ++version
  try {
    const { data } = await apiClient.get<Status>(path, { timeout: 4000 })
    if (seq !== version) return
    if (data.ready && data.restricted) {
      mode.value = 'users'
      ids.value = '2'
    } else if (data.mode !== 'builtin' && (!status.value || syncPolicy)) {
      mode.value = data.mode
      if (data.users) ids.value = data.users.join(', ')
      if (data.mode === 'canary' && data.percent) percent.value = data.percent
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
  if (valid.value) confirmPolicy(policy)
}
function confirmPolicy(policy: Policy) {
  if (window.confirm(label('confirm') + ' ' + summary(policy))) void apply(policy)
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
    await refresh(true)
  }
}
onMounted(() => {
  void refresh()
  timer = setInterval(refresh, 5000)
})
onUnmounted(() => { clearInterval(timer) })
</script>
