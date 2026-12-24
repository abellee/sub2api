<script setup lang="ts">
import { computed } from 'vue'
import type { LotteryClient } from '@/api/lotteryClient'
import type { AirdropConfig } from '@/api/airdrop'
import type { ManagedItem } from '@/api/pointsShop'
import { ConfigProvider as AConfigProvider, DatePicker as ADatePicker, TimePicker as ATimePicker, theme } from 'ant-design-vue'
import zhCN from 'ant-design-vue/es/locale/zh_CN'
import 'dayjs/locale/zh-cn'
import { useTheme } from '@/composables/useTheme'
import AirdropAudiencePicker from './airdrop/AirdropAudiencePicker.vue'
import AirdropEntryCostEditor from './airdrop/AirdropEntryCostEditor.vue'
import LotteryConditionsEditor from './LotteryConditionsEditor.vue'

const form = defineModel<Omit<AirdropConfig, 'prizes'>>({ required: true })
const props = withDefaults(defineProps<{ client: LotteryClient; items?: ManagedItem[]; searchable?: boolean; showLimits?: boolean; busy?: boolean; label?: string }>(), { label: '空投', searchable: true, showLimits: false, items: () => [] })
const { isDark } = useTheme()
const antTheme = computed(() => ({ algorithm: isDark.value ? theme.darkAlgorithm : theme.defaultAlgorithm, token: { zIndexPopupBase: 2300 } }))
const visibilityEmails = computed({ get: () => form.value.visibility?.allowed_emails?.join('\n') || '', set: (value: string) => { form.value.visibility = { mode: form.value.visibility?.mode || 'all', allowed_emails: value.split(/[\n,，]/).map(email => email.trim()).filter(Boolean) } } })
const blacklist = computed({ get: () => form.value.blacklist?.join('\n') || '', set: (value: string) => { form.value.blacklist = value.split(/[\n,，]/).map(email => email.trim()).filter(Boolean) } })
const notificationStages = computed(() => [
  { key: 'notify_preview' as const, name: '预告', label: props.label + '预告' },
  { key: 'notify_start' as const, name: '开始', label: props.label + '开始时' },
  { key: 'notify_end' as const, name: '消失', label: props.label + '消失时' }
])
const allowGroup = computed(() => form.value.audience !== 'users' && form.value.visibility?.mode === 'all')
function changeAudience() {
  form.value.user_ids = []
  changeVisibility()
}
function changeVisibility() {
  if (allowGroup.value) return
  for (const { key } of notificationStages.value) {
    form.value[key] = (form.value[key] || []).filter(channel => channel !== 'group')
  }
}
</script>

