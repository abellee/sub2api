<script setup lang="ts">
import type { Variation } from '@/api/admin/quality'
import { fmt } from './analysis'
import { isCache, liveMetrics, spread, variationMetrics } from './variation'
import { computed } from 'vue'

const props = defineProps<{ values: Variation; live?: boolean }>()
const rows = computed(() => (props.live ? liveMetrics : variationMetrics).map((m) => ({
  ...m,
  range: props.values[m.key],
  suffix: isCache(m.key) ? '%' : ' ' + m.unit,
})))
</script>

<template>
  <div class="grid gap-1 text-sm tabular-nums">
    <div v-for="m in rows" :key="m.key" class="flex flex-wrap items-baseline justify-between gap-x-4">
      <span>{{ m.label }}</span>
      <span>
        <b v-if="m.range.N >= 2">{{ fmt(spread(m.range), ' ' + m.unit, m.digits) }}</b>
        <span v-else>样本不足</span>
        <small>
          {{ m.range.N }} 次<template v-if="m.range.N >= 2">
            · {{ fmt(m.range.Min, m.suffix, m.digits) }}<template v-if="m.range.MinRound">（第 {{ m.range.MinRound }} 轮）</template>
            ～ {{ fmt(m.range.Max, m.suffix, m.digits) }}<template v-if="m.range.MaxRound">（第 {{ m.range.MaxRound }} 轮）</template>
          </template>
        </small>
      </span>
    </div>
    <small class="whitespace-normal">
      波动为最高值减最低值。首字和速度看成功请求，缓存只看续轮。比较时请留意样本量。
      <template v-if="!live">有效首字可包含推理，正文开始时才计可见首字。</template>
    </small>
  </div>
</template>
