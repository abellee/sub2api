<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useTimestamp } from '@vueuse/core'
import BaseDialog from '@/components/common/BaseDialog.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import Icon from '@/components/icons/Icon.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import groupsAPI from '@/api/admin/groups'
import {
  quality,
  editable,
  copy,
  date,
  score,
  same,
  type State,
  type Config,
  type Row,
  type Point,
  type Sample,
} from '@/api/admin/quality'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import Strategies from './quality/Strategies.vue'
import Candidate from './quality/Candidate.vue'
import Records from './quality/Records.vue'
import AdviceList from './quality/AdviceList.vue'
import Rankings from './quality/Rankings.vue'
import TrafficComparison from './quality/TrafficComparison.vue'
import ScoreLabel from './quality/ScoreLabel.vue'
import GroupMonitor from './quality/GroupMonitor.vue'
import GroupDiagnosis from './quality/GroupDiagnosis.vue'
import Admission from './quality/Admission.vue'
import QualityDetails from './quality/QualityDetails.vue'
import { type Report } from '@/api/admin/quality'
import Daily from './quality/Daily.vue'
import Attribution from './quality/Attribution.vue'
import RealtimeKline from './quality/RealtimeKline.vue'
import DetectionProgress from './quality/DetectionProgress.vue'
import { detection, planKey, probeEstimate } from './quality/detection'
import ReuseLabel from './quality/ReuseLabel.vue'
import UsageLabel from './quality/UsageLabel.vue'
import './quality/quality.css'
const app = useAppStore(),
  state = ref<State>(),
  draft = ref<Config>(),
  original = ref(''),
  error = ref(''),
  busy = ref(false),
  saving = ref(false)
const monitorDraft = ref<Config>()
const groups = ref<{ id: number; name: string }[]>([]),
  tab = ref(0),
  preview = ref<Row[]>()
const tabs = [
  ['质量概览', 'grid'],
  ['即时检测', 'beaker'],
  ['检测策略', 'cog'],
  ['评分方案', 'chart'],
  ['调度策略', 'arrowsUpDown'],
  ['检测记录', 'clock'],
  ['质量日报', 'document'],
  ['使用建议', 'lightbulb'],
  ['分组监测', 'radar'],
] as const
const index = ref(0),
  adviceDay = ref(''),
  showDailyAdvice = ref(false),
  overview = ref('账号排名'),
  independent = ref(false),
  loadingMore = ref(false),
  end = ref(false)
const diagnosing = computed(() => tab.value === 0 && overview.value === '分组排查')
const emptyFilters = () => ({ gid: 0, model: '', protocol: '', search: '' })
const overviewFilters = ref(emptyFilters())
const recordFilters = ref(emptyFilters())
const filters = computed(() => (tab.value === 5 ? recordFilters.value : overviewFilters.value))
const selectedTrendKey = ref(''),
  trendSeries = ref<Sample[]>([]),
  trendError = ref(false),
  trendLoading = ref(false)