<template>
  <label class="block"><span class="input-label">名称</span><input v-model="form.name" :aria-label="label + '名称'" class="input" maxlength="100" :disabled="busy" required /></label>
  <label class="block"><span class="input-label">活动说明（支持 Markdown）</span><textarea v-model="form.description" :aria-label="label + '说明'" class="input" :disabled="busy" rows="3" /></label>
  <fieldset :disabled="busy" class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
    <legend class="px-1 text-sm font-medium">参与规则</legend>
    <label class="block"><span class="input-label">最多参与人数（0 = 不限）</span><input v-model.number="form.max_participants" :aria-label="label + '人数上限'" type="number" min="0" step="1" class="input" /></label>
    <label v-if="searchable || showLimits" class="block"><span class="input-label">{{ searchable ? '每人每期最多中奖次数' : '可中奖次数（每人每期）' }}</span><input v-model.number="form.max_wins_per_user" aria-label="每人每期最多中奖次数" type="number" min="1" max="1000000" step="1" class="input" /><span class="text-xs text-gray-500">用于控制本期每位用户最多获得余额奖励的次数。</span></label>
    <label v-if="showLimits" class="block"><span class="input-label">可抽次数（每人每期，0 = 不限）</span><input v-model.number="form.max_searches_per_user" :aria-label="label + '可抽次数'" type="number" min="0" max="1000000" step="1" class="input" /><span class="text-xs text-gray-500">每次开启都会消耗一次次数，空箱也计入。</span></label><template v-if="showLimits"><label class="flex items-center gap-2 text-sm"><input v-model="form.allow_extra_search" type="checkbox" aria-label="可抽次数用完后允许继续" />可抽次数用完后允许继续</label><label v-if="form.allow_extra_search" class="block"><span class="input-label">允许继续的次数</span><input v-model.number="form.extra_searches_per_user" aria-label="允许继续的次数" type="number" min="1" max="1000000" step="1" class="input" /></label><AirdropEntryCostEditor v-if="form.allow_extra_search" v-model="form.extra_search_cost!" label="继续开启消耗" :items="items" /><p v-if="form.allow_extra_search" class="text-xs text-gray-500">基础次数用完后，继续开启会按此次数和消耗执行。</p></template><p v-else class="text-sm text-gray-500">每人每期可免费开启一次。</p>
    <template v-if="searchable">
      <label class="block"><span class="input-label">可搜寻次数（每人每期，0 = 不限）</span><input v-model.number="form.max_searches_per_user" aria-label="可搜寻次数" type="number" min="0" max="1000000" step="1" class="input" /><span class="text-xs text-gray-500">空箱也计次。次数只控制搜寻按钮，用户仍可进入活动查看。</span></label>
      <label class="flex items-center gap-2 text-sm"><input v-model="form.allow_extra_search" type="checkbox" aria-label="允许额外搜寻" />次数用完后允许额外搜寻</label>
      <AirdropEntryCostEditor v-if="form.allow_extra_search" v-model="form.extra_search_cost!" label="额外搜寻消耗" :items="items" />
      <p v-if="form.allow_extra_search" class="text-xs text-gray-500">进入始终免费；搜寻成功后才扣除费用，空箱也计次。额外消耗仅在可搜寻次数用完后生效，设为不限时不生效。</p>
    </template>
    <label class="flex items-center gap-2 text-sm"><input v-model="form.show_participant_count" type="checkbox" :aria-label="'显示' + label + '参与人数'" />显示参与人数</label>
    <label class="block"><span class="input-label">重复参与策略</span><select v-model="form.repeat_policy" :aria-label="label + '重复参与策略'" class="input"><option value="unlimited">不限（每期独立）</option><option value="join_once">限参与一次（该系列）</option><option value="win_once">中奖后不能再参与</option></select></label>
    <label class="block"><span class="input-label">共用参与组</span><input v-model="form.repeat_group" :aria-label="label + '共用参与组'" class="input" maxlength="64" placeholder="相同名称共用次数；留空只限制本配置" /></label>
    <label class="block"><span class="input-label">可见范围</span><select v-model="form.visibility!.mode" :aria-label="label + '可见范围'" class="input" @change="changeVisibility"><option value="all">全部用户</option><option value="eligible">仅符合条件的用户</option><option value="partial">部分用户</option></select></label>
    <label v-if="form.visibility?.mode === 'partial'" class="block"><span class="input-label">可见用户邮箱（每行一个）</span><textarea v-model="visibilityEmails" :aria-label="label + '可见用户邮箱'" class="input" rows="3" /></label>
    <label class="block"><span class="input-label">活动黑名单（每行一个邮箱）</span><textarea v-model="blacklist" :aria-label="label + '黑名单'" class="input" rows="3" /></label>
    <p class="text-xs text-gray-500">黑名单用户可以参与，但不会中奖。投放范围与可见范围须同时满足。</p>
    <label class="block"><span class="input-label">条件关系</span><select v-model="form.condition_match" :aria-label="label + '条件关系'" class="input"><option value="all">全部满足</option><option value="any">满足其一</option></select></label>
    <label class="block"><span class="input-label">自动加成默认百分比</span><input v-model.number="form.auto_bonus_percent" :aria-label="label + '自动加成'" type="number" min="0" max="1000" step="any" class="input" /></label>
    <AirdropEntryCostEditor v-model="form.entry_cost!" :label="searchable ? '搜寻消耗' : '参与消耗'" :items="items" />
    <p v-if="searchable" class="text-xs text-gray-500">进入始终免费；点击开箱并成功完成搜寻后才扣费，失败不扣费，空箱也计次。所需道具从背包自动选择，优先消耗快到期的道具；积分或道具不足时不能搜寻，仍可进入查看。</p>
    <p v-else class="text-xs text-gray-500">每人每场限开一次。开箱成功后扣除，空箱也扣，失败不扣。道具优先使用快到期的批次。</p>
    <LotteryConditionsEditor v-model="form.conditions!" :auto-bonus-percent="form.auto_bonus_percent" allow-historical-recharge />
  </fieldset>
  <slot />
  <fieldset class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700"><legend class="px-1 text-sm font-medium">{{ label }}接收用户</legend><label class="block"><span class="input-label">投放范围</span><select v-model="form.audience" :aria-label="label + '投放范围'" class="input" :disabled="busy" @change="changeAudience"><option value="all">全部用户</option><option value="users">指定用户</option></select></label><AirdropAudiencePicker v-if="form.audience === 'users'" :model-value="form.user_ids || []" @update:model-value="form.user_ids = $event" :client="client" :disabled="busy" /><p v-if="form.audience === 'users'" class="text-xs text-gray-500">到投放时间后，仅所选用户会看到并可参与活动。指定用户活动仅支持浏览器通知。</p></fieldset>
  <label class="flex items-center gap-2 text-sm"><input v-model="form.enabled" type="checkbox" :disabled="busy" />启用{{ label }}</label>
  <label class="block"><span class="input-label">重复方式</span><select v-model="form.mode" :aria-label="label + '重复方式'" class="input" :disabled="busy"><option value="daily">每天</option><option value="once">单次</option></select></label>
  <label class="block"><span class="input-label">开启方式</span><select v-model="form.timing" :aria-label="label + '开启方式'" class="input" :disabled="busy"><option value="fixed">定时开放</option><option value="random">时间范围内随机开启</option></select></label>
  <AConfigProvider :locale="zhCN" :theme="antTheme">
    <div class="grid gap-3 sm:grid-cols-2">
      <label v-if="form.mode === 'once'" class="sm:col-span-2"><span class="input-label">日期</span><ADatePicker class="w-full" :aria-label="label + '日期'" :value="form.date" value-format="YYYY-MM-DD" :allow-clear="false" :disabled="busy" @change="form.date = String($event || '')" /></label>
      <label><span class="input-label">{{ form.timing === 'fixed' ? '开始时间' : '最早开启时间' }}</span><ATimePicker class="w-full" :value="form.start_time" value-format="HH:mm" format="HH:mm" :allow-clear="false" :disabled="busy" @change="form.start_time = String($event || '')" /></label>
      <label><span class="input-label">{{ form.timing === 'fixed' ? '结束时间' : '最晚开启时间' }}</span><ATimePicker class="w-full" :value="form.end_time" value-format="HH:mm" format="HH:mm" :allow-clear="false" :disabled="busy" @change="form.end_time = String($event || '')" /></label>
    </div>
  </AConfigProvider>
  <p class="text-xs text-gray-500">{{ form.timing === 'fixed' ? '按北京时间在开始至结束时间内开放，用户点击后立即开奖。结束早于开始表示跨午夜。' : '按北京时间随机确定开启时刻，开启后按停留时长结束。结束早于开始表示跨午夜。' }}</p>
  <label v-if="form.timing !== 'fixed'" class="block"><span class="input-label">停留时长（秒）</span><input v-model.number="form.stay_seconds" :aria-label="label + '停留时长'" type="number" class="input" min="1" max="604800" step="1" :disabled="busy" required /></label>
  <fieldset class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
    <legend class="px-1 text-sm font-medium">通知</legend>
    <div v-for="stage in notificationStages" :key="stage.key" class="flex flex-wrap items-center gap-x-4 gap-y-2 text-sm">
      <span class="w-24">{{ stage.label }}</span>
      <label class="flex items-center gap-2"><input v-model="form[stage.key]" type="checkbox" value="browser" :aria-label="stage.name + '浏览器通知'" :disabled="busy" />浏览器通知</label>
      <label class="flex items-center gap-2"><input v-model="form[stage.key]" type="checkbox" value="group" :aria-label="stage.name + '群通知'" :disabled="busy || !allowGroup" />群通知</label>
      <p v-if="stage.key === 'notify_preview'" class="w-full text-xs text-gray-500">启用后立即预告下一次{{ label }}还有多久{{ form.effect === 'ember-echo' ? '开启' : '抵达' }}，并注明北京时间。随机开启也会公布具体时间。</p>
    </div>
  </fieldset>
</template>
