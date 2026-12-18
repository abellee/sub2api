<script setup lang="ts">
import { computed, ref } from 'vue'
import { copy, metrics, normalized, type Config, type State, type Plan } from '@/api/admin/quality'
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
  accounts = ref<Record<number, { id: number; name: string }[]>>({})
const config = computed(() => props.config),
  current = computed(() => config.value.Plans[index.value]),
  scheme = computed(() => config.value.Schemes[editing.value] || config.value.Schemes[0])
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
async function load(id: number) {
  try {
    const rows = []
    for (let i = 1; ; i++) {
      const page = await accountsAPI.list(i, 100, { group: String(id), lite: 'true', type: 'apikey' })
      rows.push(...page.items.filter((v) => !v.proxy_id).map(({ id, name }) => ({ id, name })))
      if (page.pages <= i || !page.items.length) break
    }
    accounts.value[id] = rows
  } catch {
    app.showError('账号列表读取失败')
  }
}
import PlanFields from './PlanFields.vue'
function removePlan() {
  config.value.Plans.splice(index.value, 1)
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
        可为同组配置多个模型或接口。新增计划沿用当前参数，默认关闭。仅检测可调度、直连的 OpenAI 兼容 API Key。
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
            启用定时检测</label
          >
        </div>
        <details
          :key="current.Group"
          @toggle="($event.target as HTMLDetailsElement).open && load(current.Group)"
        >
          <summary>
            账号范围 ·
            {{
              current.Accounts?.length ? '已指定 ' + current.Accounts.length + ' 个' : '全组符合条件的账号'
            }}
          </summary>
          <button class="btn btn-secondary" @click="current.Accounts = []">恢复全组</button>
          <div class="q-options">
            <label v-for="a in accounts[current.Group]" :key="a.id">
              <input class="q-check" type="checkbox" v-model="current.Accounts" :value="a.id" />
              #{{ a.id }} {{ a.name }}
            </label>
          </div>
        </details>
        <h3>检测项目与轮次</h3>
        <PlanFields :model-value="current" :schemes="config.Schemes" />
        <div class="q-between">
          <h3>检测间隔</h3>
          <label
            ><input class="q-check" type="checkbox" v-model="current.Adaptive" />连续高分自动延长间隔</label
          >
        </div>
        <div class="q-grid">
          <label
            >基础间隔 · 分钟<input class="input" type="number" min="1" v-model.number="current.Min"
          /></label>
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
        <p>间隔达到上限后保持不变。未达合格线或检测失败时重回基础间隔，排除后按复检间隔执行。</p>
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
        <p>费用和次数按计划分别限制。预留本次全部轮次的估算费用，余额不足时暂停派发。</p>
      </template>
    </section>
    <section class="card q-stack p-4 sm:p-6" v-if="section === 'schedule'">
      <div class="q-between"><h2>调度策略</h2></div>
      <p>
        未开启调度的计划只观察。开启后按质量加权，优先保留已有会话。糖果策略选择排除时，明确答错的账号直接跳过。
      </p>
      <label v-if="current" class="max-w-xl">
        选择分组计划
        <select class="input pr-9" v-model="index" aria-label="调度分组计划">
          <option v-for="(p, i) in config.Plans" :value="i" :key="i">
            {{ groups.find((g) => g.id === p.Group)?.name || '#' + p.Group }} /
            {{ p.Model || '未设置模型' }} · {{ p.Protocol }}
          </option>
        </select>
      </label>
      <template v-if="current">
        <div class="q-line">
          <label
            ><input class="q-check" type="checkbox" v-model="current.Route" :disabled="!current.Enabled" />
            参与账号调度</label
          >
          <label
            ><input class="q-check" type="checkbox" v-model="current.ExcludeLow" />
            排除低于合格线的账号</label
          >
        </div>
        <p v-if="!current.Enabled" class="q-note">
          此计划未启用定时检测。<button class="btn btn-secondary" @click="emit('detect')">
            前往检测策略
          </button>
        </p>
        <div class="q-grid">
          <label
            >评分方案<select class="input pr-9" v-model="current.Scheme">
              <option v-for="s in config.Schemes" :key="s.Name">{{ s.Name }}</option>
            </select></label
          ><label
            >合格线<input class="input" type="number" min="0" max="100" v-model.number="current.Pass"
          /></label>
          <label
            >调度加权强度 · 0–20<input
              class="input"
              type="number"
              min="0"
              max="20"
              v-model.number="current.Boost"
          /></label>
        </div>
      </template>
      <div v-else class="q-empty">
        <button class="btn btn-secondary" @click="emit('detect')">前往检测策略添加分组计划</button>
      </div>
      <h3>真实表现占比</h3>
      <p>主动分和真实分都有时，按成功和上游失败的总数计算。客户端、平台和未知原因不计入样本。</p>
      <div class="q-stats">
        <article
          class="card min-w-0 p-4"
          v-for="(v, k) in { '少于 5 次': '0%', '5–19 次': '20%', '20–99 次': '50%', '100 次以上': '80%' }"
          :key="k"
        >
          <small>{{ k }}</small
          ><strong>{{ v }}</strong>
        </article>
      </div>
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
        0
        权重只观察。停用项不参与评分或淘汰，糖果测试的执行与直接排除由分组独立控制。缺失项不计分，其余按比例计算。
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
              <td>{{ label }}</td>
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
                  v-model.number="scheme.Weights[k]"
                  :disabled="scheme.Disabled.includes(k)"
                />
              </td>
              <td><input class="input" type="number" v-model.number="scheme.Bounds[k][0]" /></td>
              <td><input class="input" type="number" v-model.number="scheme.Bounds[k][1]" /></td>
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
