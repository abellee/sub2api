<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { copy, date, monitorDefaults, monitorPlanError, quality, verdict, type MonitorPlan, type Config, type MonitorRow, type State } from '@/api/admin/quality'
import { extractApiErrorMessage } from '@/utils/apiError'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import ErrorSettings from './ErrorSettings.vue'
import AccountErrors from './AccountErrors.vue'
import AccountLosses from './AccountLosses.vue'
import { useGroupErrors } from './useGroupErrors'
import DubiasReport from './DubiasReport.vue'

const props = withDefaults(defineProps<{
  active?: boolean
  config: Config
  state: State
  groups: { id: number; name: string }[]
  name: (id: number) => string
}>(),{active:true})
const emit = defineEmits<{ saved: [config: Config] }>()
const tabs = ['基础监测','性能降级','质量停调','报错停调','分阶段恢复','缓存时间窗']
const opened = ref(false)
const tab = ref(0)
function settings(id: number) {
  selected.value = id
  tab.value = 0
  opened.value = true
}
const saving = ref(false)
const message = ref('')
const failed = ref(false)
const plans = computed(() => props.config.Monitors ?? [])
const selected = ref(plans.value[0]?.Group || props.groups[0]?.id || 0)
watch(
  () => props.groups,
  (groups) => {
    if (!selected.value) selected.value = groups[0]?.id || 0
  },
)
const plan = computed(() => plans.value.find((p) => p.Group === selected.value))
const baseline = ref(copy(props.state.Config.Monitors ?? []))
const find = (list: MonitorPlan[], group: number) => list.find((p) => p.Group === group)
function changed(group: number) {
  const a = find(plans.value, group)
  const b = find(baseline.value, group)
  if (!a || !b) return a !== b
  return (Object.keys(a) as (keyof MonitorPlan)[]).some((key) => JSON.stringify(a[key]) !== JSON.stringify(b[key]))
}
function replaceGroup(list: MonitorPlan[], group: number, value?: MonitorPlan) {
  const i = list.findIndex((p) => p.Group === group)
  if (i < 0) {
    if (value) list.push(copy(value))
  } else if (!value) list.splice(i, 1)
  else list[i] = copy(value)
}
function reloadGroup(group: number, saved = props.state.Config.Monitors ?? []) {
  const value = find(saved, group)
  const config = props.config
  replaceGroup(config.Monitors ??= [], group, value)
  replaceGroup(baseline.value, group, value)
  if (selected.value === group) { message.value = ''; failed.value = false }
}
watch(() => props.state.Config.Monitors, (value) => {
  const saved = value ?? []
  for (const group of new Set([...baseline.value, ...saved].map((p) => p.Group))) {
    if (!changed(group) && JSON.stringify(find(baseline.value, group)) !== JSON.stringify(find(saved, group))) reloadGroup(group, saved)
  }
})
watch(selected, () => { message.value = ''; failed.value = false })
async function saveGroup() {
  const group = selected.value
  const value = plan.value && copy(plan.value)
  const issue = value && monitorPlanError(value)
  failed.value = !!issue
  message.value = issue || ''
  if (issue) return
  const action = value?.Enabled
    ? '启用监测，可能产生上游费用，调度限制会同步到派生的隔离组和无缓组'
    : (value ? '关闭监测' : '移除监测') + '后，将解除本组监测对本组和派生组的全部限制。手动关闭的账号和其他分组的限制保持不变'
  if (!window.confirm(props.name(group) + ' · ' + action + '。确认保存本组设置？')) return
  saving.value = true
  try {
    const saved = await quality.saveMonitor(group, find(baseline.value, group), value)
    reloadGroup(group, saved.Monitors ?? [])
    emit('saved', saved)
    opened.value = false
    if (selected.value === group) message.value = '本组已保存'
  } catch (error) {
    failed.value = true
    message.value = extractApiErrorMessage(error, '本组保存失败')
  } finally {
    saving.value = false
  }
}
const groupTabs = computed(() => [...new Set([...plans.value, ...baseline.value].map((p) => p.Group))])
const options = computed(() => {
  const groups = new Map(props.groups.map((g) => [g.id, g.name]))
  for (const id of groupTabs.value) if (!groups.has(id)) groups.set(id, props.name(id))
  return [...groups]
})
const savedPlan = computed(() => props.state.Config.Monitors?.find(p => p.Group === selected.value))
const enabled = computed(() => savedPlan.value?.Enabled)
const savedPolicy = computed(() => savedPlan.value?.Errors)
const errors = useGroupErrors(() => props.active && enabled.value && savedPolicy.value?.Enabled ? selected.value : 0)
type Member = MonitorRow['Members'][number]
const restoring = ref<{ group: number; member: Member }>()
const minutes = ref(30)
const submitting = ref(false)
const restoreError = ref('')
const validMinutes = computed(() => Number.isInteger(minutes.value) && minutes.value >= 1 && minutes.value <= 10080)
const now = ref(Math.floor(Date.now() / 1000))
// Show the server's deadline immediately, until the next monitor snapshot arrives.
const recent = ref<Record<string, number>>({})
watch(() => props.state.Monitors, () => { recent.value = {} })
function until(r: MonitorRow, id: number) {
  const end = recent.value[r.Group + '/' + id] ?? r.TemporaryUntil?.[id] ?? 0
  return end > now.value ? end : 0
}
function restoredCount(r: MonitorRow) {
  return r.Members.filter(a => until(r, a.ID)).length
}
function affected(r: MonitorRow) {
  const shared = r.Paused || r.Demoted || (r.Trial && !r.Trial.Unrestricted)
  return r.Members.flatMap(a => {
    const first = r.AccountFirst?.[a.ID]
    const limited = !r.Warning && !r.Trial && (first?.RestoreAt || first?.TrialSince)
    const stage = errors.value?.data[a.ID]?.Stage
    const end = until(r, a.ID)
    return shared || limited || stage || end ? [{ ...a, first, stage, end }] : []
  })
}
function startRestore(member: Member) {
  restoring.value = { group: selected.value, member }
  minutes.value = 30
  restoreError.value = ''
}
async function submitRestore() {
  if (!restoring.value || !validMinutes.value || submitting.value) return
  const { group, member } = restoring.value
  submitting.value = true
  restoreError.value = ''
  try {
    const { Until } = await quality.restoreMonitor(group, member.ID, minutes.value)
    recent.value[group + '/' + member.ID] = Until
    restoring.value = undefined
  } catch (e) {
    restoreError.value = extractApiErrorMessage(e, '临时恢复失败，请稍后重试')
  } finally {
    submitting.value = false
  }
}
function accountLimits(r: MonitorRow) {
  return r.Members.flatMap(a => {
    const first = r.AccountFirst?.[a.ID]
    return first && (first.RestoreAt || first.TrialSince) ? [{ ...a, ...first }] : []
  })
}
function demotedCount(r: MonitorRow) {
  if (r.Paused) return 0
  if (r.Demoted) return r.Members.length - restoredCount(r)
  return accountLimits(r).filter(a => a.RestoreAt && !until(r, a.ID)).length
}
const rows = computed(() =>
  (props.state.Monitors ?? [])
    .filter((r) => r.Group === selected.value)
    .sort((a, b) => Number(!!b.Warning) - Number(!!a.Warning) || Number(!!b.Paused) - Number(!!a.Paused) || Number(!!b.Trial) - Number(!!a.Trial) || demotedCount(b) - demotedCount(a)),
)
const groupTraffic = computed(() => rows.value.reduce<MonitorRow['GroupTraffic']>((latest, row) =>
  (row.GroupTraffic?.Through ?? 0) > (latest?.Through ?? 0) ? row.GroupTraffic : latest, undefined))
