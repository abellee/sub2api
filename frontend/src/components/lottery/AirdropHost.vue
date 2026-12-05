<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { activeAirdrops, claimAirdrop, type AirdropRun, type AirdropClaim } from '@/api/airdrop'
import type { LotteryClient } from '@/api/lotteryClient'
import { refreshUserItems } from '@/composables/useUserItems'
import { pointsAssetURL } from '@/api/pointsShop'
import AirdropEffect from './airdrop/AirdropEffect.vue'
import { getAirdropEffect, resolveAirdropEffect } from './airdrop/effects'
import { useAirdropPageLock } from './airdrop/useAirdropPageLock'
import AirdropRewardModal from './airdrop/AirdropRewardModal.vue'

const props = defineProps<{ client: LotteryClient; runs: AirdropRun[]; serverTime?: string }>()
const emit = defineEmits<{ active: [value: boolean]; claimed: [receipt: AirdropClaim] }>()
const list = ref<AirdropRun[]>([]), clock = ref(0), busy = ref<number | null>(null), result = ref(''), error = ref('')
const ready = ref(new Set<number>()), resultEffect = ref('classic'), outcome = ref<'won' | 'empty'>('empty'), resultRunId = ref(0)
const resultImage = ref('')
const pendingReward = ref<AirdropClaim | null>(null)
const reward = ref<AirdropClaim | null>(null)
const pinnedDrop = ref<AirdropRun | null>(null)
const receipts = ref(new Map<number, AirdropClaim>())
const requests = new Map<number, Promise<AirdropClaim | undefined>>()
const dismissed = new Set<number>(), claimed = new Set<number>()
let serverBase = 0, monotonicBase = 0, poll = 0, ticker = 0, resultTimer = 0, stopped = false, inFlight = false
function apply(runs: AirdropRun[], time?: string) {
  const ms = Date.parse(time || '')
  if (!Number.isFinite(ms)) return
  serverBase = ms; monotonicBase = performance.now(); clock.value = ms
  list.value = runs.filter(run => !claimed.has(run.id))
}
watch(() => [props.runs, props.serverTime] as const, ([runs, time]) => apply(runs, time), { immediate: true })
const visible = computed(() => list.value.filter(run => !dismissed.has(run.id) && Date.parse(run.starts_at) <= clock.value && Date.parse(run.ends_at) > clock.value))
const classic = computed(() => visible.value.filter(run => getAirdropEffect(run.effect).layout !== 'fullscreen'))
const fullscreenResult = computed(() => !!result.value && getAirdropEffect(resultEffect.value).layout === 'fullscreen')
const fullscreenDrop = computed(() => fullscreenResult.value || reward.value ? undefined : pinnedDrop.value || visible.value.find(run => getAirdropEffect(run.effect).layout === 'fullscreen'))
useAirdropPageLock(computed(() => !!fullscreenDrop.value || fullscreenResult.value || !!reward.value))
watch(() => !!fullscreenDrop.value || fullscreenResult.value || !!reward.value, value => emit('active', value), { immediate: true, flush: 'sync' })
async function sync() {
  if (inFlight || document.hidden) return
  inFlight = true
  try { const state = await activeAirdrops(props.client); if (!stopped) apply(state.airdrops, state.server_time) } catch { /* The animation returns on the next successful sync or WebSocket update. */ } finally { inFlight = false }
}
function dismiss(id: number) {
  dismissed.add(id); list.value = [...list.value]
  if (pinnedDrop.value?.id === id) pinnedDrop.value = null
  const receipt = receipts.value.get(id)
  if (receipt?.won) { reward.value = receipt; pendingReward.value = null }
}
function landed(id: number) { ready.value = new Set([...ready.value, id]) }
function leaveResult() {
  window.clearTimeout(resultTimer)
  reward.value = pendingReward.value; pendingReward.value = null
  result.value = ''
}
async function prepare(run: AirdropRun): Promise<AirdropClaim | undefined> {
  const cached = receipts.value.get(run.id)
  if (cached) return cached
  const pending = requests.get(run.id)
  if (pending) return pending
  busy.value = run.id; error.value = ''
  const request = claimAirdrop(props.client, run.id).then(receipt => {
    if (stopped) return undefined
    receipts.value = new Map(receipts.value).set(run.id, receipt)
    if (getAirdropEffect(run.effect).layout === 'fullscreen') emit('claimed', receipt)
    if (receipt.won) {
      void refreshUserItems(true)
      if (dismissed.has(run.id)) reward.value = receipt
      else if (getAirdropEffect(run.effect).layout === 'fullscreen') pendingReward.value = receipt
    }
    return receipt
  }).catch(e => {
    if (!stopped && !dismissed.has(run.id)) error.value = e instanceof Error ? e.message : '获取补给失败，可重试'
    return undefined
  }).finally(() => { requests.delete(run.id); if (busy.value === run.id) busy.value = null })
  requests.set(run.id, request)
  return request
}
watch(() => fullscreenDrop.value?.id, () => {
  const run = fullscreenDrop.value
  if (run && !stopped) { pinnedDrop.value = run; void prepare(run) }
}, { immediate: true })
async function claim(run: AirdropRun) {
  const fullscreen = getAirdropEffect(run.effect).layout === 'fullscreen'
  if (fullscreen && !ready.value.has(run.id)) return
  if (!fullscreen && (busy.value || Date.parse(run.ends_at) <= clock.value)) return
  const receipt = await prepare(run)
  if (!receipt || stopped || dismissed.has(run.id) || claimed.has(run.id)) return
  resultEffect.value = resolveAirdropEffect(run.effect); outcome.value = receipt.won ? 'won' : 'empty'; resultRunId.value = run.id
  resultImage.value = run.lid_image_asset ? pointsAssetURL(run.lid_image_asset) : ''
  result.value = receipt.won ? `已领取 TokenFree 空投资源：${receipt.name} ×${receipt.quantity}，已放入我的道具` : '补给箱已空，请留意下一次 TokenFree 资源空投'
  claimed.add(run.id); list.value = list.value.filter(item => item.id !== run.id)
  if (pinnedDrop.value?.id === run.id) pinnedDrop.value = null
  pendingReward.value = receipt.won && fullscreen ? receipt : null
  window.clearTimeout(resultTimer); resultTimer = window.setTimeout(leaveResult, fullscreen ? 20000 : 8000)
}
function opened() {
  if (!fullscreenResult.value || !pendingReward.value) return
  window.clearTimeout(resultTimer)
  reward.value = pendingReward.value; pendingReward.value = null
}
onMounted(() => {
  void sync()
  ticker = window.setInterval(() => { if (serverBase) clock.value = serverBase + performance.now() - monotonicBase }, 250)
  poll = window.setInterval(() => { void sync() }, 15000)
  document.addEventListener('visibilitychange', sync)
})
onBeforeUnmount(() => { stopped = true; emit('active', false); window.clearInterval(poll); window.clearInterval(ticker); window.clearTimeout(resultTimer); document.removeEventListener('visibilitychange', sync) })
</script>

