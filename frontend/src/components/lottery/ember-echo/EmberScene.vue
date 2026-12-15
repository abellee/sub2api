<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import EmberRewardDialog from './EmberRewardDialog.vue'
import { mountCosmicRuins } from './scene'
import type { sceneAudio } from './audio'
import { chestSequence, type ChestOptions } from './chestSequence'

const props = defineProps<{ active: boolean; runId: string; chestOptions?: ChestOptions; audio?: ReturnType<typeof sceneAudio>; canRetry?: boolean; retryCost?: string }>()
const emit = defineEmits<{ progress: [number]; ready: []; error: []; exit: []; retry: [] }>()
const revealed = ref(false)
const stayed = ref(false)
function stay() {
  revealed.value = false
  stayed.value = true
}
const chest = chestSequence({ ...props.chestOptions, autoplay: false })
watch(() => props.active, active => {
  if (active && props.chestOptions?.autoplay !== false) chest.play()
})
function replay() { revealed.value = false; stayed.value = false; chest.reset(); chest.play() }
defineExpose({ chest, replay })

let sceneDispose: (() => void) | undefined

function control(event: KeyboardEvent) {
  if (!props.active || revealed.value) return
  if (event.code === 'Escape') return emit('exit')
  if (stayed.value || props.runId !== 'preview-01') return
  if (event.target instanceof HTMLButtonElement && (event.code === 'Space' || event.code === 'Enter')) return
  if (event.repeat || event.ctrlKey || event.altKey || event.metaKey) return
  if (event.code === 'Space') {
    event.preventDefault()
    if (chest.paused) chest.resume()
    else chest.pause()
  } else if (event.code === 'KeyR') {
    chest.reset()
    chest.play()
  } else if (event.code === 'Enter') chest.play()
}
const canvas = ref<HTMLCanvasElement | null>(null)
onMounted(() => {
  window.addEventListener('keydown', control)
  if (!canvas.value) return
  try {
    sceneDispose = mountCosmicRuins(canvas.value, chest, () => props.audio?.update(chest), {
      stageChanged: (stage) => { revealed.value = stage === 'OPEN' },
      progress: (value) => { emit('progress', Math.min(99, value)) },
      ready: () => { emit('ready') },
      error: () => { emit('error') }
    })
  } catch (error) {
    console.error('星域初始化失败', error)
    emit('error')
  }
})
onBeforeUnmount(() => {
  window.removeEventListener('keydown', control)
  chest.reset()
  props.audio?.update(chest)
  sceneDispose?.()
})
</script>

<template>
  <main class="cosmic-ruins" aria-label="暗紫宇宙遗迹场景">
    <canvas ref="canvas" tabindex="-1" aria-label="失落文明遗迹、星云与金色光束" />
    <EmberRewardDialog v-if="revealed" :run-id="runId" :can-retry="canRetry" :retry-cost="retryCost" @retry="emit('retry')" @close="stay" @exit="emit('exit')" />
    <button v-if="stayed" type="button" class="leave-realm" @click="emit('exit')">退出星域</button>
  </main>
</template>

<style scoped>
.cosmic-ruins { position: absolute; inset: 0; overflow: hidden; background: #070611; }
.leave-realm { position: absolute; bottom: max(30px, env(safe-area-inset-bottom)); left: 50%; transform: translateX(-50%); padding: 11px 32px; border: 1px solid #dbb77999; border-radius: 3px; background: #120c1ed9; color: #f8ddb0; letter-spacing: .16em; cursor: pointer; }
.leave-realm:hover, .leave-realm:focus-visible { border-color: #f5d08e; box-shadow: 0 0 20px #dfaf512e; }
canvas { display: block; width: 100%; height: 100%; outline: none; }
@font-face {
  font-family: 'Ember Ritual';
  src: url('/campaign/ember-echo/assets/fonts/ember-noto-serif-sc-subset.woff2') format('woff2');
  font-weight: 600;
  font-display: swap;
}
</style>
