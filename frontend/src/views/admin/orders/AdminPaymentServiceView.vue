<template>
  <AppLayout>
    <div class="mx-auto max-w-5xl space-y-5 text-sm text-gray-800 dark:text-gray-100">
      <header class="flex flex-wrap items-center justify-between gap-3">
        <h1 class="text-xl font-semibold">{{ t('nav.paymentService') }}</h1>
        <span v-if="state" class="rounded-full bg-gray-100 px-3 py-1 text-xs dark:bg-dark-700">
          {{ state.ready ? t('paymentService.ready') : t('paymentService.initial') }}
        </span>
      </header>
      <div v-if="loading" class="flex justify-center py-12"><LoadingSpinner /></div>
      <div v-else-if="!state" class="card space-y-4 p-6">
        <p role="alert">{{ error }}</p>
        <button class="btn btn-secondary" @click="load">{{ t('common.refresh') }}</button>
      </div>
      <form v-else autocomplete="off" @submit.prevent="save">
        <fieldset :disabled="saving" class="min-w-0 space-y-5">
          <section class="card space-y-4 p-5">
            <h2 class="text-base font-semibold">{{ t('paymentService.merchant') }}</h2>
            <p class="text-gray-500 dark:text-gray-400">{{ t('paymentService.merchantHelp') }}</p>
            <div class="grid gap-4 sm:grid-cols-2">
              <label>
                <span class="input-label">{{ t('paymentService.pid') }}</span>
                <input v-model.trim="state.config.pid" name="pid" class="input" required :readonly="state.ready" />
              </label>
              <label>
                <span class="input-label">{{ t('paymentService.ttl') }}</span>
                <input v-model.number="state.config.ttl_minutes" class="input" name="ttl_minutes" type="number" min="1" max="1440" required />
              </label>
              <label>
                <span class="input-label">{{ t('paymentService.publicUrl') }}</span>
                <input v-model.trim="state.config.public_url" class="input" name="public_url" required type="url" placeholder="https://pay.example.com" />
              </label>
              <label>
                <span class="input-label">{{ t('paymentService.notifyUrl') }}</span>
                <input v-model.trim="state.config.notify_url" class="input" name="notify_url" required type="url" />
              </label>
              <SecretField v-model="secrets.key" name="key" :configured="state.configured.key" />
            </div>
            <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('paymentService.secretsHelp') }}</p>
          </section>
          <section v-for="channel in channels" :key="channel.id" class="card space-y-4 p-5">
            <div class="flex items-center justify-between gap-3">
              <h2 class="text-base font-semibold">{{ t('paymentService.' + channel.id) }}</h2>
              <Toggle v-model="state.config[channel.enabled]" :aria-label="t('paymentService.' + channel.id)" />
            </div>
            <template v-if="state.config[channel.enabled]">
              <div class="grid gap-4 sm:grid-cols-2">
                <label v-for="field in channel.fields" :key="field">
                  <span class="input-label">{{ t('paymentService.' + field) }}</span>
                  <input v-model.trim="state.config[field]" class="input" :name="field" required />
                </label>
                <template v-if="channel.id === 'alipay'">
                  <label>
                    <span class="input-label">{{ t('paymentService.mode') }}</span>
                    <select v-model="state.config.alipay_mode" class="input" name="alipay_mode">
                      <option value="page">{{ t('paymentService.page') }}</option>
                      <option value="precreate">{{ t('paymentService.precreate') }}</option>
                    </select>
                  </label>
                  <label>
                    <span class="input-label">{{ t('paymentService.authMode') }}</span>
                    <select v-model="state.config.alipay_auth_mode" class="input" name="alipay_auth_mode">
                      <option value="public_key">{{ t('paymentService.publicKeyMode') }}</option>
                      <option value="certificate">{{ t('paymentService.certificateMode') }}</option>
                    </select>
                  </label>
                  <div class="flex items-center justify-between gap-2 sm:pt-6">
                    {{ t('paymentService.aes') }}
                    <Toggle v-model="state.config.alipay_aes" :aria-label="t('paymentService.aes')" />
                  </div>
                </template>
                <SecretField v-for="name in channel.keys" :key="name" v-model="secrets[name]" :name="name" :configured="state.configured[name]" />
                <SecretField v-if="channel.id === 'alipay' && state.config.alipay_auth_mode === 'public_key'" v-model="secrets.alipay_public_key" name="alipay_public_key" :configured="state.configured.alipay_public_key" />
                <SecretField v-if="channel.id === 'alipay' && state.config.alipay_aes" v-model="secrets.alipay_aes_key" name="alipay_aes_key" :configured="state.configured.alipay_aes_key" />
              </div>
              <div v-if="channel.id === 'alipay' && state.config.alipay_auth_mode === 'certificate'" class="space-y-3">
                <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('paymentService.certificateHelp') }}</p>
                <div class="grid gap-3 lg:grid-cols-3">
                  <label v-for="name in certificateNames" :key="name" class="min-w-0 rounded-lg border border-gray-200 p-3 dark:border-dark-700">
                    <span class="input-label">{{ t('paymentService.' + name) }}</span>
                    <code class="mb-2 block break-all text-xs text-gray-500">{{ certificateFiles[name] }}</code>
                    <input :name="name" type="file" accept=".crt,.pem" :required="!state.configured[name]" class="block w-full text-xs" />
                    <span v-if="state.configured[name]" class="mt-2 block text-xs text-emerald-600 dark:text-emerald-400">{{ t('paymentService.keep') }}</span>
                  </label>
                </div>
              </div>
              <div v-if="base" class="space-y-1 break-all rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-700">
                <p>{{ t('paymentService.notify') }} <code>{{ base }}/notify/{{ channel.id }}</code></p>
                <p v-if="channel.id === 'alipay' && state.config.alipay_mode === 'page'">
                  {{ t('paymentService.return') }} <code>{{ base }}/return/alipay/…</code>
                </p>
              </div>
            </template>
          </section>
          <div class="flex flex-wrap items-center justify-end gap-4 pb-5">
            <p v-if="error" role="alert" class="mr-auto text-red-600 dark:text-red-400">{{ error }}</p>
            <button class="btn btn-primary" type="submit">{{ saving ? t('common.saving') : t('common.save') }}</button>
          </div>
        </fieldset>
      </form>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminPaymentAPI, type AlipayCertificate, type PaymentServiceState, type ServiceSecret } from '@/api/admin/payment'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Toggle from '@/components/common/Toggle.vue'
