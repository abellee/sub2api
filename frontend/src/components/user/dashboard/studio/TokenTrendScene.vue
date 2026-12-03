<template>
  <div class="token-trend-scene">
    <div class="trend-heading"><h3>{{ t('dashboard.tokenUsageTrend') }}</h3><button v-if="trendData.length && !loading && !unavailable" type="button" @click="resetView">{{ t('dashboard.studio.resetView') }}</button></div>
    <StudioChartSkeleton v-if="loading" class="trend-loading" kind="trend" />
    <template v-else-if="trendData.length">
      <div class="trend-layout">
        <div class="trend-plot">
          <div class="trend-scale" aria-hidden="true"><span v-for="tick in [...tokenScale.ticks].reverse()" :key="tick">{{ formatTokensK(tick) }}</span></div>
          <div class="trend-scale percent-scale" aria-hidden="true"><span v-for="tick in [100, 80, 60, 40, 20, 0]" :key="tick">{{ tick }}%</span></div>
          <div ref="host" class="trend-host" role="img" tabindex="0" :aria-label="t('usage.trend3d')" @pointermove="onPointerMove" @keydown="onKeydown" />
          <p v-if="unavailable" class="trend-unavailable">{{ t('usage.trend3dUnavailable') }}</p>
          <div class="trend-dates"><span>{{ trendData[0].date }}</span><span>{{ trendData.at(-1)?.date }}</span></div>
        </div>
        <div class="trend-legend" :aria-label="t('dashboard.tokenUsageTrend')">
          <button v-for="(series, index) in seriesData" :key="series.label" type="button" :aria-pressed="!hidden.includes(index)" :class="{ muted: hidden.includes(index) }" @click="toggle(index)">
            <i :style="{ background: series.color }" aria-hidden="true"></i><span>{{ t(series.label) }}</span>
          </button>
        </div>
      </div>
      <div class="trend-readout" aria-live="polite">
        <span>{{ trendData[selected]?.date }}</span>
        <span v-for="(series, index) in seriesData" v-show="!hidden.includes(index)" :key="series.label" :title="t(series.label)">
          <i :style="{ background: series.color }" aria-hidden="true"></i>{{ series.percent ? `${series.values[selected]?.toFixed(1)}%` : formatTokensK(series.values[selected] ?? 0) }}
        </span>
      </div>
    </template>
    <div v-else class="trend-status">{{ t('dashboard.noDataAvailable') }}</div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { AmbientLight, BufferGeometry, CatmullRomCurve3, Color, DirectionalLight, DoubleSide, ExtrudeGeometry, Group, Line, LineBasicMaterial, Mesh, MeshPhysicalMaterial, MOUSE, OrthographicCamera, Plane, Raycaster, Scene, Shape, SphereGeometry, TubeGeometry, Vector2, Vector3, WebGLRenderer } from 'three'
import { OrbitControls } from 'three/addons/controls/OrbitControls.js'
import { useTheme } from '@/composables/useTheme'
import { formatTokensK } from '@/utils/format'
import type { TrendDataPoint } from '@/types'
import { tokenTrendScale } from './tokenTrendScale'
import StudioChartSkeleton from './StudioChartSkeleton.vue'