const timestamp = useTimestamp({ interval: 1000 })
// 检测轮次对齐网关的 30 秒采样时间，倒计时单独更新。
const currentBucket = computed(() => Math.floor(timestamp.value / 30000) * 30)
const plans = computed(() => new Map(state.value?.Config.Plans?.map((p) => [planKey(p), p])))
const archives = ref<Report[]>([])
const fullState = computed(() => {
  const v = state.value
  if (!v) return
  const reports = new Map([...v.Reports, ...archives.value].map((d) => [d.Day, d]))
  return { ...v, Reports: [...reports.values()].slice(0, v.Config.Digest.Days) }
})
const canLoad = computed(
  () =>
    fullState.value &&
    !end.value &&
    fullState.value.Reports.length >= 31 &&
    fullState.value.Reports.length < fullState.value.Config.Digest.Days,
)
async function more() {
  const days = fullState.value!.Reports
  loadingMore.value = true
  try {
    const next = await quality.post<Report[]>('archive', { Before: days[days.length - 1].Day })
    archives.value.push(...next)
    end.value = next.length < 30
  } catch (e) {
    app.showError(extractApiErrorMessage(e, '读取历史日报失败'))
  } finally {
    loadingMore.value = false
  }
}
function strategy(p: Point) {
  const i = draft.value!.Plans.findIndex(
    (v) => v.Group === p.Group && v.Model === p.Model && v.Protocol === p.Protocol,
  )
  if (i < 0) {
    app.showError('对应分组计划已不存在')
    return
  }
  index.value = i
  tab.value = 4
}
function viewAdvice(day: string) {
  adviceDay.value = day
  showDailyAdvice.value = !!day
  tab.value = 7
}
const dirty = computed(() => JSON.stringify(draft.value) !== original.value)
watch(
  draft,
  () => {
    preview.value = undefined
  },
  { deep: true },
)
function reset(c: Config) {
  if (index.value >= (c.Plans?.length || 0)) index.value = 0
  draft.value = editable(c)
  original.value = JSON.stringify(draft.value)
  preview.value = undefined
}
async function refresh() {
  if (busy.value) return
  busy.value = true
  try {
    const data = await quality.read()
    if (state.value?.Config.Digest.Days !== data.Config.Digest.Days) {
      archives.value = []
      end.value = false
    }
    if (!state.value) overviewFilters.value.gid = data.Config.Plans?.find((p) => p.Enabled)?.Group || 0
    if (state.value && data.Config.Revision < state.value.Config.Revision) return
    state.value = data
    if (!monitorDraft.value) monitorDraft.value = editable(data.Config)
    else monitorDraft.value.Plans = copy(data.Config.Plans ?? [])
    if (!draft.value || (!dirty.value && draft.value.Revision !== data.Config.Revision)) reset(data.Config)
    error.value = ''
  } catch (e) {
    error.value = extractApiErrorMessage(e, '质量服务未连接，请检查服务状态')
  } finally {
    busy.value = false
  }
}
let trendRequest = 0
async function loadTrend() {
  const request = ++trendRequest
  const row = trendRow.value
  trendLoading.value = !!row
  if (!row) return
  try {
    const samples = await quality.series(row)
    if (request === trendRequest) {
      trendSeries.value = samples
      trendError.value = false
    }
  } catch {
    if (request === trendRequest) trendError.value = true
  } finally {
    if (request === trendRequest) trendLoading.value = false
  }
}

