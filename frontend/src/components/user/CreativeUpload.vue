<template>
  <section class="card space-y-3 p-5">
    <h2 class="text-lg font-semibold">{{ t('mcp.uploadTitle') }}</h2>
    <p v-if="done" role="status">{{ t('mcp.uploadDone') }}</p>
    <template v-else-if="app">
      <p>{{ t('mcp.uploadHelp', { app }) }}</p>
      <input type="file" accept="image/png,image/jpeg,image/webp" :disabled="busy" @change="select" />
      <button class="btn btn-primary" :disabled="busy || !file" @click="upload">{{ t('mcp.upload') }}</button>
    </template>
    <p v-if="error" role="alert" class="text-red-600">{{ error }}</p>
  </section>
</template>
<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiClient } from '@/api/client'
const props = defineProps<{ id: string }>()
const { t } = useI18n()
const url = `/user/mcp/upload/${encodeURIComponent(props.id)}`
const file = ref<File>()
const busy = ref(false)
const app = ref('')
const done = ref(false)
const error = ref('')
onMounted(async () => {
  if (!/^up-[0-9a-f-]{36}$/.test(props.id)) { error.value = t('mcp.uploadError'); return }
  try { app.value = (await apiClient.get(url)).data.app } catch { error.value = t('mcp.uploadError') }
})
function select(e: Event) {
  const selected = (e.target as HTMLInputElement).files?.[0]
  file.value = selected && selected.size <= 10 * 1024 * 1024 ? selected : undefined
  error.value = selected && !file.value ? t('mcp.uploadError') : ''
}
async function upload() {
  if (!file.value) return
  busy.value = true
  try {
    await apiClient.post(url, file.value, { headers: { 'Content-Type': file.value.type } })
    done.value = true
    error.value = ''
  } catch { error.value = t('mcp.uploadError') } finally { busy.value = false }
}
</script>
