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
  --notch: #171d30;
  position: absolute;
  top: 0;
  left: 50%;
  transform: translateX(-50%);
  display: flex;
  justify-content: center;
  width: max-content;
  min-width: min(176px, 34%);
  max-width: min(34%, 440px);
  padding: 6px 22px 9px;
  border: 0;
  border-radius: 0 0 19px 19px;
  background: var(--notch);
  color: #f8faff;
  box-shadow: 0 5px 12px -5px rgb(6 13 40 / 32%);
  font-size: 13px;
  font-weight: 500;
  line-height: 20px;
}
.pinned-announcement::before,
.pinned-announcement::after {
  content: '';
  position: absolute;
  top: 0;
  width: 14px;
  height: 14px;
  background: radial-gradient(circle at bottom left, transparent 13.5px, var(--notch) 14px);
  pointer-events: none;
}
.pinned-announcement::before { right: 100%; }
.pinned-announcement::after { left: 100%; transform: scaleX(-1); }
:global(.dark .pinned-announcement) {
  --notch: #02040b;
  box-shadow: 0 1px 0 rgb(255 255 255 / 13%), 0 5px 12px -5px #000;
}
.pinned-announcement:hover { --notch: #283452; }
.pinned-announcement:focus-visible { outline: 2px solid #7693ff; outline-offset: 3px; }
@media (max-width: 640px) {
  .pinned-announcement { max-width: calc(100% - 64px); padding: 4px 16px 7px; font-size: 12px; }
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