let timer: ReturnType<typeof setInterval>
onMounted(() => {
  void groupsAPI
    .getAll('openai')
    .then((v) => (groups.value = v))
    .catch(() => app.showError('分组读取失败'))
  void refresh()
  timer = setInterval(() => {
    if (!document.hidden) void refresh()
  }, 10000)
})
onUnmounted(() => clearInterval(timer))
function name(id: number) {
  return groups.value.find((g) => g.id === id)?.name || (id ? '分组 #' + id : '独立检测')
}
const groupOptions = computed(() => {
  const options = new Map(groups.value.map((g) => [g.id, g]))
  for (const p of state.value?.Config.Plans || []) {
    if (!options.has(p.Group)) options.set(p.Group, { id: p.Group, name: name(p.Group) })
  }
  return [...options.values()]
})
function matches(
  p: Point & { Name: string },
  { gid, model, protocol, search }: ReturnType<typeof emptyFilters>,
) {
  const q = search.trim()
  return (
    (!gid || gid === p.Group) &&
    (!model || model === p.Model) &&
    (!protocol || protocol === p.Protocol) &&
    (/^#\d+$/.test(q) ? p.Account === Number(q.slice(1)) : p.Name.toLowerCase().includes(q.toLowerCase()))
  )
}
const observed = computed(() =>
  (state.value?.Rows || []).filter(
    (r) => r.Account > 0 && !r.Inactive && plans.value.get(planKey(r))?.Enabled,
  ),
)
const rows = computed(() =>
  observed.value
    .filter((r) => matches(r, overviewFilters.value))
    .map((r) => {
      const plan = plans.value.get(planKey(r))
      const status = detection(r, plan, state.value!.Synced, currentBucket.value)
      const usage = status.phase === 'late' || status.phase === 'pending' ? undefined : r.Recommendation
      return { ...r, status, usage }
    })
    .sort((a, b) => Number(b.Known) - Number(a.Known) || b.Score - a.Score || a.Account - b.Account),
)
const trendKey = (r: Point) => JSON.stringify([r.Group, r.Account, r.Model, r.Protocol])
const choices = computed(() =>
  [...rows.value].sort(
    (a, b) =>
      a.Group - b.Group ||
      a.Model.localeCompare(b.Model) ||
      a.Protocol.localeCompare(b.Protocol) ||
      (a.usage?.Priority || Infinity) - (b.usage?.Priority || Infinity),
  ),
)
const trendRow = computed(() => rows.value.find((r) => trendKey(r) === selectedTrendKey.value))
const trendPlans = computed(() => {
  const row = trendRow.value
  return row ? rows.value.filter((r) => r.Group === row.Group && r.Account === row.Account) : []
})
const trendScheme = computed(() => {
  const name = trendRow.value && plans.value.get(planKey(trendRow.value))?.Scheme
  return state.value?.Config.Schemes.find((s) => s.Name === name)
})
const recentProbe = computed(() => state.value?.Results.find((r) => trendKey(r) === selectedTrendKey.value))
watch(rows, () => {
  if (!trendRow.value) selectedTrendKey.value = ''
})
watch(
  () => overviewFilters.value.gid,
  () => {
    overviewFilters.value.model = ''
    overviewFilters.value.protocol = ''
    overviewFilters.value.search = ''
  },
)
watch([selectedTrendKey, () => state.value?.Synced], ([key], [previous]) => {
  if (key !== previous) {
    trendSeries.value = []
    trendError.value = false
  }
  void loadTrend()
})
const trendTitle = computed(() =>
  trendRow.value
    ? `${name(trendRow.value.Group)} / ${trendRow.value.Name} #${trendRow.value.Account} · ${trendRow.value.Model} · ${trendRow.value.Protocol}`
    : '账号',
)
const displayed = computed(() =>
  rows.value.filter((r) =>
    overview.value === '重点监测'
      ? !!r.Trial
      : overview.value === '降智账号'
        ? r.Last?.Candy === 'wrong'
        : overview.value === '异常账号'
          ? r.Excluded ||
            r.Trial?.Note ||
            r.usage?.Action === 'pause' ||
            r.Last?.Error ||
            r.Notice ||
            r.Last?.Data?.dubias === 0 ||
            r.Real.Failures > 0 ||
            r.Evidence?.Alert
          : true,
  ),
)
// Show the weakest measured plan once per group/account. Preserve every plan in details.
function byAccount(list: typeof rows.value) {
  const groups = new Map<string, typeof rows.value>()
  for (const r of list) {
    const key = r.Group + '/' + r.Account
    const group = groups.get(key) || []
    group.push(r)
    groups.set(key, group)
  }
  return [...groups.values()]
    .map((items) => {
      const representative =
        items.find((r) => r.usage?.Action === 'pause') ??
        items.filter((r) => r.Known && !r.Provisional).at(-1) ??
        items.at(-1)!
      return { r: representative, items, trial: items.find((r) => r.Trial) }
    })
    .sort(
      (a, b) =>
        Number(!!(b.r.Known && !b.r.Provisional)) - Number(!!(a.r.Known && !a.r.Provisional)) ||
        Number(b.r.Known) - Number(a.r.Known) ||
        b.r.Score - a.r.Score,
    )
}
const accounts = computed(() => byAccount(displayed.value))
const history = computed(() => state.value?.Results.filter((r) => matches(r, recordFilters.value)) || [])
const models = computed(() => [
  ...new Set([...(state.value?.Config.Plans || []), ...(state.value?.Results || [])].map((v) => v.Model)),
])
const waitingCount = computed(() => rows.value.filter((r) => r.status.phase === 'waiting').length)
const instantCount = computed(() => Object.values(state.value?.Running || {}).filter(Boolean).length)
const accountCount = (list: Point[]) => new Set(list.map((r) => r.Group + '/' + r.Account)).size
const summary = computed(() => {
  const list = rows.value
  const scored = byAccount(list)
    .map(({ r }) => r)
    .filter((v) => v.Known && !v.Provisional)
  const total = accountCount(
    observed.value.filter((r) => !overviewFilters.value.gid || r.Group === overviewFilters.value.gid),
  )
  const count = accountCount(list)
  const enabled = state.value?.Config.Plans?.filter((p) => p.Enabled) ?? []
  const specified = enabled.length === 1 ? enabled[0].Accounts?.length : 0
  const scope =
    count < total ? '已筛选，共 ' + total + ' 个' : specified ? '计划指定 ' + specified + ' 个' : ''
  return [
    [
      '观察账号',
      'users',
      count,
      [scope, '有真实分 ' + accountCount(list.filter((r) => r.RealKnown)) + ' 个']
        .filter(Boolean)
        .join(' · '),
    ],
    [
      '综合均分',
      'chart',
      scored.length ? (scored.reduce((a, r) => a + r.Score, 0) / scored.length).toFixed(1) : '—',
      '有效评分 ' + accountCount(scored) + ' 个',
    ],
    [
      '建议暂停',
      'exclamationTriangle',
      accountCount(list.filter((r) => r.usage?.Action === 'pause')),
      '仅提醒，不停用账号',
    ],
    [
      '正在检测',
      'radar',
      accountCount(list.filter((r) => r.status.phase === 'collecting' || r.status.probing)),
    ],
  ] as const
})
function monitorSaved(c: Config) {
  if (!state.value || !draft.value || c.Revision < state.value.Config.Revision) return
  state.value.Config = c
  if (!dirty.value) reset(c)
  else {
    // Advance the shared revision only if the other settings have not changed.
    const previous = JSON.parse(original.value) as Config
    const current = editable(c)
    previous.Revision = current.Revision
    previous.Monitors = current.Monitors
    if (JSON.stringify(previous) === JSON.stringify(current)) {
      draft.value.Revision = current.Revision
      draft.value.Monitors = current.Monitors
      original.value = JSON.stringify(current)
    }
  }
  void refresh()
}
async function change(save: boolean) {
  if (!draft.value) return
  saving.value = true
  try {
    const c = editable(draft.value)
    if (c.Plans.some((p) => !p.PassiveOnly && !probeEstimate(p))) {
      app.showError('对话轮次应为正整数')
      return
    }
    const trial = await quality.post<Row[]>('preview', c)
    preview.value = trial
    if (!save) return
    const empty = c.Plans.filter(
      (p) =>
        p.Enabled &&
        p.Route &&
        !c.PauseRouting &&
        !trial.some(
          (r) =>
            r.Group === p.Group &&
            r.Model === p.Model &&
            r.Protocol === p.Protocol &&
            !r.Inactive &&
            r.Known &&
            !r.Provisional,
        ),
    )
    if (
      !window.confirm(
        (empty.length
          ? empty.map((p) => name(p.Group) + ' · ' + p.Model).join('、') + ' 尚无已知可用账号。\n'
          : '') +
          (state.value?.Local
            ? '保存到本地预览？'
            : '主动检测会产生上游费用。启用调度会影响选路。保存当前设置？分组监测单独保存。'),
      )
    )
      return
    const saved = await quality.save(c)
    reset(saved)
    if (state.value) state.value.Config = saved
    app.showSuccess('配置已保存')
    await refresh()
  } catch (e) {
    app.showError(extractApiErrorMessage(e, '请检查配置'))
  } finally {
    saving.value = false
  }
}
async function retest(p: Point) {
  const dubias = plans.value.get(planKey(p))?.Dubias || observed.value.some((r) => same(r, p) && r.Trial)
  const extra = dubias ? '含 3 次 Dubias 指纹请求，' : ''
  if (!window.confirm('按当前计划安排复测，' + extra + '可能产生上游费用。继续？')) return
  try {
    await quality.post('retest', { Group: p.Group, Account: p.Account, Protocol: p.Protocol, Model: p.Model })
    app.showSuccess('已安排复测')
    await refresh()
  } catch (e) {
    app.showError(extractApiErrorMessage(e, '无法安排复测'))
  }
}
function openHistory(p: Point) {
  selectedTrendKey.value = ''
  recordFilters.value = { gid: p.Group, model: p.Model, protocol: p.Protocol, search: '#' + p.Account }
  tab.value = 5
}
function clearFilters() {
  Object.assign(filters.value, emptyFilters(), { gid: tab.value === 5 ? 0 : filters.value.gid })
}
</script>
<template>
  <AppLayout>
    <div class="quality-page flex min-w-0 flex-col gap-5 pb-6 text-sm tabular-nums">
      <header class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex min-w-0 flex-1 items-center gap-3 text-gray-500 dark:text-gray-400">
          <template v-if="state?.Local">
            <span class="badge badge-gray shrink-0">本地预览</span>
            <span>分组和账号来自生产，策略只在本地生效。手动检测会请求上游，确认导入会写入生产。</span>
          </template>
          <span v-else
            >按分组查看账号质量。{{
              state?.Config.PauseRouting || !state?.Config.Plans?.some((p) => p.Enabled && p.Route && p.Boost)
                ? '质量评分未参与调度'
                : '质量加权已启用，按调度策略生效'
            }}</span
          >
        </div>
        <div class="q-line">
          <small v-if="state?.Synced">最近同步 {{ date(state.Synced) }}</small>
          <small v-else-if="!state?.Local">等待网关同步</small>
          <button class="btn btn-secondary" :disabled="busy" @click="refresh">
            <Icon name="refresh" size="sm" :class="{ 'animate-spin': busy }" />刷新
          </button>
        </div>
      </header>
      <div v-if="error" class="q-note warn" role="alert">{{ error }}</div>
      <template v-if="state && draft">
        <nav class="card grid grid-cols-3 gap-1 p-1.5 lg:grid-cols-9" aria-label="账号质量">
          <button
            v-for="([t, icon], i) in tabs"
            :key="t"
            class="tab flex items-center justify-center gap-2 whitespace-nowrap px-1 py-2.5 text-xs sm:text-sm"
            :class="{ 'tab-active': i === tab }"
            @click="i === 7 ? viewAdvice('') : (tab = i)"
            :aria-pressed="i === tab"
          >
            <Icon :name="icon" size="sm" class="hidden xl:block" />{{ t }}
          </button>
        </nav>
        <div v-if="dirty && tab !== 8" class="q-note warn">配置尚未保存。新账号检测使用已保存的方案。</div>
        <div v-if="tab === 7" class="tabs w-fit">
          <button class="tab" :class="{ 'tab-active': !showDailyAdvice }" @click="viewAdvice('')">
            实时建议
          </button>
          <button class="tab" :class="{ 'tab-active': showDailyAdvice }" @click="showDailyAdvice = true">
            历史日报建议
          </button>
        </div>
        <div
          v-if="tab === 0 || tab === 5 || (tab === 7 && !showDailyAdvice)"
          class="grid grid-cols-2 gap-3 sm:grid-cols-[repeat(3,minmax(0,1fr))_minmax(0,1.2fr)_auto]"
        >
          <select class="input pr-9" v-model="filters.gid" aria-label="筛选分组">
            <option v-if="tab === 5 || !filters.gid" :value="0">所有分组</option>
            <option v-for="g in groupOptions" :key="g.id" :value="g.id">{{ g.name }}</option>
          </select>
          <template v-if="!diagnosing">
            <select class="input pr-9" v-model="filters.model" aria-label="筛选模型">
              <option value="">所有模型</option>
              <option v-for="m in models" :key="m">{{ m }}</option>
            </select>
            <select class="input pr-9" v-model="filters.protocol" aria-label="筛选接口">
              <option value="">所有接口</option>
              <option value="chat">Chat Completions</option>
              <option value="responses">Responses</option>
            </select>
            <div class="relative">
              <Icon
                name="search"
                size="sm"
                class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400"
              /><input
                class="input pl-9"
                v-model="filters.search"
                aria-label="搜索账号"
                placeholder="账号名或 #编号"
              />
            </div>
            <button class="btn btn-secondary" @click="clearFilters">清空筛选</button>
          </template>
        </div>
        <template v-if="tab === 0">
          <div v-if="!diagnosing" class="q-stats">
            <article
              class="stat-card min-w-0 items-center gap-3 p-3 sm:p-5"
              v-for="[label, icon, n, note] in summary"
              :key="label"
            >
              <div
                class="stat-icon hidden shrink-0 sm:flex"
                :class="icon === 'exclamationTriangle' && n ? 'stat-icon-warning' : 'stat-icon-primary'"
              >
                <Icon :name="icon" size="lg" />
              </div>
              <div class="min-w-0">
                <div class="stat-label">{{ label }}</div>
                <div class="stat-value">{{ n }}</div>
                <small v-if="note">{{ note }}</small>
                <small v-if="icon === 'radar' && waitingCount">{{ waitingCount }} 项等待下一轮</small>
                <small v-if="icon === 'radar' && instantCount">另有 {{ instantCount }} 项即时检测</small>
              </div>
            </article>
          </div>
          <section class="card q-stack p-4 sm:p-6">
            <div class="q-between">
              <div class="tabs w-fit max-w-full flex-wrap">
                <button
                  class="tab"
                  :class="{ 'tab-active': overview === v }"
                  v-for="v in [
                    '账号排名',
                    '分组排查',
                    '重点监测',
                    '异常账号',
                    '降智账号',
                    '排名对比',
                    '分组排名',
                  ]"
                  :key="v"
                  @click="overview = v"
                  :aria-pressed="overview === v"
                >
                  {{ v }}
                </button>
              </div>
              <button class="btn btn-primary" @click="tab = 2">
                <Icon name="cog" size="sm" />配置检测计划
              </button>
            </div>
            <small v-if="!diagnosing && accounts.some((a) => a.items.length > 1)"
              >同一账号有多个计划时，先显示异常，再显示最低的有效分。打开详情可切换计划。</small
            >
            <GroupDiagnosis
              v-if="diagnosing"
              :key="filters.gid"
              :group="filters.gid"
              :local="!!state.Local"
              :name="name(filters.gid)"
            />
            <TrafficComparison v-else-if="overview === '排名对比'" :rows="rows" :name="name" />
            <Rankings v-else-if="overview === '分组排名'" :rows="observed" :name="name" />
            <div v-else-if="accounts.length" class="table-container q-accounts">
              <table class="table table-fixed">
                <thead>
                  <tr>
                    <th>账号</th>
                    <th>综合分</th>
                    <th>建议</th>
                    <th>监测</th>
                    <th class="w-24">操作</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="{ r, items, trial } in accounts" :key="r.Group + '/' + r.Account">
                    <td>
                      <b>{{ r.Name }} #{{ r.Account }}</b>
                      <small
                        >{{ r.Model }} · {{ r.Protocol
                        }}{{ items.length > 1 ? ' 等 ' + items.length + ' 项' : '' }}</small
                      >
                    </td>
                    <td>
                      <small v-if="!r.Known && r.Trial && r.Last?.Admission === 'joined'"
                        >入组 {{ score(r.Last) }} 分</small
                      >
                      <ScoreLabel v-else :row="r" />
                    </td>
                    <td>
                      <b :class="{ good: r.usage?.Action === 'use', bad: r.usage?.Action === 'pause' }">
                        {{ r.status.phase === 'late' ? '同步延迟' : r.usage?.Label || '等待评估' }}
                      </b>
                      <small v-if="r.Notice || r.Last?.Error || r.usage?.Action === 'pause'">{{
                        r.Notice || r.Last?.Error || r.usage?.Basis
                      }}</small>
                    </td>
                    <td>
                      <span v-if="trial" class="badge badge-primary"
                        >重点监测 {{ trial.Trial?.Passes }}/{{
                          plans.get(planKey(trial))?.TrialPasses
                        }}</span
                      >
                      <span v-else>正式账号</span>
                      <small v-if="trial?.Trial?.Note">{{ trial.Trial.Note }}</small>
                      <small v-else-if="r.status.probing">正在检测</small>
                    </td>
                    <td>
                      <button
                        class="btn btn-secondary btn-sm whitespace-nowrap"
                        aria-haspopup="dialog"
                        @click="selectedTrendKey = trendKey(r)"
                      >
                        详情
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <EmptyState
              v-else
              title="暂无匹配的质量数据"
              :description="
                state.Local
                  ? '本地未接入生产调度，可先配置方案或检测新账号。'
                  : '启用分组计划后等待网关同步。'
              "
            />
          </section>
        </template>
        <BaseDialog
          :show="!!trendRow"
          title="账号质量详情"
          width="wide"
          close-on-click-outside
          @close="selectedTrendKey = ''"
        >
          <div v-if="trendRow" class="quality-page q-details space-y-4 text-sm tabular-nums">
            <div class="q-between">
              <strong class="min-w-0 flex-auto">{{ trendTitle }}</strong>
              <div class="q-line">
                <select
                  v-if="trendPlans.length > 1"
                  v-model="selectedTrendKey"
                  class="input pr-9"
                  aria-label="切换检测计划"
                >
                  <option v-for="item in trendPlans" :key="trendKey(item)" :value="trendKey(item)">
                    {{ item.Model }} / {{ item.Protocol }}
                  </option>
                </select>
                <button class="btn btn-secondary btn-sm" @click="openHistory(trendRow)">
                  检测记录
                </button>
                <button
                  v-if="!trendRow.PassiveOnly"
                  class="btn btn-secondary btn-sm"
                  :disabled="trendRow.Running || state.Local"
                  @click="retest(trendRow)"
                >
                  复测
                </button>
              </div>
            </div>
            <QualityDetails
              :key="selectedTrendKey"
              :row="trendRow"
              :group="name(trendRow.Group)"
              :scheme="trendScheme"
              :dubias-enabled="!!trendRow.Trial || plans.get(planKey(trendRow))?.Dubias"
              :recent="recentProbe"
              :synced="state.Synced"
            />
            <DetectionProgress :row="trendRow" :status="trendRow.status" />
            <div v-if="trendError" class="q-between q-note warn" role="alert">
              {{ trendSeries.length ? '趋势更新失败，保留上次结果。' : '趋势读取失败。' }}
              <button
                class="btn btn-secondary btn-sm"
                :disabled="trendLoading"
                @click="loadTrend"
              >
                重试
              </button>
            </div>
            <RealtimeKline
              v-if="trendSeries.length || (!trendLoading && !trendError)"
              :samples="trendSeries"
              :synced="state.Synced"
              :title="trendTitle"
              :passive-only="trendRow.PassiveOnly"
            />
          </div>
        </BaseDialog>
        <div v-show="tab === 1" class="q-stack">
          <div class="tabs w-fit">
            <button class="tab" :class="{ 'tab-active': !independent }" @click="independent = false">
              检测并入组
            </button>
            <button class="tab" :class="{ 'tab-active': independent }" @click="independent = true">
              独立检测
            </button>
          </div>
          <Admission
            v-if="!independent && tab === 1"
            :state="state"
            :group="overviewFilters.gid"
            :name="name"
            @refresh="refresh"
            @configure="tab = 2"
          />
          <Candidate v-show="independent" :state="state" :groups="groups" @refresh="refresh" />
        </div>
        <div v-if="monitorDraft" v-show="tab === 8" class="q-stack">
          <GroupMonitor :active="tab === 8" :config="monitorDraft" :state="state" :groups="groups" :name="name" @saved="monitorSaved" />
        </div>
        <Strategies
          v-if="tab >= 2 && tab <= 4"
          v-model:index="index"
          :section="tab === 2 ? 'detect' : tab === 3 ? 'score' : 'schedule'"
          :config="draft"
          :state="state"
          :groups="groups"
          @detect="tab = 2"
        />
        <Records v-if="tab === 5" :items="history" :name="name" />
        <template v-if="fullState">
          <Daily
            v-if="tab === 6"
            :state="fullState"
            :name="name"
            :groups="groups"
            :config="draft.Digest"
            @history="openHistory"
            @advice="viewAdvice"
            ><button class="btn btn-secondary" v-if="canLoad" :disabled="loadingMore" @click="more">
              加载更早日报
            </button></Daily
          >
          <section v-if="tab === 7 && !showDailyAdvice" class="card q-stack p-4 sm:p-6">
            <h2>账号使用顺序</h2>
            <p>
              同组、同模型、同接口内比较。近期异常或明显落后于同组的账号排在正常账号之后。观察中和建议暂停的账号不排顺位。
            </p>
            <div v-if="choices.length" class="table-container">
              <table class="table whitespace-nowrap">
                <thead>
                  <tr>
                    <th>分组 / 模型</th>
                    <th>账号</th>
                    <th>使用建议 / 同组顺位</th>
                    <th>综合分</th>
                    <th>本组首字 / 续轮缓存</th>
                    <th>本组成功率与归因</th>
                    <th>操作</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="r in choices" :key="trendKey(r)">
                    <td>
                      {{ name(r.Group) }}<small>{{ r.Model }} · {{ r.Protocol }}</small>
                    </td>
                    <td>{{ r.Name }} #{{ r.Account }}</td>
                    <td><UsageLabel :usage="r.usage" :status="r.status" /></td>
                    <td><ScoreLabel :row="r" /></td>
                    <td>
                      {{ r.Real.First ? (r.Real.First / 1000).toFixed(2) + 's' : '—' }} /
                      {{ r.Real.Input ? ((100 * r.Real.Read) / r.Real.Input).toFixed(1) + '%' : '—' }}
                      <ReuseLabel :live="r.Real" />
                    </td>
                    <td><Attribution :live="r.Real" /></td>
                    <td>
                      <button
                        class="btn btn-secondary btn-sm"
                        aria-haspopup="dialog"
                        @click="selectedTrendKey = trendKey(r)"
                      >
                        查看趋势
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <p v-else class="q-empty">暂无匹配的现有账号，请检查筛选条件和检测计划。</p>
          </section>
          <AdviceList
            v-if="tab === 7 && showDailyAdvice"
            :state="fullState"
            :name="name"
            :day="adviceDay"
            @refresh="refresh"
            @strategy="strategy"
            @history="openHistory"
            @retest="retest"
            ><button class="btn btn-secondary" v-if="canLoad" :disabled="loadingMore" @click="more">
              加载更早建议
            </button></AdviceList
          >
        </template>
        <section
          class="card q-stack p-4 sm:p-6"
          v-if="(tab === 2 || tab === 3 || tab === 4 || tab === 6) && preview"
        >
          <h2>试算结果 · 对比已保存配置</h2>
          <div v-if="!preview.length" class="q-empty">暂无可用于试算的历史数据</div>
          <div v-for="(r, i) in [...preview].sort((a, b) => b.Score - a.Score)" :key="i" class="q-between">
            <span>{{ i + 1 }} · {{ name(r.Group) }} / {{ r.Name }} · {{ r.Model }} · {{ r.Protocol }}</span>
            <span>
              {{ score(state.Rows.find((o) => same(o, r))) }} → {{ score(r) }}
              {{ r.Excluded ? '未达标' : '' }}
            </span>
          </div>
        </section>
        <footer
          v-if="tab === 2 || tab === 3 || tab === 4 || tab === 6"
          class="card q-between px-4 py-3 sm:sticky sm:bottom-2 sm:z-10"
        >
          <small>配置版本 {{ draft.Revision }} · {{ dirty ? '待保存' : '已同步' }}</small>
          <div class="q-line">
            <button class="btn btn-secondary" @click="reset(state.Config)">撤销修改</button>
            <button class="btn btn-secondary" :disabled="saving" @click="change(false)">
              试算排名
            </button>
            <button class="btn btn-primary" :disabled="saving || !dirty" @click="change(true)">
              保存设置（不含分组监测）
            </button>
          </div>
        </footer>
      </template>
      <div v-else-if="!error" class="q-empty">正在读取账号质量…</div>
    </div>
  </AppLayout>
</template>
