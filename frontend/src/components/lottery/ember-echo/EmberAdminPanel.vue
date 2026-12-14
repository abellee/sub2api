<script setup lang="ts">
import { computed, defineAsyncComponent, ref, shallowRef, toRaw, watch } from 'vue'
import { useAuthStore } from '@/stores/auth'
import { beijingToday } from '@/utils/beijingTime'
import { validCampaignFields, type AirdropConfig } from '@/api/airdrop'
import type { LotteryClient } from '@/api/lotteryClient'
import BaseDialog from '@/components/common/BaseDialog.vue'
import EmberArrival from './EmberArrival.vue'
import EmberRewardsEditor from './EmberRewardsEditor.vue'
import { checkRewards, createPreviewPool, defaultRewards, type EmberRewards, type PreviewPool } from './rewards'
import IdleTrialBalance from './IdleTrialBalance.vue'
import CampaignFields from '../CampaignFields.vue'

const EmberEchoLayout = defineAsyncComponent(() => import('./EmberEchoLayout.vue'))
defineProps<{ client: LotteryClient }>()
const auth = useAuthStore()
type Draft = Omit<AirdropConfig, 'prizes'> & { rewards: EmberRewards }
const preview = shallowRef<{ draft: Draft; pool: PreviewPool } | null>(null)
const pools = new WeakMap<EmberRewards, PreviewPool>()
const drafts = ref<Draft[]>([])
const open = ref(false)
const deleting = ref<Draft>()
const error = ref('')
const key = `ember_echo_draft_${auth.user?.id ?? 'preview'}`
const blank = (): Draft => ({
  id: 0, rewards: defaultRewards(), name: '余烬回响', description: '', enabled: false, effect: 'ember-echo',
  max_participants: 0, max_wins_per_user: 1,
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
// 预览余额不写入草稿。修改奖励配置后按新预算重新模拟。
watch(() => form.value.rewards, rewards => pools.delete(rewards), { deep: true })
function showPreview(draft: Draft) {
  const pool = pools.get(draft.rewards) ?? createPreviewPool(draft.rewards)
  pools.set(draft.rewards, pool)
  preview.value = { draft, pool }
}

const rewardSummary = computed(() => checkRewards(form.value.rewards))
const canSave = computed(() => !rewardSummary.value.error && validCampaignFields(form.value))
try {
  const raw = sessionStorage.getItem(key)
  if (raw) {
    const saved = JSON.parse(raw)
    const list = Array.isArray(saved) ? saved : [{ ...saved, id: 1 }]
    drafts.value = list.map(draft => {
      for (const field of ['max_searches_per_user', 'allow_extra_search', 'extra_search_cost', 'entry_cost', 'reentry_cost']) delete draft[field]
      return { ...blank(), ...draft, rewards: draft.rewards ?? defaultRewards() }
    })
  }
} catch { error.value = '本地草稿读取失败' }

function edit(draft?: Draft) {
  form.value = draft ? structuredClone(toRaw(draft)) : blank()
  error.value = ''
  open.value = true
}
function persist(next: Draft[]) {
  try {
    sessionStorage.setItem(key, JSON.stringify(next))
    drafts.value = next
    open.value = false
    deleting.value = undefined
    error.value = ''
  } catch { error.value = '浏览器无法保存草稿，请检查存储空间。' }
}
function saveDraft() {
  if (!canSave.value) return
  const draft = { ...toRaw(form.value), name: form.value.name.trim() }
  if (draft.id) persist(drafts.value.map(item => item.id === draft.id ? draft : item))
  else persist([{ ...draft, id: Date.now() }, ...drafts.value])
}
</script>

<template>
  <section class="space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h2 class="text-lg font-semibold">余烬回响</h2>
        <p class="mt-1 text-sm text-gray-500">草稿仅保存在当前标签页。预览按配置模拟抽奖，不扣费、不发奖。</p>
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
    <p v-if="!drafts.length" class="card p-6 text-sm text-gray-500">暂无余烬回响活动。</p>
    <article v-for="draft in drafts" :key="draft.id" class="card space-y-3 p-5">
      <div class="flex items-start justify-between gap-3">
        <h3 class="min-w-0 break-words font-medium">{{ draft.name }}</h3>
        <span class="shrink-0 rounded-full bg-gray-100 px-2.5 py-1 text-xs text-gray-600 dark:bg-dark-700 dark:text-gray-300">本地草稿</span>
      </div>
      <p class="text-sm text-gray-500">{{ draft.mode === 'daily' ? '每天' : draft.date }} {{ draft.start_time }}–{{ draft.end_time }} · {{ draft.timing === 'fixed' ? '定时开放' : `随机开启 · 停留 ${draft.stay_seconds} 秒` }} · 北京时间</p>
      <p class="text-sm text-gray-500">投放范围：{{ draft.audience === 'users' ? `指定 ${draft.user_ids?.length} 位用户` : '全部用户' }} · 参与人数上限：{{ draft.max_participants || '不限' }}</p>
      <p class="text-sm text-gray-500">本期发放上限：${{ draft.rewards.budget.toFixed(2) }} · {{ draft.rewards.ranges.length }} 档奖励 · 中奖概率 {{ checkRewards(draft.rewards).chance }}%</p>
      <div class="flex flex-wrap gap-2">
        <button type="button" class="btn btn-secondary btn-sm" @click="showPreview(draft)">预览特效</button>
        <button type="button" class="btn btn-secondary btn-sm" @click="edit(draft)">编辑</button>
        <button type="button" class="btn btn-secondary btn-sm text-red-600" @click="deleting = draft">删除</button>
      </div>
    </article>
    <BaseDialog :show="open" :title="form.id ? '编辑余烬回响' : '新增余烬回响'" width="medium-wide"
      :close-on-escape="!preview" @close="open = false">
      <form id="ember-config" class="space-y-4" :inert="!!preview" @submit.prevent="saveDraft">
        <CampaignFields :model-value="form" label="余烬回响" :client="client" :searchable="false">
          <EmberRewardsEditor v-model="form.rewards" :summary="rewardSummary" />
          <fieldset class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
            <legend class="px-1 text-sm font-medium">场景特效</legend>
            <label class="block"><span class="input-label">展示样式</span>
              <select v-model="form.effect" class="input"><option value="ember-echo">余烬回响 · 星域宝箱 3D</option></select>
            </label>
            <button type="button" class="btn btn-secondary btn-sm" :disabled="!!rewardSummary.error" @click="showPreview(form)">预览特效</button>
          </fieldset>
        </CampaignFields>
        <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
      </form>
      <template #footer>
        <button type="button" class="btn btn-secondary" @click="open = false">取消</button>
        <button type="submit" form="ember-config" class="btn btn-primary" :disabled="!canSave">保存草稿</button>
      </template>
    </BaseDialog>
    <BaseDialog :show="!!deleting" title="删除余烬回响" width="narrow" @close="deleting = undefined">
      <p>确认删除「{{ deleting?.name }}」的本地草稿？</p>
      <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
      <template #footer>
        <button type="button" class="btn btn-secondary" @click="deleting = undefined">取消</button>
        <button type="button" class="btn btn-danger" @click="persist(drafts.filter(item => item.id !== deleting?.id))">删除</button>
      </template>
    </BaseDialog>
    <EmberEchoLayout v-if="preview" run-id="preview-01" :client="client" :draft="preview.draft" :pool="preview.pool" :title="preview.draft.name" :description="preview.draft.description" @exit="preview = null" />
  </section>
</template>
