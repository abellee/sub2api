<script setup lang="ts">
import { computed } from 'vue'
import {
  date,
  defaultRoutingPolicy,
  type Plan,
  type RoutingPolicy,
  type RoutingRule,
  type State,
} from '@/api/admin/quality'
import { planKey } from './detection'

const props = defineProps<{ plan: Plan; state: State; paused?: boolean; shared?: boolean }>()
const policy = defineModel<RoutingPolicy>()
interface Measure {
  name: string
  unit: string
  initial: number
  lower?: boolean
  max?: number
}
const rate = (name: string, initial: number, lower = false) => ({ name, unit: '%', initial, lower, max: 100 })
const latency = (name: string, initial: number) => ({ name, unit: '秒', initial, lower: true })
const measures: Record<string, Measure> = {
  cache: rate('综合缓存率', 70),
  first: latency('首字 P50', 5),
  error: rate('报错率', 5, true),
  syncCache: rate('同步缓存率', 70),
  streamCache: rate('流式缓存率', 70),
  success: rate('成功率', 95),
  health: { name: '健康分', unit: '分', initial: 80, max: 100 },
  firstAvg: latency('平均首字', 5),
  firstP90: latency('首字 P90', 8),
  firstP95: latency('首字 P95', 10),
  duration: latency('总耗时 P50', 30),
  durationAvg: latency('平均总耗时', 30),
  durationP90: latency('总耗时 P90', 45),
  durationP95: latency('总耗时 P95', 60),
  rpm: { name: '每分钟请求数', unit: 'RPM', initial: 1 },
  tpm: { name: '每分钟 Token 数', unit: 'TPM', initial: 600 },
  tps: { name: '每秒 Token 数', unit: 'TPS', initial: 10 },
}
function rule(metric: string): RoutingRule {
  return { Metric: metric, Threshold: measures[metric].initial }
}
function toggle() {
  if (!policy.value) policy.value = { ...defaultRoutingPolicy(), Enabled: true }
  else policy.value.Enabled = !policy.value.Enabled
}
const match = computed({
  get: () => policy.value?.Match || 'priority',
  set: (value: NonNullable<RoutingPolicy['Match']>) => {
    policy.value!.Match = value
  },
})
const onPass = computed({
  get: () => !!policy.value?.InterveneOnPass,
  set: (value: boolean) => {
    policy.value!.InterveneOnPass = value
  },
})
function requireAll() {
  match.value = 'all'
  onPass.value = false
}
function anyImmediate() {
  match.value = 'any'
  onPass.value = true
  policy.value!.Passes = 1
}
const next = computed(() =>
  Object.keys(measures).find((k) => !policy.value?.Rules.some((r) => r.Metric === k)),
)
function add() {
  if (next.value) policy.value?.Rules.push(rule(next.value))
}
function move(i: number, offset: number) {
  const rules = policy.value!.Rules
  rules.splice(i + offset, 0, ...rules.splice(i, 1))
}
const saved = computed(() => props.state.Config?.Plans?.find((p) => planKey(p) === planKey(props.plan)))
const decision = computed(() => {
  const { Group, Protocol, Model } = props.plan
  return props.state.Routing?.[props.shared ? 'group/' + Group : Group + '/' + Protocol + '/' + Model]
})
const unchanged = computed(() => {
  const group = props.state.Config?.GroupRouting?.[props.plan.Group]
  return (
    !!group === !!props.shared &&
    JSON.stringify(group ?? saved.value?.Routing) === JSON.stringify(policy.value)
  )
})
const status = computed(() => {
  if (props.state.Local) return '本地预览不参与调度'
  if (props.paused || !props.plan.Route || !props.plan.Enabled || !props.plan.Boost) return '调度加权未开启'
  if (
    !saved.value?.Route ||
    !saved.value.Enabled ||
    !saved.value.Boost ||
    props.state.Config?.PauseRouting ||
    !unchanged.value
  )
    return '保存后按新条件判断'
  if (!props.state.Synced || !decision.value) return '等待渠道状态同步'
  if (Date.now() / 1000 - props.state.Synced > 180) return '同步已过期，暂不介入'
  const d = decision.value
  const metric = policy.value?.Rules[d.Priority - 1]?.Metric
  const action = d.Intervene ? '允许介入' : '不介入'
  if (d.Reason === 'unavailable') return '渠道状态未启用、不可用或数据已过期，暂不介入'
  if (d.Reason === 'empty') return '数据不足，暂不介入'
  if (d.Reason === 'pending') return action + ' · 次数未达要求，维持原状态'
  if (match.value === 'all') return action + (d.Reason === 'pass' ? ' · 全部同时达标' : ' · 有指标未达标')
  if (match.value === 'any') return action + (d.Reason === 'pass' ? ' · 至少一项达标' : ' · 全部未达标')
  return metric ? action + ' · ' + measures[metric].name + (d.Reason === 'pass' ? '达标' : '未达标') : action
})
const invalid = computed(() => {
  const p = policy.value
  if (!p?.Enabled) return ''
  if (!Number.isInteger(p.Minutes) || p.Minutes < 1 || p.Minutes > 1440) return '窗口可设置为 1～1440 分钟'
  if ([p.Passes, p.Failures].some((n) => !Number.isInteger(n) || n < 1 || n > p.Minutes))
    return '次数须为正整数，且不能超过窗口分钟数'
  if (
    p.Rules.some(
      (r) =>
        !Number.isFinite(r.Threshold) ||
        r.Threshold < 0 ||
        r.Threshold > (measures[r.Metric].max ?? Infinity),
    )
  )
    return '请填写有效的阈值，百分比和健康分不能超过 100'
  return ''
})
</script>

