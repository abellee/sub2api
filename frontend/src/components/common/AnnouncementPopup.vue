<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { useAnnouncementStore } from '@/stores/announcements'
import { formatDateTimeToMinute } from '@/utils/format'
import type { Announcement, UserAnnouncement } from '@/types'
import BaseDialog from './BaseDialog.vue'
import AnnouncementReactions from './AnnouncementReactions.vue'
import AnnouncementContent from './AnnouncementContent.vue'
import '@/styles/key-dialog.css'
import '@/styles/announcement-theme.css'

type PreviewAnnouncement = Pick<Announcement, 'title' | 'icon' | 'content' | 'created_at'> & { id?: number }

const props = defineProps<{
  announcement?: PreviewAnnouncement | null
  preview?: boolean
}>()
const emit = defineEmits<{ close: [] }>()

const { t } = useI18n()
const app = useAppStore()
const store = useAnnouncementStore()
const selected = computed(() => props.preview ? null : store.detail ?? store.currentPopup)
const loaded = ref<UserAnnouncement | null>(null)
const displayed = computed(() => props.preview ? props.announcement : loaded.value ?? selected.value)
const failed = ref(false)
const retry = ref(0)
const confirming = ref(false)
const ready = computed(() => props.preview || !!loaded.value)
const automatic = computed(() => !props.preview && !store.detail)
const needsRead = computed(() => ready.value && selected.value && !selected.value.read_at)

// 切换或关闭公告时，忽略上一条尚未返回的正文。
watch([selected, retry], async ([item], _, onCleanup) => {
  loaded.value = null
  failed.value = false
  if (!item) return
  let active = true
  onCleanup(() => { active = false })
  try {
    const result = await store.loadDetail(item.id)
    if (active) loaded.value = result
  } catch {
    if (active) failed.value = true
  }
}, { immediate: true })

function close() {
  if (props.preview) emit('close')
  else if (store.detail) store.closeDetail()
  else void store.dismissPopup(!!needsRead.value)
}

async function confirmRead() {
  const item = store.detail
  if (!item || !needsRead.value) {
    close()
    return
  }
  confirming.value = true
  const marked = await store.markAsRead(item.id)
  confirming.value = false
  if (store.detail !== item) return
  if (!marked) {
    app.showError(t('common.unknownError'))
    return
  }
  app.showSuccess(t('announcements.markedAsRead'))
  close()
}
</script>

<template>
  <BaseDialog
    :show="!!displayed"
    :title="displayed?.title ?? ''"
    width="extra-wide"
    :z-index="120"
    :show-close-button="!automatic || failed"
    :close-on-escape="!automatic || failed"
    :close-on-click-outside="!automatic"
    @close="close"
  >
    <template #title>
      <span v-if="displayed" class="announcement-heading">
        <span v-if="displayed.icon" class="mr-2">{{ displayed.icon }}</span>{{ displayed.title }}
      </span>
      <time v-if="displayed" class="announcement-published" :datetime="displayed.created_at">
        {{ formatDateTimeToMinute(displayed.created_at) }}
      </time>
    </template>

    <article v-if="displayed" class="key-dialog announcement-article" :aria-busy="!failed && !ready">
      <div v-if="failed" role="alert" class="announcement-state">
        {{ t('announcements.detailLoadFailed') }}
        <button type="button" class="key-dialog-button key-dialog-cancel" @click="retry++">
          {{ t('common.tryAgain') }}
        </button>
      </div>
      <div v-else-if="!ready" class="announcement-state" role="status">{{ t('common.loading') }}</div>
      <AnnouncementContent v-else :content="displayed.content ?? ''" />
    </article>

    <template #footer>
      <AnnouncementReactions
        v-if="ready && displayed?.id"
        :announcement-id="displayed.id"
        class="min-w-0 flex-1"
      />
      <button
        type="button"
        data-testid="announcement-popup-dismiss"
        class="key-dialog-button ml-auto shrink-0"
        :class="needsRead ? 'key-dialog-primary' : 'key-dialog-cancel'"
        :disabled="confirming"
        @click="confirmRead"
      >
        {{ needsRead ? t('announcements.markRead') : t('common.close') }}
      </button>
    </template>
  </BaseDialog>
</template>
