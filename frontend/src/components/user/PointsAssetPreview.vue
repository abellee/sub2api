<script setup lang="ts">
import { nextTick, onBeforeUnmount, ref, watch } from 'vue'
import type { AnimationItem } from 'lottie-web'
import { useI18n } from 'vue-i18n'
import { fetchPointsAnimation, pointsAssetURL } from '@/api/pointsShop'

const props = defineProps<{ asset: string; animation?: boolean; fallbackAsset?: string; once?: boolean; alignBottom?: boolean }>()
const emit = defineEmits<{ complete: [] }>()
let stillTimer: ReturnType<typeof setTimeout> | undefined
function stillLoaded() { if (props.once) { clearTimeout(stillTimer); stillTimer = setTimeout(() => emit('complete'), 1800) } }
const { t } = useI18n()
const container = ref<HTMLElement | null>(null)
const isLottie = ref(false)
const failed = ref(false)
const loading = ref(false)
let player: AnimationItem | undefined
let version = 0
watch(() => [props.asset, props.animation, props.once], async () => {
  clearTimeout(stillTimer)
  const current = ++version
  player?.destroy(); player = undefined
  isLottie.value = false; failed.value = false; loading.value = false
  if (!props.asset || !props.animation) return
  loading.value = true
  try {
    const data = await fetchPointsAnimation(props.asset)
    if (current !== version || !data || typeof data !== 'object') return
    isLottie.value = true
    await nextTick()
    const { default: lottie } = await import('lottie-web/build/player/lottie_light')
    if (current !== version || !container.value) return
    player = lottie.loadAnimation({ container: container.value, renderer: 'svg', loop: !props.once, autoplay: !window.matchMedia('(prefers-reduced-motion: reduce)').matches, animationData: data, rendererSettings: { preserveAspectRatio: props.alignBottom ? 'xMidYMax meet' : 'xMidYMid meet' } })
    if (props.once) {
      player.addEventListener('complete', () => { if (current === version) emit('complete') })
      if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) stillLoaded()
    }
    player.addEventListener('data_failed', () => { if (current === version) failed.value = true })
  } catch { if (current === version) failed.value = true }
  finally { if (current === version) loading.value = false }
}, { immediate: true })
onBeforeUnmount(() => { version++; clearTimeout(stillTimer); player?.destroy() })
</script>

<template>
  <div class="points-asset-preview">
    <img v-if="failed && fallbackAsset" :src="pointsAssetURL(fallbackAsset)" alt="" @load="stillLoaded" />
    <span v-else-if="failed" role="status" class="text-xs text-gray-500">{{ t('common.pointsCatalog.previewError') }}</span>
    <div v-else-if="isLottie" ref="container" class="points-animation" :aria-label="t('common.pointsCatalog.animation')" role="img"></div>
    <img v-else-if="asset && !loading" :src="pointsAssetURL(asset)" alt="" @load="stillLoaded" @error="failed = true" />
  </div>
</template>

<style scoped>
.points-asset-preview{display:flex;align-items:center;justify-content:center;width:100%;height:100%;min-width:0;overflow:hidden}.points-asset-preview img,.points-animation{width:100%;height:100%;object-fit:contain}.points-animation :deep(svg){max-width:100%;max-height:100%}
</style>
