<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { storeToRefs } from 'pinia'
import { useAppStore } from '@/stores/app'
import { useAnnouncementStore } from '@/stores/announcements'
import { formatDateTimeToMinute, formatRelativeTime } from '@/utils/format'
import Icon from '@/components/icons/Icon.vue'
import BaseDialog from './BaseDialog.vue'
import '@/styles/key-dialog.css'
import '@/styles/announcement-theme.css'

const PAGE_SIZE = 20
const { t } = useI18n()
const appStore = useAppStore()
const store = useAnnouncementStore()
const { announcements, loading, unreadCount } = storeToRefs(store)
const open = ref(false)
const page = ref(1)
const pages = computed(() => Math.max(1, Math.ceil(announcements.value.length / PAGE_SIZE)))
const items = computed(() => {
  const start = (page.value - 1) * PAGE_SIZE
  return announcements.value.slice(start, start + PAGE_SIZE)
})

watch(pages, total => {
  if (page.value > total) page.value = total
})

function openList() {
  page.value = 1
  open.value = true
}

async function markAllAsRead() {
  try {
    await store.markAllAsRead()
    appStore.showSuccess(t('announcements.allMarkedAsRead'))
  } catch (err) {
    appStore.showError(err instanceof Error ? err.message : t('common.unknownError'))
  }
}
</script>

<template>
  <div>
    <button
      type="button"
      class="relative flex h-9 w-9 items-center justify-center rounded-lg text-gray-600 transition-colors hover:bg-gray-100 dark:text-gray-400 dark:hover:bg-dark-800"
      :aria-label="t('announcements.title')"
      :aria-expanded="open"
      aria-haspopup="dialog"
      @click="openList"
    >
      <Icon name="bell" size="md" />
      <span v-if="unreadCount" class="absolute right-1 top-1 h-2 w-2 rounded-full bg-red-500" />
    </button>

    <BaseDialog
      :show="open"
      :title="t('announcements.title')"
      width="full"
      :z-index="100"
      :close-on-escape="!store.detail && !store.currentPopup"
      close-on-click-outside
      @close="open = false"
    >
      <template #title>
        <span class="flex items-center gap-3">
          {{ t('announcements.title') }}
          <span v-if="unreadCount" class="announcement-count">{{ unreadCount }} {{ t('announcements.unread') }}</span>
        </span>
      </template>

      <div :key="page" class="key-dialog announcement-list" :class="{ 'is-paged': pages > 1 }" :aria-busy="loading">
        <div v-if="!items.length" class="announcement-state" role="status">
          <template v-if="loading">{{ t('common.loading') }}</template>
          <template v-else>
            <Icon name="inbox" size="xl" />
            {{ t('announcements.empty') }}
          </template>
        </div>
        <div v-else class="announcement-grid">
          <button
            v-for="item in items"
            :key="item.id"
            type="button"
            class="announcement-card"
            aria-haspopup="dialog"
            @click="store.openDetail(item)"
          >
            <img
              v-if="item.cover_url"
              :key="item.cover_url"
              :src="item.cover_url"
              alt=""
              loading="lazy"
              decoding="async"
              referrerpolicy="no-referrer"
              @error="($event.target as HTMLImageElement).hidden = true"
            />
            <span class="min-w-0 flex-1">
              <span class="announcement-card-title flex items-center gap-2">
                <span v-if="!item.read_at" class="announcement-dot"><span class="sr-only">{{ t('announcements.unread') }}</span></span>
                <span v-if="item.is_pinned" class="announcement-pinned">{{ t('announcements.pinned') }}</span>
                <strong class="truncate" :title="item.title">
                  <span v-if="item.icon" class="mr-1.5">{{ item.icon }}</span>{{ item.title }}
                </strong>
                <time :datetime="item.created_at" :title="formatDateTimeToMinute(item.created_at)">
                  <span class="hidden sm:inline">{{ formatDateTimeToMinute(item.created_at) }}</span>
                  <span class="sm:hidden">{{ formatRelativeTime(item.created_at) }}</span>
                </time>
              </span>
              <span v-if="item.summary" class="announcement-summary">{{ item.summary }}</span>
            </span>
          </button>
        </div>
      </div>

      <template v-if="announcements.length" #footer>
        <button
          v-if="unreadCount"
          type="button"
          class="announcement-read-all"
          :disabled="loading"
          @click="markAllAsRead"
        >
          <Icon name="check" size="sm" />
          {{ t('announcements.markAllRead') }}
        </button>
        <nav class="announcement-pages" :aria-label="t('announcements.title')">
          <span class="hidden sm:inline">{{ announcements.length }} {{ t('announcements.total') }}</span>
          <button type="button" :disabled="page === 1" :aria-label="t('pagination.previous')" @click="page--">
            <Icon name="chevronLeft" size="sm" />
          </button>
          <span aria-live="polite">{{ page }} / {{ pages }}</span>
          <button type="button" :disabled="page === pages" :aria-label="t('pagination.next')" @click="page++">
            <Icon name="chevronRight" size="sm" />
          </button>
        </nav>
      </template>
    </BaseDialog>
  </div>
