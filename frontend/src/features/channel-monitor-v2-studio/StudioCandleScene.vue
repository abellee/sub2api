<template>
  <section ref="root" class="monitor-candle-scene" :class="{ 'scene-expanded': expanded }" :aria-label="t('channelMonitorV2.candles.title')">
    <aside class="candle-tracks" :aria-label="t('channelMonitorV2.candles.tracks')">
      <div class="candle-tracks-heading"><span>{{ t('channelMonitorV2.candles.tracks') }}</span><span>{{ tracks.length }}</span></div>
      <div v-if="loading" class="track-loading" aria-busy="true"><Skeleton v-for="n in 8" :key="n" :height="44" /></div>
      <button v-for="track in tracks" v-else :key="track.card.key" type="button" class="candle-track" :class="{ selected: selectedKey === track.card.key }" :aria-pressed="selectedKey === track.card.key" :style="{ '--brand': track.color }" @click="selectTrack(track.card.key)">
        <span class="track-number">{{ String(track.number).padStart(2, '0') }}</span>
        <span class="track-copy"><strong>{{ track.card.label }}</strong><small>{{ track.card.brandLabel }} <span>{{ track.card.rateLabel }}</span></small></span>
      </button>
    </aside>
    <div class="candle-stage">
      <div class="candle-tools">
        <span class="candle-score-label">{{ t('channelMonitorV2.candles.scoreAxis') }}</span>
        <div>
          <button type="button" :aria-pressed="isolate" :disabled="!selectedTrack" @click="isolate = !isolate">{{ t('channelMonitorV2.candles.isolate') }}</button>
          <button type="button" @click="resetView">{{ t('dashboard.studio.resetView') }}</button>
          <button type="button" :aria-pressed="expanded" @click="toggleFullscreen">{{ t(expanded ? 'channelMonitorV2.candles.exitFullscreen' : 'channelMonitorV2.candles.fullscreen') }}</button>
        </div>
      </div>
      <div v-if="loading" class="candle-skeleton" role="status" :aria-label="t('common.loading')" aria-busy="true"><Skeleton v-for="n in 6" :key="n" :height="38 + n * 9" /></div>
      <div v-else ref="host" class="candle-host" role="img" tabindex="0" :aria-label="t('channelMonitorV2.candles.keyboard')" @pointermove="onPointerMove" @pointerdown="onPointerDown" @pointerup="onPointerUp" @keydown="onKeydown" />
      <div class="candle-labels" aria-hidden="true"><span v-for="label in labels" :key="label.key" :class="{ 'label-selected': label.selected }" :style="{ left: label.x + 'px', top: label.y + 'px', opacity: label.opacity }">{{ label.text }}</span></div>
      <p v-if="!loading && (unavailable || !tracks.length)" class="candle-scene-message">{{ t(unavailable ? 'channelMonitorV2.candles.unavailable' : 'channelMonitorV2.studio.groups.empty') }}</p>
      <p v-if="!loading" class="candle-help">{{ t('channelMonitorV2.candles.hint') }}</p>
      <div v-if="selectedTrack && !loading" class="candle-readout" aria-live="polite">
        <div class="candle-selected-heading"><span :style="{ background: selectedTrack.color }"></span><strong>{{ selectedTrack.card.label }}</strong><time>{{ selectedSlot ? formatTime(selectedSlot.start) : '—' }}</time></div>
        <dl v-if="selectedSlot?.candle" class="candle-values"><div v-for="key in candleKeys" :key="key"><dt>{{ t(`channelMonitorV2.candles.${key}`) }}</dt><dd>{{ selectedSlot.candle[key].toFixed(1) }}</dd></div></dl>
        <p v-else class="candle-missing">{{ t(selectedSlot?.bucket ? 'channelMonitorV2.candles.pending' : 'channelMonitorV2.matrix.noTraffic') }}</p>
        <div v-if="selectedSlot?.bucket" class="candle-details">
          <span>{{ t('channelMonitorV2.metrics.successRate') }} <b>{{ formatMonitorPercent(selectedSlot.bucket.metrics.success_rate ?? 1 - selectedSlot.bucket.metrics.error_rate) }}</b></span>
          <span>{{ t('channelMonitorV2.metrics.ttft') }} <b>{{ formatMonitorMs(selectedSlot.bucket.metrics.ttft.p50_ms) }}</b></span>
          <span>{{ t('channelMonitorV2.metrics.syncCacheRate') }} <b>{{ formatStudioSplitCacheRate(selectedSlot.bucket.metrics.sync_cache_rate) }}</b></span>
          <span>{{ t('channelMonitorV2.metrics.streamCacheRate') }} <b>{{ formatStudioSplitCacheRate(selectedSlot.bucket.metrics.stream_cache_rate) }}</b></span>
        </div>
        <div class="candle-readout-footer"><span v-if="selectedSlot?.candle?.low_sample" class="candle-low-sample">{{ t('channelMonitorV2.candles.lowSample') }}</span><span v-if="selectedSlot?.candle">{{ t('channelMonitorV2.candles.sampling', { minutes: selectedSlot.candle.sample_seconds / 60 }) }}</span><button v-if="selectedTrack.card.groupId" type="button" @click="openClients">{{ t('channelMonitorV2.cacheClients.title') }}</button></div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { AmbientLight, BoxGeometry, BufferGeometry, Color, DirectionalLight, EdgesGeometry, Group, Line, LineBasicMaterial, LineSegments, Mesh, MeshStandardMaterial, MOUSE, OrthographicCamera, Raycaster, Scene, Vector2, Vector3, WebGLRenderer } from 'three'
