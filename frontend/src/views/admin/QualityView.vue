<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import groupsAPI from '@/api/admin/groups'
import {
  quality,
  editable,
  date,
  score,
  same,
  metrics,
  type State,
  type Config,
  type Row,
  type Point,
} from '@/api/admin/quality'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import Strategies from './quality/Strategies.vue'
import Candidate from './quality/Candidate.vue'
import Records from './quality/Records.vue'
import AdviceList from './quality/AdviceList.vue'
import Rankings from './quality/Rankings.vue'
import { verdict, type Report } from '@/api/admin/quality'
import Daily from './quality/Daily.vue'
import Attribution from './quality/Attribution.vue'
import './quality/quality.css'
const app = useAppStore(),
  state = ref<State>(),
  draft = ref<Config>(),
  original = ref(''),
  error = ref(''),
  busy = ref(false),
  saving = ref(false)
const groups = ref<{ id: number; name: string }[]>([]),
  tab = ref(0),
  gid = ref(0),
  model = ref(''),
  search = ref(''),
  preview = ref<Row[]>()
const tabs = ['质量概览', '即时检测', '检测策略', '评分方案', '调度策略', '检测记录', '质量日报', '优化建议']
const index = ref(0),
  protocol = ref(''),
  adviceDay = ref(''),
  overview = ref('账号排名'),
  loadingMore = ref(false),
  end = ref(false)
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
    state.value = data
    if (!draft.value || (!dirty.value && draft.value.Revision !== data.Config.Revision)) reset(data.Config)
    error.value = ''
  } catch (e) {
    error.value = extractApiErrorMessage(e, '质量服务未连接，请检查服务状态')
  } finally {
    busy.value = false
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
const filter = (p: Point & { Name: string }) =>
  (!gid.value || gid.value === p.Group) &&
  (!model.value || model.value === p.Model) &&
  (!protocol.value || protocol.value === p.Protocol) &&
  (/^#\d+$/.test(search.value.trim())
    ? p.Account === Number(search.value.trim().slice(1))
    : p.Name.toLowerCase().includes(search.value.trim().toLowerCase()))
const rows = computed(() =>
  (state.value?.Rows || [])
    .filter(filter)
    .sort(
      (a, b) =>
        Number(a.Excluded) - Number(b.Excluded) || Number(b.Known) - Number(a.Known) || b.Score - a.Score,
    ),
)
const displayed = computed(() =>
  rows.value.filter((r) =>
    overview.value === '降智账号'
      ? r.Last?.Candy === 'wrong'
      : overview.value === '异常账号'
        ? r.Excluded || r.Last?.Error || r.Notice || r.Last?.Data?.fingerprint === 0 || r.Real.Failures > 0
        : true,
  ),
)
const history = computed(() => state.value?.Results.filter(filter) || [])
const models = computed(() => [
  ...new Set([...(state.value?.Config.Plans || []), ...(state.value?.Results || [])].map((v) => v.Model)),
])
const summary = computed(() => {
  const list = rows.value
  const scored = list.filter((v) => v.Known)
  return [
    ['观察账号', new Set(list.map((v) => v.Account)).size],
    ['综合均分', scored.length ? (scored.reduce((a, r) => a + r.Score, 0) / scored.length).toFixed(1) : '—'],
    ['建议排除', list.filter((r) => r.Excluded).length],
    ['正在检测', list.filter((r) => r.Running).length + Object.keys(state.value?.Running || {}).length],
  ]
})
async function change(save: boolean) {
  if (!draft.value) return
  saving.value = true
  try {
    const c = editable(draft.value)
    const trial = await quality.post<Row[]>('preview', c)
    preview.value = trial
    if (!save) return
    const empty = c.Plans.filter(
      (p) =>
        p.Enabled &&
        p.Route &&
        !trial.some(
          (r) => r.Group === p.Group && r.Model === p.Model && r.Protocol === p.Protocol && !r.Excluded,
        ),
    )
    if (
      !window.confirm(
        (empty.length
          ? empty.map((p) => name(p.Group) + ' · ' + p.Model).join('、') + ' 尚无已知可用账号。\n'
          : '') +
          (state.value?.Local
            ? '保存到本地预览？'
            : '启用检测会产生上游费用，启用调度会影响选路。保存配置？'),
      )
    )
      return
    reset(await quality.save(c))
    app.showSuccess('配置已保存')
    await refresh()
  } catch (e) {
    app.showError(extractApiErrorMessage(e, '请检查配置'))
  } finally {
    saving.value = false
  }
}
async function retest(p: Point) {
  if (!window.confirm('按当前计划安排复测，可能产生上游费用。继续？')) return
  try {
    await quality.post('retest', { Group: p.Group, Account: p.Account, Protocol: p.Protocol, Model: p.Model })
    app.showSuccess('已安排复测')
    await refresh()
  } catch (e) {
    app.showError(extractApiErrorMessage(e, '无法安排复测'))
  }
}
function openHistory(p: Point) {
  protocol.value = p.Protocol
  gid.value = p.Group
  model.value = p.Model
  search.value = '#' + p.Account
  tab.value = 5
}
function clearFilters() {
  protocol.value = ''
  gid.value = 0
  model.value = ''
  search.value = ''
}
</script>
<template>
  <AppLayout>
    <main class="quality-page">
      <header class="q-between">
        <div>
          <h1>账号质量</h1>
          <p>按分组、模型和接口比较，保留已有会话的缓存。</p>
        </div>
        <div class="q-line">
          <small>{{
            state?.Synced ? '最近同步 ' + date(state.Synced) : state?.Local ? '本地预览' : '等待网关同步'
          }}</small>
          <button :disabled="busy" @click="refresh">{{ busy ? '同步中…' : '刷新' }}</button>
        </div>
      </header>
      <div v-if="error" class="q-note warn">{{ error }}</div>
      <div v-if="state?.Local" class="q-note">
        本地预览 ·
        分组和账号来自生产。策略保存在本机，不影响生产调度。手动检测会请求上游，确认导入会写入生产。
      </div>
      <template v-if="state && draft">
        <nav>
          <button
            v-for="(t, i) in tabs"
            :key="t"
            :class="{ selected: i === tab }"
            @click="i === 7 ? viewAdvice('') : (tab = i)"
            :aria-pressed="i === tab"
          >
            {{ t }}
          </button>
        </nav>
        <div v-if="dirty" class="q-note warn">配置尚未保存。新账号检测使用已保存的方案。</div>
        <div v-if="tab === 0 || tab === 5" class="q-line">
          <select v-model="gid" aria-label="筛选分组">
            <option :value="0">所有分组</option>
            <option v-for="g in groups" :key="g.id" :value="g.id">{{ g.name }}</option>
          </select>
          <select v-model="model" aria-label="筛选模型">
            <option value="">所有模型</option>
            <option v-for="m in models" :key="m">{{ m }}</option>
          </select>
          <select v-model="protocol" aria-label="筛选接口">
            <option value="">所有接口</option>
            <option value="chat">Chat Completions</option>
            <option value="responses">Responses</option></select
          ><input v-model="search" placeholder="账号名或 #编号" />
          <button @click="clearFilters">清空筛选</button>
        </div>
        <template v-if="tab === 0">
          <div class="q-stats">
            <article v-for="[label, n] in summary" :key="label">
              <small>{{ label }}</small>
              <strong>{{ n }}</strong>
            </article>
          </div>
          <section>
            <div class="q-between">
              <div class="q-line">
                <button
                  v-for="v in ['账号排名', '分组排名', '降智账号', '异常账号']"
                  :key="v"
                  @click="overview = v"
                  :aria-pressed="overview === v"
                >
                  {{ v }}
                </button>
              </div>
              <button class="primary" @click="tab = 2">配置检测计划</button>
            </div>
            <p>
              成功率只计算成功和明确的上游失败。客户端取消、无效参数、平台限制和原因不明均单列。真实流量按最近
              30 分钟已结算的数据统计。
            </p>
            <Rankings v-if="overview === '分组排名'" :rows="rows" :name="name" />
            <div v-else-if="displayed.length" class="q-scroll">
              <table>
                <thead>
                  <tr>
                    <th>账号 / 模型</th>
                    <th>综合分 / 糖果</th>
                    <th>主动 / 真实</th>
                    <th>真实首字 / 读缓存</th>
                    <th>成功率与归因</th>
                    <th>调度状态</th>
                    <th>下次检测</th>
                    <th>操作</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="r in displayed" :key="[r.Account, r.Model, r.Group, r.Protocol].join('/')">
                    <td>
                      <b>{{ r.Name }} #{{ r.Account }}</b>
                      <small>{{ name(r.Group) }} · {{ r.Model }} · {{ r.Protocol }}</small>
                    </td>
                    <td>
                      <strong :class="r.Excluded ? 'bad' : 'good'">{{ score(r) }}</strong
                      ><small>{{ r.Last ? verdict[r.Last.Candy] : '未检测' }}</small
                      ><small class="bad">{{
                        r.Last?.Error || (r.Last?.Data?.fingerprint === 0 ? '指纹异常' : '')
                      }}</small>
                    </td>
                    <td>
                      {{ r.ActiveKnown ? r.Active.toFixed(1) : '—' }} /
                      {{ r.RealKnown ? r.RealScore.toFixed(1) : '—' }}
                    </td>
                    <td>
                      {{ r.Real.N ? (r.Real.First / 1000).toFixed(2) + 's' : '—' }} /
                      {{ r.Real.Input ? ((100 * r.Real.Read) / r.Real.Input).toFixed(1) + '%' : '—' }}
                    </td>
                    <td><Attribution :live="r.Real" /></td>
                    <td>
                      <b :class="{ bad: r.Excluded }">
                        {{ r.Routed ? (r.Excluded ? '已排除' : r.Known ? '参与调度' : '待评分') : '仅观察' }}
                      </b>
                      <small>{{ metrics[r.Reason] || r.Reason || r.Last?.Scheme }}</small>
                    </td>
                    <td>
                      {{ r.Running ? '检测中' : date(r.Next) }}
                      <small>{{ r.Notice || r.Interval + ' 分钟 · 连续高分 ' + r.Hits + ' 次' }}</small>
                    </td>
                    <td>
                      <button @click="openHistory(r)">记录</button>
                      <button :disabled="r.Running || state.Local" @click="retest(r)">复测</button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <div v-else class="q-empty">
              暂无匹配的质量数据。{{
                state.Local
                  ? '本地未接入生产调度，可先配置方案或检测新账号。'
                  : '启用分组计划后等待网关同步。'
              }}
            </div>
          </section>
        </template>
        <Candidate v-show="tab === 1" :state="state" :groups="groups" @refresh="refresh" />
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
            ><button v-if="canLoad" :disabled="loadingMore" @click="more">加载更早日报</button></Daily
          >
          <AdviceList
            v-if="tab === 7"
            :state="fullState"
            :name="name"
            :day="adviceDay"
            @refresh="refresh"
            @strategy="strategy"
            @history="openHistory"
            @retest="retest"
            ><button v-if="canLoad" :disabled="loadingMore" @click="more">加载更早建议</button></AdviceList
          >
        </template>
        <section v-if="(tab === 2 || tab === 3 || tab === 4 || tab === 6) && preview">
          <h2>试算结果 · 对比已保存配置</h2>
          <div v-if="!preview.length" class="q-empty">暂无可用于试算的历史数据</div>
          <div v-for="(r, i) in [...preview].sort((a, b) => b.Score - a.Score)" :key="i" class="q-between">
            <span>{{ i + 1 }} · {{ name(r.Group) }} / {{ r.Name }} · {{ r.Model }} · {{ r.Protocol }}</span>
            <span>
              {{ score(state.Rows.find((o) => same(o, r))) }} → {{ score(r) }} {{ r.Excluded ? '排除' : '' }}
            </span>
          </div>
        </section>
        <footer v-if="tab === 2 || tab === 3 || tab === 4 || tab === 6" class="q-between">
          <small>配置版本 {{ draft.Revision }} · {{ dirty ? '待保存' : '已同步' }}</small>
          <div class="q-line">
            <button @click="reset(state.Config)">撤销修改</button>
            <button :disabled="saving" @click="change(false)">试算排名</button>
            <button class="primary" :disabled="saving || !dirty" @click="change(true)">保存全部设置</button>
          </div>
        </footer>
      </template>
      <div v-else-if="!error" class="q-empty">正在读取账号质量…</div>
    </main>
  </AppLayout>
</template>