<template>
  <section class="q-stack rounded-xl border border-gray-200 p-4 dark:border-dark-700">
    <div class="q-between">
      <label
        ><input
          class="q-check"
          type="checkbox"
          :checked="!!policy?.Enabled"
          @change="toggle"
        />按渠道状态决定是否介入</label
      >
      <b v-if="policy?.Enabled" role="status">{{ status }}</b>
    </div>
    <p v-if="!policy?.Enabled">
      关闭时，{{ shared ? '本组参与调度的计划' : '本计划' }}按原有方式加权，不判断渠道阈值。
    </p>
    <template v-else>
      <div class="grid gap-3 sm:grid-cols-2">
        <label
          >指标判断<select class="input" v-model="match" aria-label="指标判断">
            <option value="priority">按优先级</option>
            <option value="all">同一分钟全部达标</option>
            <option value="any">同一分钟任一达标</option>
          </select></label
        >
        <label
          >达到规定次数后<select class="input" v-model="onPass" aria-label="达标后">
            <option :value="false">达标不介入，未达标允许介入</option>
            <option :value="true">达标允许介入，未达标不介入</option>
          </select></label
        >
      </div>
      <div class="q-line">
        <button class="btn btn-secondary btn-sm" type="button" @click="requireAll">全部达标才不介入</button>
        <button class="btn btn-secondary btn-sm" type="button" @click="anyImmediate">任一达标即介入</button>
      </div>
      <p>
        按本组全部模型和接口统计，每个完整分钟判断一次。
        <template v-if="match === 'priority'">从上往下，第一个达到次数要求的指标决定结果。</template>
        <template v-else-if="match === 'all'"
          >所有指标同时达标才算达标一次。有一项未达标就算未达标一次。</template
        >
        <template v-else>有一项达标就算达标一次。所有指标都未达标才算未达标一次。</template>
      </p>
      <div class="grid gap-3 sm:grid-cols-2 xl:grid-cols-5">
        <label
          >统计范围<select class="input" v-model="policy.Fixed">
            <option :value="false">滚动窗口</option>
            <option :value="true">固定时段</option>
          </select></label
        >
        <label
          >窗口（分钟）<input
            class="input"
            type="number"
            aria-label="调度判断窗口"
            min="1"
            max="1440"
            v-model.number="policy.Minutes"
        /></label>
        <label
          >计数方式<select class="input" v-model="policy.Consecutive">
            <option :value="false">窗口内累计</option>
            <option :value="true">连续达标或未达标</option>
          </select></label
        >
        <label
          >达标几次{{ onPass ? '允许介入' : '停止介入'
          }}<input
            class="input"
            type="number"
            :aria-label="onPass ? '允许介入次数' : '停止介入次数'"
            min="1"
            :max="policy.Minutes"
            v-model.number="policy.Passes"
        /></label>
        <label
          >未达标几次{{ onPass ? '停止介入' : '允许介入'
          }}<input
            class="input"
            type="number"
            :aria-label="onPass ? '停止介入次数' : '允许介入次数'"
            min="1"
            :max="policy.Minutes"
            v-model.number="policy.Failures"
        /></label>
      </div>
      <small
        >{{ policy.Fixed ? '按北京时间分段，每段重新计数。' : '统计最近一个窗口。'
        }}{{
          policy.Consecutive
            ? '只算最近连续的分钟，无法判断时中断连续计数。'
            : '无法判断时不计次数。两种次数都满足时以达标为准。'
        }}次数不足时维持原状态，尚无结论或整个窗口无法判断时不介入。</small
      >
      <p v-if="invalid" class="q-note warn" role="alert">{{ invalid }}</p>
      <div v-for="(r, i) in policy.Rules" :key="r.Metric" class="flex flex-wrap items-center gap-2">
        <b class="w-16">{{ match === 'priority' ? '优先' : '指标' }} {{ i + 1 }}</b>
        <select
          class="input min-w-36 flex-1"
          :aria-label="match === 'priority' ? '优先级 ' + (i + 1) + ' 指标' : '指标 ' + (i + 1)"
          :value="r.Metric"
          @change="policy.Rules[i] = rule(($event.target as HTMLSelectElement).value)"
        >
          <option
            v-for="(m, k) in measures"
            :key="k"
            :value="k"
            :disabled="k !== r.Metric && policy.Rules.some((s) => s.Metric === k)"
          >
            {{ m.name }}
          </option>
        </select>
        <span>{{ measures[r.Metric].lower ? '≤' : '≥' }}</span>
        <input
          class="input max-w-28"
          type="number"
          step="any"
          min="0"
          :max="measures[r.Metric].max"
          :aria-label="measures[r.Metric].name + '阈值'"
          v-model.number="r.Threshold"
        />
        <span class="w-10">{{ measures[r.Metric].unit }}</span>
        <div class="q-line">
          <template v-if="match === 'priority'">
            <button class="btn btn-secondary" type="button" :disabled="i === 0" @click="move(i, -1)">
              上移
            </button>
            <button
              class="btn btn-secondary"
              type="button"
              :disabled="i === policy.Rules.length - 1"
              @click="move(i, 1)"
            >
              下移
            </button>
          </template>
          <button
            class="btn btn-secondary"
            type="button"
            :disabled="policy.Rules.length === 1"
            @click="policy.Rules.splice(i, 1)"
          >
            移除
          </button>
        </div>
      </div>
      <div class="q-line">
        <button class="btn btn-secondary" type="button" :disabled="!next" @click="add">添加指标</button>
        <small>等于阈值算达标。停止介入只取消质量分加权，监测继续运行。</small>
      </div>
      <details v-if="decision?.Counts && decision.Counts.length && unchanged">
        <summary>查看判断详情</summary>
        <p>{{ date(decision.Start) }} 至 {{ date(decision.End) }}（北京时间）</p>
        <p v-if="decision.Combined">
          组合结果 · 达标 {{ decision.Combined.Passes }} / {{ policy.Passes }} 次，未达标
          {{ decision.Combined.Failures }} / {{ policy.Failures }} 次。下表单项次数仅供参考。
        </p>
        <div class="table-container">
          <table class="table whitespace-nowrap">
            <thead>
              <tr>
                <th>指标</th>
                <th>最近读数</th>
                <th>读数时间</th>
                <th>达标次数</th>
                <th>未达标次数</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(c, i) in decision.Counts" :key="i">
                <td>
                  {{ measures[policy.Rules[i].Metric].name
                  }}{{ decision.Priority === i + 1 ? ' · 本次依据' : '' }}
                </td>
                <td>
                  {{
                    c.Last == null
                      ? '—'
                      : Number(c.Last.toFixed(3)) + ' ' + measures[policy.Rules[i].Metric].unit
                  }}
                </td>
                <td>{{ date(c.At) }}</td>
                <td>
                  {{ c.Passes }}<template v-if="!decision.Combined"> / {{ policy.Passes }}</template>
                </td>
                <td>
                  {{ c.Failures }}<template v-if="!decision.Combined"> / {{ policy.Failures }}</template>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </details>
    </template>
  </section>
</template>
