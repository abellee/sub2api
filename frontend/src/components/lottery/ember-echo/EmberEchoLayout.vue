<script setup lang="ts">
import { computed, onMounted, onUnmounted, provide, ref, shallowRef, watch } from 'vue'
import EmberSoundButton from './EmberSoundButton.vue'
import EmberEntry from './EmberEntry.vue'
import EmberScene from './EmberScene.vue'
import { useAirdropPageLock } from '../airdrop/useAirdropPageLock'
import { useAuthStore } from '@/stores/auth'
import { sceneAudio } from './audio'
import { createPreviewPool, defaultRewards, previewDrawKey, type PreviewPool } from './rewards'

const props = defineProps<{ runId: string; title?: string; description?: string; pool?: PreviewPool; remainingAmount?: number }>()
const previewPool = computed(() => {
  if (props.runId && props.runId !== 'preview-01') return
  return props.pool ?? createPreviewPool(defaultRewards())
})
provide(previewDrawKey, () => previewPool.value?.draw() ?? 0)
const emit = defineEmits<{ exit: [] }>()
const inScene = ref(false), ready = ref(false), failed = ref(false)
const progress = ref(0), attempt = ref(0)
useAirdropPageLock(ref(true))
function retry() {
  progress.value = 0
  failed.value = false
  attempt.value++
}
const auth = useAuthStore()
const confirmation = ref<HTMLDialogElement>()
const audio = shallowRef<ReturnType<typeof sceneAudio>>()
const soundError = ref(false)
const promptKey = computed(() => `ember_echo_music_asked_${auth.user?.id ?? 0}_${props.runId}`)

function mute() {
  audio.value?.stop()
  audio.value = undefined
}

async function enableSound() {
  confirmation.value?.close()
  soundError.value = false
  let session: typeof audio.value
  try {
    session = sceneAudio()
    audio.value = session
    await session.start()
  } catch (error) {
    if (audio.value !== session) return
    mute()
    soundError.value = true
    console.error('遗迹声音加载失败', error)
  }
}

function invite(key: string) {
  mute()
  soundError.value = false
  confirmation.value?.close()
  try {
    if (sessionStorage.getItem(key)) return
    sessionStorage.setItem(key, '1')
  } catch { /* Storage is optional for this preview. */ }
  confirmation.value?.showModal()
}

onMounted(() => invite(promptKey.value))
watch(promptKey, invite)
onUnmounted(mute)
</script>

<template>
  <Teleport to="body">
    <div class="ember-layer" role="dialog" aria-modal="true" aria-label="余烬回响">
      <EmberScene :key="attempt" :active="inScene" :audio="audio" :run-id="runId"
        :class="{ visible: inScene }" @progress="progress = Math.max(progress, $event)"
        @ready="ready = true" @error="failed = true" @exit="emit('exit')" />
      <Transition name="dissolve">
        <EmberEntry v-if="!inScene" :loaded="ready" :load-error="failed" :load-progress="progress"
          :remaining-amount="previewPool?.remaining ?? remainingAmount"
          :title="title" :description="description" @retry="retry" @exit="emit('exit')" @enter="inScene = true">
          <EmberSoundButton :enabled="!!audio" @toggle="audio ? mute() : enableSound()" />
        </EmberEntry>
      </Transition>
      <EmberSoundButton v-if="inScene" class="scene" :enabled="!!audio" @toggle="audio ? mute() : enableSound()" />
  <p v-if="soundError" class="sound-error" role="alert">声音加载失败，请点击喇叭重试。</p>
  <dialog ref="confirmation" aria-labelledby="sound-title" aria-describedby="sound-info" @keydown.stop>
    <div class="emblem" aria-hidden="true">
      <svg viewBox="0 0 40 40" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round">
        <path d="M5 18v4m5-10v16m5-12v8m5-18v28m5-21v14m5-17v20m5-13v6" />
      </svg>
    </div>
    <h2 id="sound-title">开启背景音乐？</h2>
    <p id="sound-info">请确认周围环境适合播放声音。<br>背景音乐和活动音效将以 <strong>50%</strong> 音量播放。</p>
    <div class="actions">
      <button type="button" autofocus @click="confirmation?.close()">保持静音</button>
      <button type="button" class="confirm" @click="enableSound">开启音乐</button>
    </div>
  </dialog>
    </div>
  </Teleport>
</template>

<style scoped>
.ember-layer { position: fixed; inset: 0; z-index: 4500; isolation: isolate; }
.cosmic-ruins { opacity: 0; pointer-events: none; transition: opacity .85s ease; }
.cosmic-ruins.visible { opacity: 1; pointer-events: auto; }
.dissolve-leave-active { transition: opacity .8s ease, transform .9s ease; pointer-events: none; }
.dissolve-leave-to { opacity: 0; transform: scale(1.055); }
@media (prefers-reduced-motion: reduce) { .cosmic-ruins, .dissolve-leave-active { transition: none; } }
button { cursor: pointer; color: #eddbbc; border: 1px solid #d5b67e70; background: #100c1ac9; }
button:hover, button:focus-visible { border-color: #ffe0a4; box-shadow: 0 0 18px #e9aa4730; }
button:focus-visible { outline: 1px solid #ffe0a4; outline-offset: 3px; }
.sound-error { position: fixed; z-index: 6; top: 74px; right: 22px; color: #ffe3bf; background: #100c1a; padding: 8px 12px; }
dialog {
  margin: auto; width: min(402px, calc(100vw - 36px)); padding: 32px clamp(18px, 5vw, 36px);
  border: 1px solid #ba945a9c; border-radius: 6px; text-align: center; color: #f6e4c1;
  background: radial-gradient(ellipse at 50% 0%, #39274c, transparent 66%), linear-gradient(150deg, #1c1427, #100d19 78%);
  box-shadow: 0 24px 90px #04020cd9, inset 0 1px #ffde9b24;
}
dialog::backdrop { background: #05030f9c; backdrop-filter: blur(6px); }
dialog::before, dialog::after { content: ''; position: absolute; width: 22px; height: 22px; border: solid #d1aa6a; }
dialog::before { top: 8px; left: 8px; border-width: 1px 0 0 1px; }
dialog::after { bottom: 8px; right: 8px; border-width: 0 1px 1px 0; }
.emblem { display: flex; align-items: center; justify-content: center; gap: 20px; color: #edc584; }
.emblem::before, .emblem::after { content: ''; width: 72px; height: 1px; background: linear-gradient(90deg, transparent, #c39b5c99); }
.emblem::after { transform: rotate(180deg); }
.emblem svg { width: 38px; filter: drop-shadow(0 0 8px #ffcc7066); }
h2 { font: 600 23px/1.5 'Ember Ritual', 'Noto Serif SC', 'Songti SC', serif; letter-spacing: .08em; margin: 14px 0 10px; }
dialog p { color: #cfc1cf; font-size: clamp(12px, 3.5vw, 14px); line-height: 1.9; margin: 0 0 24px; }
strong { color: #f0d199; font-weight: 500; }
.actions { display: flex; gap: 12px; }
.actions button { flex: 1; border-radius: 3px; padding: 12px 0; font-size: 14px; letter-spacing: .08em; }
.confirm { color: #27190c; background: linear-gradient(108deg, #e5c58b, #f0d9a8 49%, #d5b479); font-weight: 600; }
@media (prefers-reduced-motion: no-preference) {
  dialog[open] { animation: appear .35s ease-out; }
  @keyframes appear { from { opacity: 0; transform: translateY(6px); } }
}
</style>
