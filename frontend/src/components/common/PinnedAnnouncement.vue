<script setup lang="ts">
import { computed, watch } from 'vue'
import { useAnnouncementStore } from '@/stores/announcements'

const store = useAnnouncementStore()
const pinned = computed(() => store.announcements.filter(item => item.is_pinned))
const current = computed(() => pinned.value[store.pinnedAnnouncementIndex % Math.max(pinned.value.length, 1)])

watch(pinned, (items, _, onCleanup) => {
  if (items.length === 0) {
    store.setPinnedAnnouncementIndex(0)
    return
  }
  store.setPinnedAnnouncementIndex(store.pinnedAnnouncementIndex % items.length)
  if (items.length < 2) return
  const timer = window.setInterval(() => {
    store.advancePinnedAnnouncement(items.length)
  }, 5000)
  onCleanup(() => window.clearInterval(timer))
}, { immediate: true })
</script>

<template>
  <button
    v-if="current"
    class="pinned-announcement"
    type="button"
    aria-haspopup="dialog"
    :title="current.title"
    @click="store.openDetail(current)"
  >
    <span :key="current.id" class="pinned-content">
      <span v-if="current.icon" aria-hidden="true">{{ current.icon }}</span>
      <span class="truncate">{{ current.title }}</span>
    </span>
  </button>
</template>

<style scoped>
.pinned-announcement {
  display: flex;
  justify-content: center;
  justify-self: center;
  min-width: 0;
  max-width: 100%;
  padding: 7px 12px;
  border-radius: 10px;
  color: var(--tf-console-active-ink, inherit);
  background: var(--tf-console-active-bg);
  font-size: 13px;
  font-weight: 500;
  line-height: 20px;
}
.pinned-announcement:hover, .pinned-announcement:focus-visible {
  box-shadow: inset 0 0 0 1px var(--tf-console-line);
}
.pinned-content {
  display: flex;
  min-width: 0;
  align-items: center;
  gap: 7px;
}
@media (prefers-reduced-motion: no-preference) {
  .pinned-content { animation: show-notice 220ms ease-out; }
}
@keyframes show-notice {
  from { opacity: 0; transform: translateY(4px); }
  to { opacity: 1; transform: translateY(0); }
}
</style>
