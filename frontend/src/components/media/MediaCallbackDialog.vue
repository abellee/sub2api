<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { mediaLibraryAPI } from '@/api/mediaLibrary'
import { useClipboard } from '@/composables/useClipboard'
import '@/styles/key-dialog.css'

const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const { copyToClipboard, copied } = useClipboard()
const { copyToClipboard: copySecret } = useClipboard()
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

const signature = 'X-TokenFree-Signature = sha256=hex(HMAC-SHA256(secret, timestamp + "." + rawBody))'

function generateSecret() {
  const bytes = crypto.getRandomValues(new Uint8Array(32))
  secret.value = Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('')
  if (!unavailable.value) feedback.value = ''
}

function copyPrompt() {
  const prompt = [
    t('mediaLibrary.callback.prompt.task'),
    t('mediaLibrary.callback.prompt.auth'),
    signature,
    t('mediaLibrary.callback.fields'),
    ...stages.map(([event, status, label]) => `- event=${event}, status=${status} (${t('mediaLibrary.callback.' + label)})`),
    t('mediaLibrary.callback.prompt.test'),
    t('mediaLibrary.callback.prompt.delivery'),
    t('mediaLibrary.callback.prompt.finish')
  ].join('\n')
  return copyToClipboard(prompt, t('mediaLibrary.callback.promptCopied'))
}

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
    <div class="key-dialog callback-dialog space-y-4">
      <div class="space-y-2">
        <p>{{ t('mediaLibrary.callback.intro') }}</p>
        <dl class="flex flex-wrap items-center gap-x-5 gap-y-2 text-xs">
          <div class="flex items-center gap-2">
            <dt>{{ t('mediaLibrary.callback.method') }}</dt>
            <dd class="callback-method rounded-md px-2 py-1 font-mono font-semibold">POST</dd>
          </div>
          <div class="flex items-center gap-2">
            <dt>Content-Type</dt>
            <dd class="font-mono">application/json</dd>
          </div>
        </dl>
      </div>
      <p v-if="pending === 'load'" role="status">{{ t('common.loading') }}</p>
      <fieldset v-else :disabled="!!pending || confirming" class="min-w-0 space-y-4" @input="!unavailable && (feedback = '')">
        <label class="block">
          <span class="mb-1.5 block font-medium">{{ t('mediaLibrary.callback.url') }}</span>
          <input v-model="url" type="url" autocomplete="off" spellcheck="false" maxlength="2048" placeholder="https://example.com/webhook" />
        </label>
        <div>
          <label for="callback-secret" class="mb-1.5 block font-medium">{{ t('mediaLibrary.callback.secret') }}</label>
          <div class="flex items-stretch gap-2">
            <div class="relative min-w-0 flex-1">
              <input id="callback-secret" v-model="secret" type="password" autocomplete="new-password" maxlength="256" :placeholder="t(reuse ? 'mediaLibrary.callback.reuse' : 'mediaLibrary.callback.secretHint')" />
              <button v-if="secret" type="button" class="secret-copy" :aria-label="t('mediaLibrary.callback.copySecret')" :title="t('mediaLibrary.callback.copySecret')" @click="copySecret(secret, t('mediaLibrary.callback.secretCopied'))">
                <Icon name="copy" size="sm" />
              </button>
            </div>
            <button type="button" class="secret-generate" @click="generateSecret">
              <Icon name="refresh" size="sm" />{{ t('mediaLibrary.callback.generate') }}
            </button>
          </div>
          <p v-if="secret" class="mt-1.5 text-xs">{{ t('mediaLibrary.callback.secretReminder') }}</p>
        </div>
      </fieldset>
      <div class="callback-guide">
        <details>
          <summary>
            <Icon name="chevronRight" size="sm" />
            {{ t('mediaLibrary.callback.guide') }}
          </summary>
          <div class="callback-instructions space-y-3">
            <p>{{ t('mediaLibrary.callback.fields') }}</p>
            <table class="w-full text-left">
              <thead><tr><th>event</th><th>status</th><th>{{ t('mediaLibrary.callback.stage') }}</th></tr></thead>
              <tbody>
                <tr v-for="[event, status, label] in stages" :key="event">
                  <td>{{ event }}</td><td>{{ status }}</td><td>{{ t('mediaLibrary.callback.' + label) }}</td>
                </tr>
              </tbody>
            </table>
            <p>{{ t('mediaLibrary.callback.verify') }}</p>
            <code>{{ signature }}</code>
            <p>{{ t('mediaLibrary.callback.ack') }}</p>
          </div>
        </details>
        <button type="button" class="callback-copy" :title="t('mediaLibrary.callback.copyHint')" @click="copyPrompt">
          <Icon :name="copied ? 'check' : 'copy'" size="sm" />
          {{ t(copied ? 'common.copied' : 'mediaLibrary.callback.copyPrompt') }}
        </button>
      </div>
      <p class="text-xs">{{ t('mediaLibrary.callback.testHint') }}</p>
      <p v-if="feedback" :role="failed ? 'alert' : 'status'" :class="failed ? 'text-red-600 dark:text-red-400' : 'text-emerald-700 dark:text-emerald-400'">{{ feedback }}</p>
      <p v-if="confirming" role="alert">{{ t('mediaLibrary.callback.confirm') }}</p>
    </div>
    <template #footer>
      <div class="key-dialog-actions w-full flex-wrap items-center">
        <template v-if="confirming">
          <button class="key-dialog-button key-dialog-cancel gap-2" :disabled="!!pending" @click="confirming = false">{{ t('common.cancel') }}</button>
          <button class="key-dialog-button key-dialog-danger" :disabled="!!pending" @click="submit('delete')">{{ t('mediaLibrary.callback.disable') }}</button>
        </template>
        <template v-else>
          <button v-if="savedURL" class="mr-auto text-[13px] text-red-600 dark:text-red-400" :disabled="locked" @click="confirming = true; feedback = ''">{{ t('mediaLibrary.callback.disable') }}</button>
          <button class="key-dialog-button key-dialog-cancel gap-2" :disabled="locked" @click="submit('test')">
            <Icon v-if="pending === 'test'" name="refresh" size="sm" class="animate-spin" />{{ t('mediaLibrary.callback.test') }}
          </button>
          <button class="key-dialog-button key-dialog-primary" :disabled="locked" @click="submit('save')">{{ t('common.save') }}</button>
        </template>
      </div>
    </template>
  </BaseDialog>