const props = defineProps<{ trendData: TrendDataPoint[]; loading?: boolean }>()
const { t } = useI18n()
const { isDark } = useTheme()
const host = ref<HTMLDivElement>()
const unavailable = ref(false)
const hidden = ref<number[]>([])
const selected = ref(0)
const finite = (value: number) => Number.isFinite(value) ? Math.max(0, value) : 0
const seriesData = computed(() => [
  { label: 'dashboard.input', color: '#3b82f6', values: props.trendData.map(p => finite(p.input_tokens)), percent: false },
  { label: 'dashboard.output', color: '#10b981', values: props.trendData.map(p => finite(p.output_tokens)), percent: false },
  { label: 'dashboard.studio.cacheCreation', color: '#f59e0b', values: props.trendData.map(p => finite(p.cache_creation_tokens)), percent: false },
  { label: 'dashboard.studio.cacheRead', color: '#06b6d4', values: props.trendData.map(p => finite(p.cache_read_tokens)), percent: false },
  { label: 'dashboard.studio.cacheHitRate', color: '#8b5cf6', values: props.trendData.map(p => {
    const total = finite(p.input_tokens) + finite(p.cache_creation_tokens) + finite(p.cache_read_tokens)
    return total ? finite(p.cache_read_tokens) / total * 100 : 0
  }), percent: true }
])
const tokenScale = computed(() => tokenTrendScale(seriesData.value.filter((s, i) => !s.percent && !hidden.value.includes(i)).flatMap(s => s.values)))
let renderer: WebGLRenderer | undefined
let camera: OrthographicCamera | undefined
let observer: ResizeObserver | undefined
let controls: OrbitControls | undefined
let interacting = false
const scene = new Scene()
const geometry = new Group()
const cursor = new Group()
const raycaster = new Raycaster()
const pointer = new Vector2()
const hoverPlane = new Plane(new Vector3(0, 0, 1), .6)
const hoverPoint = new Vector3()
scene.add(geometry, cursor, new AmbientLight('#ffffff', 1.8))
const light = new DirectionalLight('#ffffff', 2)
light.position.set(-2, 6, 5)
scene.add(light)