import { OrbitControls } from 'three/addons/controls/OrbitControls.js'
import type { MonitorCoverage } from '@/api/channelMonitorV2'
import Skeleton from '@/components/common/Skeleton.vue'
import { useTheme } from '@/composables/useTheme'
import { formatMonitorMs, formatMonitorPercent } from '@/features/channel-monitor-v2/monitorFormat'
import { formatStudioSplitCacheRate } from './studioFormat'
import { studioCandleTracks } from './studioCandles'
import type { StudioGroupCard } from './useStudioGroupCards'

const props = defineProps<{ cards: StudioGroupCard[]; coverage: MonitorCoverage | null; loading: boolean }>()
const emit = defineEmits<{ clients: [card: StudioGroupCard] }>()
const { t, locale } = useI18n()
const { isDark } = useTheme()
const root = ref<HTMLElement>()
const host = ref<HTMLElement>()
const expanded = ref(false)
const unavailable = ref(false)
const isolate = ref(false)
const selectedKey = ref('')
const selectedIndex = ref(0)
const tracks = computed(() => studioCandleTracks(props.cards, props.coverage))
const selectedTrack = computed(() => tracks.value.find(track => track.card.key === selectedKey.value))
const selectedSlot = computed(() => selectedTrack.value?.slots[selectedIndex.value])
const candleKeys = ['open', 'high', 'low', 'close'] as const
type Label = { key: string; text: string; x: number; y: number; selected: boolean; opacity: number }
const labels = ref<Label[]>([])
let renderer: WebGLRenderer | undefined
let camera: OrthographicCamera | undefined
let controls: OrbitControls | undefined
let observer: ResizeObserver | undefined
let interacting = false
let pointerStart: { x: number; y: number } | null = null
let sceneDepth = 0
let sceneCenter = new Vector3()
let labelPoints: { key: string; text: string; point: Vector3; trackKey?: string }[] = []
let pickTargets: Mesh[] = []
let selectionLine: Line | undefined
const scene = new Scene()
const objects = new Group()
const raycaster = new Raycaster()
scene.add(objects, new AmbientLight('#ffffff', 2.1))
const light = new DirectionalLight('#ffffff', 2.8)
light.position.set(-5, 12, 9)
scene.add(light)

