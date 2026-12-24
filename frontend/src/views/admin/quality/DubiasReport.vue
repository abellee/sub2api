<script setup lang="ts">
import { computed } from 'vue'
import type { Result } from '@/api/admin/quality'

const props = defineProps<{ item: Result }>()
const report = computed(() => props.item.Dubias)
const probability = (p: number | null) => {
  if (p == null) return '未校准'
  if (p > 0 && p < 0.001) return '<0.1%'
  if (p > 0.999 && p < 1) return '>99.9%'
  return (p * 100).toFixed(1) + '%'
}
</script>

<template>
  <div v-if="report" class="q-note min-w-0 space-y-3 [overflow-wrap:anywhere]" aria-label="Dubias 分析结果">
    <div class="q-between">
      <span>目标模型 <b>{{ report.Expected }}</b></span>
      <strong :class="{ good: item.Data?.dubias === 100, bad: item.Data?.dubias === 0 }">
        {{ report.Status }}
      </strong>
    </div>
    <small>
      有效样本 {{ report.Used }}/3 · 发起 {{ report.Calls }} 次请求
      <template v-if="report.ExpectedRank"> · 目标模型排第 {{ report.ExpectedRank }} 位</template>
    </small>
    <small v-if="report.Retry" class="block">{{ report.Retry }}</small>
    <ul v-if="report.Samples?.length" aria-label="Dubias 样本">
      <li v-for="(s, i) in report.Samples" :key="i">
        第 {{ i + 1 }} 份 · {{ s.accepted ? '有效' : '未采用' }} · {{ s.parsed_numbers }} 个数字
        <template v-if="!s.accepted">（至少需要 {{ s.minimum_numbers }} 个）</template>
      </li>
    </ul>
    <ol v-if="report.Candidates?.length" class="space-y-1" aria-label="Dubias 候选模型">
      <li v-for="(c, i) in report.Candidates" :key="c.Model" class="q-between">
        <span>{{ i + 1 }}. {{ c.Model }}</span>
        <b>{{ probability(c.Probability) }}</b>
      </li>
    </ol>
    <small v-if="report.Candidates?.length">
      概率仅表示参考库内的相对可能性。目标模型已收录、3 个样本有效且第一名概率达到 80% 时，才按第一名判断匹配。
    </small>
    <small v-if="report.BuiltAt" class="block">指纹库版本 {{ report.BuiltAt }}</small>
  </div>
  <small v-else-if="item.Admission === 'checking'">正在检测…</small>
  <small v-else-if="item.Error || (item.Candy === 'wrong' && !item.Turns?.length)">前序检测未完成，未执行 Dubias。</small>
  <small v-else>本次记录没有 Dubias 检测结果。</small>
</template>