function render() { if (renderer && camera) renderer.render(scene, camera) }
function resetView() {
  if (!camera || !controls) return
  camera.position.set(1.7, 3.5, 9)
  camera.zoom = 1
  camera.updateProjectionMatrix()
  controls.target.set(0, 1.35, -.6)
  controls.update()
  render()
}
function clearGeometry(group = geometry) {
  group.traverse(object => {
    if (object instanceof Mesh || object instanceof Line) {
      object.geometry.dispose()
      const materials = Array.isArray(object.material) ? object.material : [object.material]
      materials.forEach(material => material.dispose())
    }
  })
  group.clear()
}
function xAt(index: number) { return props.trendData.length > 1 ? index / (props.trendData.length - 1) * 6 - 3 : 0 }
function line(points: Vector3[], color: string) {
  geometry.add(new Line(new BufferGeometry().setFromPoints(points), new LineBasicMaterial({ color, transparent: true, opacity: .35 })))
}
function rebuild() {
  if (!renderer) return
  clearGeometry()
  const grid = isDark.value ? '#66718d' : '#bdc8df'
  tokenScale.value.ticks.forEach((_, index, ticks) => {
    const y = index / (ticks.length - 1) * 2.8
    line([new Vector3(-3, y, -1.5), new Vector3(3, y, -1.5)], grid)
  })
  for (let index = 0; index <= 6; index++) line([new Vector3(index - 3, 0, -1.5), new Vector3(index - 3, 0, .2)], grid)
  line([new Vector3(-3, 0, -1.5), new Vector3(-3, 2.8, -1.5)], grid)
  seriesData.value.forEach((series, seriesIndex) => {
    if (hidden.value.includes(seriesIndex)) return
    const z = -seriesIndex * .28
    const scale = tokenScale.value
    const points = series.values.map((value, index) => new Vector3(xAt(index), (series.percent ? value / 100 : (value - scale.min) / (scale.max - scale.min)) * 2.8, z))
    const material = new MeshPhysicalMaterial({ color: series.color, roughness: .28, clearcoat: .5, emissive: new Color(series.color), emissiveIntensity: isDark.value ? .15 : .03 })
    if (points.length === 1) {
      const point = new Mesh(new SphereGeometry(.055, 12, 8), material)
      point.position.copy(points[0]); geometry.add(point)
    } else if (points.length > 1) {
      const curve = new CatmullRomCurve3(points, false, 'centripetal')
      geometry.add(new Mesh(new TubeGeometry(curve, Math.min(800, Math.max(32, points.length * 8)), .018, 6, false), material))
      const shape = new Shape()
      shape.moveTo(points[0].x, 0)
      for (const point of curve.getPoints(Math.min(400, Math.max(32, points.length * 4)))) shape.lineTo(point.x, Math.max(0, point.y))
      shape.lineTo(points.at(-1)!.x, 0)
      shape.closePath()
      const area = new Mesh(new ExtrudeGeometry(shape, { depth: .035, bevelEnabled: false }), new MeshPhysicalMaterial({ color: series.color, transparent: true, opacity: isDark.value ? .2 : .13, side: DoubleSide, depthWrite: false }))
      area.position.z = z - .04
      geometry.add(area)
    }
  })
  updateCursor()
}
function updateCursor() {
  clearGeometry(cursor)
  const x = xAt(selected.value)
  cursor.add(new Line(new BufferGeometry().setFromPoints([new Vector3(x, 0, .25), new Vector3(x, 2.8, .25)]), new LineBasicMaterial({ color: isDark.value ? '#e9edfa' : '#69748d', transparent: true, opacity: .35 })))
  render()
}
function toggle(index: number) {
  hidden.value = hidden.value.includes(index) ? hidden.value.filter(i => i !== index) : [...hidden.value, index]
}
function onPointerMove(event: PointerEvent) {
  if (!host.value || !camera || interacting || event.buttons) return
  const box = host.value.getBoundingClientRect()
  pointer.set((event.clientX - box.left) / box.width * 2 - 1, -(event.clientY - box.top) / box.height * 2 + 1)
  raycaster.setFromCamera(pointer, camera)
  if (raycaster.ray.intersectPlane(hoverPlane, hoverPoint)) selected.value = Math.max(0, Math.min(props.trendData.length - 1, Math.round((hoverPoint.x + 3) / 6 * (props.trendData.length - 1))))
}
function onKeydown(event: KeyboardEvent) {
  if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return
  event.preventDefault()
  const next = event.key === 'Home' ? 0 : event.key === 'End' ? props.trendData.length - 1 : selected.value + (event.key === 'ArrowRight' ? 1 : -1)
  selected.value = Math.max(0, Math.min(props.trendData.length - 1, next))
}
function contextLost(event: Event) { event.preventDefault(); unavailable.value = true }
function contextRestored() { unavailable.value = false; rebuild() }
function dispose() {
  observer?.disconnect(); observer = undefined
  controls?.dispose(); controls = undefined
  interacting = false
  renderer?.domElement.removeEventListener('webglcontextlost', contextLost)
  renderer?.domElement.removeEventListener('webglcontextrestored', contextRestored)
  clearGeometry()
  clearGeometry(cursor)
  renderer?.dispose(); renderer?.domElement.remove(); renderer = undefined
}
watch([() => props.trendData, () => props.loading], async () => {
  selected.value = Math.max(0, props.trendData.length - 1)
  await nextTick()
  if (!host.value) { dispose(); return }
  if (!renderer) {
    try { renderer = new WebGLRenderer({ alpha: true, antialias: true }) } catch { unavailable.value = true; return }
    unavailable.value = false
    renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2))
    host.value.appendChild(renderer.domElement)
    renderer.domElement.addEventListener('webglcontextlost', contextLost)
    renderer.domElement.addEventListener('webglcontextrestored', contextRestored)
    camera = new OrthographicCamera(-4, 4, 3.4, -1.4, .1, 100)
    controls = new OrbitControls(camera, renderer.domElement)
    controls.enablePan = false
    controls.enableDamping = false
    controls.minZoom = .5
    controls.maxZoom = 3
    controls.minPolarAngle = .15
    controls.maxPolarAngle = Math.PI / 2 - .08
    controls.mouseButtons = { LEFT: MOUSE.ROTATE, MIDDLE: MOUSE.DOLLY, RIGHT: null as unknown as MOUSE }
    controls.addEventListener('change', render)
    controls.addEventListener('start', () => { interacting = true })
    controls.addEventListener('end', () => { interacting = false })
    resetView()
    observer = new ResizeObserver(() => {
      if (!host.value || !renderer || !camera) return
      const { width, height } = host.value.getBoundingClientRect()
      if (!width || !height) return
      const halfHeight = Math.max(2.1, 3.6 * height / width)
      camera.left = -3.6; camera.right = 3.6; camera.top = halfHeight; camera.bottom = -halfHeight
      camera.updateProjectionMatrix(); renderer.setSize(width, height); render()
    })
    observer.observe(host.value)
  }
  rebuild()
}, { immediate: true, flush: 'post' })
watch([hidden, isDark], rebuild)
watch(selected, updateCursor)
onBeforeUnmount(dispose)
</script>

