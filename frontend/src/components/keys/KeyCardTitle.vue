<template>
  <span ref="label" class="key-card-title" :title="name" :aria-label="name">{{ displayName }}</span>
</template>

<script lang="ts">
let context: CanvasRenderingContext2D | null = null
</script>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'

const props = defineProps<{ name: string }>()
const label = ref<HTMLElement>()
const displayName = ref(props.name)
let observer: ResizeObserver | undefined

function fitTitle() {
  const el = label.value
  const name = props.name || ''
  displayName.value = name
  if (!el?.clientWidth || !name) return
  context ??= document.createElement('canvas').getContext('2d')
  if (!context) return
  const style = getComputedStyle(el)
  context.font = `${style.fontWeight} ${style.fontSize} ${style.fontFamily}`
  const width = el.clientWidth
  if (context.measureText(name).width <= width) return

  const chars = Array.from(name)
  const shorten = (count: number) =>
    chars.slice(0, Math.ceil(count / 2)).join('') + '...' + chars.slice(chars.length - Math.floor(count / 2)).join('')
  let low = 0
  let high = chars.length - 1
  while (low < high) {
    const mid = Math.ceil((low + high) / 2)
    if (context.measureText(shorten(mid)).width <= width) low = mid
    else high = mid - 1
  }
  displayName.value = shorten(low)
}

watch(() => props.name, fitTitle, { flush: 'post' })
onMounted(() => {
  if (typeof ResizeObserver === 'undefined') return fitTitle()
  observer = new ResizeObserver(fitTitle)
  observer.observe(label.value!)
})
onBeforeUnmount(() => observer?.disconnect())
</script>

<style scoped>
.key-card-title { flex: 1; min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
</style>
