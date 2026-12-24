<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import ItemGrantRecords from '@/components/admin/points/ItemGrantRecords.vue'
import { beijingToday } from '@/utils/beijingTime'
import { fetchManagedItems, pointsAssetURL, uploadPointsAsset, type ManagedItem } from '@/api/pointsShop'
import { listAdminAirdrops, saveAirdrop, deleteAirdrop, validAirdrop, type AirdropConfig, type AdminAirdrop } from '@/api/airdrop'
import type { LotteryClient } from '@/api/lotteryClient'
import CampaignFields from './CampaignFields.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import AirdropEffect from './airdrop/AirdropEffect.vue'
import AirdropPreview from './airdrop/AirdropPreview.vue'
import AirdropParticipants from './airdrop/AirdropParticipants.vue'
import AirdropPrizePoolDialog from './airdrop/AirdropPrizePoolDialog.vue'
import { airdropEffects, resolveAirdropEffect } from './airdrop/effects'
import LotteryPrizesEditor from './LotteryPrizesEditor.vue'
import { totalWeightMultiplier, type PrizeDraft } from '@/api/lottery'
import AirdropHost from './AirdropHost.vue'
import type { AirdropRun } from '@/api/airdrop'
import AirdropBattleDialog from './airdrop/AirdropBattleDialog.vue'
import { useAirdropPageLock } from './airdrop/useAirdropPageLock'
import type { ItemGrant } from '@/api/inventory'

