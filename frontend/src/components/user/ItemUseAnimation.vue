<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import PointsAssetPreview from './PointsAssetPreview.vue'
import { itemAnchorPoint, resolveItemAnimationTarget, visibleItemAnchor, type AnimationPoint, type ItemAnimationTarget } from '@/utils/itemAnimation'

const props = defineProps<{ cover: string; asset: string; target: ItemAnimationTarget; kind: string; label: string; origin?: AnimationPoint; preview?: boolean }>()
const emit = defineEmits<{ complete: []; arrived: [] }>()
const flying = ref<HTMLElement | null>(null)
const arrived = ref(false)
const positioned = ref(false)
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
  const target = visibleItemAnchor(resolveItemAnimationTarget(props.target, props.kind), props.preview ? document.querySelector('[data-item-animation-preview]') || document : document)
  destination.value = target ? itemAnchorPoint(target) : { x: innerWidth / 2, y: innerHeight / 2 }
  await nextTick()
  if (stopped) return
  positioned.value = true
  const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches
  if (props.preview && target?.animate && !reduced) highlight = target.animate([{ outline: '3px solid #8b9bfa', outlineOffset: '5px' }, { outline: '3px solid #8b9bfa', outlineOffset: '5px' }], { duration: 550 })
  if (!reduced && flying.value?.animate) {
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
    <div class="item-use-overlay" data-testid="item-use-animation" :data-phase="arrived ? 'playing' : 'flying'" :data-preview="!!preview">
      <div v-if="!arrived" ref="flying" class="item-use-flight" :style="{ visibility: positioned ? 'visible' : 'hidden' }"><div><PointsAssetPreview :asset="cover" /></div></div>
      <div v-else class="item-use-result" :style="{ left: destination.x + 'px', top: destination.y + 'px' }">
        <div class="item-use-art"><PointsAssetPreview :asset="asset" animation once :fallback-asset="cover" @complete="finish" /></div>
        <p role="status">{{ label }}</p>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.item-use-overlay{position:fixed;inset:0;z-index:12000;pointer-events:none;overflow:hidden}.item-use-flight{position:absolute;left:0;top:0;width:0;height:0}.item-use-flight>div{width:64px;height:64px;transform:translate(-50%,-50%);filter:drop-shadow(0 4px 12px #8595df66)}.item-use-result{position:absolute;transform:translate(-50%,-50%);display:grid;justify-items:center}.item-use-art{width:160px;height:160px;filter:drop-shadow(0 6px 18px #8595df66)}.item-use-result p{position:absolute;top:60%;min-width:100px;max-width:220px;margin:0;padding:6px 12px;border-radius:12px;background:#fff;color:#344078;box-shadow:0 3px 20px #0002;text-align:center;font-weight:600;font-size:13px}.dark .item-use-result p{background:#23283a;color:#d4dcff}
</style>
