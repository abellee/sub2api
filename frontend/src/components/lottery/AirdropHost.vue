<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { activeAirdrops, enterAirdrop, postponeAirdrop, closeAirdrop, claimAirdrop, canSearchAirdrop, entryCostText, type AirdropEntryCost, type AirdropRun, type AirdropClaim } from '@/api/airdrop'
import type { ManagedItem } from '@/api/pointsShop'
import type { ItemGrant } from '@/api/inventory'
import type { LotteryClient } from '@/api/lotteryClient'
import LotteryMarkdownCard from './LotteryMarkdownCard.vue'
import { refreshUserPoints } from '@/composables/useUserPoints'
import { refreshUserItems } from '@/composables/useUserItems'
import { pointsAssetURL } from '@/api/pointsShop'
import AirdropEffect from './airdrop/AirdropEffect.vue'
import { useAirdropPageLock } from './airdrop/useAirdropPageLock'
import AirdropRewardModal from './airdrop/AirdropRewardModal.vue'
import AirdropBattleDialog from './airdrop/AirdropBattleDialog.vue'
import AirdropDock from './airdrop/AirdropDock.vue'
import AirdropPrizePoolDialog from './airdrop/AirdropPrizePoolDialog.vue'
import AirdropMusicButton from './airdrop/AirdropMusicButton.vue'
import AirdropConfirmDialog from './airdrop/AirdropConfirmDialog.vue'
import AirdropArrivalBanner from './airdrop/AirdropArrivalBanner.vue'
import { useAirdropMusic } from './airdrop/useAirdropMusic'
import { formatAirdropCountdown } from './airdrop/countdown'

