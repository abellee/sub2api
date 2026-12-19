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
  --notch: rgb(118 139 255 / 17%);
  --notch-hover: rgb(118 139 255 / 25%);
  position: absolute;
  inset: 0 auto auto 50%;
  transform: translateX(-50%);
  display: flex;
  justify-content: center;
  width: max-content;
  max-width: min(44%, 440px);
  padding: 2px 18px 4px;
  border: 0;
  border-radius: 0 0 14px 14px;
  background: var(--notch);
  color: #394ba5;
  font-size: 12px;
  font-weight: 500;
  line-height: 16px;
}
.pinned-announcement::before,
.pinned-announcement::after {
  content: '';
  position: absolute;
  top: 0;
  width: 10px;
  height: 10px;
  background: radial-gradient(circle at bottom left, transparent 9.5px, var(--notch) 10px);
  pointer-events: none;
}
.pinned-announcement::before { right: 100%; }
.pinned-announcement::after { left: 100%; transform: scaleX(-1); }
:global(.dark .pinned-announcement) {
  --notch: rgb(145 164 255 / 30%);
  --notch-hover: rgb(145 164 255 / 40%);
  color: #e2e8ff;
}
.pinned-announcement:hover { --notch: var(--notch-hover); }
.pinned-announcement:focus-visible { outline: 2px solid #7693ff; outline-offset: 2px; }
@media (max-width: 1023px) {
  .pinned-announcement { padding: 1px 14px 2px; }
}
@media (max-width: 640px) {
  .pinned-announcement {
    max-width: calc(100% - 112px);
    padding: 0 12px 2px;
    border-radius: 0 0 10px 10px;
    font-size: 11px;
    line-height: 14px;
  }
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
  from { opacity: 0; transform: translateY(-4px); }
  to { opacity: 1; transform: translateY(0); }
}
</style>
