<script setup lang="ts">
import { ref, computed } from 'vue'
import { same, type State, type Config, type Point, type Summary } from '@/api/admin/quality'
import {
  fmt,
  first,
  cache,
  success,
  realGrade,
  standard,
  entry,
  delta,
  daysTo,
  anomalies,
  percent,
} from './analysis'
import ReuseLabel from './ReuseLabel.vue'
import Attribution from './Attribution.vue'
import Rankings from './Rankings.vue'
import Trend from './Trend.vue'
const props = defineProps<{
  state: State
  config: Config['Digest']
  groups: { id: number; name: string }[]
  name: (id: number) => string
}>()
const emit = defineEmits<{ history: [p: Point]; advice: [day: string] }>()
const settings = computed(() => props.config)
const pages = ['每日总结', '分组排名', '账号变化', '异常分析', '调度效果', '检测成本', '历史日报']
const page = ref(pages[0]),
  day = ref(''),
  range = ref(7)
const report = computed(() => props.state.Reports.find((r) => r.Day === day.value) ?? props.state.Reports[0])
const prior = computed(
  () => report.value && props.state.Reports.find((r) => r.Day === daysTo(report.value.Day, 1)),
)
const total = computed(() => report.value?.Total)
const series = computed(() =>
  Array.from({ length: range.value }, (_, i) => {
    const label = daysTo(report.value.Day, range.value - i - 1)
    return { label, total: props.state.Reports.find((r) => r.Day === label)?.Total }
  }),
)
const lines: [string, string, (s: Summary) => number | undefined][] = [
  ['主动统一评分', '', standard],
  ['真实评分', '', realGrade],
  ['真实首字', 's', (s) => first(s.Real)],
  ['缓存读取', '%', (s) => cache(s.Real)],
  ['成功率', '%', (s) => success(s.Real)],
  ['检测成本', ' USD', (s) => (s.Unknown ? undefined : s.Cost)],
]
const changes = computed(() =>
  report.value.Entries.map((e) => {
    const old = entry(prior.value, e),
      issues = anomalies(e)
    const diff = e.Scored && old?.Scored ? e.Standard - old.Standard : undefined
    const tags: string[] = []
    if (!old) tags.push(prior.value ? '当日新增' : '无前日样本')
    if (diff != null && Math.abs(diff) >= 10) tags.push(diff > 0 ? '明显提升' : '明显下降')
    if (e.Wrong && old && !old.Wrong) tags.push('新增降智信号')
    if (old?.Last?.Excluded && e.Last?.Known && !e.Last.Excluded && !e.Last.Error) tags.push('恢复合格')
    const alerts = report.value.Advice.filter((a) => same(a, e))
    return { e, old, issues, alerts, tags }
  }),
)
const visible = computed(() =>
  changes.value.filter(
    (v) =>
      page.value !== '异常分析' ||
      v.issues.length ||
      v.alerts.some((a) => !['idle', 'recovered', 'use', 'observe'].includes(a.Action)),
  ),
)
const channels = computed({
  get: () => settings.value.Webhook.split(',').filter(Boolean),
  set: (v: string[]) => (settings.value.Webhook = v.join(',')),
})
function open(d: string) {
  day.value = d
  page.value = pages[0]
}
</script>
<template>
  <div class="q-stack">
    <div class="q-between">
      <h2>质量日报</h2>
      <select class="input pr-9" v-if="report" v-model="day" aria-label="选择日报日期">
        <option value="">最新日报</option>
        <option v-for="d in state.Reports" :key="d.Day">{{ d.Day }}</option>
      </select>
    </div>
    <div class="tabs w-fit max-w-full flex-wrap">
      <button
        class="tab"
        :class="{ 'tab-active': page === t }"
        v-for="t in pages"
        :key="t"
        :aria-pressed="page === t"
        @click="page = t"
      >
        {{ t }}
      </button>
    </div>
    <section class="card q-stack p-4 sm:p-6">
      <details>
        <summary>日报设置 · 北京时间 {{ settings.Hour }} 点汇总前一天</summary>
        <div class="q-line">
          <label>
            <input class="q-check" type="checkbox" v-model="settings.Enabled" />
            每天生成
          </label>
          <label>
            <input class="q-check" type="checkbox" v-model="settings.AI" />
            将统计与建议交给配置的 AI 总结
          </label>
        </div>
        <div class="q-grid">
          <label>
            发送小时
            <input class="input" type="number" min="0" max="23" v-model.number="settings.Hour" />
          </label>
          <label>
            保留天数
            <input class="input" type="number" min="1" max="730" v-model.number="settings.Days" />
          </label>
          <label>
            最少有效样本
            <input class="input" type="number" min="1" v-model.number="settings.Minimum" />
          </label>
          <label>
            首字提醒 · ms
            <input class="input" type="number" v-model.number="settings.SlowMS" />
          </label>
          <label>
            低缓存线 · %
            <input class="input" type="number" v-model.number="settings.LowCache" />
          </label>
          <label>
            低成功率 · %
            <input class="input" type="number" v-model.number="settings.LowSuccess" />
          </label>
          <label v-if="settings.AI">
            AI 模型
            <input class="input" v-model.trim="settings.AIModel" />
          </label>
          <div>
            <b>通知渠道 · 默认站内</b
            ><label
              v-for="(text, k) in {
                webhook: 'Webhook',
                wecom: '企业微信',
                telegram: 'Telegram',
                email: '邮件',
              }"
              :key="k"
              ><input class="q-check" type="checkbox" :value="k" v-model="channels" />{{ text }}</label
            >
          </div>
        </div>
        <p>外部渠道须在服务端配置。默认汇总所有检测分组，不含独立新账号检测。</p>
        <div class="q-options">
          <label v-for="g in groups" :key="g.id">
            <input class="q-check" type="checkbox" v-model="settings.Groups" :value="g.id" />
            {{ g.name }}
          </label>
        </div>
      </details>
    </section>

    <section class="card q-stack p-4 sm:p-6" v-if="page === '历史日报'">
      <div class="q-between">
        <h2>历史日报</h2>
        <small>已读取 {{ state.Reports.length }} 份</small>
      </div>
      <div class="table-container" v-if="state.Reports.length">
        <table class="table whitespace-nowrap">
          <thead>
            <tr>
              <th>日期</th>
              <th>统一评分</th>
              <th>检测次数</th>
              <th>成功率</th>
              <th>建议</th>
              <th>送达情况</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="d in state.Reports" :key="d.Day">
              <td>
                <button class="btn btn-secondary btn-sm" @click="open(d.Day)">{{ d.Day }}</button>
              </td>
              <td>{{ fmt(standard(d.Total)) }}</td>
              <td>{{ d.Total.Runs }}</td>
              <td>{{ fmt(success(d.Total.Real), '%') }}</td>
              <td>
                <button class="btn btn-secondary btn-sm" @click="emit('advice', d.Day)">
                  {{ d.Advice.length }} 条
                </button>
              </td>
              <td>{{ d.Delivery || '站内' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else>尚未生成日报。</p>
      <slot />
    </section>
    <section class="card q-stack p-4 sm:p-6" v-else-if="report && total">
      <div class="q-between">
        <h2>{{ page }} · {{ report.Day }}</h2>
        <button class="btn btn-secondary" @click="emit('advice', report.Day)">
          查看当日建议 · {{ report.Advice.length }}
        </button>
      </div>
      <template v-if="page === '每日总结'">
        <p v-if="report.AI">{{ report.AI }}</p>
        <div class="q-stats">
          <article
            class="card min-w-0 p-4"
            v-for="(v, k) in {
              评估账号: new Set(report.Entries.map((e) => e.Account)).size,
              真实均分: fmt(realGrade(total)),
              主动均分: fmt(total.Scored ? total.Score : undefined),

              上游失败: total.Real.Failures + ' 次',
            }"
            :key="k"
          >
            <small>{{ k }}</small
            ><strong>{{ v }}</strong>
          </article>
        </div>
        <Attribution :live="total.Real" />
        <p>
          真实分只统计当日本组同模型、同接口的请求，满 5 个有效样本后按综合均衡方案评分。主动检测糖果答错
          {{ total.Wrong }} 次。
        </p>
        <div class="q-between">
          <h3>趋势与前日对比</h3>
          <select class="input pr-9" v-model.number="range" aria-label="趋势范围">
            <option :value="7">近 7 天</option>
            <option :value="30">近 30 天</option>
          </select>
        </div>
        <div class="q-grid">
          <div v-for="[label, unit, get] in lines" :key="label">
            <Trend
              :label="label"
              :unit="unit"
              :labels="series.map((d) => d.label.slice(5))"
              :values="series.map((d) => (d.total ? get(d.total) : undefined))"
            /><small
              >较前日
              {{ delta(get(total), prior && get(prior.Total), unit === '%' ? ' 个百分点' : unit) }}</small
            >
          </div>
        </div>
        <p>
          按北京时间统计。首字为各时间段中位数按成功量加权，灰色虚线表示缺少数据。成功率仅计算成功和明确的上游失败。
        </p>
        <slot />
      </template>
      <Rankings
        v-else-if="page === '分组排名'"
        daily
        :rows="report.Entries"
        :previous="prior?.Entries"
        :name="name"
      />
      <template v-else-if="page === '检测成本'">
        <p>按采购价估算，未接入上游实际账单。缺少费用的检测共 {{ total.Unknown }} 次。</p>
        <div class="q-stats">
          <article class="card min-w-0 p-4">
            <small>已知部分估算</small><strong>{{ fmt(total.Cost, ' USD', 4) }}</strong>
          </article>
          <article class="card min-w-0 p-4">
            <small>预算使用率</small
            ><strong>{{
              fmt(
                report.Unlimited || total.Unknown ? undefined : percent(total.Cost, report.Budget || 0),
                '%',
              )
            }}</strong>
          </article>
          <article class="card min-w-0 p-4">
            <small>糖果 / 多轮请求</small
            ><strong
              >{{ total.CandyCalls ?? '—' }} /
              {{ total.CandyCalls == null ? '—' : total.Calls - total.CandyCalls }}</strong
            >
          </article>
          <article class="card min-w-0 p-4">
            <small>检测次数 / 总请求</small><strong>{{ total.Runs }} / {{ total.Calls }}</strong>
          </article>
        </div>
        <p>
          输入 {{ total.Input }} · 缓存读取 {{ total.Read }} · 输出
          {{ total.Output }} Token。预算取生成时启用计划的合计。有不限额计划或费用不全时不显示使用率。
        </p>
      </template>
      <template v-else-if="page === '调度效果'"
        ><p>按实际账号请求量观察流量分配。重试、慢请求和得分的变化只能辅助判断，无法单独证明策略效果。</p>
        <Attribution :live="total.Real" />
        <p>
          重试 {{ total.Real.Retries }} 次 · 首字超过 30 秒 {{ total.Real.Slow }} 次 · 分段 P95 加权值
          {{ fmt(total.Real.N ? total.Real.Tail / 1000 : undefined, 's') }}
        </p></template
      >
      <div v-if="!['每日总结', '分组排名'].includes(page) && visible.length" class="table-container">
        <table class="table whitespace-nowrap">
          <thead>
            <tr>
              <th>分组 / 账号 / 模型</th>
              <template v-if="page === '检测成本'"
                ><th>调用次数</th>
                <th>输入 / 缓存 / 输出</th>
                <th>估算费用</th></template
              >
              <template v-else-if="page === '异常分析'"
                ><th>异常及建议</th>
                <th>请求归因</th></template
              >
              <template v-else
                ><th>主动统一分 / 较前日</th>
                <th>真实分 / 较前日</th>
                <th>{{ page === '调度效果' ? '成功占比 / 重试 / 慢请求' : '变化' }}</th>
                <th>真实首字 / 缓存</th>
                <th>真实成功率</th></template
              >
            </tr>
          </thead>
          <tbody>
            <tr v-for="({ e, old, issues, alerts, tags }, i) in visible" :key="i">
              <td>
                <button class="btn btn-secondary btn-sm" @click="emit('history', e)">
                  {{ name(e.Group) }} · #{{ e.Account }}</button
                ><small>{{ e.Model }} · {{ e.Protocol }}</small>
              </td>
              <template v-if="page === '检测成本'"
                ><td>{{ e.Calls }}</td>
                <td>{{ e.Input }} / {{ e.Read }} / {{ e.Output }}</td>
                <td>{{ fmt(e.Cost, ' USD', 5) }} {{ e.Unknown ? '部分未知' : '' }}</td></template
              >
              <template v-else-if="page === '异常分析'"
                ><td>
                  {{ issues.join(' · ') }}<small v-for="a in alerts" :key="a.ID">{{ a.Text }}</small>
                </td>
                <td><Attribution :live="e.Real" /></td
              ></template>
              <template v-else
                ><td>{{ fmt(standard(e)) }} / {{ delta(standard(e), standard(old)) }}</td>
                <td>{{ fmt(realGrade(e)) }} / {{ delta(realGrade(e), realGrade(old)) }}</td>
                <td v-if="page === '调度效果'">
                  {{ fmt(percent(e.Real.N, total.Real.N), '%') }} / {{ e.Real.Retries }} / {{ e.Real.Slow }}
                </td>
                <td v-else>{{ tags.join(' · ') || '无明显变化' }}</td>
                <td>
                  {{ fmt(first(e.Real), 's') }} / {{ fmt(cache(e.Real), '%')
                  }}
                  <ReuseLabel :live="e.Real" />
                  <small v-if="old"
                    >前日 {{ fmt(first(old.Real), 's') }} / {{ fmt(cache(old.Real), '%') }}</small
                  >
                </td>
                <td><Attribution :live="e.Real" /></td
              ></template>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-if="!visible.length && page !== '分组排名'" class="q-empty">
        {{ report.Entries.length ? '当天没有发现异常' : '当天没有检测或真实请求样本' }}
      </p>
    </section>
    <section v-else class="card q-stack p-4 sm:p-6 q-empty">
      {{ page }} · 尚未生成日报。{{
        state.Local ? '本地预览未接入生产定时检测和流量。' : '请检查日报设置和检测计划。'
      }}
    </section>
  </div>
</template>