const props = defineProps<{ client: LotteryClient; runs: AirdropRun[]; serverTime?: string; preview?: boolean; previewItem?: ManagedItem; userId?: number }>()
const emit = defineEmits<{ active: [value: boolean]; claimed: [receipt: AirdropClaim] }>()
const previewGrant = computed<ItemGrant | undefined>(() => {
  const item = props.previewItem
  if (!item) return undefined
  return { id: 0, user_id: 0, item_id: item.id, name: item.name, description: item.description, cover_asset: item.cover_asset, general_animation_asset: item.general_animation_asset || '', quantity: 1, created_at: '', use_mode: item.use_mode, requires_event: item.requires_event, usage_scope: item.usage_scope, effect: item.effect }
})
const list = ref<AirdropRun[]>([]), clock = ref(0), busy = ref(false), error = ref(''), entering = ref(false)
const minimized = ref(new Set<number>()), known = new Set<number>()
const music = useAirdropMusic()
const musicRun = ref<AirdropRun | null>(null)
const musicRejected = ref(false)
const entryStates = new Map<number, { count: number; draws: number; wins: number; cost?: AirdropEntryCost; blocked?: string }>()
function toggleMusic(run: AirdropRun) { if (!visible.value.some(item => item.id === run.id)) return; musicRun.value = run; if (!music.playing.value) musicRejected.value = false; music.toggle(run.id) }
function confirmMusic() { if (musicAvailable.value) music.confirm(); else music.fadeOut() }
function fadeIfUnavailable(reason: unknown, runID: number) {
  const status = (reason as { status?: number } | null)?.status
  if (musicRun.value?.id === runID && (status === 403 || status === 404 || status === 409)) musicRejected.value = true
}
const closed = ref(new Set<number>()), prepared = ref(new Set<number>()), loaded = ref(new Set<number>())
const storageKey = `airdrop_entrances_${props.userId || 0}`
const savedEntrances = new Map<number, { state: 'minimized' | 'closed'; until: number }>()
if (!props.preview) {
  try {
    const saved: unknown = JSON.parse(sessionStorage.getItem(storageKey) || '[]')
    if (Array.isArray(saved)) for (const value of saved) {
      if (Number.isSafeInteger(value.id) && ['minimized', 'closed'].includes(value.state) && Number.isFinite(value.until)) savedEntrances.set(value.id, value)
    }
  } catch { /* Server state remains available when storage is disabled. */ }
}
function saveEntrance(run: AirdropRun, state: 'minimized' | 'closed') {
  if (props.preview) return
  for (const [id, value] of savedEntrances) if (value.until <= clock.value) savedEntrances.delete(id)
  savedEntrances.set(run.id, { state, until: Date.parse(run.ends_at) })
  try { sessionStorage.setItem(storageKey, JSON.stringify([...savedEntrances].map(([id, value]) => ({ id, ...value })))) } catch { /* The current session and server still retain the entrance state. */ }
}
const progress = ref(new Map<number, number>()), failed = ref(new Set<number>()), versions = ref(new Map<number, number>())
const closing = ref<AirdropRun | null>(null), closingBusy = ref(false), closeError = ref('')
const postponements = new Map<number, Promise<unknown>>()
const poolRun = ref<AirdropRun | null>(null)
const scene = ref<AirdropRun | null>(null), receipt = ref<AirdropClaim | null>(null), revealed = ref(false), ready = ref(false)
let serverBase = 0, monotonicBase = 0, poll = 0, ticker = 0, resultTimer = 0, stopped = false, inFlight = false
const isOpen = (run: AirdropRun) => Date.parse(run.starts_at) <= clock.value && Date.parse(run.ends_at) > clock.value
const remaining = (run: AirdropRun) => Math.max(0, Math.ceil((Date.parse(run.ends_at) - clock.value) / 1000))
function apply(runs: AirdropRun[], time?: string) {
  const ms = Date.parse(time || '')
  if (!Number.isFinite(ms)) return
  serverBase = ms; monotonicBase = performance.now(); clock.value = ms
  list.value = runs.map(run => {
    const local = entryStates.get(run.id)
    if (!local) return run
    const stale = local.count > (run.entry_count || 0) || local.draws > (run.draw_count || 0)
    return { ...run, wins: Math.max(run.wins || 0, local.wins), ...(stale ? { entry_count: local.count, draw_count: local.draws, next_entry_cost: local.cost, search_blocked_reason: local.draws > (run.draw_count || 0) ? local.blocked : run.search_blocked_reason ?? local.blocked } : {}) }
  })
  for (const run of list.value) {
    if (scene.value?.id === run.id) scene.value = { ...scene.value, wins: Math.max(scene.value.wins || 0, run.wins || 0), max_wins_per_user: run.max_wins_per_user ?? scene.value.max_wins_per_user, prize_pool: run.prize_pool, max_searches_per_user: run.max_searches_per_user, allow_extra_search: run.allow_extra_search, next_entry_cost: run.next_entry_cost, search_blocked_reason: run.search_blocked_reason, draw_count: run.draw_count === undefined ? scene.value.draw_count : Math.max(scene.value.draw_count || 0, run.draw_count) }
    if (known.has(run.id)) continue
    known.add(run.id)
    const saved = savedEntrances.get(run.id)
    if (saved?.state === 'closed') closed.value.add(run.id)
    if (closed.value.has(run.id)) continue
    if (run.minimized || saved?.state === 'minimized') { minimized.value.add(run.id); prepared.value.add(run.id) }
    else if (run.entered_at && (run.draw_count === undefined || (run.entry_count || 0) > run.draw_count) && !scene.value && isOpen(run)) scene.value = run
  }
}
watch(() => [props.runs, props.serverTime] as const, ([runs, time]) => apply(runs, time), { immediate: true })
const visible = computed(() => list.value.filter(run => !closed.value.has(run.id) && isOpen(run)))
const arriving = computed(() => clock.value > 0 ? list.value
  .filter(run => !closed.value.has(run.id) && Date.parse(run.starts_at) > clock.value && Date.parse(run.ends_at) > Date.parse(run.starts_at))
  .sort((a, b) => Date.parse(a.starts_at) - Date.parse(b.starts_at) || a.id - b.id)[0] : undefined)
