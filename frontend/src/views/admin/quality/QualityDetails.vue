<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  date,
  quality,
  score,
  type Measurements,
  type Result,
  type Row,
  type Scheme,
} from '@/api/admin/quality'
import { fmt, confidence } from './analysis'
import HistoryItem from './HistoryItem.vue'
import Attribution from './Attribution.vue'
import VariationDetails from './VariationDetails.vue'
import DubiasReport from './DubiasReport.vue'
import MetricReadings from './MetricReadings.vue'

const props = defineProps<{ row: Row; group: string; synced: number; scheme?: Scheme; recent?: Result; dubiasEnabled?: boolean }>()
const ranges = [
  [0, '评分窗口'],
  [30, '近 30 分钟'],
  [60, '近 1 小时'],
  [1440, '近 24 小时'],
] as const
const minutes = ref(0)
const report = ref<Measurements>()
const retry = ref(0)
const failed = ref(false)
watch([minutes, () => props.synced, retry], async ([range], [previous], onCleanup) => {
  if (range !== previous) report.value = undefined
  failed.value = false
  if (!range) return
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  try {
    const data = await quality.measurements(props.row, range, controller.signal)
    if (!controller.signal.aborted) report.value = data
  } catch {
    if (!controller.signal.aborted) failed.value = true
  }
})
const live = computed(() => report.value?.Real ?? props.row.Real)
const samples = computed(() => report.value?.ActiveSamples ?? props.row.ActiveSamples)
const last = computed(() => {
  if (report.value) return report.value.Last
  const { recent, row } = props
  return recent && (!row.Last || recent.At > row.Last.At) ? recent : row.Last
})
</script>
<template>
  <div class="q-stack">
    <div class="q-between">
      <h3>指标详情</h3>
      <div class="tabs flex-wrap" role="group" aria-label="统计范围">
        <button
          v-for="[n, label] in ranges"
          :key="n"
          class="tab"
          :class="{ 'tab-active': n === minutes }"
          :aria-pressed="n === minutes"
          @click="minutes = n"
        >
          {{ label }}
        </button>
      </div>
    </div>
    <div v-if="failed" class="q-note warn q-between" role="alert">
      历史统计读取失败。{{ report ? '保留上次结果。' : '' }}
      <button class="btn btn-secondary btn-sm" @click="retry++">重试</button>
    </div>
    <template v-if="!minutes || report">
      <small v-if="report"
        >{{ date(report.From) }} 至 {{ date(report.Until) }} ·
        历史统计只供查看，不改变评分和调度。下方进度和趋势仍按原时间范围显示。</small
      >
      <section class="space-y-2" aria-label="指纹检测">
        <div class="q-between">
          <h3>Dubias 指纹检测</h3>
          <small v-if="last">{{ report ? '范围内最近一次' : '最近一次' }}主动检测 · {{ date(last.At) }}</small>
        </div>
        <DubiasReport v-if="last" :item="last" />
        <small v-else>{{ report ? '所选范围内' : '' }}暂无主动检测记录。</small>
        <small v-if="row.PassiveOnly">当前仅统计真实请求。Dubias 需要单独发起主动检测，可在「即时检测 → 独立检测」中使用。</small>
        <small v-else-if="!dubiasEnabled">当前计划未启用 Dubias，可在「检测策略」中开启。</small>
        <HistoryItem v-if="last" :key="last.ID" :item="last" :group="group" checks-shown />
      </section>
      <div class="q-between">
        <h3>
          真实请求 · {{ live.N + live.Failures }} 次<span v-if="!report && row.RealKnown">
            · {{ fmt(row.RealScore) }} 分</span
          >
        </h3>
        <div>成功率 <Attribution class="inline-block align-top" :live="live" /></div>
      </div>
      <p v-if="!live.N && !live.Failures" class="q-note">
        这段时间没有有效请求，可以切换统计范围查看其他时段。
      </p>
      <MetricReadings
        v-else
        :live="live"
        :values="report ? report.Metrics : row.Evidence?.Metrics"
        :parts="row.Evidence?.Parts"
        :history="!!report"
        :scheme="scheme"
        :counted="row.RealKnown && (!row.Shares || row.Shares[0] > 0)"
        :reason="report ? undefined : row.Reason"
      />
      <small v-if="live.N">
        首字中位和长尾按各 30 秒内的中位数和 P95 加权汇总。<template v-if="!report"
          >其中
          {{
            row.Evidence?.Comparable ?? 0
          }}
          次请求符合输入长度和推理强度要求，只有可比值用于首字评分。</template
        >
        报错率只算上游失败，缓存只统计续轮。
      </small>
      <details v-if="live.Variation">
        <summary>查看真实请求波动范围</summary>
        <VariationDetails :values="live.Variation" live />
      </details>
      <template v-if="report ? samples > 0 : !row.PassiveOnly">
        <h3>
          主动检测 · {{ samples }} 次有效样本<span v-if="!report && row.ActiveKnown">
            · {{ fmt(row.Active) }} 分</span
          >
        </h3>
        <small v-if="samples">每项取有读数的检测均值。Dubias 匹配率只统计有明确判断的记录。</small>
        <MetricReadings
          v-if="samples"
          :values="report ? report.ActiveMetrics : row.ActiveMetrics"
          :parts="row.Parts"
          :scheme="scheme"
          :history="!!report"
          :reason="report ? undefined : row.Reason"
          :counted="row.ActiveKnown && (!row.Shares || row.Shares[1] > 0)"
        />
        <small v-else>评分窗口内暂无主动样本。</small>
      </template>
    </template>
    <p v-else-if="!failed" role="status">正在读取历史统计…</p>
    <div class="q-line">
      <b>{{ row.Routed ? '允许质量加权' : '未介入调度' }}</b>
      <span v-if="row.Routed">上轮调度参考分 {{ score(row.Reference) }}</span>
      <span v-if="row.RealKnown">真实样本 · {{ confidence(row) }}</span>
      <span v-if="row.Known && row.Coverage != null">指标覆盖 {{ fmt(row.Coverage * 100, '%') }}</span>
      <span v-if="row.Known && row.Reliability != null"
        >综合可信度 {{ fmt(row.Reliability * 100, '%') }}</span
      >
      <span v-if="row.Shares && row.Known"
        >真实 {{ row.Shares[0] }}% · 主动 {{ row.Shares[1] }}% · 负载 {{ row.Shares[2] }}%</span
      >
      <span v-if="row.Load"
        >并发 {{ row.Load.Current }}/{{ row.Load.Capacity }} · 排队 {{ row.Load.Waiting }} · 负载分
        {{ fmt(row.LoadScore) }}</span
      >
      <span v-if="!row.PassiveOnly && row.Next">下次检测 {{ date(row.Next) }}</span>
    </div>
    <p v-if="row.Trial">从 {{ date(row.Trial.Since) }} 开始重点监测。{{ row.Trial.Note }}</p>
  </div>
</template>
