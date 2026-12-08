<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { formatAirdropCountdown } from './countdown'

const props = defineProps<{ remaining: number; belowNavigation?: boolean }>()
defineEmits<{ open: [] }>()
const navigationBottom = ref(0)
let observer: ResizeObserver | undefined
async function measureNavigation() {
  observer?.disconnect()
  await nextTick()
  if (!props.belowNavigation) { navigationBottom.value = 0; return }
  const navigation = document.querySelector('.tf-nav-bar')
  if (!navigation) return
  const measure = () => { navigationBottom.value = Math.max(0, navigation.getBoundingClientRect().bottom) }
  measure()
  observer = new ResizeObserver(measure)
  observer.observe(navigation)
}
watch(() => props.belowNavigation, measureNavigation, { flush: 'post' })
onMounted(measureNavigation)
onBeforeUnmount(() => observer?.disconnect())
</script>

<template>
  <aside class="airdrop-arrival" :style="belowNavigation ? { top: `max(${navigationBottom + 12}px, env(safe-area-inset-top))` } : undefined" aria-label="空投抵达提醒" data-testid="airdrop-arrival-banner">
    <button type="button" class="arrival-strip" aria-label="查看本场空投物资清单" aria-haspopup="dialog" @click="$emit('open')">
      <svg class="arrival-icon" viewBox="0 0 48 48" fill="none" aria-hidden="true">
        <path d="M5 22a19 19 0 0 1 38 0M5 22q6-7 12 0 7-7 14 0 6-7 12 0M24 3c-7 5-9 12-7 19M24 3c7 5 9 12 7 19M5 22l14 14m24-14L29 36M17 22l5 14m9-14-5 14" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" />
        <path d="M17 35h14v10H17zM21 35v10m6-10v10" stroke="currentColor" stroke-width="1.5" />
      </svg>
      <span class="arrival-content">
        <span class="arrival-channel"><i /> 空投补给预警 · 点击查看物资</span>
        <span class="arrival-message">空投补给箱将于 <time role="timer" aria-live="off" :aria-label="`距离空投抵达还有 ${remaining} 秒`">{{ formatAirdropCountdown(remaining) }}</time> 后到达<span class="arrival-ready">，做好准备</span></span>
      </span>
      <span class="arrival-marker" aria-hidden="true">TF<br />↗</span>
    </button>
  </aside>
</template>

<style scoped>
@font-face{font-family:BlackOpsOne;src:url('/tokenfree/fonts/BlackOpsOne-Regular.ttf') format('truetype');font-display:swap}
.airdrop-arrival{position:fixed;top:max(12px,env(safe-area-inset-top));left:50%;transform:translateX(-50%);z-index:2100;width:max-content;max-width:calc(100vw - 24px);filter:drop-shadow(0 6px 16px #0005)}
.arrival-strip{width:100%;cursor:pointer;font-family:inherit;text-align:left}.arrival-strip:hover{border-color:#d4df9e}.arrival-strip:focus-visible{outline:3px solid #f0e2a5;outline-offset:-4px}
.arrival-strip{box-sizing:border-box;display:flex;align-items:center;gap:14px;padding:12px 20px 12px 16px;border:1px solid #8b9b5e;background:repeating-linear-gradient(0deg,transparent,transparent 3px,#ffffff03 4px),linear-gradient(120deg,#293322f5,#0c160ff5);color:#c1ce9b;clip-path:polygon(10px 0,100% 0,100% calc(100% - 10px),calc(100% - 10px) 100%,0 100%,0 10px)}
.arrival-icon{flex-shrink:0;width:36px;height:40px;color:#c3cd96}.arrival-content{min-width:0}.arrival-channel{display:flex;align-items:center;gap:6px;margin-bottom:4px;color:#97a87b;font-size:9px;letter-spacing:2px}.arrival-channel i{width:5px;height:5px;background:#c4d28c;box-shadow:0 0 8px #c4d28c80;animation:arrival-signal 2s ease-in-out infinite}.arrival-message{margin:0;color:#dce1c4;font-size:13px;line-height:1.6;white-space:nowrap}.arrival-message time{display:inline-block;margin:0 6px;color:#f0e2a5;font:20px BlackOpsOne,monospace;font-variant-numeric:tabular-nums;letter-spacing:1px;vertical-align:-1px}.arrival-ready{color:#a7b58c}.arrival-marker{align-self:stretch;display:flex;align-items:center;padding-left:14px;border-left:1px solid #8c9d5938;color:#8f9f73;font:11px/1.5 monospace;text-align:center;letter-spacing:2px}
@keyframes arrival-signal{50%{opacity:.35}}
@media(max-width:540px){.airdrop-arrival{top:max(8px,env(safe-area-inset-top))}.arrival-strip{gap:9px;padding:10px 14px 10px 11px}.arrival-icon{width:28px;height:34px}.arrival-message{font-size:11px;white-space:normal}.arrival-message time{margin:0 3px;font-size:18px;white-space:nowrap}.arrival-ready,.arrival-marker{display:none}.arrival-channel{font-size:8px;letter-spacing:1px}}
@media(prefers-reduced-motion:reduce){.arrival-channel i{animation:none}}
</style>