const props = defineProps<{ client: LotteryClient }>()
const recordsFor = ref<AirdropConfig | null>(null)
const participantsFor = ref<AirdropConfig | null>(null)
const statuses = {
  pending: { label: '等待开始', color: 'bg-blue-50 text-blue-700 dark:bg-blue-900/30 dark:text-blue-300' },
  active: { label: '进行中', color: 'bg-green-50 text-green-700 dark:bg-green-900/30 dark:text-green-300' },
  ended: { label: '已结束', color: 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-400' },
  disabled: { label: '已停用', color: 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-400' },
  exhausted: { label: '进行中', color: 'bg-green-50 text-green-700 dark:bg-green-900/30 dark:text-green-300' }
}
function cardStatus(c: AdminAirdrop) { return statuses[!c.enabled ? 'disabled' : c.status || 'pending'] }
const list = ref<AdminAirdrop[]>([]), items = ref<ManagedItem[]>([])
const loading = ref(false), busy = ref(false), error = ref(''), formError = ref(''), open = ref(false), deleting = ref<AirdropConfig | null>(null)
const itemsLoading = ref(false), itemsError = ref('')
const blank = (): AirdropConfig => ({ draw_mode: 'probability', id: 0, name: '', enabled: false, max_wins_per_user: 1, max_searches_per_user: 0, allow_extra_search: false, extra_search_cost: { kind: 'none' }, entry_cost: { kind: 'none' }, effect: 'military', audience: 'all', user_ids: [], mode: 'daily', timing: 'fixed', date: beijingToday(), start_time: '09:00', end_time: '18:00', stay_seconds: 60, notify_preview: [], notify_start: [], notify_end: [], prizes: [{ item_id: 0, name: '', quantity: 1, probability: 0, prize_type: 'item', value: 1, weight: 0, stock: 1 }] })
const form = ref(blank())
const legacyPrizes = computed(() => !form.value.prizes[0]?.prize_type)
const prizeDrafts = ref<(PrizeDraft & { probability?: number; repeat_win_decay_percent?: number })[]>([])
const config = computed<AirdropConfig>(() => ({ ...form.value, prizes: legacyPrizes.value ? form.value.prizes : prizeDrafts.value.map(p => ({ item_id: p.item_id || 0, name: p.name, quantity: p.value, probability: p.probability ?? 0, repeat_win_decay_percent: p.repeat_win_decay_percent ?? 0, prize_type: 'item', value: p.value, weight: p.weight, stock: p.stock })) }))
const previewKey = ref(0)
const previewOpen = ref(false), previewEffect = ref('military')
const battlePreview = ref<'invite' | 'empty' | 'found' | null>(null), previewRemaining = ref(3600), invitationPreviewKey = ref(0)
const invitationPreviewRuns = ref<AirdropRun[]>([]), invitationPreviewTime = ref('')
const poolPreviewOpen = ref(false)
const previewPool = computed(() => items.value.slice(0, 12).map((item, index) => ({
  item_id: item.id, name: item.name, quantity: 1, cover_asset: item.cover_asset, description: item.description,
  use_mode: item.use_mode || 'passive' as const, requires_event: item.requires_event, usage_scope: item.usage_scope,
  effect: item.effect ? { ...item.effect, item_name: items.value.find(target => target.id === item.effect?.item_id)?.name } : undefined,
  total_quantity: 20, remaining_quantity: index === 2 ? 0 : 20 - index * 3
})))
const poolPreviewRun = computed<AirdropRun>(() => ({ id: -1, name: 'TokenFree 补给行动（物资清单预览）', starts_at: '', ends_at: '', prize_pool: previewPool.value }))
const previewReward = computed<ItemGrant>(() => ({ id: 0, user_id: 0, item_id: items.value[0]?.id || 0, name: items.value[0]?.name || '示例空投物资', quantity: 1, cover_asset: items.value[0]?.cover_asset || '', general_animation_asset: items.value[0]?.general_animation_asset || '', description: items.value[0]?.description || '本次找到的补给物资', created_at: '' }))
let previewTimer = 0
function previewBattle(mode: 'invite' | 'empty' | 'found', reentry = false) {
  window.clearInterval(previewTimer); battlePreview.value = mode; previewRemaining.value = 3600
  if (mode === 'invite') {
    const now = new Date(); invitationPreviewTime.value = now.toISOString(); invitationPreviewKey.value++
    invitationPreviewRuns.value = [{ id: -now.getTime(), name: reentry ? 'TokenFree 补给行动（第二次搜索预览）' : 'TokenFree 补给行动（预览）', starts_at: now.toISOString(), ends_at: new Date(now.getTime() + 3600000).toISOString(), max_searches_per_user: 2, effect: 'military', entry_count: reentry ? 1 : 0, draw_count: reentry ? 1 : 0, next_entry_cost: reentry ? { kind: 'points', quantity: 10 } : { kind: 'none' }, prize_pool: previewPool.value }]
  }
  const deadline = performance.now() + 3600000
  if (mode === 'invite') previewTimer = window.setInterval(() => { previewRemaining.value = Math.max(0, Math.ceil((deadline - performance.now()) / 1000)); if (!previewRemaining.value) closeBattlePreview() }, 250)
}
function closeBattlePreview() { window.clearInterval(previewTimer); battlePreview.value = null }
useAirdropPageLock(computed(() => !!battlePreview.value && battlePreview.value !== 'invite'))
onBeforeUnmount(() => window.clearInterval(previewTimer))
const previewImage = ref(''), assetUploading = ref(false), assetError = ref('')
const previewPrize = ref<{ item_id: number; quantity: number }>()
const previewItem = computed(() => previewPrize.value ? items.value.find(item => item.id === previewPrize.value!.item_id) : items.value[0])
function preview(effect?: string, image?: string, prize?: { item_id: number; quantity: number }) { previewEffect.value = resolveAirdropEffect(effect); previewImage.value = image ? pointsAssetURL(image) : ''; previewPrize.value = prize; previewOpen.value = true }
async function uploadImage(event: Event) {
  const input = event.target as HTMLInputElement, file = input.files?.[0]
  if (!file) return
  assetError.value = ''
  if (!['image/png', 'image/jpeg'].includes(file.type) || file.size > 8 * 1024 * 1024) { assetError.value = '请选择不超过 8 MB 的 PNG 或 JPEG 图片'; input.value = ''; return }
  assetUploading.value = true
  try { const asset = await uploadPointsAsset(file, 'icon'); if (asset.kind !== 'image') throw new Error('请选择 PNG 或 JPEG 图片'); form.value.lid_image_asset = asset.id; previewKey.value++ }
  catch (e) { assetError.value = e instanceof Error ? e.message : '图片上传失败' }
  finally { assetUploading.value = false; input.value = '' }
}
async function loadAirdrops() {
  loading.value = true; error.value = ''
  try { list.value = (await listAdminAirdrops(props.client)).airdrops }
  catch (e) { error.value = e instanceof Error ? e.message : '加载失败' } finally { loading.value = false }
}
async function loadItems() {
  if (itemsLoading.value) return
  itemsLoading.value = true; itemsError.value = ''
  try { items.value = await fetchManagedItems(true) }
  catch (e) { itemsError.value = e instanceof Error ? e.message : '加载失败' } finally { itemsLoading.value = false }
}
async function load() { await Promise.all([loadAirdrops(), loadItems()]) }
function edit(c?: AirdropConfig) {
  form.value = { description: '', max_participants: 0, show_participant_count: false, repeat_policy: 'unlimited', repeat_group: '', visibility: { mode: 'all', allowed_emails: [] }, blacklist: [], condition_match: 'all', auto_bonus_percent: 0, conditions: [], ...blank(), ...(c ? JSON.parse(JSON.stringify(c)) : {}), timing: c ? c.timing || 'random' : 'fixed', effect: resolveAirdropEffect(c?.effect) }
  delete form.value.reentry_cost
  form.value.max_wins_per_user ||= 1
  form.value.extra_search_cost ||= { kind: 'none' }
  if (!legacyPrizes.value) form.value.draw_mode = 'probability'
  else delete form.value.draw_mode
  if (!c?.entry_cost) {
    const points = form.value.conditions?.filter(condition => condition.dimension === 'points_spend').reduce((sum, condition) => sum + (condition.threshold || 0), 0) || 0
    form.value.entry_cost = points ? { kind: 'points', quantity: points } : { kind: 'none' }
  }
  form.value.conditions = (form.value.conditions || []).filter(condition => condition.dimension !== 'points_spend')
  form.value.visibility ||= { mode: 'all', allowed_emails: [] }
  prizeDrafts.value = c?.prizes[0]?.prize_type ? c.prizes.map(p => ({ name: p.name, prize_type: 'item', item_id: p.item_id, value: p.value || 1, probability: p.probability || 0, repeat_win_decay_percent: p.repeat_win_decay_percent ?? c.repeat_win_decay_percent ?? 0, weight: p.weight || 0, stock: p.stock || 1, codesText: '' })) : [{ name: '', prize_type: 'item', item_id: 0, value: 1, weight: 0, stock: 1, codesText: '' }]
  delete form.value.repeat_win_decay_percent
  previewKey.value++; formError.value = ''; assetError.value = ''; open.value = true
}
async function save() {
  if (!validAirdrop(config.value) || busy.value || assetUploading.value) return
  busy.value = true; formError.value = ''
  try { await saveAirdrop(props.client, { ...config.value, name: form.value.name.trim() }); open.value = false; await load() }
  catch (e) { formError.value = e instanceof Error ? e.message : '保存失败' } finally { busy.value = false }
}
async function toggle(c: AirdropConfig) {
  if (busy.value) return
  busy.value = true; error.value = ''
  try { await saveAirdrop(props.client, { ...c, enabled: !c.enabled }); await load() } catch (e) { error.value = e instanceof Error ? e.message : '保存失败' } finally { busy.value = false }
}
async function remove() {
  if (!deleting.value || busy.value) return
  busy.value = true; error.value = ''
  try { await deleteAirdrop(props.client, deleting.value.id); deleting.value = null; await load() } catch (e) { error.value = e instanceof Error ? e.message : '删除失败' } finally { busy.value = false }
}
onMounted(load)
</script>

<template>
  <section class="space-y-5" data-testid="airdrop-admin">
    <div class="flex flex-wrap items-center justify-between gap-3"><div><h2 class="text-lg font-semibold">空投</h2><p class="mt-1 text-sm text-gray-500">在设定时间范围内投放 TokenFree 资源补给，可面向全部或指定用户；中奖次数仅控制发奖成本，可搜寻次数及额外消耗单独设置，不限制进入查看。</p></div><div class="flex flex-wrap gap-2"><button type="button" class="btn btn-secondary" @click="preview('military')">预览空投特效</button><button type="button" class="btn btn-secondary" @click="previewBattle('invite')">预览入场邀请</button><button type="button" class="btn btn-secondary" @click="previewBattle('invite', true)">预览再次搜索（积分）</button><button type="button" class="btn btn-secondary" @click="previewBattle('empty')">预览未获物资</button><button type="button" class="btn btn-secondary" @click="previewBattle('found')">预览找到物资</button><button type="button" class="btn btn-primary" @click="edit()">新增空投</button></div></div>
    <p v-if="error" role="alert" class="text-sm text-red-600">空投列表加载失败：{{ error }} <button type="button" class="underline" @click="loadAirdrops">重试</button></p>
    <button type="button" class="btn btn-secondary" :disabled="itemsLoading || !items.length" @click="poolPreviewOpen = true">预览物资清单</button>
    <p v-if="loading" role="status">加载中…</p>
    <p v-else-if="!error && !list.length" class="card p-6 text-sm text-gray-500">暂无空投。</p>
    <article v-for="c in list" :key="c.id" class="card space-y-3 p-5">
      <div class="flex items-start justify-between gap-3"><h3 class="min-w-0 break-words font-medium">{{ c.name }}</h3><span class="shrink-0 rounded-full px-2.5 py-1 text-xs font-medium" :class="cardStatus(c).color" data-testid="airdrop-status">{{ cardStatus(c).label }}</span></div>
      <p class="text-sm text-gray-500">{{ c.mode === 'daily' ? '每天' : c.date }} {{ c.start_time }}–{{ c.end_time }} {{ c.timing === 'fixed' ? '开放领取' : `随机开启 · 停留 ${c.stay_seconds} 秒` }} · 北京时间</p>
      <p class="text-sm text-gray-500">特效：{{ airdropEffects.find(effect => effect.id === resolveAirdropEffect(c.effect))?.name }}</p>
      <p class="text-sm text-gray-500">每人每期最多中奖 {{ c.max_wins_per_user || 1 }} 次 · 可搜寻 {{ c.max_searches_per_user || '不限' }} 次{{ c.allow_extra_search ? '（允许额外搜寻）' : '' }} · 投放范围：{{ c.audience === 'users' ? `指定 ${c.user_ids?.length || 0} 位用户` : '全部用户' }}</p>
      <p v-for="(p, index) in c.stock_summary?.prizes || c.prizes" :key="index" class="text-sm" data-testid="airdrop-prize-stock">{{ p.name }} {{ p.prize_type ? `×${p.value} · 库存 ${'remaining_stock' in p ? p.remaining_stock : p.stock}/${p.stock} · ${c.draw_mode === 'probability' ? '中奖概率 ' + p.probability / 10000 + '%' : '旧版权重，请编辑设置概率'}` : `×${p.quantity} · ${p.probability / 10000}% · 库存 不限` }}<span v-if="p.prize_type && c.draw_mode === 'probability'"> · 中奖后概率降低 {{ p.repeat_win_decay_percent ?? c.repeat_win_decay_percent ?? 0 }}%</span></p>
      <p class="text-sm text-gray-500" data-testid="airdrop-search-count">本期已搜寻 {{ (c.stock_summary?.searches || 0).toLocaleString() }} 次（含空箱）</p>
      <div class="flex flex-wrap gap-2"><button type="button" class="btn btn-secondary btn-sm" @click="participantsFor = c">参与用户</button><button type="button" class="btn btn-secondary btn-sm" @click="recordsFor = c">获得记录</button></div>
      <div class="flex flex-wrap gap-2"><button type="button" class="btn btn-secondary btn-sm" @click="preview(c.effect, c.lid_image_asset, c.prizes[0])">预览特效</button><button type="button" class="btn btn-secondary btn-sm" :disabled="busy || loading" @click="loadAirdrops">刷新数量</button><button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="edit(c)">编辑</button><button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="toggle(c)">{{ c.enabled ? '停用' : '启用' }}</button><button type="button" class="btn btn-secondary btn-sm text-red-600" :disabled="busy" @click="deleting = c">删除</button></div>
    </article>
    <BaseDialog :show="open" :title="form.id ? '编辑空投' : '新增空投'" width="medium-wide" :close-on-escape="!busy && !assetUploading && !previewOpen" :show-close-button="!busy && !assetUploading" @close="!busy && !assetUploading && (open = false)">
      <form class="space-y-4" data-testid="airdrop-form" @submit.prevent="save">
        <CampaignFields v-model="form" :client="client" :busy="busy" :items="items">
        <fieldset class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
          <legend class="px-1 text-sm font-medium">空投特效</legend>
          <label class="block"><span class="input-label">展示样式</span><select v-model="form.effect" aria-label="空投特效" class="input" :disabled="busy"><option v-for="effect in airdropEffects" :key="effect.id" :value="effect.id">{{ effect.name }}</option></select></label>
          <p class="text-xs text-gray-500">{{ airdropEffects.find(effect => effect.id === form.effect)?.description }}</p>
          <div v-if="open" class="mx-auto max-w-xs rounded-xl bg-gradient-to-b from-slate-600 to-stone-700 p-2" data-testid="airdrop-effect-preview"><AirdropEffect :key="`${form.effect}-${previewKey}`" :effect="form.effect" :lid-image-url="form.lid_image_asset ? pointsAssetURL(form.lid_image_asset) : ''" /></div>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="previewKey++">重播特效</button>
          <button type="button" class="btn btn-secondary btn-sm ml-2" @click="preview(form.effect, form.lid_image_asset, config.prizes[0])">放大预览</button>
        </fieldset>
        <fieldset class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700"><legend class="px-1 text-sm font-medium">箱盖内侧图片</legend><input type="file" accept="image/png,image/jpeg" aria-label="上传空投箱盖图片" :disabled="busy || assetUploading" @change="uploadImage" /><p class="text-xs text-gray-500">开箱后显示在箱盖内侧。支持 PNG、JPEG，最大 8 MB，边长不超过 4096 像素；图片会完整展示。</p><p v-if="assetUploading" role="status" class="text-sm text-gray-500">图片上传中…</p><p v-if="assetError" role="alert" class="text-sm text-red-600">{{ assetError }}</p><div v-if="form.lid_image_asset" class="flex items-center gap-3"><img :src="pointsAssetURL(form.lid_image_asset)" alt="箱盖内侧图片预览" class="h-28 max-w-full rounded-lg object-contain" /><button type="button" class="btn btn-secondary btn-sm" :disabled="busy || assetUploading" @click="form.lid_image_asset = ''; previewKey++">移除图片</button></div></fieldset>
        </CampaignFields>
        <fieldset v-if="!legacyPrizes" :disabled="busy" class="space-y-3"><legend class="mb-2 text-sm font-medium">空投道具</legend>
          <p v-if="itemsLoading" role="status" class="text-sm text-gray-500">道具库加载中…</p>
          <p v-else-if="itemsError" role="alert" class="text-sm text-red-600">道具库加载失败：{{ itemsError }} <button type="button" class="underline" :disabled="busy" @click="loadItems">重试加载道具</button></p>
          <LotteryPrizesEditor v-model="prizeDrafts" :available-items="items" :max-participants="form.max_participants" :weight-multiplier="totalWeightMultiplier(form.conditions || [], form.auto_bonus_percent || 0)" :has-conditions="!!form.conditions?.length" instant item-only probability />
          <p class="text-xs text-gray-500">每个奖项单独设置中奖后概率降低比例，0% 表示不降低，100% 表示同一用户本期只能中该奖项一次。例如原概率 50%、降低比例 50%，每中一次后依次变为 25%、12.5%。各用户、各奖项独立计算，本期结束后重置；缩小范围后，同一个随机值仍可匹配后面的奖项。修改后立即按本期已中奖次数计算。</p>
          <p class="text-xs text-gray-500">点击时立即开奖，在可搜寻次数内可再次开箱，达到每人中奖上限后不再发奖，库存按本期共用。每次搜寻按奖项概率及同奖项中奖后的降低比例开奖，条件仅用于判断参与资格，不放大中奖率。修改概率立即对本期生效，已发数量和库存不重置。每位道具中奖用户获得 1 件；物资发完后仍可按原消耗规则搜寻，结果为空箱，直到空投结束。</p>
        </fieldset>
        <p v-if="!legacyPrizes" class="text-xs text-gray-500">每项概率单独设置为 0%～100%，无需加总。每次只取一个随机值，从上往下匹配，优先发放第一个有库存且命中的奖项；发完的奖项直接跳过。未命中任何奖项、达到中奖上限或全部发完时为空箱。前面的概率范围会遮住后面重叠的部分，建议稀有奖在前、普通奖在后。最低可设 0.0001%；进行中的本期保留原奖项顺序。</p>
        <fieldset v-else class="space-y-3"><legend class="mb-2 text-sm font-medium">补给资源与出现概率</legend>
          <p v-if="itemsLoading" role="status" class="text-sm text-gray-500">道具库加载中…</p>
          <p v-else-if="itemsError" role="alert" class="text-sm text-red-600">道具库加载失败：{{ itemsError }} <button type="button" class="underline" :disabled="busy" @click="loadItems">重试加载道具</button></p>
          <p v-else-if="!items.length" class="text-sm text-gray-500">暂无已启用道具，请先到道具管理中配置。</p>
          <div v-for="(p, index) in form.prizes" :key="index" class="grid items-end gap-3 rounded-xl border border-gray-200 p-3 dark:border-dark-700 sm:grid-cols-[1fr_100px_110px_auto]" data-testid="airdrop-prize-row"><label><span class="input-label">道具</span><select v-model.number="p.item_id" aria-label="空投道具" class="input" :disabled="busy || itemsLoading" @change="p.name = items.find(i => i.id === p.item_id)?.name || ''"><option :value="0" disabled>请选择道具</option><option v-if="p.item_id && !items.some(item => item.id === p.item_id)" :value="p.item_id" disabled>{{ p.name }}（不可用）</option><option v-for="item in items" :key="item.id" :value="item.id">{{ item.name }}</option></select></label><label><span class="input-label">数量</span><input v-model.number="p.quantity" aria-label="空投道具数量" type="number" class="input" min="1" max="1000000" step="1" :disabled="busy" /></label><label><span class="input-label">概率（%）</span><input :value="p.probability / 10000" aria-label="空投资源概率" type="number" class="input" min="0" max="100" step="0.0001" :disabled="busy" @input="p.probability = ($event.target as HTMLInputElement).value === '' ? NaN : Math.round(Number(($event.target as HTMLInputElement).value) * 10000)" /></label><button type="button" class="btn btn-secondary" :disabled="busy" @click="form.prizes.splice(index, 1)">删除</button></div>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || form.prizes.length >= 20" @click="form.prizes.push({ item_id: 0, name: '', quantity: 1, probability: 0 })">添加道具</button>
          <p class="text-xs text-gray-500">每项概率单独设置，无需加总。每次用同一个随机值从上往下匹配，只领取第一个命中的奖项；前面的概率范围会遮住后面重叠的部分。未命中任何奖项或达到每人中奖上限时为空箱，仍可在可搜寻次数内继续搜寻。</p>
        </fieldset>
        <p v-if="formError" role="alert" class="text-sm text-red-600">{{ formError }}</p>
        <div class="flex justify-end gap-3"><button type="button" class="btn btn-secondary" :disabled="busy || assetUploading" @click="open = false">取消</button><button type="submit" class="btn btn-primary" :disabled="busy || assetUploading || !validAirdrop(config)">{{ busy ? '保存中…' : '保存' }}</button></div>
      </form>
    </BaseDialog>
    <AirdropHost v-if="battlePreview === 'invite'" :key="invitationPreviewKey" :client="client" :runs="invitationPreviewRuns" :server-time="invitationPreviewTime" :preview-item="items[0]" preview />
    <AirdropPrizePoolDialog v-if="poolPreviewOpen" :run="poolPreviewRun" :client="client" preview @close="poolPreviewOpen = false" />
    <Teleport to="body"><AirdropBattleDialog v-if="battlePreview && battlePreview !== 'invite'" :key="battlePreview" :mode="battlePreview" name="TokenFree 补给行动" :remaining="previewRemaining" :reward="previewReward" preview @close="closeBattlePreview" /></Teleport>
    <BaseDialog :show="!!recordsFor" :title="`获得记录 · ${recordsFor?.name || ''}`" width="wide" @close="recordsFor = null"><ItemGrantRecords v-if="recordsFor" :key="recordsFor.id" :airdrop-id="recordsFor.id" :client="client" /></BaseDialog>
    <BaseDialog :show="!!participantsFor" :title="`参与用户 · ${participantsFor?.name || ''}`" width="wide" :close-on-click-outside="true" @close="participantsFor = null"><AirdropParticipants v-if="participantsFor" :key="participantsFor.id" :airdrop-id="participantsFor.id" :client="client" /></BaseDialog>
    <AirdropPreview :show="previewOpen" :effect="previewEffect" :lid-image-url="previewImage" :reward-item="previewItem" :reward-quantity="previewPrize?.quantity" @close="previewOpen = false" />
    <BaseDialog :show="!!deleting" title="删除空投" width="narrow" :show-close-button="!busy" :close-on-escape="!busy" @close="!busy && (deleting = null)"><p>确认删除「{{ deleting?.name }}」？正在展示的该空投也会停止。</p><template #footer><button type="button" class="btn btn-secondary" :disabled="busy" @click="deleting = null">取消</button><button type="button" class="btn btn-danger" :disabled="busy" @click="remove">删除</button></template></BaseDialog>
  </section>
</template>
