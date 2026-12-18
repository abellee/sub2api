<template>
  <span ref="label" class="middle-ellipsis" :title="text" :aria-label="text">{{ displayText }}</span>
</template>

<script lang="ts">
let context: CanvasRenderingContext2D | null = null
</script>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'

const props = defineProps<{ text: string }>()
const label = ref<HTMLElement>()
const displayText = ref(props.text)
let observer: ResizeObserver | undefined

function fitText() {
  const el = label.value
  const text = props.text || ''
  displayText.value = text
  if (!el?.clientWidth || !text) return
  context ??= document.createElement('canvas').getContext('2d')
  if (!context) return
  const style = getComputedStyle(el)
  context.font = `${style.fontWeight} ${style.fontSize} ${style.fontFamily}`
  const width = el.clientWidth
  if (context.measureText(text).width <= width) return

  const chars = Array.from(text)
  const shorten = (count: number) =>
    chars.slice(0, Math.ceil(count / 2)).join('') + '...' + chars.slice(chars.length - Math.floor(count / 2)).join('')
  let low = 0
  let high = chars.length - 1
  while (low < high) {
    const mid = Math.ceil((low + high) / 2)
    if (context.measureText(shorten(mid)).width <= width) low = mid
    else high = mid - 1
  }
  displayText.value = shorten(low)
}

watch(() => props.text, fitText, { flush: 'post' })
onMounted(() => {
  if (typeof ResizeObserver === 'undefined') return fitText()
  observer = new ResizeObserver(fitText)
  observer.observe(label.value!)
})
onBeforeUnmount(() => observer?.disconnect())
</script>

<style scoped>
.middle-ellipsis { flex: 1; min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
</style>