const groupErrors = computed(() => Object.values(errors.value?.data ?? {}).find(row => row.GroupTotal != null))
const fastTrial = (p: MonitorPlan) => p.GroupCacheMin > 0 || p.GroupFirstMaxSeconds > 0
const count = (items: MonitorRow[]) => items.reduce((sum, r) => sum + r.Members.length, 0)
watch(() => props.active && rows.value.some(r => restoredCount(r)), (running, _, cleanup) => {
  if (!running) return
  const tick = () => { now.value = Math.floor(Date.now() / 1000) }
  tick()
  const timer = setInterval(tick, 1000)
  cleanup(() => clearInterval(timer))
}, { immediate: true })
function add() {
  const group = selected.value
  const p = props.config.Plans.find((v) => v.Group === group)
  const config = props.config
  config.Monitors ??= []
  config.Monitors.push({
    Group: group,
    Enabled: true,
    Model: p?.Model || '',
    Protocol: p?.Protocol === 'chat' ? 'chat' : 'responses',
    Minutes: 30,
    CacheMin: 70,
    ...copy(monitorDefaults),
  })
  settings(group)
}
function undo() {
  reloadGroup(selected.value)
  if (!plan.value) opened.value=false
}
function remove() {
  const config = props.config
  config.Monitors = plans.value.filter((p) => p.Group !== selected.value)
  if (!changed(selected.value)) opened.value=false
}
const time = (ms?: number) => (ms != null && ms > 0 ? (ms / 1000).toFixed(2) + ' 秒' : '—')
function trialThreshold(p: MonitorPlan) {
  return Math.max(p.CacheMin, p.CacheStop, p.TimedCache.Low, p.TimedCache.Stop)
}
function otherSessions(r: MonitorRow) {
  const other = r.TimedCache?.Other
  if (!other) return ''
  const policy = r.Plan.TimedCache
  if (other.Samples < policy.MinSamples) return `其余 ${other.Samples} 次样本不足，继续观察`
  const outcome = other.Rate >= Math.max(policy.Low, policy.Stop) ? '达标，本窗口不降级' : '仍偏低，降级观察'
  return `其余 ${other.Samples} 次缓存率 ${other.Rate.toFixed(2)}%，${outcome}`
}
function showTraffic(r: MonitorRow) {
  return restoredCount(r) > 0 || (!r.Paused && !(r.Warning && r.Running))
}
function windows(r: MonitorRow) {
  if (r.Trial || !showTraffic(r)) return []
  const p = r.Plan
  return [
    { name: '续轮缓存率', data: r.CacheWindow, low: p.CacheMin, stop: p.CacheStop, lowPct: p.CacheLowPercent, stopPct: p.CacheStopPercent },
    { name: '平均首字', data: r.FirstWindow, low: p.FirstMaxSeconds, stop: p.FirstStopSeconds, lowPct: p.FirstLowPercent, stopPct: p.FirstStopPercent },
  ].filter((item) => item.low || item.stop).map((item) => ({ ...item, size: item.data?.Values?.length ?? 0 }))
}
function timedEnabled(r: MonitorRow) {
  return r.Plan.TimedCache?.Low > 0 || r.Plan.TimedCache?.Stop > 0
}
function label(r: MonitorRow) {
  const restored = restoredCount(r)
  if (restored) return restored === r.Members.length ? '临时恢复中' : `临时恢复 ${restored} 个账号`
  if (r.Warning) return '仅提醒，继续调度'
  if (r.Paused) return '本组已停调'
  if (r.Trial) return r.VerifyFirst ? '首字试运行中' : '缓存试运行中'
  if (r.Demoted) return '最低优先级'
  if (demotedCount(r)) return '单账号降级'
  if (accountLimits(r).length) return '单账号试运行中'
  if (r.Issue) return '仅统计真实请求'
  if (r.ObserveSince) return '恢复观察中'
  if (r.Running) return '检测中'
  if (timedEnabled(r) && (r.TimedCache?.Samples ?? 0) < r.Plan.TimedCache.MinSamples) return '观察中'
  if (!r.Last) return '待检测'
  if (windows(r).some((item) => item.size < 20)) return '观察中'
  return r.Last.Candy === 'pass' && r.Last?.Data.dubias === 100 ? '监测通过' : '待复测'
}
function nextCheck(r: MonitorRow) {
  if (r.Issue) return '无法主动检测'
  if (r.Running) return r.Paused || r.Warning ? '正在全套复检' : '正在检测'
  if (!r.Next) return '等待派发'
  if (r.Demoted && r.RestoreAt && r.RestoreAt <= r.Next) return ''
  return (r.Paused || r.Warning ? '下次全套复检 ' : '下次主动检测 ') + date(r.Next)
}
</script>
<template>
  <section class="card q-stack p-4 sm:p-6">
    <div class="q-between">
      <h2>分组监测</h2>
      <div class="q-line">
        <select class="input pr-9" v-model="selected" aria-label="监测分组">
          <option v-if="!selected" :value="0">选择 OpenAI 分组</option>
          <option v-for="[id, title] in options" :key="id" :value="id">
            {{ title }}{{ plans.some((p) => p.Group === id) ? ' · 已配置' : '' }}
          </option>
        </select>
        <button v-if="!groupTabs.includes(selected)" class="btn btn-primary" :disabled="!selected" @click="add">添加监测</button>
      </div>
    </div>
    <span v-if="message && !opened && !failed" role="status" class="text-sm text-green-600">{{ message }}</span>
    <div v-if="groupTabs.length" class="q-line">
      <div v-for="id in groupTabs" :key="id" class="inline-flex max-w-full items-stretch">
        <button class="btn btn-sm min-w-0 rounded-r-none whitespace-normal break-all" :class="id===selected?'btn-primary':'btn-secondary'" :aria-pressed="id===selected" @click="selected=id">
          {{ name(id) }} · {{ changed(id) ? '待保存' : find(plans,id)?.Enabled ? '开启' : '关闭' }}
        </button>
        <button class="btn btn-sm shrink-0 gap-1 rounded-l-none border-l border-gray-300/40" :class="id===selected?'btn-primary':'btn-secondary'" :aria-label="name(id)+'设置'" @click="settings(id)">
          <Icon name="cog" size="sm"/>设置
        </button>
      </div>
    </div>
    <BaseDialog v-if="opened" :show="opened" :title="name(selected)+' · 监测设置'" width="wide" @close="!saving && (opened=false)">
      <div class="quality-page q-stack text-sm">
        <template v-if="plan">
          <nav class="flex flex-wrap gap-1 rounded-xl bg-gray-100 p-1 dark:bg-dark-800" aria-label="监测设置分类">
            <button v-for="(title,i) in tabs" :key="title" class="btn btn-sm flex-1 whitespace-nowrap" :class="tab===i?'tab-active':'text-gray-500'" :aria-pressed="tab===i" @click="tab=i">{{ title }}</button>
          </nav>
          <p class="q-note">账号管理中关闭调度的账号不参与监测，也不会自动开启。本组的停调、降级和恢复会同步到派生的隔离组和无缓组。子组单独设置的限制仍然有效。</p>
          <fieldset class="q-stack" :disabled="saving">
            <div
              v-show="tab===0"
              class="grid min-w-0 items-end gap-3 sm:grid-cols-2 "
            >
              <label class="pb-2"><input type="checkbox" v-model="plan.Enabled" class="q-check" />启用监测</label>
              <label
                >检测模型<input class="input" v-model.trim="plan.Model" maxlength="160" placeholder="填写本组模型名"
              /></label>
              <label
                >检测接口<select class="input pr-8" v-model="plan.Protocol">
                  <option value="responses">Responses</option>
                  <option value="chat">Chat Completions</option>
                </select></label
              >
              <label
                >监测间隔（分钟）<input
                  type="number"
                  class="input"
                  v-model.number="plan.Minutes"
                  min="1"
                  max="10080"
                  step="1"
              /></label>
            </div>
            <fieldset v-if="tab===0" class="min-w-0 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
              <legend class="px-1 font-semibold">分组可接受范围</legend>
              <div class="grid gap-3 sm:grid-cols-3">
                <label>最低续轮缓存率（%）
                  <input v-model.number="plan.GroupCacheMin" class="input" type="number" aria-label="分组最低缓存率" min="0" max="100" step="0.1" />
                </label>
                <label>最高平均首字（秒）
                  <input v-model.number="plan.GroupFirstMaxSeconds" class="input" type="number" aria-label="分组最高平均首字" min="0" step="0.1" />
                </label>
                <label>最高报错率（%）
                  <input v-model.number="plan.Errors.GroupMaxPercent" class="input" type="number" aria-label="分组最高报错率" min="0" max="100" step="0.1" />
                </label>
              </div>
              <small class="mt-2 block">填 0 沿用原规则。设置后，账号触发原规则时，只有全组同一项越线、且账号或来源表现不优于组平均，才降级或停调。刚好达标可继续调度。</small>
              <small class="mt-1 block">缓存率按续轮输入 Token 统计，首字按请求平均，均取近 {{ plan.TimedCache.Minutes }} 分钟，每分钟更新。报错率取近 {{ plan.Errors.WindowSeconds }} 秒，须开启报错自动停调。</small>
              <small v-if="fastTrial(plan)" class="mt-1 block">分组回稳后可提前试运行。试运行优先分配约 15% 的新会话，启用分组限制的指标有 5 次新样本且同时达到两条线，可提前通过该项。</small>
            </fieldset>
            <fieldset v-if="tab===0" class="min-w-0 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
              <legend class="px-1 font-semibold">调度优先级</legend>
              <label class="flex items-center gap-2">
                <input v-model="plan.OAuthFirst" type="checkbox" class="q-check" aria-label="OAuth 账号优先" />
                OAuth 账号优先
              </label>
              <small class="mt-2 block">启用监测后，新会话优先使用本组正常可用的 OAuth 账号，没有可用名额时再选其他账号。已有会话沿用原绑定规则，停调、降级和试运行限制仍然生效。</small>
              <small class="mt-1 block">未单独启用监测的隔离组和无缓组沿用本组设置。</small>
            </fieldset>
            <fieldset v-if="tab===0" class="min-w-0 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
              <legend class="px-1 font-semibold">账号倒挂提醒</legend>
              <div class="grid gap-3 sm:grid-cols-2">
                <label>检测间隔（分钟）
                  <input v-model.number="plan.Loss.Interval" class="input" type="number" aria-label="倒挂检测间隔" min="0" max="10080" step="1" />
                </label>
                <label>统计窗口（分钟）
                  <input v-model.number="plan.Loss.Minutes" class="input" type="number" aria-label="倒挂统计窗口" min="1" max="10080" step="1" />
                </label>
              </div>
              <small class="mt-2">逐个账号统计本组最近一段时间的收支。总成本高于用户实收时提醒，不影响调度。间隔填 0 关闭。</small>
            </fieldset>
            <div v-show="tab===1 || tab===2" class="grid gap-4">
              <fieldset v-show="tab===1" class="min-w-0 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
                <legend class="px-1 font-semibold">降到最低优先级</legend>
                <div class="grid gap-3 sm:grid-cols-2">
                  <label>续轮缓存率低于（%）
                    <input class="input" type="number" aria-label="降级缓存率" v-model.number="plan.CacheMin" min="0" max="100" step="0.1" />
                  </label>
                  <label>缓存降级异常占比（%）
                    <input class="input" type="number" aria-label="缓存降级异常占比（%）" v-model.number="plan.CacheLowPercent" min="1" max="100" step="1" />
                  </label>
                  <label>平均首字高于（秒）
                    <input class="input" type="number" aria-label="降级首字耗时" v-model.number="plan.FirstMaxSeconds" min="0" step="0.1" />
                  </label>
                  <label>首字降级异常占比（%）
                    <input class="input" type="number" aria-label="首字降级异常占比（%）" v-model.number="plan.FirstLowPercent" min="1" max="100" step="1" />
                  </label>
                  <label class="sm:col-span-2">降级后多久尝试恢复（分钟）
                    <input class="input" type="number" aria-label="试恢复间隔" v-model.number="plan.RestoreMinutes" min="1" max="10080" step="1" />
                  </label>
                </div>
                <small class="mt-2">同一来源按近 20 轮判断。每分钟还会单独检查每个账号最近 20 次有效请求。平均首字超过设置值，且超时请求占比达到设置值时，只降低该账号的优先级。可切换的老会话优先改用正常账号。</small>
                <small v-if="plan.GroupFirstMaxSeconds" class="mt-2">分组首字回稳后可提前试运行。来源看 5 次新请求的平均首字，单账号看 5 次是否都达标。未提前通过时收满 20 次再判断。</small>
                <small v-else class="mt-2">首字降级到期后，用新的 20 次有效请求试运行。平均首字须达标，单账号还须低于异常占比。样本不足时继续试运行。</small>
              </fieldset>
              <fieldset v-show="tab===2" class="min-w-0 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
                <legend class="px-1 font-semibold">停止本组调度</legend>
                <div class="grid gap-3 sm:grid-cols-2">
                  <label>续轮缓存率低于（%）
                    <input class="input" type="number" aria-label="停调缓存率" v-model.number="plan.CacheStop" min="0" max="100" step="0.1" />
                  </label>
                  <label>缓存停调异常占比（%）
                    <input class="input" type="number" aria-label="缓存停调异常占比（%）" v-model.number="plan.CacheStopPercent" min="1" max="100" step="1" />
                  </label>
                  <label>平均首字高于（秒）
                    <input class="input" type="number" aria-label="停调首字耗时" v-model.number="plan.FirstStopSeconds" min="0" step="0.1" />
                  </label>
                  <label>首字停调异常占比（%）
                    <input class="input" type="number" aria-label="首字停调异常占比（%）" v-model.number="plan.FirstStopPercent" min="1" max="100" step="1" />
                  </label>
                  <label class="sm:col-span-2">停调后全套复检间隔（分钟）
                    <input class="input" type="number" aria-label="停调复检间隔" v-model.number="plan.RetestMinutes" min="1" max="10080" step="1" />
                  </label>
                </div>
                <small class="mt-2">复检要求糖果题和 Dubias 指纹通过，且检测请求成功。开启首字停调阈值后，首字耗时也须达标。缓存率只看试运行期间的真实续轮。</small>
              </fieldset>
            </div>
            <div v-show="tab<3" class="q-note space-y-1">
              <p v-if="tab!==0">缓存率或首字阈值填 0 关闭该项。同一来源的两项指标各自收满 20 轮有效数据后，按最近 20 轮的异常占比判断。达到设定占比时执行，停调优先。无数据的轮次跳过，恢复后重新收集。</p>
              <template v-if="tab===0">
                <p>每个启用监测的分组独立评分。新会话参考本组同模型近 30 分钟的表现，续轮缓存率占 40%，首字和成功率各占 30%。</p>
                <p>同一来源的账号合并统计，满 {{ plan.TimedCache.MinSamples }} 次续轮后缓存率参与评分，样本不足时缓存项保持中性。仅因缓存降级或试运行时，已有会话优先沿用可用的原账号。</p>
                <p>常规指标按监测间隔统计，缓存时间窗每分钟更新。主动检测最多同时执行 4 项，错峰启动，繁忙时会排队。</p>
              </template>
              <p v-if="tab!==1">糖果题答错或指纹明确不匹配会立即停调。同地址、同 Key 算一个来源。组内只剩最后一个可用来源时只提醒，不停调。</p>
              <template v-if="tab===0">
                <label><input v-model="plan.RetryDubias" type="checkbox" class="q-check" aria-label="指纹失败补试" />Dubias 遇到临时故障时，只补试失败的样本，每轮最多补试 1 次</label>
                <p>常规检测和全套复检每次最多发起 {{ plan.RetryDubias ? 6 : 5 }} 次上游请求。补试也可能产生费用。</p>
              </template>
            </div>
            <div v-if="tab===2 || tab===4 || tab===5" class="q-note space-y-1">
              <b>降级或停调后的缓存试运行</b>
              <p v-if="!trialThreshold(plan)">未设置缓存率阈值，缓存率仍参与新会话评分。本组不会因缓存率低而降级或停调，恢复时跳过缓存验证。</p>
              <template v-else>
                <p v-if="fastTrial(plan)">试运行来源优先共享约 15% 的新会话。全组恢复达标后可提前试运行。没有正常来源时，保留一个来源接收正常流量。</p>
                <p v-else>各试运行来源共享约 5% 的新会话。仅因缓存降级且历史表现好的来源，等待满 10 分钟或组内有至少 3 个来源试运行时，可额外分到 5% 至 10%。全组最多 15%。没有正常来源时，保留一个来源接收正常流量。</p>
                <p>每组优先验证两个来源，兼顾等待时间和近 24 小时续轮缓存率。启用独立调度后，会优先验证本次表现达标、接近收满样本的来源。历史数据不计入本次样本。</p>
                <p>每分钟累计同一来源的真实续轮。收满「缓存时间窗」设置的 {{ plan.TimedCache.MinSamples }} 次后，缓存率达到 {{ trialThreshold(plan) }}% 即通过缓存验证。因首字降级的来源还须通过首字验证。</p>
                <p v-if="plan.GroupCacheMin">新续轮满 5 次且缓存率达到 {{ Math.max(plan.GroupCacheMin, trialThreshold(plan)) }}% 可提前通过缓存验证。收满常规样本后，按分组影响判断是否继续限制。</p>
                <p v-else>近 24 小时至少 {{ Math.max(100, plan.TimedCache.MinSamples) }} 次续轮且缓存率达到 {{ Math.max(95, trialThreshold(plan)) }}% 视为历史表现好。<template v-if="plan.TimedCache.MinSamples > 10">仅因缓存降级时，新的 {{ Math.max(10, Math.ceil(plan.TimedCache.MinSamples / 2)) }} 次续轮也达到此值，可提前恢复。未达到时继续收集，按原标准判断。</template></p>
                <p>常规和时间窗的同类阈值取较高值。低于停调线且能确认异常分散在多个会话时重新停调，否则先降级。无法直连的来源通过真实请求验证恢复。</p>
              </template>
            </div>
            <ErrorSettings v-if="tab===3 || tab===4" v-model="plan.Errors" :recovery="tab===4" />
            <div v-if="tab===5" class="grid gap-4">
              <fieldset class="min-w-0 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
                <legend class="px-1 font-semibold">按最近一段时间的续轮缓存率调度</legend>
                <div class="grid gap-3 sm:grid-cols-2">
                  <label>时间窗口（分钟）
                    <input v-model.number="plan.TimedCache.Minutes" class="input" type="number" aria-label="缓存时间窗口" min="1" max="1440" step="1" />
                  </label>
                  <label>最少续轮请求数
                    <input v-model.number="plan.TimedCache.MinSamples" class="input" type="number" aria-label="最少续轮请求数" min="1" max="1000000" step="1" />
                  </label>
                  <label>低于此值降至最低优先级（%）
                    <input v-model.number="plan.TimedCache.Low" class="input" type="number" aria-label="时间窗降级缓存率" min="0" max="100" step="0.1" />
                  </label>
                  <label>低于此值停止调度（%）
                    <input v-model.number="plan.TimedCache.Stop" class="input" type="number" aria-label="时间窗停调缓存率" min="0" max="100" step="0.1" />
                  </label>
                </div>
                <small class="mt-3">阈值填 0 关闭该项。两项都开启时，停调阈值须低于降级阈值。</small>
              </fieldset>
              <div class="q-note space-y-1">
                <p>同一会话 30 分钟内的连续请求才算续轮。切换来源后的首轮跳过，同一来源换账号仍计入。优先使用客户端会话标识，缺失时使用调度会话摘要。</p>
                <p>每分钟按来源统计，用命中缓存的输入 Token 总数除以输入 Token 总数。请求数不足时不触发，等于阈值时不触发该项。</p>
                <p>单一会话占未命中输入过半时，先看其余续轮。其余样本不足就继续观察，达标就不降级，仍低于阈值才降级。原始缓存率照常显示。</p>
                <p>未命中分散时，低于时间窗停调线先降级，连续两分钟样本充足且低于停调线才停调。近 20 轮规则独立判断。最后一个可用来源只提醒。恢复时间和复检间隔沿用「性能降级」和「质量停调」的设置。</p>
              </div>
            </div>
            <button v-if="tab===0" class="self-start text-red-600" @click="remove">移除监测</button>
          </fieldset>
        </template>
        <p v-else>移除后将停止本组监测，并解除本组及派生组受此监测影响的调度限制。</p>
      </div>
      <template #footer>
        <div class="flex w-full flex-wrap items-center justify-between gap-3 text-sm">
          <span :class="{ 'text-red-600': failed }" role="status">{{ failed ? message : changed(selected) ? (plan ? '本组有未保存的修改' : '保存后移除本组监测') : message || '本组已同步' }}</span>
          <div class="flex flex-wrap gap-2">
            <button class="btn btn-secondary" :disabled="saving || !changed(selected)" @click="undo">撤销本组修改</button>
            <button class="btn btn-primary" :disabled="saving || !changed(selected)" @click="saveGroup">保存本组</button>
          </div>
        </div>
      </template>
    </BaseDialog>
  </section>
  <section v-if="enabled" class="card q-stack p-4 sm:p-6">
    <div class="q-between">
      <div class="q-line">
        <h2>监测结果 · {{ name(selected) }}</h2>
        <span v-if="savedPlan?.OAuthFirst" class="rounded-full bg-emerald-50 px-2 py-1 text-xs font-medium text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300">OAuth 优先</span>
        <AccountLosses v-if="active && savedPlan?.Loss?.Interval && rows.length" :key="selected" :group="name(selected)"
          :minutes="savedPlan.Loss.Minutes" :rows="rows" :report="state.Losses?.[selected]" />
      </div>
      <small>按已保存的设置运行 · 北京时间</small>
    </div>
    <div v-if="savedPlan && (fastTrial(savedPlan) || (savedPolicy?.Enabled && savedPolicy.GroupMaxPercent))" class="q-note space-y-1">
      <b>分组可接受范围</b>
      <div v-if="fastTrial(savedPlan)" class="q-line">
        <span v-if="savedPlan.GroupCacheMin">续轮缓存率
          <b :class="{ bad: groupTraffic?.Samples && groupTraffic.Rate < savedPlan.GroupCacheMin }">{{ groupTraffic?.Samples ? groupTraffic.Rate.toFixed(2) + '%' : '暂无数据' }}</b>
          · 最低 {{ savedPlan.GroupCacheMin }}%
        </span>
        <span v-if="savedPlan.GroupFirstMaxSeconds">平均首字
          <b :class="{ bad: groupTraffic && groupTraffic.FirstMS > savedPlan.GroupFirstMaxSeconds * 1000 }">{{ time(groupTraffic?.FirstMS) }}</b>
          · 最高 {{ savedPlan.GroupFirstMaxSeconds }} 秒
        </span>
        <small>近 {{ savedPlan.TimedCache.Minutes }} 分钟<template v-if="groupTraffic"> · 截至 {{ date(groupTraffic.Through) }}</template></small>
      </div>
      <div v-if="savedPolicy?.Enabled && savedPolicy.GroupMaxPercent" class="q-line">
        <span>报错率
          <b v-if="errors?.failed" class="bad">更新失败</b>
          <b v-else-if="groupErrors?.GroupTotal" :class="{ bad: (groupErrors.GroupFailed ?? 0) * 100 > groupErrors.GroupTotal * savedPolicy.GroupMaxPercent }">{{ (100 * (groupErrors.GroupFailed ?? 0) / groupErrors.GroupTotal).toFixed(2) }}%</b>
          <b v-else>暂无数据</b>
          · 最高 {{ savedPolicy.GroupMaxPercent }}%
        </span>
        <small>近 {{ savedPolicy.WindowSeconds }} 秒</small>
      </div>
    </div>
    <div v-if="rows.some((r) => r.Warning)" class="q-note warn" role="alert">本组仅剩一个可用来源，已保留调度并安排复检。</div>
    <div v-if="rows.length" class="q-stats">
      <div>
        组内账号<strong>{{ count(rows) }}</strong>
      </div>
      <div>
        去重后可检测<strong>{{ rows.filter((r) => !r.Issue).length }}</strong>
      </div>
      <div>
        质量停调账号<strong>{{ rows.reduce((sum, r) => sum + (r.Paused ? r.Members.length - restoredCount(r) : 0), 0) }}</strong>
      </div>
      <div>
        性能降级账号<strong>{{ rows.reduce((sum, r) => sum + demotedCount(r), 0) }}</strong>
      </div>
    </div>
    <article
      v-for="r in rows"
      :key="r.Members[0].ID"
      class="min-w-0 rounded-xl border border-gray-200 p-4 [overflow-wrap:anywhere] dark:border-dark-700"
    >
      <div class="q-between">
        <div class="min-w-0">
          <b>{{ r.Name || r.Members[0].Name }} #{{ r.Account || r.Members[0].ID }}</b> · 共
          {{ r.Members.length }} 个账号<small>{{ r.Upstream || r.Plan.Model }} · {{ r.Plan.Protocol }}</small>
        </div>
        <div>
          <b :class="{ bad: !restoredCount(r) && (r.Warning || r.Paused || demotedCount(r) > 0) }">{{ label(r) }}</b>
          <small v-if="r.Reason" :class="{ bad: r.Warning || r.Paused || r.Demoted }">
            {{ r.Warning ? '提醒原因' : r.Paused ? '停调原因' : r.Demoted ? '降级原因' : '上次限制原因' }} · {{ r.Reason }}
          </small>
          <small v-if="r.Note">{{ r.Note }}</small>
          <small v-if="r.GroupTraffic">本来源近 {{ r.Plan.TimedCache.Minutes }} 分钟
            <template v-if="r.Plan.GroupCacheMin"> · 缓存率 {{ r.GroupTraffic.SourceSamples ? r.GroupTraffic.SourceRate.toFixed(2) + '%' : '暂无数据' }}</template>
            <template v-if="r.Plan.GroupFirstMaxSeconds"> · 首字 {{ time(r.GroupTraffic.SourceFirstMS) }}</template>
          </small>
          <small v-if="(r.Trial || r.Demoted) && r.History?.Samples">
            近 24 小时同来源续轮 {{ r.History.Rate.toFixed(2) }}% · {{ r.History.Samples }} 次，不计入试运行样本
          </small>
          <small v-if="r.Issue">{{ r.Issue }}，真实用量仍参与评分</small>
          <small v-if="r.TrialFocused">优先分配试运行会话</small>
          <small v-else-if="r.Trial && !r.Trial.Unrestricted">等待轮换，已有会话继续统计</small>
        </div>
        <div>
          <small>上次主动检测 {{ date(r.Last?.At || 0) }}</small>
          <small v-if="showTraffic(r) && r.TrafficThrough && r.Cache">用量统计至 {{ date(r.TrafficThrough) }}</small>
          <small v-if="r.Demoted && !r.Paused && r.RestoreAt">{{ r.RetryTrial ? '预计重新试运行' : '预计恢复优先级' }} {{ date(r.RestoreAt) }}</small>
          <small v-if="r.ObserveSince">{{ r.Trial ? '试运行始于' : '恢复观察始于' }} {{ date(r.ObserveSince) }}</small>
          <small>{{ nextCheck(r) }}</small>
        </div>
      </div>
      <details v-if="r.Members.some(a => a.Ratings)" class="my-2">
        <summary class="cursor-pointer">新会话选路评分 · 近 30 分钟</summary>
        <small>同组同模型比较，续轮缓存率占 40%，首字和成功率各占 30%。样本少时分数靠近 70。报错统计上游 429 和 5xx，含重试后成功的请求。</small>
        <div v-for="a in r.Members" :key="a.ID">
          <small v-for="(v, model) in a.Ratings" :key="model">
            #{{ a.ID }} · {{ model }} · {{ v.Score.toFixed(2) }} 分 · 有输出 {{ v.Outputs }} 次 · 报错 {{ v.Failures }} 次 · 截至 {{ date(v.Through) }}
          </small>
        </div>
      </details>
      <div v-for="a in affected(r)" :key="a.ID" class="q-note q-between my-2">
        <div class="min-w-0">
          <b>#{{ a.ID }} {{ a.Name }}<template v-if="a.first?.RestoreAt || a.first?.TrialSince"> · {{ a.first.RestoreAt ? '首字降级' : '首字试运行' }}</template></b>
          <span v-if="r.Paused"> · 质量停调</span>
          <span v-else-if="r.Demoted"> · 性能降级</span>
          <span v-else-if="r.Trial && !r.Trial.Unrestricted"> · 试运行</span>
          <span v-if="a.stage"> · {{ a.stage === -1 ? '报错冷却' : '报错恢复阶段 ' + a.stage }}</span>
          <small v-if="a.first?.RestoreAt">{{ a.first.Reason }} · 预计试运行 {{ date(a.first.RestoreAt) }}</small>
          <small v-else-if="a.first?.TrialSince">已收集 {{ a.first.Window.Values?.length ?? 0 }}/20 次 · 平均首字 {{ time(a.first.Average * 1000) }} · 上次限制原因 {{ a.first.Reason }}</small>
        </div>
        <span v-if="a.end" class="font-medium text-emerald-600 dark:text-emerald-400">
          临时恢复至 {{ date(a.end) }} · 剩余 {{ Math.ceil((a.end - now) / 60) }} 分钟
        </span>
        <button v-else type="button" class="btn btn-sm btn-secondary shrink-0" @click="startRestore(a)">临时恢复</button>
      </div>
      <div
        v-if="r.Last || r.Cache || r.Trial || errors"
        class="my-3 grid grid-cols-2 gap-3 rounded-lg bg-gray-50 p-3 dark:bg-dark-800"
        :class="showTraffic(r) ? (errors ? 'lg:grid-cols-6' : 'lg:grid-cols-5') : (errors ? 'lg:grid-cols-4' : 'lg:grid-cols-3')"
      >
        <div>
          <small>Dubias 指纹</small
          ><b :class="{ bad: r.Last?.Data.dubias === 0 }">{{
            r.Last?.Dubias?.Status || (r.Running ? '检测中' : '—')
          }}</b>
        </div>
        <div :class="{ 'order-first lg:order-none': errors }">
          <small>糖果题</small><b :class="{ bad: r.Last?.Candy === 'wrong' }">{{ r.Last ? verdict[r.Last.Candy] : '—' }}</b>
        </div>
        <AccountErrors v-if="errors && savedPolicy" :key="selected" class="order-first lg:order-none"
          :policy="savedPolicy" :members="r.Members" :stats="errors" :until="id => until(r, id)" @restore="startRestore" />
        <div v-if="r.Trial && trialThreshold(r.Plan)">
          <small>试运行真实续轮缓存率</small>
          <b>{{ r.Trial.Samples ? r.Trial.Rate.toFixed(2) + '%' : '无数据' }}</b>
          <small>已收集 {{ r.Trial.Samples }}/{{ r.Plan.TimedCache.MinSamples }} 次续轮请求</small>
        </div>
        <div v-else-if="!r.Trial && showTraffic(r)">
          <small>真实续轮缓存率</small>
          <b>{{ r.Cache?.Samples ? r.Cache.Rate.toFixed(1) + '%' : '无数据' }}</b
          ><small v-if="r.Cache?.Samples"
            >{{ r.Cache.Samples }} 次 / {{ r.Cache.Minutes }} 分钟 · 分钟最高
            {{ r.Cache.Peak.toFixed(1) }}%</small
          >
        </div>
        <div v-if="r.Trial && r.VerifyFirst">
          <small>试运行平均首字</small><b>{{ time(r.Trial.FirstMS) }}</b>
          <small>已收集 {{ r.Trial.FirstSamples ?? 0 }} 次，{{ r.Plan.GroupFirstMaxSeconds ? '满 5 次可提前评估' : '至少 20 次' }}，平均不超过 {{ r.Plan.FirstMaxSeconds }} 秒</small>
        </div>
        <div v-else-if="showTraffic(r)">
          <small>真实平均首字</small><b>{{ time(r.Cache?.FirstMS) }}</b>
          <small v-if="r.Cache?.FirstSamples">{{ r.Cache.FirstSamples }} 次 / {{ r.Cache.FirstMinutes }} 分钟 · 分钟最快 {{ time(r.Cache.BestFirstMS) }}</small>
        </div>
        <div>
          <small>检测首字</small><b>{{ time(r.Last?.Data.first) }}</b>
        </div>
      </div>
      <div v-if="r.Trial" class="q-note my-3">
        <small>
          {{ r.Trial.Unrestricted ? '没有其他正常来源，保留调度' : fastTrial(r.Plan) ? '各来源共享约 15% 的新会话' : '各来源共享约 5% 的新会话' }}
          <template v-if="r.Trial.ExtraPercent"> · 本来源额外分配约 {{ r.Trial.ExtraPercent }}%</template>
          <template v-if="trialThreshold(r.Plan)"> · 缓存率须达到 {{ trialThreshold(r.Plan) }}%</template>
          <template v-if="r.Plan.GroupCacheMin && trialThreshold(r.Plan)"> · 满 {{ Math.min(5, r.Plan.TimedCache.MinSamples) }} 次且达到 {{ Math.max(r.Plan.GroupCacheMin, trialThreshold(r.Plan)) }}% 可提前通过缓存验证</template>
          <template v-else-if="r.Trial.EarlySamples"> · 满 {{ r.Trial.EarlySamples }} 次且达到 {{ Math.max(95, trialThreshold(r.Plan)) }}% 可提前恢复</template>
          <template v-if="r.VerifyFirst"> · {{ r.Plan.GroupFirstMaxSeconds ? '首字按分组影响判断' : '首字达标后才能恢复' }}</template>
          <template v-if="r.Trial.Switched"> · 已跳过跨来源首轮 {{ r.Trial.Switched }} 次</template>
          <template v-if="r.Trial.Unidentified"> · 无法识别会话 {{ r.Trial.Unidentified }} 次</template>
          <template v-if="r.Trial.Through > r.ObserveSince"> · 统计至 {{ date(r.Trial.Through) }}</template>
        </small>
      </div>
      <div v-else-if="showTraffic(r) && timedEnabled(r)" class="my-3 rounded-lg bg-gray-50 p-3 text-sm dark:bg-dark-800">
        <div class="q-between">
          <span>近 {{ r.Plan.TimedCache.Minutes }} 分钟续轮缓存率
            <b :class="{ bad: r.TimedCache && r.TimedCache.Samples >= r.Plan.TimedCache.MinSamples && r.TimedCache.Rate < Math.max(r.Plan.TimedCache.Low, r.Plan.TimedCache.Stop) }">
              {{ r.TimedCache?.Samples ? r.TimedCache.Rate.toFixed(2) + '%' : '无数据' }}
            </b>
          </span>
          <small v-if="r.TimedCache?.Through">统计至 {{ date(r.TimedCache.Through) }}</small>
        </div>
        <small>
          {{ r.TimedCache?.Samples ?? 0 }} 次续轮请求（至少 {{ r.Plan.TimedCache.MinSamples }} 次）
          <span v-if="(r.TimedCache?.Samples ?? 0) < r.Plan.TimedCache.MinSamples"> · 样本不足</span>
          <span v-if="r.Plan.TimedCache.Low"> · 低于 {{ r.Plan.TimedCache.Low }}% 降级</span>
          <span v-if="r.Plan.TimedCache.Stop"> · 低于 {{ r.Plan.TimedCache.Stop }}% 停调</span>
        </small>
        <small v-if="r.TimedCache?.Other" class="block">单一会话占未命中输入过半。{{ otherSessions(r) }}</small>
      </div>
      <small v-if="r.Last?.Error" class="bad">{{ r.Last.Error }}</small>
      <small v-for="item in windows(r)" :key="item.name">
        {{ item.name }} · <template v-if="item.size < 20">已收集 {{ item.size }}/20 轮有效数据</template>
        <template v-else>近 20 轮异常占比
          <span v-if="item.low" :class="{ bad: item.data.Low >= item.lowPct }"> · 降级 {{ item.data.Low }}%（阈值 {{ item.lowPct }}%）</span>
          <span v-if="item.stop" :class="{ bad: item.data.Stop >= item.stopPct }"> · 停调 {{ item.data.Stop }}%（阈值 {{ item.stopPct }}%）</span>
        </template>
      </small>
      <details>
        <summary>查看关联账号与指纹详情</summary>
        <div v-for="a in r.Members" :key="a.ID">
          #{{ a.ID }} {{ a.Name }} · {{ a.ID === r.Account ? '代表账号' : a.Note || '共用检测结果' }}
          <small v-if="r.AccountFirst?.[a.ID]">
            账号平均首字 {{ time(r.AccountFirst[a.ID].Average * 1000) }} · {{ r.AccountFirst[a.ID].Window.Values?.length ?? 0 }}/20 次
            <template v-if="r.AccountFirst[a.ID].Window.Values?.length === 20"> · 超时占比 {{ r.AccountFirst[a.ID].Window.Low }}%</template>
          </small>
        </div>
        <DubiasReport v-if="r.Last?.Dubias" :item="r.Last" />
      </details>
    </article>
    <p v-if="!rows.length" class="q-empty">
      {{ state.Local ? '本地预览不执行监测。' : '暂无组内账号数据，保存后等待网关同步。' }}
    </p>
    <BaseDialog v-if="restoring" :show="true" title="临时恢复" width="narrow" :show-close-button="!submitting"
      @close="!submitting && (restoring = undefined)">
      <form class="quality-page space-y-4 text-sm" @submit.prevent="submitRestore">
        <b class="break-all">{{ name(restoring.group) }} · #{{ restoring.member.ID }} {{ restoring.member.Name }}</b>
        <label class="block">恢复时长（分钟）
          <input v-model.number="minutes" type="number" min="1" max="10080" step="1" required
            aria-label="恢复时长（分钟）" class="input mt-1" :disabled="submitting" />
        </label>
        <p v-if="!validMinutes" class="bad" role="alert">请输入 1～10080 之间的整数。</p>
        <p>期间继续监测，暂不执行本组对该账号的质量和报错限制。到期按最新监测结果调度。</p>
        <p>派生组同步生效。其他分组的独立限制、全局开关和限流保持不变。</p>
        <p v-if="restoreError" class="bad" role="alert">{{ restoreError }}</p>
        <div class="flex justify-end gap-2">
          <button type="button" class="btn btn-secondary" :disabled="submitting" @click="restoring = undefined">取消</button>
          <button type="submit" class="btn btn-primary" :disabled="!validMinutes || submitting">{{ submitting ? '提交中…' : '确认恢复' }}</button>
        </div>
      </form>
    </BaseDialog>
  </section>
</template>