const arrivalRemaining = computed(() => arriving.value ? Math.max(0, Math.ceil((Date.parse(arriving.value.starts_at) - clock.value) / 1000)) : 0)
const musicAvailable = computed(() => !!musicRun.value && visible.value.some(run => run.id === musicRun.value?.id))
watch([musicAvailable, musicRejected, () => scene.value?.id], ([available, rejected, sceneID]) => {
  if ((!available || rejected) && sceneID !== musicRun.value?.id) music.fadeOut()
})
const invitation = computed(() => !scene.value ? visible.value.find(run => !minimized.value.has(run.id)) : undefined)
const docks = computed(() => !scene.value ? visible.value.filter(run => minimized.value.has(run.id)) : [])
const renderRuns = computed(() => {
  const runs = visible.value.filter(run => prepared.value.has(run.id))
  if (scene.value && !runs.some(run => run.id === scene.value?.id)) runs.push(scene.value)
  return runs
})
watch(renderRuns, (runs, previous) => {
  const ids = new Set(runs.map(run => run.id))
  for (const run of previous || []) if (!ids.has(run.id)) { loaded.value.delete(run.id); progress.value.delete(run.id); failed.value.delete(run.id) }
})
function prepareScene(run: AirdropRun) { if (isOpen(run) && !closed.value.has(run.id)) prepared.value.add(run.id) }
const invitationArrived = new Set<number>()
function arrive(run: AirdropRun) {
  invitationArrived.add(run.id); musicRun.value = run
  if (!music.invite(run.id)) prepareScene(run)
}
watch(() => music.confirmation.value, showing => {
  const run = invitation.value
  if (!showing && run && invitationArrived.has(run.id)) prepareScene(run)
})
const active = computed(() => !!scene.value || !!invitation.value || !!closing.value || !!poolRun.value)

