<script setup lang="ts">
import { computed, defineAsyncComponent, onMounted, ref, shallowRef, toRaw, watch } from 'vue'
import { useAuthStore } from '@/stores/auth'
import { beijingToday } from '@/utils/beijingTime'
import { fetchManagedItems, type ManagedItem } from '@/api/pointsShop'
import { entryCostText, validCampaignFields, type AirdropConfig } from '@/api/airdrop'
import { unwrap, type LotteryClient } from '@/api/lotteryClient'
import BaseDialog from '@/components/common/BaseDialog.vue'
import EmberArrival from './EmberArrival.vue'
import EmberRewardsEditor from './EmberRewardsEditor.vue'
import { checkRewards, createPreviewPool, defaultRewards, type EmberRewards, type PreviewPool } from './rewards'
import IdleTrialBalance from './IdleTrialBalance.vue'
import CampaignFields from '../CampaignFields.vue'
import EmberParticipants from './EmberParticipants.vue'

const EmberEchoLayout = defineAsyncComponent(() => import('./EmberEchoLayout.vue'))
const props = defineProps<{ client: LotteryClient }>()
const auth = useAuthStore()
type Draft = Omit<AirdropConfig, 'prizes'> & { rewards: EmberRewards; participant_count?: number; status?: string; stock_summary?: unknown }
const preview = shallowRef<{ draft: Draft; pool: PreviewPool } | null>(null)
const participantsFor = ref<Draft | null>(null)
const pools = new WeakMap<EmberRewards, PreviewPool>()
const drafts = ref<Draft[]>([])
const remote = ref<Draft[]>([])
const campaigns = computed(() => [...remote.value, ...drafts.value])
const busy = ref(false)
const statuses: Record<string, string> = { active: '进行中', pending: '待开启', ended: '本场已结束', disabled: '未启用' }
const endpoint = '/v1/admin/embers'
const open = ref(false)
const deleting = ref<Draft>()
const error = ref('')
const key = `ember_echo_draft_${auth.user?.id ?? 'preview'}`
const blank = (): Draft => ({
  id: 0, rewards: defaultRewards(), name: '余烬回响', description: '', enabled: false, effect: 'ember-echo',
  max_participants: 0, max_wins_per_user: 1, max_searches_per_user: 0, extra_searches_per_user: 0, allow_extra_search: false, extra_search_cost: { kind: 'none' }, entry_cost: { kind: 'none' },
  repeat_policy: 'unlimited', repeat_group: '', show_participant_count: false,
  condition_match: 'all', auto_bonus_percent: 0, conditions: [], blacklist: [],
  audience: 'all', user_ids: [], visibility: { mode: 'all', allowed_emails: [] },
  mode: 'daily', timing: 'fixed', date: beijingToday(), start_time: '09:00', end_time: '18:00',
  stay_seconds: 60, notify_start: [], notify_end: []
})
const example = blank()
const countdown = ref<number>()
function toggleCountdown() {
  countdown.value = countdown.value ? undefined : Date.now()
}
function openExample() {
  countdown.value = undefined
  showPreview(example)
}
const form = ref(blank())
const items = ref<ManagedItem[]>([])
const itemError = ref(false)
async function loadItems() {
  itemError.value = false
  try { items.value = await fetchManagedItems(true) }
  catch { itemError.value = true }
}
// 预览余额不写入草稿。修改奖励配置后按新预算重新模拟。
watch(() => form.value.rewards, rewards => pools.delete(rewards), { deep: true })
function showPreview(draft: Draft) {
  const pool = pools.get(draft.rewards) ?? createPreviewPool(draft.rewards)
  pools.set(draft.rewards, pool)
  const cost = draft.entry_cost
  const item = cost?.kind === 'item' && items.value.find(i => i.id === cost.item_id)
  preview.value = { draft: item ? { ...draft, entry_cost: { ...cost, item_name: item.name } } : draft, pool }
}