<style scoped>
.token-trend-scene { min-width: 0; color: var(--studio-ink); }
.trend-heading { display: flex; align-items: center; justify-content: space-between; gap: 12px; height: 28px; margin-bottom: 14px; }
.trend-heading h3 { font-size: 13px; font-weight: 500; }
.trend-heading button { padding: 5px 9px; border-radius: 9px; background: transparent; font-size: 10px; color: var(--studio-muted); }
.trend-heading button:hover { color: var(--studio-ink); background: var(--tf-console-hover); }
.trend-layout { display: grid; grid-template-columns: minmax(0, 1fr) 108px; gap: 12px; height: 208px; }
.trend-plot { position: relative; min-width: 0; min-height: 0; height: 208px; }
.trend-host { position: absolute; inset: 0 26px 24px 35px; outline-offset: -2px; cursor: grab; touch-action: none; }
.trend-host:active { cursor: grabbing; }
.trend-host :deep(canvas) { display: block; width: 100%; height: 100%; }
.trend-scale { position: absolute; top: 20px; bottom: 40px; left: 0; display: flex; flex-direction: column; justify-content: space-between; font-size: 10px; color: var(--studio-muted); font-variant-numeric: tabular-nums; }
.percent-scale { left: auto; right: 0; color: #8b5cf6; }
.trend-dates { position: absolute; bottom: 0; left: 35px; right: 0; display: flex; justify-content: space-between; gap: 8px; color: var(--studio-muted); font-size: 10px; }
.trend-dates span { overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
.trend-legend { display: flex; flex-direction: column; justify-content: center; gap: 14px; }
.trend-legend button { display: flex; align-items: center; gap: 7px; text-align: left; font-size: 11px; color: var(--studio-muted); }
.trend-legend .muted { opacity: .35; text-decoration: line-through; }
.trend-legend i, .trend-readout i { display: inline-block; flex-shrink: 0; width: 7px; height: 7px; border-radius: 50%; }
.trend-readout { display: flex; align-items: center; justify-content: center; flex-wrap: wrap; gap: 6px 12px; min-height: 28px; margin-top: 6px; font-size: 10px; color: var(--studio-muted); font-variant-numeric: tabular-nums; text-align: center; }
.trend-readout span { display: inline-flex; align-items: center; gap: 5px; }
.trend-status { height: 236px; display: grid; place-items: center; font-size: 12px; color: var(--studio-muted); }
.trend-loading :deep(.trend-placeholder) { display: grid; grid-template-columns: minmax(0, 1fr) 108px; grid-template-rows: minmax(0, 1fr) 14px; gap: 12px; height: 242px; }
.trend-loading :deep(.legend-chips) { grid-column: 2; grid-row: 1; flex-direction: column; flex-wrap: nowrap; justify-content: center; gap: 14px; }
.trend-loading :deep(.plot-placeholder) { grid-column: 1; grid-row: 1; padding-top: 20px; }
.trend-loading :deep(.axis-placeholder) { grid-column: 1; grid-row: 2; gap: 8px; overflow: hidden; }
.trend-unavailable { position: absolute; top: 35%; left: 40px; right: 0; text-align: center; color: var(--studio-muted); font-size: 12px; }
button:focus-visible, .trend-host:focus-visible { outline: 2px solid var(--tf-console-active-ink); outline-offset: 3px; border-radius: 5px; }
@media(max-width:640px) { .trend-layout { grid-template-columns: minmax(0, 1fr) 94px; gap: 6px; }.trend-loading :deep(.trend-placeholder) { grid-template-columns: minmax(0, 1fr) 94px; gap: 6px; }.trend-legend button { font-size: 10px; }.trend-dates { font-size: 9px; } }
</style>
