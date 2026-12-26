<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import type { MediaFile } from '@/api/mediaLibrary'

const props = defineProps<{ file: MediaFile; now: number; disabled: boolean; paused?: boolean }>()
defineEmits<{ preview: []; delete: [] }>()
const { t } = useI18n()
const root = ref<HTMLElement>()
const previewVideo = ref<HTMLVideoElement>()
function stopPreview() {
  const player = previewVideo.value
  if (!player?.hasAttribute('src')) return
  player.pause(); player.removeAttribute('src'); player.load()
}
watch(() => props.paused, paused => { if (paused) stopPreview() })
onBeforeUnmount(stopPreview)
const near = ref(false)
const failed = ref(false)
let observer: IntersectionObserver | undefined
const video = computed(() => props.file.content_type.startsWith('video/'))
const remaining = computed(() => props.file.expires_at ? Math.max(0, Math.ceil((Date.parse(props.file.expires_at) - props.now) / 1000)) : null)
const countdown = computed(() => {
  if (props.file.remote) return t('mediaLibrary.upstreamExpiry')
  const seconds = remaining.value
  if (seconds === null) return t('mediaLibrary.noExpiry')
  if (!seconds) return t('mediaLibrary.expired')
  const days = Math.floor(seconds / 86400)
  const time = [Math.floor(seconds % 86400 / 3600), Math.floor(seconds % 3600 / 60), seconds % 60].map(v => String(v).padStart(2, '0')).join(':')
  return t('mediaLibrary.remaining', { time: days ? `${t('mediaLibrary.days', { count: days })} ${time}` : time })
})
const previewURL = computed(() => video.value ? `${props.file.download_url}#t=0.1` : props.file.download_url)
onMounted(() => {
  observer = new IntersectionObserver(entries => { if (entries.some(entry => entry.isIntersecting)) { near.value = true; observer?.disconnect() } }, { rootMargin: '200px' })
  if (root.value) observer.observe(root.value)
})
onUnmounted(() => observer?.disconnect())
</script>

<template>
  <article ref="root" class="media-card" :data-media-id="file.id">
    <button class="card-preview" :disabled="disabled" :aria-label="t('mediaLibrary.openPreview', { name: file.model || t(video ? 'mediaLibrary.video' : 'mediaLibrary.image') })" @click="$emit('preview')">
      <div v-if="paused" class="card-placeholder" />
      <div v-else-if="failed" class="card-fallback"><Icon name="exclamationCircle" size="sm" :title="t('mediaLibrary.previewError')" /></div>
      <video v-else-if="video" ref="previewVideo" :src="near ? previewURL : undefined" muted playsinline preload="metadata" @error="failed = true" />
      <img v-else :src="file.download_url" :alt="file.model || t('mediaLibrary.image')" loading="lazy" decoding="async" referrerpolicy="no-referrer" @error="failed = true" />
      <span v-if="video && !failed" class="card-play"><Icon name="play" size="lg" /></span>
    </button>
    <div class="card-info">
      <div class="card-actions">
        <a class="card-download" :href="disabled ? undefined : file.download_url" download :aria-label="t('mediaLibrary.download')" :aria-disabled="disabled || undefined" :tabindex="disabled ? -1 : undefined" referrerpolicy="no-referrer" @click.stop>
          <Icon name="download" size="sm" />{{ t('mediaLibrary.save') }}
        </a>
        <button class="card-delete" :disabled="disabled" :aria-label="t('mediaLibrary.deleteTitle')" @click="$emit('delete')"><Icon name="trash" size="sm" /></button>
      </div>
      <span class="card-countdown" :class="{ urgent: remaining !== null && remaining < 3600 }" :title="file.expires_at ? new Date(file.expires_at).toLocaleString() : ''">{{ countdown }}</span>
    </div>
  </article>
</template>

<style scoped>
.media-card, .card-actions, .card-download { display: flex; align-items: center; gap: 8px; }
.card-preview { flex: none; position: relative; width: 50px; height: 50px; background: var(--track); border-radius: 8px; overflow: hidden; }
.card-preview img, .card-preview video { width: 100%; height: 100%; object-fit: cover; pointer-events: none; }
.card-play, .card-fallback { position: absolute; inset: 0; display: grid; place-items: center; }
.card-play { background: #111b2e55; color: white; }
.card-info { min-width: 0; }
.card-download { gap: 5px; padding: 5px 9px; background: var(--action-bg); color: var(--action); border-radius: 7px; font-size: 12px; font-weight: 600; }
.card-download:hover { background: #2563eb; color: #fff; }
.card-delete { padding: 6px; color: var(--muted); border-radius: 7px; }
.card-delete:hover { color: #dc3545; background: #fff0f1; }
.card-download[aria-disabled=true], .card-delete:disabled { opacity: .4; cursor: not-allowed; }
.card-countdown { display: block; margin-top: 4px; font-size: 11px; font-variant-numeric: tabular-nums; color: var(--muted); }
.card-countdown.urgent { color: #c56b1c; }
</style>
