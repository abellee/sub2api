<script setup lang="ts">
import { computed, onMounted, onUnmounted, provide, ref, shallowRef, watch } from 'vue'
import type { LotteryClient } from '@/api/lotteryClient'
import { formatAirdropCountdown } from '../airdrop/countdown'
import { useEmberInvitation, type EmberDraft } from './useEmberInvitation'
import EmberSoundButton from './EmberSoundButton.vue'
import EmberEntry from './EmberEntry.vue'
import EmberScene from './EmberScene.vue'
import { useAirdropPageLock } from '../airdrop/useAirdropPageLock'
import { useAuthStore } from '@/stores/auth'
import { sceneAudio } from './audio'
import { createPreviewPool, defaultRewards, emberButtonCost, emberReceiptKey, previewDrawKey, type PreviewPool } from './rewards'

const props = defineProps<{ runId: string; client?: LotteryClient; draft?: EmberDraft; title?: string; description?: string; pool?: PreviewPool }>()
const { activity, receipt, simulated, check, error, pending, conditions, match, blocked, reward, seconds, upcoming, live, enter, leave } = useEmberInvitation(props)
const previewPool = computed(() => {
  if (props.runId && props.runId !== 'preview-01') return
  return props.pool ?? createPreviewPool(defaultRewards())
})
provide(emberReceiptKey, receipt)
const previewDraws = ref(0)
provide(previewDrawKey, () => {
  previewDraws.value++
  return previewPool.value?.draw() ?? 0
})
const emit = defineEmits<{ exit: [] }>()
const inScene = ref(false), ready = ref(false), failed = ref(false)
const scene = ref<{ replay: () => void }>()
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

const exitDialog = ref<HTMLDialogElement>()
const leaving = ref(false), exitError = ref(false)
async function openScene() {
  if (ready.value && await enter()) inScene.value = true
}
const canRetry = computed(() => {
  if (!inScene.value || pending.value || !seconds.value || !conditions.value.every(row => row.satisfied)) return false
  const rules = activity.value ?? props.draft
  const limit = receipt.value?.max_searches_per_user ?? rules?.max_searches_per_user
  const count = receipt.value?.draw_count ?? activity.value?.draw_count ?? previewDraws.value
  const extra = receipt.value?.extra_searches_per_user ?? rules?.extra_searches_per_user ?? 0
  const allowExtra = receipt.value?.allow_extra_search ?? rules?.allow_extra_search
  return !limit || count < limit + (allowExtra ? extra : 0)
})
const retryCost = computed(() => {
  const draft = props.draft
  if (!draft) return emberButtonCost(activity.value?.entry_cost)
  const extra = draft.max_searches_per_user && previewDraws.value >= draft.max_searches_per_user
  return emberButtonCost(extra ? draft.extra_search_cost : draft.entry_cost)
})
async function retryOpen() {
  if (await enter()) scene.value?.replay()
}
function askExit() {
  exitError.value = false
  exitDialog.value?.showModal()
}
async function confirmExit() {
  leaving.value = true
  exitError.value = false
  try {
    await leave()
    exitDialog.value?.close()
    emit('exit')
  } catch {
    exitError.value = true
  } finally {
    leaving.value = false
  }
}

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
      <div class="countdown" role="timer">
        <span>{{ upcoming ? '距开启' : '距结束' }}</span>
        <strong>{{ !activity && !previewPool ? '--:--:--' : formatAirdropCountdown(seconds) }}</strong>
      </div>
      <EmberScene ref="scene" :key="attempt" :active="inScene" :can-retry="canRetry" :retry-cost="retryCost" :audio="audio" :run-id="runId"
        :class="{ visible: inScene }" @progress="progress = Math.max(progress, $event)"
        @ready="ready = true" @error="failed = true" @exit="askExit" @retry="retryOpen" />
      <Transition name="dissolve">
        <EmberEntry v-if="!inScene" :loaded="ready" :load-error="failed" :load-progress="progress"
          :budget="previewPool?.budget ?? activity?.ember_budget" :draw-count="activity?.draw_count ?? 0" :max-searches="activity?.max_searches_per_user ?? draft?.max_searches_per_user" :extra-searches="activity?.extra_searches_per_user ?? draft?.extra_searches_per_user" :allow-extra-search="activity?.allow_extra_search ?? draft?.allow_extra_search" :wins="activity?.wins ?? 0" :max-wins="activity?.max_wins_per_user ?? draft?.max_wins_per_user" :entry-cost="draft?.entry_cost ?? activity?.entry_cost" :extra-entry-cost="draft?.extra_search_cost ?? activity?.extra_entry_cost" :preview="!!previewPool"
          :simulated="simulated" :conditions="conditions" :match="match" :blocked="blocked" :reward="reward" :joined="activity?.joined"
          :pending="pending" :check-error="error" :title="title || activity?.name" :description="description || activity?.description"
          :can-dismiss="upcoming || (!activity && !previewPool)" @dismiss="emit('exit')"
          @check="check" @retry="retry" @exit="askExit" @enter="openScene">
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
  <dialog ref="exitDialog" aria-labelledby="exit-title" aria-describedby="exit-info" @keydown.stop @cancel="leaving && $event.preventDefault()">
    <div class="emblem" aria-hidden="true">✦</div>
    <h2 id="exit-title">确认退出星域？</h2>
    <p id="exit-info">
      <template v-if="receipt">退出不会影响本场开箱结果。</template>
      <template v-else-if="live || previewPool">退出后将无法再参与本场次余烬回响。<br>
        <strong v-if="previewPool">当前为预览，可再次打开。</strong>
        <strong v-else-if="activity?.joined">本场报名也将取消。</strong>
      </template>
      <template v-else-if="reward">退出不会影响已获得的奖励。</template>
      <template v-else>即将离开本场余烬回响。</template>
    </p>
    <p v-if="exitError" role="alert">退出未成功，请稍后重试。</p>
    <div class="actions">
      <button type="button" autofocus :disabled="leaving" @click="exitDialog?.close()">取消</button>
      <button type="button" class="confirm" :disabled="leaving || pending" @click="confirmExit">{{ leaving ? '正在退出…' : '确认退出' }}</button>
    </div>
  </dialog>
    </div>
  </Teleport>
</template>

<style scoped>
.ember-layer { position: fixed; inset: 0; z-index: 4500; isolation: isolate; }
.countdown { position: absolute; top: max(12px, env(safe-area-inset-top)); left: 50%; transform: translateX(-50%); z-index: 4; display: flex; align-items: center; gap: 12px; white-space: nowrap; padding: 6px 24px; color: #dec7a1; font-size: 12px; letter-spacing: .12em; pointer-events: none; background: linear-gradient(90deg, transparent, #100b19ea 16% 84%, transparent); }
.countdown::before, .countdown::after { content: ''; width: 5px; height: 5px; transform: rotate(45deg); background: #d3a462; box-shadow: 0 0 9px #dcac5c99; }
.countdown strong { font: 600 18px/1.3 Georgia, serif; font-variant-numeric: tabular-nums; color: #ffe0a2; }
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
