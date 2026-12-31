<template>
  <div v-if="file" class="flex flex-wrap items-stretch gap-3">
    <Select
      v-if="options.length > 1"
      class="min-w-0 flex-[2_1_11rem]"
      :model-value="file.slot"
      :options="options"
      :aria-label="t('admin.appCatalog.platform')"
      :searchable="false"
      @update:model-value="slot = String($event)"
    >
      <template #selected>
        <span class="block truncate font-medium" :title="file.label">{{ file.label }}</span>
        <span v-if="file.version" class="block truncate text-xs opacity-70" :title="file.version">{{ file.version }}</span>
      </template>
      <template #option="{ option, selected }">
        <span class="min-w-0 [overflow-wrap:anywhere]">
          {{ option.label }}
          <span class="block text-xs opacity-70">{{ option.version }}</span>
        </span>
        <Icon v-if="selected" name="check" size="sm" class="shrink-0" />
      </template>
    </Select>
    <div v-else class="min-w-0 flex-[2_1_11rem] self-center text-sm [overflow-wrap:anywhere]">
      {{ file.label }}
      <span v-if="file.version" class="block text-xs opacity-70">{{ file.version }}</span>
    </div>
    <a
      class="btn btn-primary grow whitespace-nowrap py-2"
      data-testid="installer-download"
      :href="buildApiUrl(`/app-catalog/${app.id}/download/${encodeURIComponent(file.slot)}`)"
    >
      <Icon name="download" size="md" />
      <span>
        {{ t('admin.appCatalog.downloadInstaller') }}
        <span class="block text-xs font-normal opacity-90">{{ (file.size / 1048576).toFixed(1) }} MiB</span>
      </span>
    </a>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { CatalogApp } from '@/api/appCatalog'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import { buildApiUrl } from '@/api/url'

const props = defineProps<{ app: CatalogApp }>()
const { t } = useI18n()
const slot = ref('')
const options = computed(() => (props.app.downloads ?? []).map(({ slot, label, version }) => ({
  value: slot, label, version,
})))
const file = computed(() => {
  const files = props.app.downloads ?? []
  const platform = /Win/i.test(navigator.platform) ? 'Windows x64' : /Mac/i.test(navigator.platform) ? 'macOS' : 'Linux x64'
  return files.find(item => item.slot === slot.value) ?? files.find(item => item.label.startsWith(platform)) ?? files[0]
})
</script>
