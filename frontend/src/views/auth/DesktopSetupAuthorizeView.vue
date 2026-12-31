<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import api from '@/api/client'
import { useAuthStore } from '@/stores/auth'

const auth = useAuthStore()
const route = useRoute()
const { t } = useI18n()
const id = computed(() => route.query.request_id)
const preview = ref('')
const busy = ref(false)
const error = ref('')
const returning = ref(false)
let current = 0

async function submit(approved?: boolean) {
  const run = ++current
  const request = id.value
  error.value = ''
  returning.value = false
  busy.value = false
  if (typeof request !== 'string' || !/^[A-Za-z0-9_-]{43}$/.test(request)) {
    error.value = 'expired'
    return
  }
  busy.value = true
  try {
    const { data } = await api.post('/user/desktop/setup/authorize', { request_id: request, approved })
    if (run !== current) return
    if (approved === undefined) {
      if (data.request_id !== request) throw new Error()
      preview.value = request
      return
    }
    const url = new URL(data.redirect_url)
    if (!/^http:\/\/127\.0\.0\.1:\d+\/callback$/.test(url.origin + url.pathname) ||
      url.username || url.password || url.hash || !url.searchParams.get('state') ||
      !(approved ? url.searchParams.get('code') : url.searchParams.get('error') === 'access_denied')) throw new Error()
    returning.value = true
    window.location.replace(url.href)
  } catch (e) {
    if (run === current) error.value = (e as {status?:number})?.status === 400 ? 'expired' : 'failed'
  } finally {
    if (run === current) busy.value = false
  }
}

watch(id, () => { preview.value = ''; void submit() }, { immediate: true })
onUnmounted(() => { current++ })
</script>

<template>
  <main class="tokenfree-console grid min-h-screen place-items-center bg-gray-50 px-4 py-8 text-gray-900 dark:bg-dark-950 dark:text-gray-100">
    <section class="card mx-auto w-full max-w-md space-y-5 p-6 sm:p-8" aria-labelledby="setup-title" :aria-busy="busy">
      <img src="/tokenfree/logo.svg" alt="" class="mx-auto h-14 w-14" />
      <h1 id="setup-title" class="text-center text-xl font-semibold">{{ t('desktopSetup.title') }}</h1>
      <p v-if="returning || (busy && !preview)" role="status" class="text-center text-sm">
        {{ t(returning ? 'desktopSetup.returning' : 'desktopSetup.loading') }}
      </p>
      <template v-else-if="error">
        <p role="alert" class="text-center text-sm text-red-600 dark:text-red-400">{{ t(error === 'expired' ? 'desktopSetup.expired' : 'desktopSetup.failed') }}</p>
        <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('desktopSetup.close') }}</p>
        <button v-if="error === 'failed'" class="btn btn-primary w-full" :disabled="busy" @click="submit()">{{ t('desktopSetup.retry') }}</button>
        <button v-if="error === 'failed'" class="btn btn-secondary w-full" :disabled="busy" @click="submit(false)">{{ t('desktopSetup.back') }}</button>
      </template>
      <template v-else-if="preview">
        <p v-if="auth.user?.email" class="break-all text-center text-sm">{{ t('desktopSetup.account') }} · {{ auth.user.email }}</p>
        <div class="rounded-2xl bg-gray-50 p-4 text-center dark:bg-dark-900">
          <strong class="font-mono text-2xl tracking-widest">{{ preview.slice(0, 6) }}</strong>
          <p class="mt-2 text-sm leading-relaxed text-gray-600 dark:text-gray-300">{{ t('desktopSetup.check') }}</p>
        </div>
        <p class="text-sm leading-relaxed">{{ t('desktopSetup.access') }}</p>
        <p class="text-sm leading-relaxed text-gray-500 dark:text-gray-400">{{ t('desktopSetup.expiry') }}</p>
        <div class="space-y-2">
          <button class="btn btn-primary w-full" :disabled="busy" @click="submit(true)">{{ t('desktopSetup.allow') }}</button>
          <button class="btn btn-secondary w-full" :disabled="busy" @click="submit(false)">{{ t('desktopSetup.cancel') }}</button>
        </div>
      </template>
    </section>
  </main>
</template>
