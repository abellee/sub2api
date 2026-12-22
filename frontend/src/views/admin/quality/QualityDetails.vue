<script setup lang="ts">
import { date, metrics, score, type Row } from '@/api/admin/quality'
import { fmt, confidence } from './analysis'
import HistoryItem from './HistoryItem.vue'
import Attribution from './Attribution.vue'
import VariationDetails from './VariationDetails.vue'
defineProps<{ row: Row; group: string }>()
function reading(key: string, value?: number) {
  return value == null ? '—' : fmt(key === 'success' ? 100 - value : value, '', 2)
}
</script>
<template>
  <div class="q-stack">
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
    <Attribution :live="row.Real" />
    <div class="table-container">
      <table class="table whitespace-nowrap">
        <thead>
          <tr>
            <th>指标</th>
            <th>真实请求</th>
            <th>真实分 {{ row.RealKnown ? fmt(row.RealScore) : '—' }}</th>
            <template v-if="!row.PassiveOnly"
              ><th>主动检测</th>
              <th>主动分 {{ row.ActiveKnown ? fmt(row.Active) : '—' }}</th></template
            >
          </tr>
        </thead>
        <tbody>
          <tr v-for="(label, k) in metrics" :key="k" :class="{ bad: row.Reason === k }">
            <td>{{ k === 'success' ? '报错率 · %' : label }}</td>
            <td>{{ reading(k, row.Evidence?.Metrics?.[k]) }}</td>
            <td>{{ fmt(row.Evidence?.Parts?.[k]) }}</td>
            <template v-if="!row.PassiveOnly">
              <td>{{ reading(k, row.ActiveMetrics?.[k]) }}</td>
              <td>{{ fmt(row.Parts?.[k]) }}</td>
            </template>
          </tr>
        </tbody>
      </table>
    </div>
    <small
      >—
      表示没有数据或未计分。报错率只计算上游失败，缓存持久性取末轮等待后的历史沿用率。没有读数的指标不计分，实测为零会正常计分。覆盖率按已测指标权重计算，可信度还考虑样本量和来源占比。</small
    >
    <VariationDetails v-if="row.Real.Variation" :values="row.Real.Variation" />
    <HistoryItem v-if="row.Last" :item="row.Last" :group="group" />
  </div>
</template>
