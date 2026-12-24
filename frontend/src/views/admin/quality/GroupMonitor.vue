<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { date, verdict, type Config, type MonitorRow, type State } from '@/api/admin/quality'
import DubiasReport from './DubiasReport.vue'

const props = defineProps<{
  config: Config
  state: State
  groups: { id: number; name: string }[]
  name: (id: number) => string
}>()
const plans = computed(() => props.config.Monitors ?? [])
const selected = ref(plans.value[0]?.Group || props.groups[0]?.id || 0)
watch(
  () => props.groups,
  (groups) => {
    if (!selected.value) selected.value = groups[0]?.id || 0
  },
)
const plan = computed(() => plans.value.find((p) => p.Group === selected.value))
const options = computed(() => {
  const groups = new Map(props.groups.map((g) => [g.id, g.name]))
  for (const p of plans.value) if (!groups.has(p.Group)) groups.set(p.Group, props.name(p.Group))
  return [...groups]
})
const enabled = computed(() =>
  props.state.Config.Monitors?.some((p) => p.Group === selected.value && p.Enabled),
)
const rows = computed(() =>
  (props.state.Monitors ?? [])
    .filter((r) => r.Group === selected.value)
    .sort((a, b) => Number(b.Paused) - Number(a.Paused) || Number(b.Demoted) - Number(a.Demoted)),
)
const count = (items: MonitorRow[]) => items.reduce((sum, r) => sum + r.Members.length, 0)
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
  })
}
function remove() {
  const config = props.config
  config.Monitors = plans.value.filter((p) => p.Group !== selected.value)
}
const time = (ms?: number) => (ms != null && ms > 0 ? (ms / 1000).toFixed(2) + ' 秒' : '—')
const label = (r: MonitorRow) =>
  r.Paused
    ? '本组已停调'
    : r.Demoted
      ? '最低优先级'
      : r.Issue
        ? '无法检测'
        : r.Running
          ? '检测中'
          : !r.Last
            ? '待检测'
            : r.LowSince
              ? '观察中'
              : r.Last.Candy === 'pass' && r.Last.Data.dubias === 100
                ? '监测通过'
                : '待复测'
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
        <button v-if="!plan" class="btn btn-primary" :disabled="!selected" @click="add">添加监测</button>
        <button v-else class="btn btn-secondary" @click="remove">移除监测</button>
      </div>
    </div>
    <div v-if="plans.length" class="q-line">
      <button
        v-for="p in plans"
        :key="p.Group"
        class="btn btn-sm max-w-full whitespace-normal break-all"
        :class="p.Group === selected ? 'btn-primary' : 'btn-secondary'"
        @click="selected = p.Group"
      >
        {{ name(p.Group) }} · {{ p.Enabled ? '开启' : '关闭' }}
      </button>
    </div>
    <div
      v-if="plan"
      class="grid min-w-0 items-end gap-3 sm:grid-cols-2 xl:grid-cols-[auto_2fr_1.4fr_1fr_1fr]"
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
        >间隔（分钟）<input
          type="number"
          class="input"
          v-model.number="plan.Minutes"
          min="1"
          max="10080"
          step="1"
      /></label>
      <label
        >最低缓存率（%）<input
          type="number"
          class="input"
          v-model.number="plan.CacheMin"
          min="0"
          max="100"
          step="0.1"
      /></label>
    </div>
    <div class="q-note space-y-1">
      <p>
        覆盖本组全部账号。同地址、同 Key 只测一个，停调和降级仅对本组生效，不改变账号的全局调度开关。每轮最多 5 次上游请求，单独产生费用。
      </p>
      <p>
        Dubias 明确不匹配或糖果题答错，立即停调，每 5
        分钟复测两项。两项通过才解除停调。无法判定时保留原状态并复测。
      </p>
      <p>
        缓存率只看本组真实续轮请求。持续低于阈值满一个间隔，降到最低优先级。达标后恢复，缺少数据时维持原优先级。首字仅供观察。
      </p>
    </div>
  </section>
  <section v-if="enabled" class="card q-stack p-4 sm:p-6">
    <div class="q-between">
      <h2>监测结果 · {{ name(selected) }}</h2>
      <small>按已保存的设置运行 · 北京时间</small>
    </div>
    <div v-if="rows.length" class="q-stats">
      <div>
        组内账号<strong>{{ count(rows) }}</strong>
      </div>
      <div>
        去重后可检测<strong>{{ rows.filter((r) => !r.Issue).length }}</strong>
      </div>
      <div>
        停调账号<strong>{{ count(rows.filter((r) => r.Paused)) }}</strong>
      </div>
      <div>
        最低优先级<strong>{{ count(rows.filter((r) => r.Demoted && !r.Paused)) }}</strong>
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
          <b :class="{ bad: r.Paused || r.Demoted }">{{ label(r) }}</b
          ><small>{{ r.Issue || r.Note }}</small>
        </div>
        <div>
          <small>上次 {{ date(r.Last?.At || 0) }}</small
          ><small>{{
            r.Issue ? '暂无下次检测' : r.Running ? '正在检测' : r.Next ? '下次 ' + date(r.Next) : '等待派发'
          }}</small>
        </div>
      </div>
      <div
        v-if="r.Last"
        class="my-3 grid grid-cols-2 gap-3 rounded-lg bg-gray-50 p-3 dark:bg-dark-800 lg:grid-cols-5"
      >
        <div>
          <small>Dubias 指纹</small
          ><b :class="{ bad: r.Last.Data.dubias === 0 }">{{
            r.Last.Dubias?.Status || (r.Running ? '检测中' : '—')
          }}</b>
        </div>
        <div>
          <small>糖果题</small><b :class="{ bad: r.Last.Candy === 'wrong' }">{{ verdict[r.Last.Candy] }}</b>
        </div>
        <div>
          <small>真实续轮缓存率</small><b>{{ r.Cache?.Samples ? r.Cache.Rate.toFixed(1) + '%' : '无数据' }}</b
          ><small v-if="r.Cache?.Samples"
            >{{ r.Cache.Samples }} 次 / {{ r.Cache.Minutes }} 分钟 · 分钟最高
            {{ r.Cache.Peak.toFixed(1) }}%</small
          >
        </div>
        <div>
          <small>真实平均首字</small><b>{{ time(r.Cache?.FirstMS) }}</b>
        </div>
        <div>
          <small>检测首字</small><b>{{ time(r.Last.Data.first) }}</b>
        </div>
      </div>
      <small v-if="r.Last?.Error" class="bad">{{ r.Last.Error }}</small>
      <small v-if="r.LowSince">持续低于 {{ r.Plan.CacheMin }}% · 从 {{ date(r.LowSince) }} 开始</small>
      <details>
        <summary>查看关联账号与指纹详情</summary>
        <div v-for="a in r.Members" :key="a.ID">
          #{{ a.ID }} {{ a.Name }} · {{ a.ID === r.Account ? '代表账号' : a.Note || '共用检测结果' }}
        </div>
        <DubiasReport v-if="r.Last?.Dubias" :item="r.Last" />
      </details>
    </article>
    <p v-if="!rows.length" class="q-empty">
      {{ state.Local ? '本地预览不执行监测。' : '暂无组内账号数据，保存后等待网关同步。' }}
    </p>
  </section>
</template>