</template>

<style scoped>
.callback-dialog { color: var(--key-form-muted); font-size: 13px; line-height: 1.6; }
.callback-dialog :is(label, dd, summary, th, code) { color: var(--key-form-ink); }
.callback-dialog input {
  display: block;
  width: 100%;
  padding: 10px 12px;
  color: var(--key-form-ink);
  background: var(--key-form-field);
  border: 1px solid var(--key-form-line);
  border-radius: 10px;
}
.callback-dialog input::placeholder { color: var(--key-form-muted); }
.callback-dialog input:focus { outline: none; border-color: #536eff; box-shadow: 0 0 0 3px var(--key-form-haze); }
.callback-guide {
  position: relative;
  border: 1px solid var(--key-form-line);
  border-radius: 12px;
  background: var(--key-form-field);
}
.callback-guide summary {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 12px 126px 12px 12px;
  min-height: 48px;
  font-weight: 500;
  cursor: pointer;
}
.callback-guide summary::-webkit-details-marker { display: none; }
.callback-guide summary svg { flex-shrink: 0; }
.callback-guide details[open] summary svg { transform: rotate(90deg); }
.callback-dialog .callback-method, .callback-copy, .secret-generate {
  color: var(--tf-console-active-ink, #536eff);
  background: var(--key-form-haze);
}
.callback-copy {
  position: absolute;
  top: 8px;
  right: 8px;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 10px;
  font-size: 12px;
  font-weight: 500;
  border-radius: 8px;
}
#callback-secret:not(:placeholder-shown) { padding-right: 40px; }
.secret-copy { position: absolute; inset: 4px 4px 4px auto; display: grid; place-items: center; width: 32px; border-radius: 7px; }
.secret-copy:hover { color: var(--tf-console-active-ink); background: var(--key-form-haze); }
.secret-generate { display: inline-flex; align-items: center; gap: 6px; padding: 0 12px; border-radius: 10px; font-weight: 500; }
.callback-copy:hover, .secret-generate:hover { box-shadow: inset 0 0 0 1px currentColor; }
.callback-instructions { padding: 12px 14px; border-top: 1px solid var(--key-form-line); font-size: 12px; overflow-wrap: anywhere; }
.callback-instructions :is(th, td) { padding: 4px 4px 4px 0; }
.callback-instructions code { display: block; padding: 10px; border-radius: 8px; background: var(--key-form-surface); }
</style>
