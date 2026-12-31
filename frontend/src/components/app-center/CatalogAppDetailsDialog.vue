<template>
  <BaseDialog
    :show="Boolean(app)"
    :title="detailTitle"
    width="wide"
    data-testid="app-detail-dialog"
    @close="$emit('close')"
  >
    <div v-if="app" class="space-y-5" data-testid="app-detail-body">
      <div class="flex items-center gap-4">
        <button
          v-if="detailLogo"
          type="button"
          class="h-16 w-16 shrink-0 cursor-zoom-in overflow-hidden rounded-xl bg-white ring-1 ring-[var(--tf-console-line)]"
          :class="{ 'p-2.5': !app.icon_url?.trim() }"
          data-testid="detail-logo"
          @click="openLightbox(detailGallery, 0)"
        >
          <img
            :src="detailLogo"
            :alt="t('admin.appCatalog.logo')"
            class="h-full w-full object-contain"
            referrerpolicy="no-referrer"
          />
        </button>
        <div class="min-w-0 space-y-2 [overflow-wrap:anywhere]">
          <div class="flex flex-wrap gap-x-4 gap-y-1 text-xs text-gray-500 dark:text-gray-400">
            <span v-if="app.version && !app.downloads?.length">{{ t('admin.appCatalog.version') }} {{ app.version }}</span>
            <span>
              {{ t('admin.appCatalog.lastUpdated') }}
              {{ app.updated_at ? formatDateTime(app.updated_at) : t('common.notAvailable') }}
            </span>
          </div>
          <CatalogLinks :app="app" :include-download-page="!showDownloadAction" class="text-sm" />
        </div>
      </div>

      <CatalogDownload v-if="app.downloads?.length" :app="app" />

      <div v-if="detailScreenshots.length" class="flex gap-2 overflow-x-auto">
        <button
          v-for="(shot, index) in detailScreenshots"
          :key="shot"
          type="button"
          class="block h-24 w-40 flex-shrink-0 cursor-zoom-in overflow-hidden rounded-md bg-gray-100 dark:bg-dark-800"
          data-testid="app-screenshot-thumb"
          @click="openLightbox(detailGallery, detailScreenshotOffset + index)"
        >
          <img :src="shot" alt="" class="h-full w-full object-cover" referrerpolicy="no-referrer" />
        </button>
      </div>

      <div
        v-if="app.description"
        class="markdown-body break-words text-sm"
        data-testid="app-detail-intro"
        v-html="renderCatalogMarkdown(app.description)"
      />

      <section v-if="app.changelog">
        <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
          {{ t('admin.appCatalog.changelog') }}
        </h4>
        <div
          class="markdown-body mt-2 max-h-[min(32vh,20rem)] overflow-auto break-words text-sm"
          data-testid="changelog-dialog-body"
          v-html="renderCatalogMarkdown(app.changelog)"
        />
      </section>
    </div>
    <template #footer>
      <button type="button" class="btn btn-secondary" @click="$emit('close')">
        {{ t('common.close') }}
      </button>
      <a
        v-if="!app?.downloads?.length && showDownloadAction && downloadUrl"
        :href="downloadUrl"
        target="_blank"
        rel="noopener noreferrer"
        class="btn btn-primary"
        data-testid="download-page-button"
      >
        {{ t('appCenter.openDownloadPage') }}
      </a>
      <button
        v-if="showEdit"
        type="button"
        class="btn btn-primary"
        data-testid="detail-edit-button"
        @click="$emit('edit')"
      >
        {{ t('admin.appCatalog.edit') }}
      </button>
    </template>
  </BaseDialog>

  <Teleport to="body">
    <Transition name="fade">
      <div
        v-if="lightbox"
        class="fixed inset-0 z-[100] flex items-center justify-center bg-black/80 p-4"
        data-testid="screenshot-lightbox"
        role="dialog"
        aria-modal="true"
        @click.self="closeLightbox"
      >
        <button
          type="button"
          class="absolute right-4 top-4 rounded-full bg-black/50 p-2 text-white transition-colors hover:bg-black/70"
          :aria-label="t('common.close')"
          @click="closeLightbox"
        >
          <Icon name="x" size="lg" :stroke-width="2" />
        </button>
        <button
          v-if="lightbox.shots.length > 1"
          type="button"
          class="absolute left-4 top-1/2 -translate-y-1/2 rounded-full bg-black/50 p-2 text-white transition-colors hover:bg-black/70"
          :aria-label="t('admin.appCatalog.screenshotPrev')"
          data-testid="lightbox-prev"
          @click="lightboxPrev"
        >
          <Icon name="chevronLeft" size="lg" :stroke-width="2" />
        </button>
        <img
          :src="lightbox.shots[lightbox.index]"
          :alt="t('admin.appCatalog.screenshotLightboxAlt')"
          class="max-h-[90vh] max-w-[90vw] rounded-lg object-contain shadow-2xl"
          :class="{ 'bg-white p-4': detailLogo && lightbox.index === 0 }"
          data-testid="lightbox-image"
          referrerpolicy="no-referrer"
        />
        <button
          v-if="lightbox.shots.length > 1"
          type="button"
          class="absolute right-4 top-1/2 -translate-y-1/2 rounded-full bg-black/50 p-2 text-white transition-colors hover:bg-black/70"
          :aria-label="t('admin.appCatalog.screenshotNext')"
          data-testid="lightbox-next"
          @click="lightboxNext"
        >
          <Icon name="chevronRight" size="lg" :stroke-width="2" />
        </button>
        <p
          v-if="lightbox.shots.length > 1"
          class="absolute bottom-4 rounded-full bg-black/50 px-3 py-1 text-xs text-white"
        >
          {{ lightbox.index + 1 }} / {{ lightbox.shots.length }}
        </p>
      </div>
    </Transition>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { CatalogApp } from '@/api/appCatalog'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { formatDateTime } from '@/utils/format'
