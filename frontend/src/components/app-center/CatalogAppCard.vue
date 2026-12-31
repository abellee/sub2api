<template>
  <article class="card flex min-w-0 flex-col overflow-hidden" data-testid="app-card">
    <div class="flex-1 space-y-4 p-5">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex min-w-0 flex-1 basis-44 items-center gap-3">
          <img
            v-if="logo"
            :src="logo"
            alt=""
            class="h-12 w-12 shrink-0 rounded-xl bg-white object-contain ring-1 ring-[var(--tf-console-line)]"
            :class="{ 'p-2': !app.icon_url?.trim() }"
            referrerpolicy="no-referrer"
          />
          <div v-else class="catalog-badge grid h-12 w-12 shrink-0 place-items-center rounded-xl text-lg font-semibold">
            {{ (app.name || '?').slice(0, 1).toUpperCase() }}
          </div>
          <div class="min-w-0 space-y-1.5 [overflow-wrap:anywhere]">
            <h3 class="text-base font-semibold">{{ app.name || t('appCenter.empty') }}</h3>
            <div v-if="app.category || (app.version && !app.downloads?.length)" class="flex flex-wrap items-center gap-2 text-xs">
              <span v-if="app.category" class="catalog-badge rounded-md px-2 py-0.5">{{ app.category }}</span>
              <span v-if="app.version && !app.downloads?.length" class="catalog-muted">{{ t('admin.appCatalog.version') }} {{ app.version }}</span>
            </div>
          </div>
        </div>
        <div class="ml-auto flex flex-wrap justify-end gap-2">
          <button type="button" class="btn btn-secondary btn-sm" data-testid="view-app-button" @click="$emit('details')">
            {{ t('admin.appCatalog.details') }}
          </button>
          <slot name="actions" />
        </div>
      </div>
      <div
        v-if="app.description"
        class="app-catalog-intro markdown-body catalog-muted line-clamp-4 [overflow-wrap:anywhere]"
        data-testid="app-intro-preview"
        v-html="renderCatalogMarkdown(app.description)"
      />
    </div>

    <slot name="monitor" />
    <div class="space-y-4 border-t border-[var(--tf-console-line)] p-5">
      <div class="catalog-muted flex flex-wrap items-center justify-between gap-3 text-xs">
        <span class="inline-flex items-center gap-1.5" data-testid="app-updated-at">
          <Icon name="clock" size="sm" />
          {{ t('admin.appCatalog.lastUpdated') }}
          <time v-if="app.updated_at" :datetime="app.updated_at">{{ formatDateTime(app.updated_at) }}</time>
          <span v-else>{{ t('common.notAvailable') }}</span>
        </span>
        <CatalogLinks :app="app" :include-download-page="!showDownloadAction" />
        <a
          v-if="!app.downloads?.length && showDownloadAction && downloadUrl"
          :href="downloadUrl"
          target="_blank"
          rel="noopener noreferrer"
          class="btn btn-primary btn-sm"
          data-testid="download-page-button"
        >
          {{ t('appCenter.openDownloadPage') }}
        </a>
      </div>
      <CatalogDownload v-if="app.downloads?.length" :app="app" />
    </div>
  </article>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { CatalogApp } from '@/api/appCatalog'
import Icon from '@/components/icons/Icon.vue'
import { catalogLogo } from './catalogPresets'
import { formatDateTime } from '@/utils/format'
import { renderCatalogMarkdown } from './catalogMarkdown'
import CatalogLinks from './CatalogLinks.vue'
import CatalogDownload from './CatalogDownload.vue'
import '@/styles/announcement-markdown.css'

const props = withDefaults(defineProps<{
  app: CatalogApp
  showDownloadAction?: boolean
}>(), {
  showDownloadAction: false,
})

defineEmits<{
  details: []
}>()

const { t } = useI18n()
const logo = computed(() => catalogLogo(props.app))
const downloadUrl = computed(() => props.app.download_page_url?.trim() || '')
</script>

<style scoped>
.catalog-badge {
  background: var(--tf-console-active-bg);
  color: var(--tf-console-active-ink);
}

.catalog-muted {
  color: var(--studio-muted, rgb(var(--tf-console-neutral-500)));
}

.app-catalog-intro {
  font-size: 14px;
}

.app-catalog-intro :deep(h1),
.app-catalog-intro :deep(h2),
.app-catalog-intro :deep(h3),
.app-catalog-intro :deep(h4) {
  @apply mb-1 mt-0 border-0 pb-0 text-sm font-semibold;
}

.app-catalog-intro :deep(p),
.app-catalog-intro :deep(ul),
.app-catalog-intro :deep(ol) {
  @apply mb-1;
}

.app-catalog-intro :deep(ul),
.app-catalog-intro :deep(ol) {
  @apply ml-4 space-y-0;
}

.app-catalog-intro :deep(li) {
  @apply pl-0;
}
</style>
