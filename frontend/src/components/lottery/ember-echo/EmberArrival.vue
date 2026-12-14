<script setup lang="ts">
import { computed, watch } from 'vue'
import { formatAirdropCountdown, useServerClock } from '../airdrop/countdown'
import { useArrivalPosition } from '../useArrivalPosition'

export interface EmberRun { id: number; eligible?: boolean; ember_version?: string; starts_at: string; draws_at: string }
const props = defineProps<{ runs: EmberRun[]; serverTime?: string; activeId?: number; blocked?: boolean; stacked?: boolean; belowNavigation?: boolean }>()
const emit = defineEmits<{ open: [id: number] }>()
const navigationBottom = useArrivalPosition(() => props.belowNavigation)
const { clock, sync } = useServerClock()
watch(() => props.serverTime, time => sync(time), { immediate: true })
const ordered = computed(() => props.runs.map(run => ({ id: run.id, start: Date.parse(run.starts_at), end: Date.parse(run.draws_at) }))
  .filter(run => run.end > run.start).sort((a, b) => a.start - b.start || a.id - b.id))
const shown = new Set<number>()
const next = computed(() => clock.value && !props.blocked ? ordered.value.find(run => run.end > clock.value && !shown.has(run.id)) : undefined)
const remaining = computed(() => next.value ? Math.ceil((next.value.start - clock.value) / 1000) : 0)
watch([next, remaining, () => props.activeId], ([run, seconds, activeId]) => {
  if (!run || seconds > 0 || (activeId && activeId !== run.id)) return
  shown.add(run.id)
  if (!activeId) emit('open', run.id)
}, { immediate: true })
</script>

<template>
  <Teleport to="body">
    <aside v-if="!activeId && next && remaining > 0" class="ember-arrival" :class="{ stacked }" :style="{ '--nav': `${navigationBottom}px` }" aria-label="余烬回响开启提醒">
      <button type="button" aria-label="查看余烬回响入场邀请" aria-haspopup="dialog" @click="emit('open', next.id)">
        <svg viewBox="0 0 44 48" fill="none" stroke="currentColor" aria-hidden="true">
          <path d="M22 1 42 24 22 47 2 24Z M22 7 37 24 22 41 7 24Z" opacity=".58" />
          <path d="M22 34c-11-2-8-11-5-15 0 3 1 4 2 5 3-4 5-8 3-13 10 9 13 20 0 23Z" fill="#c07a39" stroke="#ffd797" />
          <path d="M22 34q-6-3 1-11 5 9-1 11" fill="#fff2be" />
        </svg>
        <span><small>星域邀请 <i /> 查看详情</small>余烬回响将于 <time role="timer" aria-live="off">{{ formatAirdropCountdown(remaining) }}</time> 后开启</span>
      </button>
    </aside>
  </Teleport>
</template>

<style scoped>
.ember-arrival { position: fixed; top: max(calc(var(--nav) + 12px),env(safe-area-inset-top)); left: 50%; z-index: 2100; transform: translateX(-50%); filter: drop-shadow(0 6px 14px #0d051947); width: max-content; max-width: calc(100vw - 16px); }
.stacked { margin-top: 86px; }
button { display: flex; align-items: center; gap: 14px; width: 100%; padding: 10px 24px 11px 16px; border: 1px solid #bc955d; border-radius: 3px; cursor: pointer; color: #f1dec0; background: radial-gradient(ellipse at 14% 110%,#58387377,transparent 55%),linear-gradient(115deg,#21132f,#110c1c 70%,#2d1b39); box-shadow: inset 0 0 0 3px #130e1c,inset 0 0 0 4px #a586584d; text-align: left; font: 14px/1.4 'Songti SC',SimSun,serif; }
button:hover,button:focus-visible { border-color: #ffe4aa; outline: 1px solid #dfbc75; outline-offset: 2px; }
svg { width: 38px; color: #f2cc88; filter: drop-shadow(0 0 7px #ffa43a66); }
small { display: flex; align-items: center; gap: 8px; color: #c4aacc; letter-spacing: .18em; font: 10px/1.7 sans-serif; }
i { width: 28px; height: 1px; background: #b29366; }
time { display: inline-block; margin: 0 4px; font: 600 20px/1.3 ui-monospace,monospace; color: #ffdc92; text-shadow: 0 0 12px #feaf505c; }
@media(max-width: 420px) { button { padding: 9px 14px; gap: 8px; font-size: 12px; } svg { width: 29px; } time { font-size: 17px; margin: 0 1px; } }
</style>