import { renderCatalogMarkdown } from './catalogMarkdown'
import { catalogLogo } from './catalogPresets'
import CatalogLinks from './CatalogLinks.vue'
import CatalogDownload from './CatalogDownload.vue'
import '@/styles/announcement-markdown.css'

const props = withDefaults(defineProps<{
  app: CatalogApp | null
  showEdit?: boolean
  showDownloadAction?: boolean
}>(), {
  showEdit: false,
  showDownloadAction: false,
})

defineEmits<{
  close: []
  edit: []
}>()

const { t } = useI18n()
const lightbox = ref<{ shots: string[]; index: number } | null>(null)
const downloadUrl = computed(() => props.app?.download_page_url?.trim() || '')

const detailTitle = computed(() => {
  const current = props.app
  if (!current) return t('admin.appCatalog.details')
  return current.name || t('admin.appCatalog.details')
})

const detailLogo = computed(() => props.app && catalogLogo(props.app))
const detailScreenshots = computed(() => {
  const shots = props.app?.screenshots?.map(shot => shot.trim()).filter(shot => shot && shot !== detailLogo.value)
  return [...new Set(shots)]
})
const detailGallery = computed(() => detailLogo.value ? [detailLogo.value, ...detailScreenshots.value] : detailScreenshots.value)
const detailScreenshotOffset = computed(() => (detailLogo.value ? 1 : 0))

function openLightbox(shots: string[], index: number): void {
  lightbox.value = { shots: [...shots], index }
}

function closeLightbox(): void {
  lightbox.value = null
}

function lightboxPrev(): void {
  const current = lightbox.value
  if (!current?.shots.length) return
  current.index = (current.index + current.shots.length - 1) % current.shots.length
}

function lightboxNext(): void {
  const current = lightbox.value
  if (!current?.shots.length) return
  current.index = (current.index + 1) % current.shots.length
}

function onLightboxKey(event: KeyboardEvent): void {
  if (!lightbox.value) return
  if (event.key === 'Escape') {
    closeLightbox()
    return
  }
  if (event.key === 'ArrowLeft') {
    lightboxPrev()
    return
  }
  if (event.key === 'ArrowRight') {
    lightboxNext()
  }
}

watch(lightbox, (value) => {
  if (value) {
    document.body.style.overflow = 'hidden'
    window.addEventListener('keydown', onLightboxKey)
    return
  }
  document.body.style.overflow = ''
  window.removeEventListener('keydown', onLightboxKey)
})

watch(() => props.app, (value) => {
  if (!value) closeLightbox()
})

onUnmounted(() => {
  window.removeEventListener('keydown', onLightboxKey)
  document.body.style.overflow = ''
})
</script>

<style scoped>
.fade-enter-active,
.fade-leave-active {
  transition: opacity 0.15s ease;
}

.fade-enter-from,
.fade-leave-to {
  opacity: 0;
}
</style>