</template>

<style scoped>
.announcement-count {
  padding: 4px 10px;
  border-radius: 999px;
  background: var(--key-form-haze);
  color: var(--tf-console-active-ink);
  font-size: 12px;
  line-height: 18px;
  font-weight: 500;
  letter-spacing: normal;
}
.announcement-list {
  overflow-y: auto;
  overscroll-behavior: contain;
  scrollbar-gutter: stable;
  padding: 5px;
  margin: -5px;
}
.announcement-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px;
}
.announcement-card {
  --cover-size: 96px;
  --inset: 15px;
  display: flex;
  align-items: flex-start;
  gap: 16px;
  height: calc(var(--cover-size) + 2 * var(--inset) + 2px);
  padding: var(--inset);
  border: 1px solid var(--key-form-line);
  border-radius: 16px;
  background: var(--key-form-field);
  text-align: left;
  color: var(--key-form-ink);
  transition: background-color .16s, border-color .16s;
}
.announcement-card:hover {
  background: var(--key-form-haze);
  border-color: color-mix(in srgb, var(--tf-console-active-ink) 45%, var(--key-form-line));
}
.announcement-card img {
  width: var(--cover-size);
  height: var(--cover-size);
  flex: none;
  object-fit: cover;
  border-radius: 11px;
  filter: brightness(.75) saturate(.88);
}
.announcement-dot { flex: none; width: 7px; height: 7px; border-radius: 50%; background: #536eff; }
.announcement-pinned {
  flex: none;
  padding: 0 6px;
  border-radius: 5px;
  background: var(--tf-console-active-bg);
  color: var(--tf-console-active-ink);
  font-size: 11px;
  font-weight: 600;
  line-height: 19px;
}
.announcement-card strong { font-size: 16px; font-weight: 600; line-height: 24px; }
.announcement-card time {
  flex: none;
  margin-left: auto;
  color: var(--key-form-muted);
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}
.announcement-summary {
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 3;
  overflow: hidden;
  overflow-wrap: anywhere;
  margin-top: 6px;
  color: var(--key-form-muted);
  font-size: 14px;
  line-height: 22px;
}
.announcement-read-all, .announcement-pages, .announcement-pages button {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  font-size: 13px;
  color: var(--tf-console-active-ink);
}
.announcement-pages {
  gap: 14px;
  margin-left: auto;
  color: var(--key-form-muted);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}
.announcement-pages button { width: 34px; height: 34px; border-radius: 9px; background: var(--key-form-field); }
.announcement-pages button:enabled:hover { background: var(--key-form-haze); }
.announcement-read-all:enabled:hover { text-decoration: underline; text-underline-offset: 4px; }
button:disabled { opacity: .45; cursor: default; }

@media (max-width: 959px) {
  .announcement-grid { grid-template-columns: minmax(0, 1fr); }
}
@media (max-width: 639px) {
  .announcement-list { scrollbar-gutter: auto; }
  .announcement-grid { gap: 10px; }
  .announcement-card { --cover-size: 72px; --inset: 11px; gap: 10px; border-radius: 13px; }
  .announcement-card strong { font-size: 14px; line-height: 22px; }
  .announcement-card time { font-size: 11px; }
  .announcement-summary { -webkit-line-clamp: 2; font-size: 13px; line-height: 21px; }
  .announcement-pages { gap: 8px; }
}
@media (max-width: 420px) {
  .announcement-card-title { gap: 4px; }
  .announcement-pinned { padding: 0 4px; }
  .announcement-card { gap: 7px; }
}
</style>