import { useAppStore } from '@/stores/app'
import SecretField from './PaymentServiceSecret.vue'

const certificateNames = ['alipay_app_cert', 'alipay_platform_cert', 'alipay_root_cert'] as const
const certificateFiles = computed<Record<AlipayCertificate, string>>(() => ({
  alipay_app_cert: 'appCertPublicKey_' + (state.value?.config.alipay_app_id || 'APPID') + '.crt',
  alipay_platform_cert: 'alipayCertPublicKey_RSA2.crt',
  alipay_root_cert: 'alipayRootCert.crt',
}))
const channels = [
  { id: 'alipay', enabled: 'alipay_enabled', fields: ['alipay_app_id', 'alipay_seller_id'], keys: ['alipay_private_key'] },
  { id: 'wxpay', enabled: 'wxpay_enabled', fields: ['wxpay_app_id', 'wxpay_mch_id', 'wxpay_cert_serial', 'wxpay_public_key_id'], keys: ['wxpay_private_key', 'wxpay_public_key', 'wxpay_api_v3_key'] },
] as const
const { t, te } = useI18n()
const app = useAppStore()
const state = ref<PaymentServiceState>()
const secrets = ref<Partial<Record<ServiceSecret, string>>>({})
const loading = ref(true)
const saving = ref(false)
const error = ref('')
const base = computed(() => state.value?.config.public_url.replace(/\/+$/, ''))

function showError(err: unknown) {
  const message = (err as { message?: string })?.message
  const key = 'paymentService.errors.' + message
  error.value = te(key) ? t(key) : t('paymentService.errors.unavailable')
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const { data } = await adminPaymentAPI.getService()
    data.config.alipay_auth_mode ||= 'public_key'
    if (!data.ready) {
      data.config.pid ||= '1001'
      data.config.notify_url ||= window.location.origin + '/api/v1/payment/webhook/easypay'
      data.config.alipay_enabled = true
    }
    state.value = data
  } catch (err) {
    showError(err)
  } finally {
    loading.value = false
  }
}

async function save(event: Event) {
  if (!state.value || saving.value) return
  saving.value = true
  error.value = ''
  try {
    const form = event.currentTarget as HTMLFormElement
    const config = state.value.config
    const changes: Partial<Record<ServiceSecret, string>> = {}
    for (const name of Object.keys(secrets.value) as ServiceSecret[]) {
      if (name.startsWith('alipay_') && !config.alipay_enabled) continue
      if (name.startsWith('wxpay_') && !config.wxpay_enabled) continue
      if (name === 'alipay_public_key' && config.alipay_auth_mode !== 'public_key') continue
      if (name === 'alipay_aes_key' && !config.alipay_aes) continue
      const value = secrets.value[name]?.trim()
      if (value) changes[name] = value
    }
    const inputs: HTMLInputElement[] = []
    if (config.alipay_enabled && config.alipay_auth_mode === 'certificate') {
      for (const name of certificateNames) {
        const input = form.elements.namedItem(name) as HTMLInputElement
        const file = input.files?.[0]
        if (!file && state.value.configured[name]) continue
        if (!file || file.size > 64 * 1024) throw new Error(name)
        const content = (await file.text().catch(() => '')).trim()
        if (!content.startsWith('-----BEGIN CERTIFICATE-----') || !content.endsWith('-----END CERTIFICATE-----')) throw new Error(name)
        changes[name] = content
        inputs.push(input)
      }
    }
    state.value = (await adminPaymentAPI.saveService(config, changes)).data
    for (const input of inputs) input.value = ''
    secrets.value = {}
    app.showSuccess(t('paymentService.saved'))
  } catch (err) {
    showError(err)
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>
