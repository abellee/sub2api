<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import PointsAssetPreview from './PointsAssetPreview.vue'
import { itemAnchorPoint, resolveItemAnimationTarget, visibleItemAnchor, type AnimationPoint, type ItemAnimationTarget } from '@/utils/itemAnimation'

const props = defineProps<{ cover: string; asset: string; target: ItemAnimationTarget; kind: string; origin?: AnimationPoint; preview?: boolean }>()
const corner = props.target === 'bottom_right'
const emit = defineEmits<{ complete: []; arrived: [] }>()
const flying = ref<HTMLElement | null>(null)
const arrived = ref(false)
const positioned = ref(false)
const anchored = ref(false)
const destination = ref<AnimationPoint>({ x: innerWidth / 2, y: innerHeight / 2 })
let flight: Animation | undefined, highlight: Animation | undefined
let timer: ReturnType<typeof setTimeout> | undefined
let stopped = false
function finish() {
  if (stopped) return
  stopped = true
  clearTimeout(timer); flight?.cancel(); highlight?.cancel()
  emit('complete')
}
onBeforeUnmount(() => { stopped = true; clearTimeout(timer); flight?.cancel(); highlight?.cancel() })
onMounted(async () => {
  if (props.target === 'none') {
    emit('arrived')
    finish()
    return
  }
  const target = visibleItemAnchor(resolveItemAnimationTarget(props.target, props.kind), props.preview ? document.querySelector('[data-item-animation-preview]') || document : document)
  destination.value = target ? itemAnchorPoint(target) : { x: innerWidth / 2, y: innerHeight / 2 }
  anchored.value = !!target
  await nextTick()
  if (stopped) return
  positioned.value = true
  const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches
  if (props.preview && target?.animate && !reduced) highlight = target.animate([{ outline: '3px solid #8b9bfa', outlineOffset: '5px' }, { outline: '3px solid #8b9bfa', outlineOffset: '5px' }], { duration: 550 })
  if (!corner && !reduced && flying.value?.animate) {
    const start = props.origin || { x: innerWidth / 2, y: innerHeight * .65 }
    const end = destination.value
    flight = flying.value.animate([
      { transform: `translate(${start.x}px, ${start.y}px) scale(1)` },
      { transform: `translate(${(start.x + end.x) / 2}px, ${Math.min(start.y, end.y) - 50}px) scale(.85)`, offset: .55 },
      { transform: `translate(${end.x}px, ${end.y}px) scale(.65)` }
    ], { duration: 550, easing: 'ease-in-out', fill: 'forwards' })
    try { await flight.finished } catch { return }
  }
  if (stopped) return
  arrived.value = true
  emit('arrived')
  if (target?.animate && !reduced) highlight = target.animate([{ outline: '3px solid transparent', outlineOffset: '5px' }, { outline: '3px solid #8b9bfa', outlineOffset: '5px' }, { outline: '3px solid transparent', outlineOffset: '5px' }], { duration: 1600 })
  // SVGs have no completion callback; Lottie ends on its own, with a timeout for failed assets.
  timer = setTimeout(finish, reduced ? 800 : 8000)
})
</script>

<template>
  <Teleport to="body">
    <div v-if="target !== 'none'" class="item-use-overlay" data-testid="item-use-animation" :data-phase="arrived ? 'playing' : 'flying'" :data-preview="!!preview">
      <div v-if="!arrived" ref="flying" class="item-use-flight" :class="{ 'item-use-flight-anchored': anchored }" :style="{ visibility: positioned ? 'visible' : 'hidden' }"><div><PointsAssetPreview :asset="cover" /></div></div>
      <div v-else class="item-use-result" :class="{ 'item-use-anchored': anchored, 'item-use-corner': corner }" :style="corner ? undefined : { left: destination.x + 'px', top: destination.y + 'px' }">
        <div class="item-use-art"><PointsAssetPreview :asset="asset" animation once :align-bottom="anchored" :fallback-asset="cover" @complete="finish" /></div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.item-use-overlay{position:fixed;inset:0;z-index:12000;pointer-events:none;overflow:hidden}.item-use-flight{position:absolute;left:0;top:0;width:0;height:0}.item-use-flight>div{width:64px;height:64px;transform:translate(-50%,-50%);filter:drop-shadow(0 4px 12px #8595df66)}.item-use-result{position:absolute;transform:translate(-50%,-50%);display:grid;justify-items:center}.item-use-art{width:160px;height:160px;filter:drop-shadow(0 6px 18px #8595df66)}.item-use-flight-anchored>div{transform:translate(-50%,-100%)}.item-use-anchored{transform:translate(-50%,-100%)}.item-use-anchored :deep(img){object-position:center bottom}
.item-use-corner{right:max(16px,env(safe-area-inset-right));bottom:max(16px,env(safe-area-inset-bottom));transform:none}.item-use-corner .item-use-art{width:min(160px,calc(100vw - 32px));height:min(160px,calc(100vh - 32px))}
</style>