const rewardSummary = computed(() => checkRewards(form.value.rewards))
const canSave = computed(() => !rewardSummary.value.error && validCampaignFields(form.value))
try {
  const raw = sessionStorage.getItem(key)
  if (raw) {
    const saved = JSON.parse(raw)
    const list = Array.isArray(saved) ? saved : [{ ...saved, id: 1 }]
    drafts.value = list.map(draft => {
      delete draft.reentry_cost
      return { ...blank(), ...draft, id: -Math.abs(draft.id), enabled: false, rewards: draft.rewards ?? defaultRewards() }
    })
  }
} catch { error.value = '本地草稿读取失败' }

function edit(draft?: Draft) {
  form.value = draft ? structuredClone(toRaw(draft)) : blank()
  error.value = ''
  open.value = true
  void loadItems()
}
async function load() {
  const { embers } = await unwrap<{ embers: Draft[] }>(props.client.http.get(endpoint))
  remote.value = (embers ?? []).map(item => ({ ...blank(), ...item }))
}
async function run(action: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try { await action() }
  catch (e) { error.value = e instanceof Error ? e.message : '操作未成功，请重试。' }
  finally { busy.value = false }
}
onMounted(() => run(load))
function removeLocal(id: number) {
  drafts.value = drafts.value.filter(d => d.id !== id)
  sessionStorage.setItem(key, JSON.stringify(drafts.value))
}
function save(draft: Draft) {
  return run(async () => {
    const payload = { ...draft, id: Math.max(0, draft.id), name: draft.name.trim() }
    delete payload.status
    delete payload.stock_summary
    const http = props.client.http
    await unwrap(payload.id ? http.put(`${endpoint}/${payload.id}`, payload) : http.post(endpoint, payload))
    open.value = false
    if (draft.id < 0) removeLocal(draft.id)
    await load()
  })
}
function remove(draft: Draft) {
  return run(async () => {
    if (draft.id < 0) removeLocal(draft.id)
    else await unwrap(props.client.http.delete(`${endpoint}/${draft.id}`))
    deleting.value = undefined
    await load()
  })
}
</script>

