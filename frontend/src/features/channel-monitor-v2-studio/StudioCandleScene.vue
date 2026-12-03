<template>
  <section ref="root" class="monitor-candle-scene" :class="{ 'scene-expanded': expanded, 'has-summary': Boolean($slots.summary) }" :aria-label="t('channelMonitorV2.candles.title')" @click="onBackgroundClick">
    <div v-if="$slots.summary" class="candle-global-summary"><slot name="summary" /></div>
    <div class="candle-stage">
      <div class="candle-tools">
        <div class="candle-score-heading"><span class="candle-score-label">{{ t('channelMonitorV2.candles.scoreAxis') }}<small v-if="hasSummaryPoints"> · {{ t('channelMonitorV2.candles.summaryPoints') }}</small></span><span class="candle-series-legend"><span><i></i>{{ t('channelMonitorV2.candles.healthSeries') }}</span><span><i class="hollow"></i>{{ t('channelMonitorV2.candles.syncCacheSeries') }}</span></span></div>
        <div>
          <button type="button" :aria-pressed="isolate" @click="isolate = !isolate">{{ t('channelMonitorV2.candles.isolate') }}</button>
          <button type="button" @click="resetView">{{ t('dashboard.studio.resetView') }}</button>
          <button type="button" :aria-pressed="expanded" @click="toggleFullscreen">{{ t(expanded ? 'channelMonitorV2.candles.exitFullscreen' : 'channelMonitorV2.candles.fullscreen') }}</button>
        </div>
      </div>
      <div v-if="loading" class="candle-skeleton" role="status" :aria-label="t('common.loading')" aria-busy="true"><Skeleton v-for="n in 6" :key="n" :height="38 + n * 9" /></div>
      <div v-else ref="host" class="candle-host" role="img" tabindex="0" :aria-label="t('channelMonitorV2.candles.keyboard')" @pointermove="onPointerMove" @pointerleave="onPlotLeave" @pointerdown="onPointerDown" @pointerup="onPointerUp" @keydown="onKeydown" @blur="clearSelection('keyboard')" />
      <div class="candle-labels" aria-hidden="true"><span v-for="label in labels" :key="label.key" :class="{ 'label-selected': label.selected }" :style="{ left: label.x + 'px', top: label.y + 'px', opacity: label.opacity }">{{ label.text }}</span></div>
      <p v-if="!loading && (unavailable || !tracks.length)" class="candle-scene-message">{{ t(unavailable ? 'channelMonitorV2.candles.unavailable' : 'channelMonitorV2.studio.groups.empty') }}</p>
      <p v-if="!loading" class="candle-help">{{ t('channelMonitorV2.candles.hint') }}</p>
      <div v-if="intervalActive && selectedTrack && !loading" class="candle-readout" aria-live="polite">
        <div class="candle-selected-heading"><StudioBrandIcon :platform="selectedTrack.card.platform" size="sm" /><strong>{{ selectedTrack.card.label }}</strong><time>{{ selectedSlot ? formatTime(selectedSlot.start) : '—' }}</time></div>
        <dl v-if="intervalMetrics" class="candle-details">
          <div><dt>{{ t('channelMonitorV2.metrics.successRate') }}</dt><dd :class="metricTextClass(errorRateTone(1 - (intervalMetrics.success_rate ?? 1 - intervalMetrics.error_rate), thresholds))">{{ formatMonitorPercent(intervalMetrics.success_rate ?? 1 - intervalMetrics.error_rate) }}</dd></div>
          <div><dt>{{ t('channelMonitorV2.metrics.ttft') }}</dt><dd :class="metricTextClass(ttftTone(intervalMetrics.ttft.p50_ms, thresholds))">{{ formatMonitorMs(intervalMetrics.ttft.p50_ms) }}</dd></div>
          <div><dt>{{ t('channelMonitorV2.metrics.syncCacheRate') }}</dt><dd :class="metricTextClass(cacheTone(intervalMetrics.sync_cache_rate, thresholds))">{{ formatStudioSplitCacheRate(intervalMetrics.sync_cache_rate) }}</dd></div>
          <div><dt>{{ t('channelMonitorV2.metrics.streamCacheRate') }}</dt><dd :class="metricTextClass(cacheTone(intervalMetrics.stream_cache_rate, thresholds))">{{ formatStudioSplitCacheRate(intervalMetrics.stream_cache_rate) }}</dd></div>
        </dl>
        <p v-else class="candle-missing">{{ t('channelMonitorV2.matrix.noTraffic') }}</p>
        <span v-if="selectedSlot?.candle?.low_sample || selectedSlot?.syncCacheCandle?.low_sample" class="candle-low-sample">{{ t('channelMonitorV2.candles.lowSample') }}</span>
      </div>
      <div class="plot-client-details" @pointerenter="cancelClear" @pointerleave="scheduleClear()">
        <StudioCacheClientsPanel :group="selectedTrack?.card || null" :range="range" :thresholds="thresholds" />
      </div>
    </div>
    <aside class="candle-tracks" :aria-label="t('channelMonitorV2.candles.tracks')">
      <div class="candle-tracks-heading"><span>{{ t('channelMonitorV2.candles.tracks') }}</span><span>{{ tracks.length }}</span></div>
      <div v-if="loading" class="track-loading" aria-busy="true"><Skeleton v-for="n in 8" :key="n" :height="44" /></div>
      <div v-else class="track-groups">
        <section v-for="section in trackSections" :key="section.platform" class="track-brand-section" :aria-label="section.label">
          <header class="track-brand-heading"><StudioBrandIcon :platform="section.icon" size="sm" /><span>{{ section.label }}</span></header>
          <button v-for="track in section.tracks" :key="track.card.key" type="button" class="candle-track" :class="{ selected: pinnedKey === track.card.key, highlighted: selectedKey === track.card.key }" :aria-pressed="pinnedKey === track.card.key" @pointerenter="selectTrack(track.card.key)" @pointerleave="scheduleClear('track')" @focus="selectTrack(track.card.key, 'keyboard')" @blur="clearSelection('keyboard')" @click="pinTrack(track.card.key)">
            <StudioBrandIcon :platform="track.card.platform" size="md" />
            <span class="track-copy"><strong>{{ track.card.label }}</strong><small>{{ track.card.rateLabel }}</small></span>
          </button>
        </section>
      </div>
    </aside>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { AmbientLight, BoxGeometry, BufferGeometry, Color, DirectionalLight, EdgesGeometry, Group, Line, LineBasicMaterial, LineSegments, Mesh, MeshStandardMaterial, MOUSE, OrthographicCamera, Raycaster, Scene, SphereGeometry, Vector2, Vector3, WebGLRenderer } from 'three'
