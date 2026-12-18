<template>
  <div class="space-y-4 text-sm">
    <p v-if="!account.configured" class="text-amber-600">{{ t('admin.r2.setup') }}</p>
    <template v-else>
      <p class="text-gray-500 dark:text-gray-400">{{ t('admin.r2.direct') }}</p>
      <p v-if="retention" class="text-amber-700 dark:text-amber-400">{{ t('admin.r2.deleteAfter', { minutes: retention }) }}</p>
      <input class="input w-full" type="file" :disabled="active" @change="select" />
      <div v-if="active || link" class="flex items-center gap-3" aria-live="polite">
        <progress class="h-2 w-full accent-primary-500" :value="progress" max="100" />
        <span class="tabular-nums">{{ progress }}%</span>
      </div>
      <p v-if="error" role="alert" class="text-red-500">{{ error }}</p>
      <div v-if="link" class="space-y-2 rounded-lg bg-primary-50 p-3 dark:bg-primary-500/10">
        <p>{{ t(account.endpoint ? 'admin.r2.link' : 'admin.r2.privateLink') }}</p>
        <a :href="link" target="_blank" rel="noreferrer" class="block max-h-32 overflow-y-auto break-all text-primary-600 underline dark:text-primary-400">{{ link }}</a>
        <button class="btn btn-secondary btn-sm" @click="copy">{{ t(copied ? 'admin.r2.copied' : 'admin.r2.copy') }}</button>
      </div>
      <button v-if="active" class="btn btn-secondary" @click="controller?.abort()">{{ t('common.cancel') }}</button>
      <button v-else-if="!link" class="btn btn-primary" :disabled="!file || !!error" @click="start">{{ t('admin.r2.start') }}</button>
    </template>
  </div>
</template>
<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { uploadR2, type R2Account, type R2Bucket } from '@/api/admin/r2Buckets'
const props = defineProps<{account: R2Account; bucket: R2Bucket; free: number | null; retention: number}>()
const emit = defineEmits<{ done: []; active: [boolean] }>()
const { t, te } = useI18n()
const active = ref(false)
const progress = ref(0)
const file = ref<File>()
const link = ref('')
const error = ref('')
const copied = ref(false)
let controller: AbortController | undefined
function select(event: Event) {
  file.value = (event.target as HTMLInputElement).files?.[0]
  link.value = ''
  copied.value = false
  error.value = file.value && (!file.value.size || props.free === null || file.value.size > props.free) ? t('admin.r2.R2_SPACE') : ''
}
async function start() {
  if (!file.value) return
  active.value = true
  emit('active', true)
  progress.value = 0
  controller = new AbortController()
  try {
    link.value = await uploadR2(props.account, props.bucket, file.value, n => { progress.value = n }, controller.signal)
    emit('done')
  } catch (e) {
    const key = 'admin.r2.' + (e as {reason?: string})?.reason
    if (!controller.signal.aborted) error.value = t(te(key) ? key : 'admin.r2.R2_TRANSFER')
  } finally {
    active.value = false
    emit('active', false)
  }
}
async function copy() {
  try {
    await navigator.clipboard.writeText(link.value)
    copied.value = true
  } catch { error.value = t('admin.r2.copyManually') }
}
onBeforeUnmount(() => controller?.abort())
</script>