<template>
  <section class="space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h2 class="text-lg font-semibold">余烬回响</h2>
        <p class="mt-1 text-sm text-gray-500">启用后按北京时间自动开场。预览仅模拟开箱，不扣费、不发奖。</p>
      </div>
      <div class="flex flex-wrap gap-2">
        <button type="button" class="btn btn-secondary" @click="toggleCountdown">{{ countdown ? '取消倒计时预览' : '预览开始倒计时' }}</button>
        <button type="button" class="btn btn-secondary" @click="openExample">预览入场邀请</button>
        <button type="button" class="btn btn-primary" @click="edit()">新增余烬回响</button>
      </div>
    </div>
    <EmberArrival v-if="countdown" :server-time="new Date(countdown).toISOString()"
      :runs="[{ id: 1, starts_at: new Date(countdown + 10000).toISOString(), draws_at: new Date(countdown + 610000).toISOString() }]"
      :blocked="open || !!preview" @open="openExample" />
    <IdleTrialBalance v-if="auth.isAdmin" />
    <p v-if="error && !open && !deleting" role="alert" class="text-sm text-red-600">{{ error }}</p>
    <p v-if="!campaigns.length && !busy" class="card p-6 text-sm text-gray-500">暂无余烬回响活动。</p>
    <article v-for="draft in campaigns" :key="draft.id" class="card space-y-3 p-5">
      <div class="flex items-start justify-between gap-3">
        <h3 class="min-w-0 break-words font-medium">{{ draft.name }}</h3>
        <span class="shrink-0 rounded-full bg-gray-100 px-2.5 py-1 text-xs text-gray-600 dark:bg-dark-700 dark:text-gray-300">{{ draft.id < 0 ? '本地草稿 · 编辑后保存' : statuses[draft.status || ''] || (draft.enabled ? '已启用' : '未启用') }}</span>
      </div>
      <p class="text-sm text-gray-500">{{ draft.mode === 'daily' ? '每天' : draft.date }} {{ draft.start_time }}–{{ draft.end_time }} · {{ draft.timing === 'fixed' ? '定时开放' : `随机开启 · 停留 ${draft.stay_seconds} 秒` }} · 北京时间</p>
      <p class="text-sm text-gray-500">投放范围：{{ draft.audience === 'users' ? `指定 ${draft.user_ids?.length} 位用户` : '全部用户' }} · 参与人数上限：{{ draft.max_participants || '不限' }}</p>
      <p class="text-sm text-gray-500">本期发放上限：${{ draft.rewards.budget.toFixed(2) }} · 可抽 {{ draft.max_searches_per_user || '不限' }} 次{{ draft.allow_extra_search ? ` · 额外 ${draft.extra_searches_per_user || 0} 次` : '' }} · 可中奖 {{ draft.max_wins_per_user || 1 }} 次 · 参与消耗：{{ entryCostText(draft.entry_cost) }} · {{ draft.rewards.ranges.length }} 档奖励 · 中奖概率 {{ checkRewards(draft.rewards).chance }}%</p>
      <div class="flex flex-wrap gap-2">
        <button type="button" class="btn btn-secondary btn-sm" @click="showPreview(draft)">预览特效</button><button v-if="draft.id > 0" type="button" class="btn btn-secondary btn-sm" @click="participantsFor = draft">参与人数 {{ draft.participant_count || 0 }}</button>
        <button v-if="draft.id > 0" type="button" class="btn btn-primary btn-sm" :disabled="busy" @click="save({ ...draft, enabled: !draft.enabled })">{{ draft.enabled ? '停用' : '启用' }}</button>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="edit(draft)">编辑</button>
        <button type="button" class="btn btn-secondary btn-sm text-red-600" @click="deleting = draft">删除</button>
      </div>
    </article>
    <BaseDialog :show="open" :title="form.id ? '编辑余烬回响' : '新增余烬回响'" width="medium-wide"
      :close-on-escape="!preview" @close="open = false">
      <form id="ember-config" class="space-y-4" :inert="!!preview" @submit.prevent="canSave && save(form)">
        <CampaignFields :model-value="form" label="余烬回响" :client="client" :searchable="false" :show-limits="true" :busy="busy" :items="items">
          <p v-if="itemError" class="text-sm text-red-600">道具库加载失败。<button type="button" class="underline" @click="loadItems">重试</button></p>
          <EmberRewardsEditor v-model="form.rewards" :summary="rewardSummary" />
          <fieldset class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
            <legend class="px-1 text-sm font-medium">场景特效</legend>
            <label class="block"><span class="input-label">展示样式</span>
              <select v-model="form.effect" class="input"><option value="ember-echo">余烬回响 · 星域宝箱 3D</option></select>
            </label>
            <button type="button" class="btn btn-secondary btn-sm" :disabled="!!rewardSummary.error" @click="showPreview(form)">预览特效</button>
          </fieldset>
        </CampaignFields>
        <p class="text-sm text-gray-500">{{ form.enabled ? '启用后按设定时间开放，当前已在固定开放时段内则立即开始。' : '保存后暂不开放，可在列表中点「启用」。' }}参与条件和消耗保存后立即生效。已开场的发放上限和奖励档位保持不变。</p>
        <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
      </form>
      <template #footer>
        <button type="button" class="btn btn-secondary" @click="open = false">取消</button>
        <button type="submit" form="ember-config" class="btn btn-primary" :disabled="!canSave || busy">{{ busy ? '保存中…' : form.enabled ? '保存并启用' : '保存' }}</button>
      </template>
    </BaseDialog>
    <BaseDialog :show="!!participantsFor" :title="`参与明细 · ${participantsFor?.name || ''}`" width="wide" :close-on-click-outside="true" @close="participantsFor = null"><EmberParticipants v-if="participantsFor" :key="participantsFor.id" :ember-id="participantsFor.id" :client="client" /></BaseDialog>
    <BaseDialog :show="!!deleting" title="删除余烬回响" width="narrow" @close="deleting = undefined">
      <p>确认删除「{{ deleting?.name }}」{{ deleting && deleting.id < 0 ? '的本地草稿' : '' }}？</p>
      <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
      <template #footer>
        <button type="button" class="btn btn-secondary" @click="deleting = undefined">取消</button>
        <button type="button" class="btn btn-danger" :disabled="busy" @click="deleting && remove(deleting)">删除</button>
      </template>
    </BaseDialog>
    <EmberEchoLayout v-if="preview" run-id="preview-01" :client="client" :draft="preview.draft" :pool="preview.pool" :title="preview.draft.name" :description="preview.draft.description" @exit="preview = null" />
  </section>
</template>
