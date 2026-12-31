<template>
  <div v-if="links.length" class="flex flex-wrap gap-3">
    <a
      v-for="link in links"
      :key="link.label"
      :href="link.url"
      target="_blank"
      rel="noopener noreferrer"
      class="inline-flex items-center gap-1 text-[var(--tf-console-active-ink)] hover:underline"
    >
      {{ link.label }} <Icon name="externalLink" size="xs" />
    </a>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { CatalogApp } from '@/api/appCatalog'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{ app: CatalogApp; includeDownloadPage: boolean }>()
const { t } = useI18n()
const links = computed(() => [
  { url: props.app.official_url, label: t('admin.appCatalog.official') },
  { url: props.app.github_url, label: t('admin.appCatalog.github') },
  { url: props.includeDownloadPage ? props.app.download_page_url : '', label: t('admin.appCatalog.download') },
].filter(link => link.url))
</script>
