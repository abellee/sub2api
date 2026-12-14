<template>
  <BaseDialog
    :show="!!pendingMail" :title="t('auth.imageCaptcha')" width="narrow" :z-index="1100"
    :show-close-button="!sending" :close-on-escape="!sending" @close="cancel"
  >
    <form class="space-y-5" @submit.prevent="submit">
      <p class="break-words text-sm text-gray-600 dark:text-dark-300">
        {{ t('auth.imageCaptchaHint') }}
        <strong v-if="pendingMail?.email" class="mt-1 block break-all text-gray-900 dark:text-white">{{ pendingMail.email }}</strong>
      </p>
      <div class="flex items-center justify-center gap-4">
        <button
          type="button" :disabled="loading || sending" :aria-label="t('auth.imageCaptchaRefresh')"
          class="flex h-14 w-[172px] items-center justify-center overflow-hidden rounded-lg bg-slate-100 text-sm text-slate-600"
          @click="refresh()"
        >
          <img v-if="challenge" width="172" height="56" :src="challenge.image" :alt="t('auth.imageCaptcha')" />
          <span v-else>{{ loading ? t('auth.captchaLoading') : t('auth.imageCaptchaRetry') }}</span>
        </button>
        <button type="button" class="text-sm font-medium text-primary-600 dark:text-primary-400" :disabled="loading || sending" @click="refresh()">
          {{ t('auth.imageCaptchaRefresh') }}
        </button>
      </div>
      <div>
        <input
          ref="field" v-model="answer" :aria-label="t('auth.imageCaptcha')" :placeholder="t('auth.imageCaptchaPlaceholder')"
          class="input text-center font-mono text-lg uppercase tracking-widest placeholder:tracking-normal"
          maxlength="5" autocomplete="off" autocapitalize="characters" :spellcheck="false" :disabled="!challenge || sending"
        />
        <p v-if="error" role="alert" class="mt-2 text-sm text-red-600 dark:text-red-400">{{ error }}</p>
      </div>
      <button type="submit" class="btn btn-primary w-full" :disabled="!ready">
        {{ sending ? t('auth.sendingCode') : t('auth.imageCaptchaSend') }}
      </button>
    </form>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { loadMailCaptcha, pendingMail } from '@/api/mailCaptcha'

const { t } = useI18n()
const field = ref<HTMLInputElement>()
const challenge = ref<Awaited<ReturnType<typeof loadMailCaptcha>>>()
const answer = ref('')
const error = ref('')
const sending = ref(false)
const loading = ref(false)
const ready = computed(() => !!challenge.value && !sending.value && /^[a-z0-9]{5}$/i.test(answer.value))
let controller: AbortController | undefined

async function refresh(message = '') {
  controller = new AbortController()
  const { signal } = controller
  challenge.value = undefined
  answer.value = ''
  error.value = message
  loading.value = true
  try {
    const data = await loadMailCaptcha(signal)
    if (signal.aborted) return
    if (!data?.id || !data.image) throw new Error('Missing image captcha')
    challenge.value = data
    await nextTick()
    field.value?.focus()
  } catch {
    if (!signal.aborted) error.value = t('auth.imageCaptchaLoadFailed')
  } finally {
    if (!signal.aborted) loading.value = false
  }
}

async function submit() {
  if (!ready.value || !pendingMail.value || !challenge.value) return
  sending.value = true
  const done = await pendingMail.value.send(`${challenge.value.id}.${answer.value}`)
  sending.value = false
  if (!done) await refresh(t('auth.imageCaptchaInvalid'))
}

function cancel() {
  if (!sending.value) pendingMail.value?.cancel()
}

watch(pendingMail, (mail, _, onCleanup) => {
  if (!mail) return
  onCleanup(() => controller?.abort())
  void refresh()
}, { immediate: true })

onUnmounted(cancel)
</script>
