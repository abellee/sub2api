<template>
  <div v-if="file" class="flex min-w-0 flex-wrap items-center gap-2">
    <select v-if="app.downloads && app.downloads.length > 1" class="input max-w-full truncate text-sm sm:max-w-64"
      :aria-label="t('admin.appCatalog.platform')" :value="file.slot"
      @change="slot = ($event.target as HTMLSelectElement).value">
      <option v-for="item in app.downloads" :key="item.slot" :value="item.slot">{{ item.label }} · {{ item.version }}</option>
    </select>
    <span v-else class="break-all text-xs text-gray-500">{{ file.label }}</span>
    <a class="btn btn-primary btn-sm" data-testid="installer-download"
      :href="buildApiUrl(`/app-catalog/${app.id}/download/${encodeURIComponent(file.slot)}`)">
      {{ t('admin.appCatalog.downloadInstaller') }} · {{ (file.size / 1048576).toFixed(1) }} MiB
    </a>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { CatalogApp } from '@/api/appCatalog'
import { buildApiUrl } from '@/api/url'

const props = defineProps<{ app: CatalogApp }>()
const { t } = useI18n()
const slot = ref('')
const file = computed(() => {
  const files = props.app.downloads ?? []
  const platform = /Win/i.test(navigator.platform) ? 'Windows x64' : /Mac/i.test(navigator.platform) ? 'macOS' : 'Linux x64'
  return files.find(item => item.slot === slot.value) ?? files.find(item => item.label.startsWith(platform)) ?? files[0]
})
</script>