import { OrbitControls } from 'three/addons/controls/OrbitControls.js'
import type { MonitorCoverage, MonitorRange } from '@/api/channelMonitorV2'
import Skeleton from '@/components/common/Skeleton.vue'
import { useTheme } from '@/composables/useTheme'
import { formatMonitorMs, formatMonitorPercent } from '@/features/channel-monitor-v2/monitorFormat'
import { cacheTone, errorRateTone, formatStudioSplitCacheRate, metricTextClass, ttftTone, type StudioThresholds } from './studioFormat'
import StudioBrandIcon from './StudioBrandIcon.vue'
import StudioCacheClientsPanel from './StudioCacheClientsPanel.vue'
import { pickStudioCandleRow, studioCandleCellColor, studioCandleTracks, STUDIO_CANDLE_SERIES, STUDIO_CANDLE_TRACK_GAP, type StudioProjectedRow } from './studioCandles'
import type { StudioGroupCard } from './useStudioGroupCards'

const props = defineProps<{ cards: StudioGroupCard[]; coverage: MonitorCoverage | null; loading: boolean; range: MonitorRange; thresholds?: StudioThresholds | null }>()
const { t, locale } = useI18n()
const { isDark } = useTheme()
const root = ref<HTMLElement>()
const host = ref<HTMLElement>()
const expanded = ref(false)
const unavailable = ref(false)
const isolate = ref(false)
const pinnedKey = ref('')
const hoveredKey = ref('')
const selectedKey = computed(() => hoveredKey.value || pinnedKey.value)
const selectedIndex = ref(0)
const intervalActive = ref(false)
const selectionSource = ref<'track' | 'candle' | 'keyboard' | null>(null)
let clearTimer: ReturnType<typeof setTimeout> | undefined
const tracks = computed(() => studioCandleTracks(props.cards, props.coverage))
const hasSummaryPoints = computed(() => tracks.value.some(track => track.slots.some(slot => STUDIO_CANDLE_SERIES.some(series => !slot[series.candle] && slot[series.score] != null))))
const selectedTrack = computed(() => tracks.value.find(track => track.card.key === selectedKey.value))
const selectedSlot = computed(() => selectedTrack.value?.slots[selectedIndex.value])
const intervalMetrics = computed(() => selectedSlot.value?.bucket?.metrics)
const trackSections = computed(() => {
  const sections: { platform: string; label: string; icon: StudioGroupCard['platform']; tracks: typeof tracks.value }[] = []
  for (const track of tracks.value) {
    const platform = track.card.sourcePlatform || track.card.platform || ''
    let section = sections.find(item => item.platform === platform)
    if (!section) { section = { platform, label: track.card.brandLabel, icon: track.card.platform, tracks: [] }; sections.push(section) }
    section.tracks.push(track)
  }
  return sections
})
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
let projectedRows: StudioProjectedRow[] = []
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
  const project = (point: Vector3) => {
    const p = point.project(camera!)
    return { x: (p.x + 1) * width / 2, y: (1 - p.y) * height / 2, depth: p.z }
  }
  const visible = isolate.value && selectedTrack.value ? [selectedTrack.value] : tracks.value
  projectedRows = visible.flatMap((track, lane) => [...STUDIO_CANDLE_SERIES, null].map(series => ({
    key: track.card.key,
    samples: track.slots.map((slot, index) => {
      const x = xAt(index, track.slots.length), z = -lane * STUDIO_CANDLE_TRACK_GAP
      const candle = series ? slot[series.candle] : null
      const score = series ? slot[series.score] : null
      const summaryY = score != null ? score / 25 : -.1
      const low = project(new Vector3(x, candle ? candle.low / 25 : summaryY, z + (series?.offset ?? .48)))
      const high = project(new Vector3(x, candle ? candle.high / 25 : summaryY, z + (series?.offset ?? -.48)))
      return { index, low, high, depth: low.depth }
    }).filter(sample => sample.depth >= -1 && sample.depth <= 1),
  })))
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
  projectedRows = []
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
  const depth = Math.max(0, (visible.length - 1) * STUDIO_CANDLE_TRACK_GAP)
  sceneCenter = new Vector3(0, 1.6, -depth / 2)
  sceneDepth = depth
  const grid = isDark.value ? '#7482a0' : '#9daec9'
  for (let score = 0; score <= 100; score += 20) {
    const y = score / 100 * 4
    line([new Vector3(-6.3, y, .65), new Vector3(-6.3, y, -depth - .6)], grid, .2)
    labelPoints.push({ key: 'score-' + score, text: String(score), point: new Vector3(-6.5, y, .9) })
  }
  visible.forEach((track, lane) => {
    const z = -lane * STUDIO_CANDLE_TRACK_GAP
    const selected = track.card.key === selectedKey.value
    const opacity = !selectedKey.value || selected ? 1 : .16
    line([new Vector3(-6, 0, z), new Vector3(6, 0, z)], track.color, selected ? .75 : .22)
    if (selected) labelPoints.push({ key: 'track-' + track.card.key, text: track.card.label, point: new Vector3(-6.25, .2, z), trackKey: track.card.key })
    const width = Math.min(.38, 7.5 / Math.max(1, track.slots.length))
    track.slots.forEach((slot, index) => {
      const x = xAt(index, track.slots.length)
      const cellColor = studioCandleCellColor(slot.bucket, slot.candle)
      const marker = new Mesh(new BoxGeometry(width, .025, .96), new MeshStandardMaterial({ color: cellColor || grid, transparent: true, opacity: opacity * (cellColor ? .85 : .2), roughness: 1 }))
      marker.position.set(x, -.1, z)
      marker.userData = { key: track.card.key, index }
      objects.add(marker); pickTargets.push(marker)
      STUDIO_CANDLE_SERIES.forEach(series => {
        const seriesZ = z + series.offset
        const candle = slot[series.candle], summaryScore = slot[series.score]
        if (!candle && summaryScore != null) {
          const point = new Mesh(new SphereGeometry(selected ? .075 : .06, 10, 8), new MeshStandardMaterial({ color: track.color, transparent: opacity < 1, opacity, emissive: new Color(track.color), emissiveIntensity: .25, wireframe: series.hollow }))
          point.position.set(x, summaryScore / 25, seriesZ)
          point.userData = { key: track.card.key, index }
          objects.add(point); pickTargets.push(point)
          const previous = track.slots[index - 1]
          const previousScore = previous?.[series.candle]?.close ?? previous?.[series.score]
          if (previousScore != null) line([new Vector3(xAt(index - 1, track.slots.length), previousScore / 25, seriesZ), point.position.clone()], track.color, opacity * .7)
          return
        }
        if (!candle) return
        const open = candle.open / 25, close = candle.close / 25
        const body = new Mesh(new BoxGeometry(width, Math.max(.035, Math.abs(close - open)), .22), new MeshStandardMaterial({ color: track.color, transparent: opacity < 1 || series.hollow, opacity: series.hollow ? opacity * .12 : opacity, roughness: .34, metalness: .12, emissive: new Color(track.color), emissiveIntensity: selected ? .3 : .08, depthWrite: !series.hollow }))
        body.position.set(x, (open + close) / 2, seriesZ)
        body.userData = { key: track.card.key, index }
        objects.add(body); pickTargets.push(body)
        const outline = new LineSegments(new EdgesGeometry(body.geometry), new LineBasicMaterial({ color: series.hollow ? track.color : isDark.value ? '#f0f5ff' : '#243453', transparent: true, opacity: opacity * (series.hollow ? 1 : selected ? .8 : .45) }))
        outline.position.copy(body.position)
        objects.add(outline)
        line([new Vector3(x, candle.low / 25, seriesZ), new Vector3(x, candle.high / 25, seriesZ)], track.color, opacity)
        // The close tick remains visible even when the brand and candle body colors are identical.
        line([new Vector3(x, close, seriesZ + .12), new Vector3(x + width * .8, close, seriesZ + .12)], series.hollow ? track.color : isDark.value ? '#ffffff' : '#17243e', opacity * .85)
      })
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
    selectionLine.position.z = -selectedLane * STUDIO_CANDLE_TRACK_GAP + .5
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
function cancelClear() { clearTimeout(clearTimer) }
function deselect() { pinnedKey.value = ''; clearSelection() }
function onBackgroundClick(event: MouseEvent) {
  if ((event.target as Element).closest('button,.candle-host,.plot-client-details,.candle-readout')) return
  deselect()
}
function clearSelection(source?: typeof selectionSource.value) {
  if (source && source !== selectionSource.value) return
  cancelClear()
  hoveredKey.value = ''; selectionSource.value = null; intervalActive.value = false
}
function scheduleClear(source?: typeof selectionSource.value) {
  cancelClear()
  const key = selectedKey.value
  clearTimer = setTimeout(() => { if (selectedKey.value === key) clearSelection(source) }, 120)
}
function selectTrack(key: string, source: 'track' | 'keyboard' = 'track') {
  cancelClear()
  hoveredKey.value = key
  selectionSource.value = source
  intervalActive.value = false
  let last = -1
  tracks.value.find(track => track.card.key === key)?.slots.forEach((slot, index) => { if (STUDIO_CANDLE_SERIES.some(series => slot[series.candle] || slot[series.score] != null)) last = index })
  selectedIndex.value = Math.max(0, last)
}
function pinTrack(key: string) {
  pinnedKey.value = key
  selectTrack(key)
}
function hit(event: PointerEvent) {
  if (!host.value || !camera) return
  const box = host.value.getBoundingClientRect()
  const row = pickStudioCandleRow({ x: event.clientX - box.left, y: event.clientY - box.top }, projectedRows, hoveredKey.value)
  if (row?.key === hoveredKey.value) return row
  raycaster.setFromCamera(new Vector2((event.clientX - box.left) / box.width * 2 - 1, -(event.clientY - box.top) / box.height * 2 + 1), camera)
  return (raycaster.intersectObjects(pickTargets, false)[0]?.object.userData as { key: string; index: number } | undefined) || row
}
function onPointerMove(event: PointerEvent) {
  if (interacting || event.buttons) return
  const item = hit(event)
  if (item) {
    cancelClear()
    hoveredKey.value = item.key; selectedIndex.value = item.index
    selectionSource.value = 'candle'; intervalActive.value = true
  } else { clearSelection('candle') }
}
function onPlotLeave() { intervalActive.value = false; scheduleClear('candle') }
function onPointerDown(event: PointerEvent) { pointerStart = event.button === 0 ? { x: event.clientX, y: event.clientY } : null; intervalActive.value = false }
function onPointerUp(event: PointerEvent) {
  if (!pointerStart || Math.hypot(event.clientX - pointerStart.x, event.clientY - pointerStart.y) > 5) { pointerStart = null; return }
  pointerStart = null
  const item = hit(event)
  if (item) { cancelClear(); pinnedKey.value = item.key; hoveredKey.value = item.key; selectedIndex.value = item.index; selectionSource.value = 'candle'; intervalActive.value = true }
  else deselect()
}
function onKeydown(event: KeyboardEvent) {
  if (!['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key)) return
  event.preventDefault()
  cancelClear()
  if (!selectedKey.value && tracks.value.length) selectTrack(tracks.value[0].card.key, 'keyboard')
  const index = tracks.value.findIndex(track => track.card.key === selectedKey.value)
  if (event.key === 'ArrowUp' || event.key === 'ArrowDown') {
    const next = Math.min(tracks.value.length - 1, Math.max(0, index + (event.key === 'ArrowUp' ? -1 : 1)))
    if (tracks.value[next]) selectTrack(tracks.value[next].card.key, 'keyboard')
    intervalActive.value = true
    return
  }
  const count = selectedTrack.value?.slots.length || 1
  selectionSource.value = 'keyboard'; intervalActive.value = true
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
  if (pinnedKey.value && !tracks.value.some(track => track.card.key === pinnedKey.value)) pinnedKey.value = ''
  if (hoveredKey.value && !tracks.value.some(track => track.card.key === hoveredKey.value)) clearSelection()
  selectedIndex.value = Math.max(0, Math.min(selectedIndex.value, (selectedTrack.value?.slots.length || 1) - 1))
  void init()
}, { immediate: true })
watch(() => props.loading, () => { void init() })
watch([selectedKey, isDark], rebuild)
watch(selectedIndex, updateSelection)
watch(isolate, () => { rebuild(); resetView() })
watch(expanded, () => { void nextTick(resize) })
onMounted(() => { document.addEventListener('keydown', exitExpanded) })
onBeforeUnmount(() => { cancelClear(); dispose(); document.removeEventListener('keydown', exitExpanded) })
</script>

<style scoped>
.monitor-candle-scene.has-summary{grid-template-rows:auto minmax(0,1fr)}.candle-global-summary{grid-column:1 / -1;padding:10px 0 14px}
.monitor-candle-scene{--scene-ink:#25334d;--scene-muted:#78869b;--scene-bg:var(--tf-console-surface,#f5f7fc);position:relative;display:grid;grid-template-columns:minmax(0,1fr) 292px;height:calc(100dvh - 106px);min-height:540px;color:var(--scene-ink);background:transparent}
:global(.dark .monitor-candle-scene){--scene-ink:#e7edf9;--scene-muted:#9ba8c0;--scene-bg:var(--tf-console-surface,#11182a)}
.scene-expanded{position:fixed;inset:0;z-index:90;height:100dvh!important;min-height:0;background:var(--scene-bg)}
.candle-stage{position:relative;min-width:0;min-height:0}.candle-tracks{display:flex;flex-direction:column;min-width:0;min-height:0;padding:14px 0 0 20px}.candle-tracks-heading{display:flex;justify-content:space-between;margin:0 10px 12px;font-size:11px;color:var(--scene-muted)}.track-loading{display:grid;gap:12px;padding:8px}.track-groups{flex:1;min-height:0;overflow:auto;scrollbar-width:thin;scrollbar-color:#8797b555 transparent}.track-brand-section{margin-bottom:20px}.track-brand-heading{display:flex;align-items:center;gap:8px;margin:6px 8px 8px;font-size:11px;font-weight:600;color:var(--scene-muted)}
.candle-track{display:flex;gap:11px;align-items:center;width:100%;padding:10px 8px;text-align:left;border-radius:8px;opacity:.65}.candle-track.selected,.candle-track.highlighted,.candle-track:hover{background:#8797b514;opacity:1}.candle-track.selected{box-shadow:inset 2px 0 0 #8797b588}.track-copy{display:grid;gap:4px;min-width:0}.track-copy strong{font-size:11px;font-weight:500;line-height:1.55;overflow-wrap:anywhere}.track-copy small{color:var(--scene-muted);font-size:10px}.plot-client-details{position:absolute;right:14px;bottom:42px;z-index:4;width:min(520px,calc(100% - 390px));min-width:230px}
.candle-tools{position:absolute;inset:12px 12px auto;display:flex;align-items:center;justify-content:space-between;gap:12px;z-index:3;font-size:11px}.candle-tools>div{display:flex;gap:6px;flex-wrap:wrap;justify-content:flex-end}.candle-tools button{border-radius:8px;padding:6px 9px;color:var(--scene-muted)}.candle-tools button:hover{background:#8797b512}.candle-tools button[aria-pressed=true]{color:var(--scene-ink);background:#4d7bfa15}.candle-score-label{white-space:normal;line-height:1.5;color:var(--scene-muted)}.candle-tools>.candle-score-heading{display:grid;gap:6px;justify-items:start;min-width:0}.candle-series-legend{display:flex;align-items:center;gap:14px;font-size:10px;color:var(--scene-muted)}.candle-series-legend>span{display:inline-flex;align-items:center;gap:5px}.candle-series-legend i{width:7px;height:11px;border:1px solid currentColor;background:currentColor;border-radius:1px}.candle-series-legend i.hollow{background:transparent}
.candle-host,.candle-labels{position:absolute;inset:46px 0 32px;outline-offset:-3px}.candle-host{touch-action:none;cursor:grab}.candle-host:active{cursor:grabbing}.candle-host :deep(canvas){display:block;width:100%;height:100%}.candle-labels{pointer-events:none;overflow:hidden}.candle-labels span{position:absolute;transform:translate(-50%,-50%);white-space:nowrap;font-size:10px;color:var(--scene-muted);text-shadow:0 1px 5px var(--scene-bg)}.candle-labels .label-selected{padding:3px 6px;max-width:210px;white-space:normal;color:var(--scene-ink);font-weight:600}
.candle-scene-message{position:absolute;inset:45% 20px auto;text-align:center;color:var(--scene-muted);font-size:13px}.candle-help{position:absolute;bottom:8px;left:20px;right:20px;font-size:10px;text-align:center;color:var(--scene-muted);pointer-events:none}.candle-skeleton{position:absolute;inset:80px 10% 80px;display:flex;align-items:flex-end;justify-content:center;gap:5%;opacity:.5}.candle-skeleton>*{flex:1}
.candle-readout{pointer-events:none;position:absolute;z-index:4;bottom:42px;left:18px;width:min(342px,calc(100% - 36px));padding:16px 18px;background:color-mix(in srgb,var(--scene-bg) 92%,transparent);box-shadow:0 10px 40px #17243e12;border-radius:14px;backdrop-filter:blur(16px);font-size:11px}.candle-selected-heading{display:flex;align-items:center;gap:8px}.candle-selected-heading strong{min-width:0;overflow-wrap:anywhere;font-weight:600}.candle-selected-heading time{margin-left:auto;white-space:nowrap;color:var(--scene-muted);font-size:10px}.candle-details{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:16px 20px;margin-top:16px}.candle-details dt{font-size:10px;color:var(--scene-muted)}.candle-details dd{margin-top:5px;font-size:25px;line-height:1.15;font-weight:650;font-variant-numeric:tabular-nums;letter-spacing:-.7px}.candle-low-sample{display:block;margin-top:12px;font-size:10px;color:#d39a38}.candle-missing{margin-top:12px;color:var(--scene-muted)}
button:focus-visible,.candle-host:focus-visible{outline:2px solid #4d7bfa;outline-offset:2px}button:disabled{cursor:default}
@media(max-width:1000px){.monitor-candle-scene{grid-template-columns:minmax(0,1fr) 250px}.candle-tracks{padding-left:12px}.candle-tools{left:8px;right:8px;gap:4px}.candle-tools button{padding:5px 6px;font-size:10px}}
@media(max-width:1100px){.plot-client-details{width:min(380px,calc(100% - 24px))}.candle-readout{bottom:258px}}
@media(max-width:640px){.monitor-candle-scene{grid-template-columns:minmax(0,1fr) 140px;height:calc(100dvh - 128px);min-height:640px}.candle-tracks{padding-left:8px}.track-brand-heading{font-size:10px;gap:5px}.candle-track{gap:6px;padding:8px 4px}.track-copy strong{font-size:10px}.track-copy small{font-size:9px}.plot-client-details{right:6px;bottom:32px;width:calc(100% - 12px);min-width:0}.plot-client-details :deep(.cache-clients-panel){padding:10px 8px}.candle-tools{flex-direction:column;align-items:flex-start;gap:6px}.candle-tools>div{gap:2px}.candle-score-label{font-size:10px}.candle-host,.candle-labels{top:112px}.candle-help{font-size:8px;left:6px;right:6px}.candle-readout{bottom:258px;left:8px;width:calc(100% - 16px);padding:12px}.candle-selected-heading{flex-wrap:wrap;gap:5px}.candle-selected-heading time{width:100%;margin-left:0}.candle-details{gap:12px 8px}.candle-details dd{font-size:20px}.candle-details dt{font-size:9px}}
</style>
