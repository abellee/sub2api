<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { mediaLibraryAPI } from '@/api/mediaLibrary'

const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const url = ref('')
const secret = ref('')
const savedURL = ref('')
const reuse = computed(() => !!savedURL.value && url.value.trim() === savedURL.value)
const pending = ref<'load' | 'save' | 'test' | 'delete' | ''>('load')
const unavailable = ref(false)
const feedback = ref('')
const failed = ref(false)
const confirming = ref(false)
const locked = computed(() => !!pending.value || unavailable.value || confirming.value)
const stages = [
  ['task.submit_unknown', 'submitting', 'unknown'],
  ['task.accepted', 'processing', 'accepted'],
  ['task.succeeded', 'succeeded', 'succeeded'],
  ['task.failed', 'failed', 'failed']
]

function reportError(error: unknown) {
  const e = error as { status?: number; message?: string }
  failed.value = true
  feedback.value = e.status === 404 ? t('mediaLibrary.callback.unavailable')
    : e.status === 400 && e.message ? e.message
    : e.status === 429 ? t('mediaLibrary.callback.throttled')
    : pending.value === 'test' ? t('mediaLibrary.callback.unreachable') : t('mediaLibrary.callback.error')
}

onMounted(async () => {
  try {
    const settings = await mediaLibraryAPI.callback()
    if (typeof settings.url !== 'string') throw Object.assign(new Error(), { status: 404 })
    savedURL.value = url.value = settings.url
  } catch (error) {
    unavailable.value = true
    reportError(error)
  } finally {
    pending.value = ''
  }
})

async function submit(action: 'test' | 'save' | 'delete') {
  if (pending.value || unavailable.value) return
  const settings = { url: url.value.trim(), secret: secret.value || undefined }
  feedback.value = ''
  failed.value = false
  if (action !== 'delete') {
    const size = new TextEncoder().encode(secret.value).length
    if (!/^https:\/\/[^/]/i.test(settings.url) || ((!reuse.value || secret.value) && (size < 16 || size > 256 || !secret.value.trim()))) {
      failed.value = true
      feedback.value = t('mediaLibrary.callback.invalid')
      return
    }
  }
  pending.value = action
  try {
    if (action === 'test') {
      const { http_status: code } = await mediaLibraryAPI.testCallback(settings)
      failed.value = code < 200 || code >= 300
      feedback.value = t(failed.value ? 'mediaLibrary.callback.rejected' : 'mediaLibrary.callback.reached', { code })
      return
    }
    if (action === 'delete') {
      await mediaLibraryAPI.deleteCallback()
      savedURL.value = ''
    } else {
      savedURL.value = (await mediaLibraryAPI.saveCallback(settings)).url
    }
    url.value = savedURL.value
    secret.value = ''
    feedback.value = t(action === 'delete' ? 'mediaLibrary.callback.disabled' : 'mediaLibrary.callback.saved')
  } catch (error) {
    reportError(error)
  } finally {
    pending.value = ''
    confirming.value = false
  }
}
</script>

<template>
  <BaseDialog show :title="t('mediaLibrary.callback.title')" :show-close-button="!pending" :close-on-escape="!pending" @close="emit('close')">
    <div class="space-y-4 text-sm text-gray-600 dark:text-dark-300">
      <div class="space-y-2">
        <p>{{ t('mediaLibrary.callback.intro') }}</p>
        <dl class="flex flex-wrap items-center gap-x-5 gap-y-2 text-xs">
          <div class="flex items-center gap-2">
            <dt>{{ t('mediaLibrary.callback.method') }}</dt>
            <dd class="rounded bg-emerald-50 px-2 py-1 font-mono font-semibold text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300">POST</dd>
          </div>
          <div class="flex items-center gap-2">
            <dt>Content-Type</dt>
            <dd class="font-mono text-gray-900 dark:text-white">application/json</dd>
          </div>
        </dl>
      </div>
      <p v-if="pending === 'load'" role="status">{{ t('common.loading') }}</p>
      <fieldset v-else :disabled="!!pending || confirming" class="space-y-4" @input="!unavailable && (feedback = '')">
        <label class="block">
          <span class="mb-1.5 block font-medium text-gray-900 dark:text-white">{{ t('mediaLibrary.callback.url') }}</span>
          <input v-model="url" type="url" autocomplete="off" spellcheck="false" class="input w-full" maxlength="2048" placeholder="https://example.com/webhook" />
        </label>
        <label class="block">
          <span class="mb-1.5 block font-medium text-gray-900 dark:text-white">{{ t('mediaLibrary.callback.secret') }}</span>
          <input v-model="secret" type="password" autocomplete="new-password" class="input w-full" maxlength="256" :placeholder="t(reuse ? 'mediaLibrary.callback.reuse' : 'mediaLibrary.callback.secretHint')" />
        </label>
      </fieldset>
      <details class="rounded-xl bg-gray-50 p-3 text-xs leading-5 dark:bg-dark-800">
        <summary class="cursor-pointer font-medium text-gray-800 dark:text-dark-100">{{ t('mediaLibrary.callback.guide') }}</summary>
        <p class="my-2">{{ t('mediaLibrary.callback.fields') }}</p>
        <table class="w-full text-left">
          <thead><tr><th>event</th><th>status</th><th>{{ t('mediaLibrary.callback.stage') }}</th></tr></thead>
          <tbody>
            <tr v-for="[event, status, label] in stages" :key="event">
              <td>{{ event }}</td><td>{{ status }}</td><td>{{ t('mediaLibrary.callback.' + label) }}</td>
            </tr>
          </tbody>
        </table>
        <p class="mt-3">{{ t('mediaLibrary.callback.verify') }}</p>
        <code class="mt-1 block break-words">X-TokenFree-Signature = sha256=hex(HMAC-SHA256(secret, timestamp + "." + rawBody))</code>
        <p class="mt-2">{{ t('mediaLibrary.callback.ack') }}</p>
      </details>
      <p class="text-xs">{{ t('mediaLibrary.callback.testHint') }}</p>
      <p v-if="feedback" :role="failed ? 'alert' : 'status'" :class="failed ? 'text-red-600 dark:text-red-400' : 'text-emerald-700 dark:text-emerald-400'">{{ feedback }}</p>
      <p v-if="confirming" role="alert">{{ t('mediaLibrary.callback.confirm') }}</p>
    </div>
    <template #footer>
      <div class="flex w-full flex-wrap items-center justify-end gap-2">
        <template v-if="confirming">
          <button class="btn btn-secondary" :disabled="!!pending" @click="confirming = false">{{ t('common.cancel') }}</button>
          <button class="btn bg-red-600 text-white" :disabled="!!pending" @click="submit('delete')">{{ t('mediaLibrary.callback.disable') }}</button>
        </template>
        <template v-else>
          <button v-if="savedURL" class="mr-auto text-sm text-red-600 dark:text-red-400" :disabled="locked" @click="confirming = true; feedback = ''">{{ t('mediaLibrary.callback.disable') }}</button>
          <button class="btn btn-secondary" :disabled="locked" @click="submit('test')">
            <Icon v-if="pending === 'test'" name="refresh" size="sm" class="animate-spin" />{{ t('mediaLibrary.callback.test') }}
          </button>
          <button class="btn btn-primary" :disabled="locked" @click="submit('save')">{{ t('common.save') }}</button>
        </template>
      </div>
    </template>
  </BaseDialog>
</template>
