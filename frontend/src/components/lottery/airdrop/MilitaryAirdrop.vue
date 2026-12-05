<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { AirdropPhase } from './effects'
import type { createMilitaryScene } from './militaryScene'
import { LANDING_SECONDS, OPENING_SECONDS, OPENING_ANIMATION_SECONDS } from './landingPhysics'
import { AIRDROP_FLIGHT_MS, descentProgress } from './militaryFraming'

const props = withDefaults(defineProps<{ result?: 'won' | 'empty'; fullscreen?: boolean; lidImageUrl?: string; active?: boolean }>(), { active: true })
const emit = defineEmits<{ ready: []; opened: []; loaded: []; progress: [value: number]; loadError: [] }>()
const host = ref<HTMLElement>(), unavailable = ref(false)
let scene: Awaited<ReturnType<typeof createMilitaryScene>> | undefined
let frame = 0, stopped = false, start = 0, landingAt = 0, entryHeight = 8, phase: AirdropPhase = 'airborne'
let observer: ResizeObserver | undefined
let motion: MediaQueryList | undefined
let opened = false
function activate() {
  cancelAnimationFrame(frame)
  if (!scene || !props.active || stopped) return
  start = performance.now(); landingAt = start; phase = 'airborne'; opened = false
  entryHeight = scene.getEntryHeight(); scene.setFlightProgress(0); scene.setDropHeight(entryHeight)
  if (props.result) startResult()
  else frame = requestAnimationFrame(draw)
}
watch(() => props.active, activate)

function contextLost(event: Event) { event.preventDefault(); emit('loadError'); fallback() }
function fallback() {
  unavailable.value = true
  cancelAnimationFrame(frame)
  emit('ready')
  if (props.result && !opened) { opened = true; emit('opened') }
}
function draw(now: number) {
  if (!scene || stopped || unavailable.value || !props.active) return
  const reduced = motion?.matches || false
  if (props.result) phase = props.result
  else if (phase === 'airborne') {
    // The page controls descent; terrain stays fixed in world space.
    const progress = reduced ? 1 : Math.min(1, (now - start) / AIRDROP_FLIGHT_MS)
    scene.setFlightProgress(progress)
    scene.setDropHeight(entryHeight * (1 - descentProgress(progress)))
    if (progress === 1) { phase = 'landing'; landingAt = now }
  } else if (phase === 'landing' && (reduced || now - landingAt >= LANDING_SECONDS * 1000)) {
    phase = 'landed'; emit('ready')
  }
  scene.setPhase(phase, now)
  if (!document.hidden) scene.render(now, reduced)
  if (!document.hidden && props.result && !opened && (reduced || now - landingAt >= OPENING_SECONDS * 1000)) { opened = true; emit('opened') }
  if (!(phase === 'landed' && reduced) && !(props.result && now - landingAt > OPENING_ANIMATION_SECONDS * 1000)) frame = requestAnimationFrame(draw)
}
function startResult() {
  opened = false
  if (unavailable.value) {
    if (props.result) { opened = true; emit('opened') }
    return
  }
  if (!scene || !props.active) return
  cancelAnimationFrame(frame)
  scene.setDropHeight(0)
  landingAt = performance.now(); phase = props.result || 'landed'
  scene.setPhase(phase, landingAt)
  frame = requestAnimationFrame(draw)
}
watch(() => props.result, startResult)
function refresh() { if (scene && props.active && !document.hidden) scene.render(performance.now(), motion?.matches) }
onMounted(async () => {
  motion = window.matchMedia?.('(prefers-reduced-motion: reduce)')
  try {
    const { createMilitaryScene } = await import('./militaryScene')
    if (stopped || !host.value) return
    const created = await createMilitaryScene(host.value, props.lidImageUrl, value => { if (!stopped) emit('progress', value) })
    if (stopped) { created.dispose(); return }
    scene = created
    scene.canvas.addEventListener('webglcontextlost', contextLost)
    observer = new ResizeObserver(() => {
      if (!host.value || !scene) return
      scene.resize(host.value.clientWidth, host.value.clientHeight); refresh()
    })
    observer.observe(host.value)
    scene.resize(host.value.clientWidth, host.value.clientHeight)
    entryHeight = scene.getEntryHeight()
    // Warm up shaders and upload textures while the invitation is still open.
    scene.setFlightProgress(0); scene.setDropHeight(entryHeight)
    scene.render(performance.now(), true)
    emit('progress', 100); emit('loaded')
    activate()
    document.addEventListener('visibilitychange', refresh)
  } catch { if (!stopped) { emit('loadError'); fallback() } }
})
onBeforeUnmount(() => {
  stopped = true; cancelAnimationFrame(frame); observer?.disconnect()
  document.removeEventListener('visibilitychange', refresh)
  scene?.canvas.removeEventListener('webglcontextlost', contextLost)
  scene?.dispose()
})
</script>

<template>
  <div class="military-airdrop" :class="{ 'is-fullscreen': fullscreen }">
    <div v-if="unavailable" class="military-airdrop-fallback"><div class="fallback-tarp" /><div class="fallback-crate"><span>{{ result === 'empty' ? '未找到物资' : result === 'won' ? '补给已领取' : '补给空投' }}</span></div></div>
    <div v-else ref="host" class="military-airdrop-canvas" aria-hidden="true" />
  </div>
</template>

<style scoped>
.military-airdrop{height:260px;width:100%;position:relative;overflow:hidden;pointer-events:none}
.military-airdrop.is-fullscreen{position:absolute;inset:0;height:100%;width:100%}
.military-airdrop-canvas{height:100%;width:100%}
.military-airdrop-canvas :deep(canvas){display:block;width:100%;height:100%}
.military-airdrop-fallback{position:absolute;left:50%;top:55%;width:120px;transform:translate(-50%,-50%)}
.fallback-tarp{height:22px;background:linear-gradient(145deg,#397da1,#1e445c);transform:skewY(-4deg);border:2px solid #314b4e}
.fallback-crate{height:75px;background:repeating-linear-gradient(0deg,#85332b 0 23px,#5b2924 24px 26px);border:5px solid #515545;box-shadow:8px 5px 0 #382b24;display:grid;place-items:center;color:#e1d7ba;font-size:12px}
.fallback-crate::before,.fallback-crate::after{content:'';position:absolute;top:8px;bottom:0;width:9px;background:#75745c}.fallback-crate::before{left:20px}.fallback-crate::after{right:20px}
</style>