function formatTime(value: string) {
  return new Intl.DateTimeFormat(locale.value || undefined, { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' }).format(new Date(value))
}
function render() {
  if (!renderer || !camera || !host.value) return
  renderer.render(scene, camera)
  const { width, height } = host.value.getBoundingClientRect()
  labels.value = labelPoints.flatMap(label => {
    const point = label.point.clone().project(camera!)
    if (point.z < -1 || point.z > 1 || Math.abs(point.x) > .98 || Math.abs(point.y) > .98) return []
    return [{ key: label.key, text: label.text, x: (point.x + 1) * width / 2, y: (1 - point.y) * height / 2, selected: label.trackKey === selectedKey.value, opacity: label.trackKey && label.trackKey !== selectedKey.value ? .45 : 1 }]
  })
}
function clear() {
  objects.traverse(object => {
    if (object instanceof Mesh || object instanceof Line || object instanceof LineSegments) {
      object.geometry.dispose()
      const materials = Array.isArray(object.material) ? object.material : [object.material]
      materials.forEach(material => material.dispose())
    }
  })
  objects.clear()
  labelPoints = []
  pickTargets = []
  selectionLine = undefined
}
function line(points: Vector3[], color: string, opacity: number) {
  objects.add(new Line(new BufferGeometry().setFromPoints(points), new LineBasicMaterial({ color, transparent: true, opacity, depthWrite: false })))
}
function xAt(index: number, count: number) { return count > 1 ? -5.8 + index / (count - 1) * 11.6 : 0 }
function rebuild() {
  if (!renderer) return
  clear()
  const visible = isolate.value && selectedTrack.value ? [selectedTrack.value] : tracks.value
  const depth = Math.max(0, (visible.length - 1) * 1.1)
  sceneCenter = new Vector3(0, 1.6, -depth / 2)
  sceneDepth = depth
  const grid = isDark.value ? '#7482a0' : '#9daec9'
  for (let score = 0; score <= 100; score += 20) {
    const y = score / 100 * 4
    line([new Vector3(-6.3, y, .65), new Vector3(-6.3, y, -depth - .6)], grid, .2)
    labelPoints.push({ key: 'score-' + score, text: String(score), point: new Vector3(-6.5, y, .9) })
  }
  visible.forEach((track, lane) => {
    const z = -lane * 1.1
    const selected = track.card.key === selectedKey.value
    const opacity = !selectedKey.value || selected ? 1 : .16
    line([new Vector3(-6, 0, z), new Vector3(6, 0, z)], track.color, selected ? .75 : .22)
    labelPoints.push({ key: 'track-' + track.card.key, text: selected ? `${track.number} · ${track.card.label}` : String(track.number).padStart(2, '0'), point: new Vector3(-6.25, .2, z), trackKey: track.card.key })
    const width = Math.min(.38, 7.5 / Math.max(1, track.slots.length))
    track.slots.forEach((slot, index) => {
      const x = xAt(index, track.slots.length)
      if (!slot.candle) {
        // Empty and uncomputed intervals stay at the floor rather than masquerading as score zero.
        const marker = new Mesh(new BoxGeometry(width, .025, .3), new MeshStandardMaterial({ color: grid, transparent: true, opacity: opacity * .35 }))
        marker.position.set(x, -.1, z)
        marker.userData = { key: track.card.key, index }
        objects.add(marker); pickTargets.push(marker)
        return
      }
      const candle = slot.candle
      const open = candle.open / 25, close = candle.close / 25
      const body = new Mesh(new BoxGeometry(width, Math.max(.035, Math.abs(close - open)), .35), new MeshStandardMaterial({ color: track.color, transparent: opacity < 1, opacity, roughness: .34, metalness: .12, emissive: new Color(track.color), emissiveIntensity: selected ? .3 : .08 }))
      body.position.set(x, (open + close) / 2, z)
      body.userData = { key: track.card.key, index }
      objects.add(body); pickTargets.push(body)
      const outline = new LineSegments(new EdgesGeometry(body.geometry), new LineBasicMaterial({ color: isDark.value ? '#f0f5ff' : '#243453', transparent: true, opacity: opacity * (selected ? .8 : .45) }))
      outline.position.copy(body.position)
      objects.add(outline)
      line([new Vector3(x, candle.low / 25, z), new Vector3(x, candle.high / 25, z)], selected ? (isDark.value ? '#edf3ff' : track.color) : track.color, opacity)
      // The close tick remains visible even when the brand and candle body colors are identical.
      line([new Vector3(x, close, z + .185), new Vector3(x + width * .8, close, z + .185)], isDark.value ? '#ffffff' : '#17243e', opacity * .85)
    })
  })
  const slots = visible[0]?.slots || []
  const indices = [...new Set([0, Math.floor((slots.length - 1) / 2), slots.length - 1])].filter(index => index >= 0 && index < slots.length)
  indices.forEach(index => {
    line([new Vector3(xAt(index, slots.length), -.13, .4), new Vector3(xAt(index, slots.length), -.13, -depth - .4)], grid, .15)
    labelPoints.push({ key: 'time-' + index, text: formatTime(slots[index].start), point: new Vector3(xAt(index, slots.length), -.35, 1) })
  })
  const selectedLane = visible.findIndex(track => track.card.key === selectedKey.value)
  if (selectedLane >= 0) {
    selectionLine = new Line(new BufferGeometry().setFromPoints([new Vector3(0, -.2, 0), new Vector3(0, 4.2, 0)]), new LineBasicMaterial({ color: isDark.value ? '#d9e7ff' : '#4d7bfa', transparent: true, opacity: .35, depthWrite: false }))
    selectionLine.position.z = -selectedLane * 1.1 + .21
    objects.add(selectionLine)
    updateSelection()
  }
  render()
}
function updateSelection() {
  if (selectionLine) selectionLine.position.x = xAt(selectedIndex.value, selectedTrack.value?.slots.length || 1)
  render()
}
function resize() {
  if (!host.value || !renderer || !camera) return
  const { width, height } = host.value.getBoundingClientRect()
  if (!width || !height) return
  const aspect = width / height
  camera.updateMatrixWorld(true)
  const corners: Vector3[] = []
  for (const x of [-6.8, 6.4]) for (const y of [-.6, 4.5]) for (const z of [-sceneDepth - .6, 1.2]) corners.push(new Vector3(x, y, z).applyMatrix4(camera.matrixWorldInverse))
  const minX = Math.min(...corners.map(p => p.x)), maxX = Math.max(...corners.map(p => p.x))
  const minY = Math.min(...corners.map(p => p.y)), maxY = Math.max(...corners.map(p => p.y))
  let halfW = (maxX - minX) * .53, halfH = (maxY - minY) * .53
  if (halfW / halfH < aspect) halfW = halfH * aspect
  else halfH = halfW / aspect
  const centerX = (minX + maxX) / 2, centerY = (minY + maxY) / 2
  camera.left = centerX - halfW; camera.right = centerX + halfW
  camera.top = centerY + halfH; camera.bottom = centerY - halfH
  camera.updateProjectionMatrix(); renderer.setSize(width, height); render()
}
function resetView() {
  if (!camera || !controls) return
  camera.position.copy(sceneCenter).add(new Vector3(11, 12, 18))
  camera.zoom = 1
  controls.target.copy(sceneCenter)
  controls.update(); resize()
}
function selectTrack(key: string) {
  selectedKey.value = key
  let last = -1
  tracks.value.find(track => track.card.key === key)?.slots.forEach((slot, index) => { if (slot.candle) last = index })
  selectedIndex.value = Math.max(0, last)
}
function openClients() {
  if (!selectedTrack.value) return
  const card = selectedTrack.value.card
  expanded.value = false
  emit('clients', card)
}
function hit(event: PointerEvent) {
  if (!host.value || !camera) return
  const box = host.value.getBoundingClientRect()
  raycaster.setFromCamera(new Vector2((event.clientX - box.left) / box.width * 2 - 1, -(event.clientY - box.top) / box.height * 2 + 1), camera)
  return raycaster.intersectObjects(pickTargets, false)[0]?.object.userData as { key: string; index: number } | undefined
}
function onPointerMove(event: PointerEvent) {
  if (interacting || event.buttons) return
  const item = hit(event)
  if (item && item.key === selectedKey.value) selectedIndex.value = item.index
}
function onPointerDown(event: PointerEvent) { pointerStart = { x: event.clientX, y: event.clientY } }
function onPointerUp(event: PointerEvent) {
  if (!pointerStart || Math.hypot(event.clientX - pointerStart.x, event.clientY - pointerStart.y) > 5) { pointerStart = null; return }
  pointerStart = null
  const item = hit(event)
  if (item) { selectedKey.value = item.key; selectedIndex.value = item.index }
}
function onKeydown(event: KeyboardEvent) {
  if (!['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key)) return
  event.preventDefault()
  const index = tracks.value.findIndex(track => track.card.key === selectedKey.value)
  if (event.key === 'ArrowUp' || event.key === 'ArrowDown') {
    const next = Math.min(tracks.value.length - 1, Math.max(0, index + (event.key === 'ArrowUp' ? -1 : 1)))
    if (tracks.value[next]) selectTrack(tracks.value[next].card.key)
    return
  }
  const count = selectedTrack.value?.slots.length || 1
  selectedIndex.value = Math.min(count - 1, Math.max(0, event.key === 'Home' ? 0 : event.key === 'End' ? count - 1 : selectedIndex.value + (event.key === 'ArrowRight' ? 1 : -1)))
}
function toggleFullscreen() { expanded.value = !expanded.value }
function exitExpanded(event: KeyboardEvent) { if (event.key === 'Escape') expanded.value = false }
function lostContext(event: Event) { event.preventDefault(); unavailable.value = true }
function restoredContext() { unavailable.value = false; rebuild(); render() }
function dispose() {
  observer?.disconnect(); observer = undefined
  controls?.dispose(); controls = undefined
  renderer?.domElement.removeEventListener('webglcontextlost', lostContext)
  renderer?.domElement.removeEventListener('webglcontextrestored', restoredContext)
  clear(); labels.value = []
  renderer?.dispose(); renderer?.domElement.remove(); renderer = undefined
}
async function init() {
  await nextTick()
  if (!host.value) { dispose(); return }
  if (!renderer) {
    try { renderer = new WebGLRenderer({ alpha: true, antialias: true }) } catch { unavailable.value = true; return }
    renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2))
    host.value.appendChild(renderer.domElement)
    renderer.domElement.addEventListener('webglcontextlost', lostContext)
    renderer.domElement.addEventListener('webglcontextrestored', restoredContext)
    camera = new OrthographicCamera(-10, 10, 8, -8, .1, 300)
    controls = new OrbitControls(camera, renderer.domElement)
    controls.minZoom = .5; controls.maxZoom = 6
    controls.minPolarAngle = .12; controls.maxPolarAngle = Math.PI / 2 - .04
    controls.mouseButtons = { LEFT: MOUSE.ROTATE, MIDDLE: MOUSE.DOLLY, RIGHT: MOUSE.PAN }
    controls.addEventListener('change', render)
    controls.addEventListener('start', () => { interacting = true })
    controls.addEventListener('end', () => { interacting = false })
    observer = new ResizeObserver(resize); observer.observe(host.value)
    unavailable.value = false
    rebuild(); resetView()
  } else { rebuild(); resize() }
}
watch([() => props.cards, () => props.coverage], () => {
  const previous = selectedTrack.value
  if (!previous && tracks.value.length) selectTrack(tracks.value[0].card.key)
  selectedIndex.value = Math.max(0, Math.min(selectedIndex.value, (selectedTrack.value?.slots.length || 1) - 1))
  void init()
}, { immediate: true })
watch(() => props.loading, () => { void init() })
watch([selectedKey, isDark], rebuild)
watch(selectedIndex, updateSelection)
watch(isolate, () => { rebuild(); resetView() })
watch(expanded, () => { void nextTick(resize) })
onMounted(() => { document.addEventListener('keydown', exitExpanded) })
onBeforeUnmount(() => { dispose(); document.removeEventListener('keydown', exitExpanded) })
</script>

<style scoped>
.monitor-candle-scene{--scene-ink:#25334d;--scene-muted:#78869b;--scene-bg:#f5f7fc;position:relative;display:grid;grid-template-columns:224px minmax(0,1fr);height:calc(100dvh - 112px);min-height:540px;overflow:hidden;border:1px solid #dfe5f0;border-radius:20px;background:var(--scene-bg);color:var(--scene-ink)}
:global(.dark .monitor-candle-scene){--scene-ink:#e7edf9;--scene-muted:#9ba8c0;--scene-bg:#11182a;border-color:#2d3750}.monitor-candle-scene:fullscreen,.scene-expanded{height:100dvh!important;min-height:0;border-radius:0}.scene-expanded{position:fixed;inset:0;z-index:90}
.candle-tracks{display:flex;flex-direction:column;overflow:auto;min-width:0;padding:16px 10px;border-right:1px solid #8797b522;scrollbar-width:thin;scrollbar-color:#8797b555 transparent}.candle-tracks-heading{display:flex;justify-content:space-between;margin:0 10px 12px;font-size:11px;color:var(--scene-muted)}.track-loading{display:grid;gap:12px;padding:8px}
.candle-track{display:flex;gap:10px;align-items:flex-start;flex:none;width:100%;padding:12px 10px;text-align:left;border-radius:12px;border:1px solid transparent;opacity:.65}.candle-track.selected{background:color-mix(in srgb,var(--brand) 9%,transparent);border-color:color-mix(in srgb,var(--brand) 30%,transparent);opacity:1}.candle-track:hover{opacity:1;background:#8797b510}.track-number{display:grid;place-items:center;min-width:26px;height:26px;border-radius:7px;background:var(--brand);color:white;box-shadow:inset 0 0 0 1px #ffffff44;font-size:10px;font-weight:700}.track-copy{display:grid;gap:5px;min-width:0}.track-copy strong{font-size:11px;line-height:1.55;overflow-wrap:anywhere}.track-copy small{color:var(--scene-muted);font-size:10px}.track-copy small span{margin-left:5px}
.candle-stage{position:relative;min-width:0;min-height:0;background:radial-gradient(ellipse at 60% 35%,#4d7bfa0b,transparent 65%)}.candle-tools{position:absolute;inset:16px 18px auto;display:flex;align-items:center;justify-content:space-between;gap:12px;z-index:3;font-size:11px}.candle-tools>div{display:flex;gap:6px;flex-wrap:wrap;justify-content:flex-end}.candle-tools button{border-radius:8px;padding:6px 9px;background:#8797b512;color:var(--scene-muted)}.candle-tools button[aria-pressed=true]{color:var(--scene-ink);background:#4d7bfa22}.candle-tools button:disabled{opacity:.4}.candle-score-label{white-space:nowrap;color:var(--scene-muted)}
.candle-host,.candle-labels{position:absolute;inset:54px 0 182px;outline-offset:-3px}.candle-host{touch-action:none;cursor:grab}.candle-host:active{cursor:grabbing}.candle-host :deep(canvas){display:block;width:100%;height:100%}.candle-labels{pointer-events:none;overflow:hidden}.candle-labels span{position:absolute;transform:translate(-50%,-50%);white-space:nowrap;font-size:10px;color:var(--scene-muted);text-shadow:0 1px 5px var(--scene-bg)}.candle-labels .label-selected{padding:3px 6px;border-radius:6px;background:var(--scene-bg);max-width:210px;white-space:normal;color:var(--scene-ink);font-weight:600}
.candle-scene-message{position:absolute;inset:35% 20px auto;text-align:center;color:var(--scene-muted);font-size:13px}.candle-help{position:absolute;bottom:161px;left:20px;right:20px;font-size:10px;text-align:center;color:var(--scene-muted)}.candle-skeleton{position:absolute;inset:80px 10% 230px;display:flex;align-items:flex-end;justify-content:center;gap:5%;opacity:.5}.candle-skeleton>*{flex:1}
.candle-readout{position:absolute;bottom:14px;left:18px;right:18px;padding:12px 16px;border:1px solid #8797b522;background:color-mix(in srgb,var(--scene-bg) 92%,transparent);border-radius:14px;font-size:11px}.candle-selected-heading{display:flex;align-items:center;gap:8px}.candle-selected-heading>span{width:7px;height:7px;border-radius:50%;box-shadow:0 0 0 1px #8797b566}.candle-selected-heading strong{min-width:0;overflow-wrap:anywhere}.candle-selected-heading time{margin-left:auto;white-space:nowrap;color:var(--scene-muted);font-size:10px}.candle-values{display:flex;gap:24px;margin-top:8px}.candle-values>div{display:flex;gap:8px}.candle-values dt{color:var(--scene-muted)}.candle-values dd{font-weight:700;font-variant-numeric:tabular-nums}.candle-details{display:flex;flex-wrap:wrap;gap:6px 18px;margin-top:8px;color:var(--scene-muted);font-size:10px}.candle-details b{font-weight:500;color:var(--scene-ink)}.candle-readout-footer{display:flex;align-items:center;gap:8px;margin-top:8px;font-size:10px;color:var(--scene-muted)}.candle-readout-footer button{margin-left:auto;text-decoration:underline;text-underline-offset:3px}.candle-low-sample{color:#d39a38}.candle-missing{margin-top:8px;color:var(--scene-muted)}
button:focus-visible,.candle-host:focus-visible{outline:2px solid #4d7bfa;outline-offset:2px}button:disabled{cursor:default}
@media(max-width:900px){.monitor-candle-scene{grid-template-columns:180px minmax(0,1fr)}.candle-values{gap:12px}.candle-values>div{gap:5px}.candle-tools{left:12px;right:12px;gap:4px}.candle-tools button{padding:5px 6px;font-size:10px}}
@media(max-width:640px){.monitor-candle-scene{grid-template-columns:1fr;grid-template-rows:108px minmax(0,1fr);height:calc(100dvh - 128px);min-height:640px}.candle-tracks{flex-direction:row;gap:4px;padding:10px;border-right:0;border-bottom:1px solid #8797b522}.candle-tracks-heading{display:none}.candle-track{width:170px;padding:8px;overflow:auto}.track-number{min-width:22px;height:22px}.track-copy strong{font-size:10px}.candle-host,.candle-labels{bottom:210px}.candle-help{bottom:185px;font-size:9px;left:10px;right:10px}.candle-readout{left:10px;right:10px;bottom:10px;padding:10px}.candle-selected-heading time{font-size:9px}.candle-values{gap:12px;font-size:10px}.candle-tools{inset:10px 10px auto}.candle-score-label{font-size:10px}.candle-details{gap:6px 10px}.track-loading{display:flex}.track-loading>*{min-width:100px}}
</style>
