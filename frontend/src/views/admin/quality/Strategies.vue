<script setup lang="ts">
import { computed, ref } from 'vue'
import { probeEstimate } from './detection'
import RoutingThresholds from './RoutingThresholds.vue'
import {
  activeOnly,
  copy,
  defaultMix,
  defaultRoutingPolicy,
  metrics,
  normalized,
  type Config,
  type State,
  type Plan,
} from '@/api/admin/quality'
import accountsAPI from '@/api/admin/accounts'
import { useAppStore } from '@/stores/app'
const props = defineProps<{
  config: Config
  state: State
  groups: { id: number; name: string }[]
  section: 'detect' | 'score' | 'schedule'
}>()
const index = defineModel<number>('index', { required: true })
const emit = defineEmits<{ detect: [] }>()
const app = useAppStore(),
  selected = ref<number[]>([]),
  editing = ref(0),
  newName = ref(''),
  accounts = ref<Record<number, { id: number; name: string; schedulable: boolean }[]>>({})
const config = computed(() => props.config),
  current = computed(() => config.value.Plans[index.value]),
  scheme = computed(() => config.value.Schemes[editing.value] || config.value.Schemes[0])
const groupIds = computed(() => [...new Set(config.value.Plans.map((p) => p.Group))])
const scheduleGroup = computed({
  get: () => current.value.Group,
  set: (id: number) => {
    index.value = config.value.Plans.findIndex((p) => p.Group === id)
  },
})
const groupPlans = computed(() =>
  config.value.Plans.map((p, i) => ({ p, i })).filter(({ p }) => p.Group === scheduleGroup.value),
)
const shared = computed({
  get: () => !!config.value.GroupRouting?.[scheduleGroup.value],
  set: (on: boolean) => {
    const id = scheduleGroup.value
    if (on) {
      config.value.GroupRouting ??= {}
      config.value.GroupRouting[id] = current.value.Routing
        ? copy(current.value.Routing)
        : defaultRoutingPolicy()
    } else delete config.value.GroupRouting?.[id]
  },
})
const routing = computed({
  get: () => config.value.GroupRouting?.[scheduleGroup.value] ?? current.value.Routing,
  set: (policy) => {
    if (shared.value && policy) config.value.GroupRouting![scheduleGroup.value] = policy
    else current.value.Routing = policy
  },
})
const mixFields = { Real: '真实体验', Active: '主动检测', Load: '实时负载' }
const estimate = computed(() =>
  current.value && !current.value.PassiveOnly ? probeEstimate(current.value) : undefined,
)
const mixTotal = computed(() => Object.values(current.value?.Mix ?? {}).reduce((n, v) => n + Number(v), 0))
const sum = computed(() =>
  Object.keys(metrics).reduce(
    (a, k) => a + (scheme.value.Disabled.includes(k) ? 0 : Number(scheme.value.Weights[k])),
    0,
  ),
)
function add() {
  for (const id of selected.value) {
    const p: Plan = copy(current.value || props.state.Plan)
    p.Group = id
    if (!current.value) p.Candy = 'score'
    p.Mix ??= defaultMix()
    p.Accounts = []
    p.Enabled = false
    p.Route = false
    config.value.Plans.push(p)
  }
  index.value = config.value.Plans.length - selected.value.length
  selected.value = []
}
function restore() {
  const preset = props.state.Defaults.Schemes.find((s) => s.Name === scheme.value.Name)
  if (preset) {
    const s = copy(preset)
    s.Gates ??= {}
    s.Disabled ??= []
    for (const k in metrics) s.Gates[k] ??= 0
    config.value.Schemes[editing.value] = s
  }
}
function duplicate() {
  const s = copy(scheme.value)
  s.Name = newName.value
  config.value.Schemes.push(s)
  editing.value = config.value.Schemes.length - 1
  newName.value = ''
}
const active = computed({
  get: () => !current.value?.PassiveOnly,
  set: (value: boolean) => {
    current.value.PassiveOnly = !value
  },
})
async function load(id: number) {
  try {
    const rows = []
    for (let i = 1; ; i++) {
      const page = await accountsAPI.list(i, 100, {
        group: String(id),
        lite: 'true',
      })
      rows.push(...page.items.map(({ id, name, schedulable }) => ({ id, name, schedulable })))
      if (page.pages <= i || !page.items.length) break
    }
    accounts.value[id] = rows
  } catch {
    app.showError('账号列表读取失败')
  }
}
import PlanFields from './PlanFields.vue'
function removePlan() {
  const [removed] = config.value.Plans.splice(index.value, 1)
  if (!config.value.Plans.some((p) => p.Group === removed.Group))
    delete config.value.GroupRouting?.[removed.Group]
  index.value = 0
}
</script>
<template>
  <div class="q-stack">
    <section class="card q-stack p-4 sm:p-6" v-if="section === 'detect'">
      <div class="q-between">
        <h2>分组计划</h2>
        <button @click="add" class="btn btn-primary" :disabled="!selected.length">
          添加所选分组 {{ selected.length || '' }}
        </button>
      </div>
      <p>
        可为同组配置多个模型或接口。新增计划沿用当前参数，默认关闭。主动检测支持直连的 OpenAI 兼容 API
        Key。其他可调度账号只按本组真实流量评分。
      </p>
      <details>
        <summary>选择分组 · {{ selected.length }} 个已选</summary>
        <div class="q-options">
          <label v-for="g in groups" :key="g.id">
            <input class="q-check" type="checkbox" v-model="selected" :value="g.id" />
            {{ g.name }}
          </label>
        </div>
      </details>
      <template v-if="current">
        <div class="q-line">
          <select class="input pr-9" v-model="index" aria-label="当前计划">
            <option v-for="(p, i) in config.Plans" :value="i" :key="i">
              {{ groups.find((g) => g.id === p.Group)?.name || '#' + p.Group }} /
              {{ p.Model || '未设置模型' }} · {{ p.Protocol }} {{ p.Enabled ? '' : '(停用)' }}
            </option>
          </select>
          <button class="btn btn-danger btn-sm" @click="removePlan">删除计划</button>
        </div>
        <div class="q-line">
          <label
            ><input
              class="q-check"
              type="checkbox"
              v-model="current.Enabled"
              @change="!current.Enabled && (current.Route = false)"
            />
            启用质量评估</label
          >
          <label><input class="q-check" type="checkbox" v-model="active" />主动检测</label>
        </div>
        <div v-if="!active" class="q-note">
          仅真实流量 · 真实分占 100%。不发起定时检测或手动复测，不使用历史主动分、糖果结果或负载分。
          有有效评分就参与对比。仅靠真实流量参与调度时，同模型折算需满 5 次。
        </div>
        <details
          :key="current.Group + '/' + active"
          @toggle="($event.target as HTMLDetailsElement).open && load(current.Group)"
        >
          <summary>
            账号范围 ·
            {{
              current.Accounts?.length ? '已指定 ' + current.Accounts.length + ' 个' : '全组符合条件的账号'
            }}
          </summary>
          <p>只观察可调度且支持当前模型的账号。账号恢复可用后会自动加入观察。</p>
          <button class="btn btn-secondary" @click="current.Accounts = []">恢复全组</button>
          <div class="q-options">
            <label v-for="a in accounts[current.Group]" :key="a.id">
              <input
                class="q-check"
                type="checkbox"
                v-model="current.Accounts"
                :value="a.id"
                :disabled="!a.schedulable && !current.Accounts.includes(a.id)"
              />
              #{{ a.id }} {{ a.name }}
              <small v-if="!a.schedulable">已关闭调度</small>
            </label>
          </div>
        </details>
        <template v-if="active && current.Mix">
          <div class="q-between">
            <h3>综合评分占比</h3>
            <div class="q-line">
              <strong :class="mixTotal === 100 && current.Mix.Load < 100 ? 'good' : 'bad'"
                >合计 {{ mixTotal }}%</strong
              >
              <button class="btn btn-secondary btn-sm" @click="current.Mix = defaultMix()">
                恢复 60 / 30 / 10
              </button>
            </div>
          </div>
          <div class="q-grid">
            <label v-for="(label, key) in mixFields" :key="key">
              {{ label }} · %
              <input
                class="input"
                type="number"
                min="0"
                :max="key === 'Load' ? 99 : 100"
                v-model.number="current.Mix[key]"
              />
            </label>
          </div>
          <p>
            三项合计 100%，负载不能单独评分。真实样本不足时降低真实分占比。各来源只按有读数的指标折算评分。
          </p>
        </template>
        <h3>{{ active ? '检测项目与轮次' : '真实请求的比较条件' }}</h3>
        <PlanFields :model-value="current" :schemes="config.Schemes" />
        <div class="q-grid">
          <label
            >轮次间隔 · 分钟<input
              class="input"
              type="number"
              min="0"
              max="10080"
              v-model.number="current.Min"
          /></label>
          <label>
            持续检测时长
            <select class="input pr-9" v-model.number="current.WindowMinutes">
              <option :value="5">5 分钟</option>
              <option :value="30">30 分钟</option>
              <option :value="360">6 小时</option>
              <option :value="1440">24 小时</option>
            </select>
          </label>
        </div>
        <p>
          每轮持续采集，结束后等待设定的间隔再开始下一轮。间隔为 0 时连续检测。实时分约每 30
          秒更新一次。开启调度后，上一轮的汇总分用于下一轮选号。
        </p>
        <template v-if="active">
          <div class="q-between">
            <h3>主动复测频率</h3>
            <label
              ><input class="q-check" type="checkbox" v-model="current.Adaptive" />连续高分自动延长间隔</label
            >
          </div>
          <div class="q-grid">
            <label
              >间隔上限 · 分钟<input class="input" type="number" min="1" v-model.number="current.Max"
            /></label>
            <label
              >高分线<input class="input" type="number" min="0" max="100" v-model.number="current.High"
            /></label>
            <label
              >连续高分次数<input class="input" type="number" min="1" v-model.number="current.Streak"
            /></label>
            <label
              >延长倍数<input class="input" type="number" min="2" max="10" v-model.number="current.Factor"
            /></label>
            <label
              >降智后复检 · 分钟<input class="input" type="number" min="1" v-model.number="current.Recovery"
            /></label>
          </div>
          <p>
            每次主动对话结束后，轮内下次同步可再次检测。实际次数受对话时长、并发和预算限制。间隔大于 0
            且开启自适应时， 真实流量充足且表现优秀可延长间隔。近期样本不足或出现异常时恢复基础间隔。并发达到
            90% 或有排队时推迟 1 分钟再检查，糖果答错后按复检间隔执行。
          </p>
          <h3>新账号重点监测</h3>
          <div class="q-grid">
            <label
              >复测间隔 · 分钟<input
                class="input"
                type="number"
                min="1"
                max="1440"
                v-model.number="current.TrialMinutes"
            /></label>
            <label
              >连续通过几次转正<input
                class="input"
                type="number"
                min="1"
                max="100"
                v-model.number="current.TrialPasses"
            /></label>
          </div>
          <p>
            入组和转正复测均包含 3 次 Dubias 请求，不受常规检测开关影响。未通过会重新计数，转正后按常规计划检测。入组和复测共用每日预算。
          </p>
          <h3>检测预算</h3>
          <div class="q-grid">
            <label>
              每日调用上限
              <input class="input" type="number" min="1" v-model.number="current.DailyLimit" />
            </label>
            <label>
              每日预算 · $，0 不限
              <input class="input" type="number" step="0.1" min="0" v-model.number="current.Budget" />
            </label>
          </div>
          <p v-if="estimate">
            每个账号单次预留 {{ estimate.calls }} 次调用，轮间共等待 {{ estimate.wait }} 秒。
            <template v-if="estimate.cost != null">预计预留 ${{ estimate.cost.toFixed(4) }}。</template>
            <b class="bad" v-if="estimate.calls > current.DailyLimit">每日调用上限不足以完成一次检测。</b>
            <b
              class="bad"
              v-if="current.Budget > 0 && estimate.cost != null && estimate.cost > current.Budget"
              >每日预算不足以完成一次检测。</b
            >
          </p>
          <p v-else class="bad">对话轮次应为正整数。</p>
        </template>
      </template>
    </section>
    <section class="card q-stack p-4 sm:p-6" v-if="section === 'schedule'">
      <div class="q-between">
        <h2>调度策略</h2>
        <label
          ><input
            class="q-check"
            type="checkbox"
            :checked="!config.PauseRouting"
            @change="config.PauseRouting = !($event.target as HTMLInputElement).checked"
          />允许质量分参与调度</label
        >
      </div>
      <p>
        总开关和计划开关都开启时，质量分只调整原有调度分。按可信度缩小调整幅度，50
        分不调整，最大加减幅度为强度的一半。观察中不加减分，明确异常不加分。质量分不会移除候选账号。
      </p>
      <template v-if="current">
        <div class="q-grid">
          <label
            >分组
            <select class="input pr-9" v-model="scheduleGroup" aria-label="调度分组">
              <option v-for="id in groupIds" :value="id" :key="id">
                {{ groups.find((g) => g.id === id)?.name || '#' + id }}
              </option>
            </select>
          </label>
          <label
            >分组计划
            <select class="input pr-9" v-model="index" aria-label="调度分组计划">
              <option v-for="{ p, i } in groupPlans" :value="i" :key="i">
                {{ p.Model || '未设置模型' }} · {{ p.Protocol }}
              </option>
            </select>
          </label>
        </div>
        <div class="q-line">
          <label
            ><input class="q-check" type="checkbox" v-model="current.Route" :disabled="!current.Enabled" />
            本计划参与调度</label
          >
        </div>
        <p v-if="!current.Enabled" class="q-note">
          此计划未启用质量评估。<button class="btn btn-secondary" @click="emit('detect')">
            前往检测策略
          </button>
        </p>
        <div class="q-grid">
          <label
            >评分方案<select class="input pr-9" v-model="current.Scheme">
              <option v-for="s in config.Schemes" :key="s.Name">{{ s.Name }}</option>
            </select></label
          >
          <label
            >调度加权强度 · 0–20<input
              class="input"
              type="number"
              min="0"
              max="20"
              v-model.number="current.Boost"
          /></label>
        </div>
        <div class="q-stack">
          <label
            ><input class="q-check" type="checkbox" v-model="shared" aria-label="本组共用策略" /> 本组
            {{ groupPlans.length }} 个计划共用介入条件</label
          >
          <small>{{
            shared
              ? '只影响本组参与调度的计划。取消共用后恢复各计划原有条件。'
              : '当前只设置所选计划。勾选后，以当前条件创建本组策略。'
          }}</small>
        </div>
        <RoutingThresholds
          v-model="routing"
          :shared="shared"
          :plan="current"
          :state="state"
          :paused="config.PauseRouting"
        />
      </template>
      <div v-else class="q-empty">
        <button class="btn btn-secondary" @click="emit('detect')">前往检测策略添加分组计划</button>
      </div>
      <h3>真实流量如何参与评分</h3>
      <p>
        在检测策略中按计划设置综合评分占比。按同一账号的流式请求统计，客户端取消、平台限制和原因不明均不扣分。仅开启参与调度后，综合分才会影响选路。
      </p>
      <p>
        只统计当前分组、账号、模型和接口的请求。关闭账号调度后，下次同步会移出评估队列并停止进行中的检测。重新启用后按计划恢复。
      </p>
    </section>
    <section class="card q-stack p-4 sm:p-6" v-if="section === 'score'">
      <div class="q-between">
        <h2>评分方案</h2>
        <strong :class="Math.abs(sum - 100) < 0.001 ? 'good' : 'bad'">合计 {{ sum.toFixed(2) }}%</strong>
      </div>
      <div class="q-line">
        <select class="input pr-9" v-model="editing" aria-label="修改评分方案">
          <option v-for="(s, i) in config.Schemes" :key="s.Name" :value="i">{{ s.Name }}</option>
        </select>
        <button class="btn btn-secondary" v-if="current" @click="current.Scheme = scheme.Name">
          应用到当前计划 #{{ current.Group }} · {{ current.Model }} / {{ current.Protocol }}</button
        ><input class="input" placeholder="新方案名称" v-model.trim="newName" />
        <button
          class="btn btn-secondary"
          :disabled="!newName || config.Schemes.some((s) => s.Name === newName)"
          @click="duplicate"
        >
          复制为新方案
        </button>
        <button
          class="btn btn-secondary"
          v-if="state.Defaults.Schemes.some((s) => s.Name === scheme.Name)"
          @click="restore"
        >
          恢复预置权重和阈值</button
        ><button class="btn btn-secondary" @click="normalized(scheme)">按比例调整至 100%</button>
      </div>
      <p>
        缺少数据的指标不计分。例如首字占 40%、缓存占 60%，只测到首字且满分时，评分为 100，覆盖率为
        40%，继续观察。 整轮无有效样本时暂不评分。停用项不参与评分或提醒，糖果测试和 Dubias 指纹按计划设置执行。
      </p>
      <p>
        波动越小得分越高。首字和速度波动至少测 2 轮，缓存和历史复用率波动至少测 3
        轮。波动取最高值减最低值，百分比之间的差值用百分点表示。单项最低分只对实测值生效。
      </p>
      <p>
        主动检测和真实流量分别按适用项的权重折算为 100
        分，再按计划合并。真实流量的波动、平均和最低历史复用率只看本组同模型同接口。
      </p>
      <div class="table-container">
        <table class="table whitespace-nowrap">
          <thead>
            <tr>
              <th>指标</th>
              <th>停用</th>
              <th>权重 %</th>
              <th>满分值</th>
              <th>零分值</th>
              <th>单项最低分 · 0 关闭</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(label, k) in metrics" :key="k">
              <td>
                {{ label }}
                <small v-if="k === 'cache'">读缓存量占本轮输入的比例</small>
                <small v-else-if="k === 'reuse'">读缓存量占上轮输入的比例，最高 100%</small>
                <small v-else-if="k === 'success'">报错率 = 100% − 成功率</small>
                <small v-else-if="k === 'dubias'">仅统计有明确判断的主动检测，匹配率与候选概率分开计算</small>
                <small v-else-if="activeOnly.has(k)"
                  >仅主动检测</small
                >
                <small v-if="k.endsWith('Spread')">越小越好</small>
              </td>
              <td>
                <input
                  class="q-check"
                  type="checkbox"
                  v-model="scheme.Disabled"
                  :value="k"
                  :aria-label="'停用' + label"
                />
              </td>
              <td>
                <input
                  class="input"
                  type="number"
                  min="0"
                  max="100"
                  step="any"
                  :aria-label="label + '权重'"
                  v-model.number="scheme.Weights[k]"
                  :disabled="scheme.Disabled.includes(k)"
                />
              </td>
              <td><input class="input" type="number" step="any" v-model.number="scheme.Bounds[k][0]" /></td>
              <td><input class="input" type="number" step="any" v-model.number="scheme.Bounds[k][1]" /></td>
              <td>
                <input class="input" type="number" min="0" max="100" v-model.number="scheme.Gates[k]" />
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>