function loadProgress(id: number, value: number) { progress.value.set(id, Math.max(progress.value.get(id) || 0, Math.min(99, value))) }
function sceneLoaded(id: number) { loaded.value.add(id); progress.value.set(id, 100); failed.value.delete(id) }
function reloadScene(id: number) { loaded.value.delete(id); progress.value.set(id, 0); failed.value.delete(id); versions.value.set(id, (versions.value.get(id) || 0) + 1) }
async function confirmClose() {
  const run = closing.value
  if (!run || closingBusy.value) return
  closingBusy.value = true; closeError.value = ''
  try {
    await postponements.get(run.id)
    if (!props.preview) await closeAirdrop(props.client, run.id)
    if (!stopped) { closed.value.add(run.id); saveEntrance(run, 'closed'); closing.value = null }
  } catch (e) { closeError.value = e instanceof Error ? e.message : '关闭失败，请重试' }
  finally { closingBusy.value = false }
}
const searchBlockedReason = computed(() => scene.value?.search_blocked_reason || '')
const canRetry = computed(() => !!scene.value && isOpen(scene.value) && canSearchAirdrop(scene.value) && list.value.some(run => run.id === scene.value?.id))
useAirdropPageLock(active)
watch(active, value => emit('active', value), { immediate: true, flush: 'sync' })
async function sync() {
  if (props.preview || inFlight || document.hidden) return
  inFlight = true
  try { const state = await activeAirdrops(props.client); if (!stopped) apply(state.airdrops, state.server_time) } catch { /* Retry at the next poll or WebSocket update. */ } finally { inFlight = false }
}
function minimize(run: AirdropRun) {
  if (busy.value || entering.value) return
  prepareScene(run)
  minimized.value = new Set([...minimized.value, run.id])
  saveEntrance(run, 'minimized')
  scene.value = null; receipt.value = null; revealed.value = false; ready.value = false; error.value = ''
  window.clearTimeout(resultTimer)
  postponements.set(run.id, props.preview ? Promise.resolve() : postponeAirdrop(props.client, run.id).catch(() => { /* Keep the local dock available if the network is interrupted. */ }))
}
function expand(run: AirdropRun) { minimized.value = new Set([...minimized.value].filter(id => id !== run.id)); error.value = '' }
async function enter(run: AirdropRun) {
  if (!run || entering.value || closing.value || closed.value.has(run.id) || !isOpen(run) || !loaded.value.has(run.id)) return
  entering.value = true; error.value = ''
  try {
    await postponements.get(run.id)
    if (!canSearchAirdrop(run)) {
      // Re-entering to view the scene cannot reserve or charge another search.
      scene.value = run; ready.value = false; receipt.value = null; revealed.value = false
      return true
    }
    const entry = props.preview ? { entry_count: Math.max(run.entry_count || 0, (run.draw_count || 0) + 1), cost: { kind: 'none' as const }, next_entry_cost: run.next_entry_cost, search_blocked_reason: '' } : await enterAirdrop(props.client, run.id)
    if (musicRun.value?.id === run.id) musicRejected.value = false
    const state = { count: entry.entry_count || (run.entry_count || 0) + 1, draws: run.draw_count || 0, wins: run.wins || 0, cost: entry.next_entry_cost || run.next_entry_cost, blocked: entry.search_blocked_reason ?? run.search_blocked_reason }
    entryStates.set(run.id, state)
    list.value = list.value.map(item => item.id === run.id ? { ...item, entry_count: state.count, next_entry_cost: state.cost, search_blocked_reason: state.blocked } : item)
    run = { ...run, entry_count: state.count, next_entry_cost: state.cost, search_blocked_reason: state.blocked }
    if (!stopped && isOpen(run) && !closed.value.has(run.id)) { scene.value = run; ready.value = false; receipt.value = null; revealed.value = false; return true }
  } catch (e) { fadeIfUnavailable(e, run.id); error.value = e instanceof Error ? e.message : '进入失败，请重试' }
  finally { entering.value = false }
}
async function claim() {
  const current = scene.value
  if (!current || busy.value || receipt.value || !ready.value || !isOpen(current) || !canSearchAirdrop(current) || searchBlockedReason.value) return
  let run = current
  busy.value = true; error.value = ''
  try {
    // A rule change can enable searches in a scene entered only for viewing.
    if (run.draw_count !== undefined && (run.entry_count || 0) <= run.draw_count) {
      if (!await enter(run) || !scene.value) return
      run = scene.value; ready.value = true
      if (searchBlockedReason.value) return
    }
    const result: AirdropClaim = props.preview ? { run_id: run.id, won: true, item_id: props.previewItem?.id, item: previewGrant.value, name: props.previewItem?.name || '示例空投物资', quantity: 1 } : await claimAirdrop(props.client, run.id)
    if (stopped) return
    const draws = result.draw_count ?? (run.draw_count || 0) + 1
    const wins = result.wins ?? (run.wins || 0) + (result.won ? 1 : 0)
    const state = { count: run.entry_count || draws, draws, wins, cost: result.next_entry_cost || run.next_entry_cost, blocked: result.search_blocked_reason }
    entryStates.set(run.id, state)
    const searchRules = { wins, max_wins_per_user: result.max_wins_per_user ?? run.max_wins_per_user, max_searches_per_user: result.max_searches_per_user ?? run.max_searches_per_user, allow_extra_search: result.allow_extra_search ?? run.allow_extra_search }
    list.value = list.value.map(item => item.id === run.id ? { ...item, entry_count: state.count, draw_count: draws, next_entry_cost: state.cost, search_blocked_reason: state.blocked, ...searchRules } : item)
    scene.value = { ...run, draw_count: draws, next_entry_cost: state.cost, search_blocked_reason: state.blocked, ...searchRules }
    receipt.value = result
    if (!props.preview) emit('claimed', result)
    if (!props.preview && (result.won || run.next_entry_cost?.kind === 'item')) void refreshUserItems(true)
    if (!props.preview && run.next_entry_cost?.kind === 'points') void refreshUserPoints(true)
    resultTimer = window.setTimeout(opened, 20000)
  } catch (e) { if (!stopped) { fadeIfUnavailable(e, run.id); error.value = e instanceof Error ? e.message : '获取补给失败，可重试'; void sync() } }
  finally { busy.value = false }
}
function opened() { if (receipt.value) { window.clearTimeout(resultTimer); revealed.value = true } }
async function retry() {
  if (!canRetry.value || !scene.value || entering.value || searchBlockedReason.value) return
  const run = scene.value
  if (await enter(run)) reloadScene(run.id)
}
watch(clock, () => { if (closing.value && !isOpen(closing.value)) closing.value = null; if (scene.value && !isOpen(scene.value) && !busy.value && !receipt.value) scene.value = null })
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
    <AirdropArrivalBanner v-if="arriving && !active" :remaining="arrivalRemaining" />
    <AirdropBattleDialog v-if="invitation" :key="invitation.id" mode="invite" :name="invitation.name" :remaining="remaining(invitation)" :busy="entering" :error="error || music.error.value" :load-progress="progress.get(invitation.id) || 0" :load-failed="failed.has(invitation.id)" :entry-ready="loaded.has(invitation.id)" :music-playing="music.playing.value" :suspended="music.confirmation.value || !!closing || !!poolRun" @arrived="arrive(invitation)" :entry-cost="!canSearchAirdrop(invitation) ? '免费进入，仅可查看' : '免费'" :entry-count="invitation.draw_count" @music="toggleMusic(invitation)" @reload="reloadScene(invitation.id)" :show-prize-pool="true" @prize-pool="poolRun = invitation" @enter="enter(invitation)" @close="minimize(invitation)" />
    <div v-if="docks.length" class="airdrop-docks"><AirdropDock v-for="run in docks" :key="run.id" :name="run.name" :remaining="remaining(run)" :progress="progress.get(run.id) || 0" :failed="failed.has(run.id)" :busy="entering" :entry-cost="!canSearchAirdrop(run) ? '免费进入，仅可查看' : '免费'" :error="error" @prize-pool="poolRun = run" @enter="enter(run)" @retry="reloadScene(run.id)" @close="closing = run; closeError = ''" @open="expand(run)" /></div>
    <section v-for="run in renderRuns" :key="run.id" class="fullscreenDrop-overlay" :class="{ 'airdrop-preloading': scene?.id !== run.id }" :role="scene?.id === run.id ? 'dialog' : undefined" :aria-modal="scene?.id === run.id ? true : undefined" :aria-hidden="scene?.id !== run.id" aria-label="TokenFree 资源空投" :data-testid="scene?.id === run.id ? 'airdrop-fullscreen' : 'airdrop-preloader'">
      <AirdropEffect :key="run.id + '-' + (versions.get(run.id) || 0)" :effect="run.effect" fullscreen :active="scene?.id === run.id" :result="scene?.id === run.id && receipt ? receipt.won ? 'won' : 'empty' : undefined" :lid-image-url="run.lid_image_asset ? pointsAssetURL(run.lid_image_asset) : ''" @loaded="sceneLoaded(run.id)" @progress="loadProgress(run.id, $event)" @load-error="failed.add(run.id); loaded.delete(run.id)" @ready="scene?.id === run.id && (ready = true)" @opened="scene?.id === run.id && opened()" />
      <template v-if="scene?.id === run.id && scene">
      <div v-if="!receipt" class="fullscreenDrop-controls airdrop-panel" data-testid="airdrop-animation">
        <div class="airdrop-panel-topline"><span class="airdrop-panel-signal"><i /> {{ ready ? '补给已抵达' : '补给正在降落' }}</span><div class="airdrop-panel-tools"><span>TF // SUPPLY</span><AirdropMusicButton :playing="music.playing.value" @toggle="toggleMusic(scene)" /></div></div>
        <div class="airdrop-panel-content">
        <strong class="airdrop-panel-title">{{ scene.name }}</strong>
        <LotteryMarkdownCard v-if="scene.description" :source="scene.description" embedded :collapse-height="120" />
        <div class="airdrop-panel-meta"><span v-if="scene.participant_count !== undefined">已参与 {{ scene.participant_count }} 人</span><span>本期已搜寻 {{ scene.draw_count || 0 }}{{ scene.max_searches_per_user ? ' / ' + scene.max_searches_per_user : '' }} 次{{ scene.allow_extra_search && scene.max_searches_per_user ? '，可额外搜寻' : '' }}</span><span data-testid="airdrop-win-count">本期已中奖 {{ scene.wins || 0 }} / 最多 {{ scene.max_wins_per_user || 1 }} 次</span></div>
        <p role="status" class="airdrop-panel-status">{{ !canSearchAirdrop(scene) ? '本期搜寻次数已用完，仍可自由进出空投区' : searchBlockedReason ? searchBlockedReason : !ready ? '补给正在降落…' : 'TokenFree 补给已抵达，点击开启' }}</p>
        <div class="airdrop-panel-countdown"><span>距离空投区关闭</span><time>{{ formatAirdropCountdown(remaining(scene)) }}</time></div>
        <div class="airdrop-panel-actions">
          <button type="button" class="airdrop-panel-open" :disabled="busy || !ready || !isOpen(scene) || !canSearchAirdrop(scene) || !!searchBlockedReason" :title="searchBlockedReason" :aria-label="`领取${scene.name}空投`" @click="claim"><span>{{ !canSearchAirdrop(scene) ? '本期搜寻次数已用完' : busy ? '正在获取补给…' : ready ? '打开补给箱' : '等待落地' }}</span><span v-if="canSearchAirdrop(scene) && scene.next_entry_cost?.kind !== 'none' && scene.next_entry_cost?.quantity" class="airdrop-panel-open-cost">消耗 {{ entryCostText(scene.next_entry_cost) }}</span></button>
          <button type="button" class="airdrop-panel-dismiss" :disabled="busy" @click="minimize(scene)">离开空投区域</button>
        </div>
        <button type="button" class="airdrop-panel-pool" :disabled="busy" @click="poolRun = scene">查看本场空投物资清单</button>
        <p v-if="error || music.error.value" role="alert" class="airdrop-panel-error">{{ error || music.error.value }}</p>
        </div>
        <div class="airdrop-panel-footer"><span>资源由 TOKENFREE 提供</span><span>{{ ready ? '等待开箱指令' : '正在确认补给坐标' }}</span></div>
      </div>
      <AirdropRewardModal v-if="receipt?.won" :reward="receipt" :preview="preview" :show="revealed" :client="client" :can-retry="canRetry" :retry-cost="scene.next_entry_cost" :retry-disabled-reason="searchBlockedReason" :busy="entering" :error="error" @retry="retry" @close="minimize(scene)" />
      <AirdropBattleDialog v-if="receipt && !receipt.won && revealed" mode="empty" :can-retry="canRetry" :retry-cost="scene.next_entry_cost" :retry-disabled-reason="searchBlockedReason" :busy="entering" :error="error" @retry="retry" @close="minimize(scene)" />
      </template>
    </section>
    <AirdropPrizePoolDialog v-if="poolRun" :run="poolRun" :client="client" :preview="preview" @close="poolRun = null" />
    <AirdropConfirmDialog v-model:dont-ask-again="music.dontAskAgain.value" show-dont-ask-again :show="music.confirmation.value" title="开启背景音乐？" message="将以 50% 音量循环播放战场纯音乐。请确认你当前的场景适合播放声音。" confirm-text="适合，开启音乐" @confirm="confirmMusic" @cancel="music.cancel" />
    <AirdropConfirmDialog :show="!!closing" title="关闭本次空投入口？" message="关闭面板后，将无法再进入本次空投区。刷新页面也不会恢复，确认放弃本次空投吗？" confirm-text="确认关闭并放弃" :busy="closingBusy" :error="closeError" @confirm="confirmClose" @cancel="!closingBusy && (closing = null)" />
  </Teleport>
</template>

<style src="./airdrop/airdropControls.css"></style>
<style scoped>
.airdrop-docks{position:fixed;right:max(20px,env(safe-area-inset-right));bottom:max(20px,env(safe-area-inset-bottom));z-index:2190;display:flex;flex-direction:column;gap:12px;max-height:90dvh;overflow:auto}
.fullscreenDrop-overlay{position:fixed;inset:0;z-index:2200;pointer-events:auto;touch-action:none;overscroll-behavior:contain;background:radial-gradient(ellipse at 50% 62%,rgba(17,24,17,.13),transparent 72%)}
.airdrop-preloading{visibility:hidden;pointer-events:none;z-index:-1}
.fullscreenDrop-controls{position:absolute;right:max(24px,env(safe-area-inset-right));bottom:max(24px,env(safe-area-inset-bottom));width:min(380px,calc(100vw - 32px));max-height:calc(100dvh - 48px)}
@media(max-width:600px){.fullscreenDrop-controls{top:auto;right:max(16px,env(safe-area-inset-right));bottom:max(16px,env(safe-area-inset-bottom));transform:none;width:min(340px,calc(100vw - 32px));max-height:calc(100dvh - 32px)}}
</style>