<template>
  <Teleport to="body">
    <section v-if="fullscreenDrop || fullscreenResult" class="fullscreenDrop-overlay" role="dialog" aria-modal="true" aria-label="TokenFree 资源空投" data-testid="airdrop-fullscreen">
      <AirdropEffect :key="fullscreenResult ? resultRunId : fullscreenDrop?.id" :effect="fullscreenResult ? resultEffect : fullscreenDrop?.effect" fullscreen :result="fullscreenResult ? outcome : undefined" :lid-image-url="fullscreenResult ? resultImage : fullscreenDrop?.lid_image_asset ? pointsAssetURL(fullscreenDrop.lid_image_asset) : ''" @ready="fullscreenDrop && landed(fullscreenDrop.id)" @opened="opened" />
      <div v-if="fullscreenDrop" class="fullscreenDrop-controls airdrop-panel" data-testid="airdrop-animation">
        <strong class="airdrop-panel-title">{{ fullscreenDrop.name }}</strong>
        <span class="airdrop-panel-provider">资源由 TokenFree 提供</span>
        <p role="status" class="airdrop-panel-status">{{ !ready.has(fullscreenDrop.id) ? '补给正在降落…' : 'TokenFree 补给已抵达，点击开启' }} · 剩余 {{ Math.max(0, Math.ceil((Date.parse(fullscreenDrop.ends_at) - clock) / 1000)) }} 秒</p>
        <div class="airdrop-panel-actions">
          <button type="button" class="airdrop-panel-open" :disabled="!!busy || !ready.has(fullscreenDrop.id)" :aria-label="`领取${fullscreenDrop.name}空投`" @click="claim(fullscreenDrop)">{{ busy === fullscreenDrop.id ? '正在获取补给…' : ready.has(fullscreenDrop.id) ? '打开补给箱' : '等待落地' }}</button>
          <button type="button" class="airdrop-panel-dismiss" :disabled="busy === fullscreenDrop.id" @click="dismiss(fullscreenDrop.id)">离开空投区域</button>
        </div>
        <p v-if="error" role="alert" class="mt-3 text-sm text-red-300">{{ error }}</p>
      </div>
      <div v-else class="fullscreenDrop-controls airdrop-panel" role="status" data-testid="airdrop-result">{{ outcome === 'won' ? '物资已收好' : result }}<button type="button" class="mt-4 block w-full text-sm text-stone-300 underline" @click="leaveResult">离开空投区域</button></div>
    </section>
    <aside v-if="classic.length && !reward" class="fixed right-4 top-24 z-[2050] flex max-h-[75dvh] w-44 max-w-[calc(100vw-2rem)] flex-col gap-3 overflow-y-auto" aria-label="正在进行的空投" data-testid="airdrop-host">
      <div v-for="run in classic" :key="run.id" class="rounded-2xl border border-amber-300/60 bg-white/95 p-3 text-center shadow-xl dark:bg-dark-800/95" data-testid="airdrop-animation">
        <button type="button" class="w-full rounded-xl focus-visible:outline focus-visible:outline-2 focus-visible:outline-amber-500" :disabled="!!busy" :aria-label="`领取${run.name}空投`" @click="claim(run)">
          <AirdropEffect :effect="run.effect" @ready="landed(run.id)" />
          <strong class="block break-words text-sm">{{ run.name }}</strong><span class="mt-1 block text-xs text-amber-600">{{ busy === run.id ? '正在开启…' : '打开补给箱领取资源' }}</span><span class="mt-1 block text-xs text-gray-500">剩余 {{ Math.max(0, Math.ceil((Date.parse(run.ends_at) - clock) / 1000)) }} 秒</span>
        </button>
        <button type="button" class="mt-2 text-xs text-gray-400" :disabled="busy === run.id" @click="dismiss(run.id)">离开空投区域</button>
      </div>
      <p v-if="error" role="alert" class="rounded-xl bg-white p-3 text-xs text-red-600 shadow dark:bg-dark-800">{{ error }}</p>
    </aside>
    <div v-if="result && !fullscreenResult" role="status" class="fixed right-4 top-20 z-[2250] max-w-xs rounded-xl border border-amber-300 bg-white p-4 text-sm shadow-xl dark:bg-dark-800" data-testid="airdrop-result">{{ result }}<button type="button" class="mt-3 block text-xs text-gray-500 underline" @click="result = ''">关闭</button></div>
    <AirdropRewardModal :reward="reward || pendingReward" :show="!!reward" :client="client" @close="reward = null" />
  </Teleport>
</template>

<style src="./airdrop/airdropControls.css"></style>
<style scoped>
.fullscreenDrop-overlay{position:fixed;inset:0;z-index:2200;pointer-events:auto;touch-action:none;overscroll-behavior:contain;background:radial-gradient(ellipse at 50% 62%,rgba(17,24,17,.13),transparent 72%)}
.fullscreenDrop-controls{position:absolute;bottom:max(4vh,24px);left:50%;transform:translateX(-50%);width:min(90vw,480px)}
</style>
