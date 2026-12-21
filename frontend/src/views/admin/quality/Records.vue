<script setup lang="ts">
import { computed } from 'vue'
import { date, type Result } from '@/api/admin/quality'
import HistoryItem from './HistoryItem.vue'
import Trend from './Trend.vue'
import { fmt } from './analysis'
const props = defineProps<{ items: Result[]; name: (id: number) => string }>()
const series = computed(() => props.items.slice(0, 30).reverse())
const cost = computed(() => props.items.reduce((n, r) => n + r.Cost, 0))
</script>
<template>
  <section class="card q-stack p-4 sm:p-6">
    <div class="q-between">
      <h2>主动检测 · {{ items.length }} 条</h2>
      <small
        >已知部分估算 {{ fmt(cost, ' USD', 5) }} · 费用不全 {{ items.filter((i) => i.Unpriced).length }} 次</small
      >
    </div>
    <p>这里展示最近 500 条主动检测记录，图表显示筛选后的最近 30 次。真实流量的检测进度和评分请看「质量概览」。</p>
    <div v-if="series.length" class="q-grid">
      <Trend
        v-for="(label, k) in { first: '首字中位', reuse: '历史缓存沿用率', score: '综合评分' }"
        :key="k"
        :label="label"
        :labels="series.map((r) => date(r.At))"
        :values="
          series.map((r) =>
            k === 'score'
              ? r.Known
                ? r.Score
                : undefined
              : k === 'reuse' && r.Data?.duration == null
                ? r.Data?.cache
                : r.Data?.[k],
          )
        "
        :unit="k === 'first' ? 'ms' : k === 'reuse' ? '%' : ''"
      />
    </div>
    <HistoryItem v-for="item in items" :key="item.ID" :item="item" :group="name(item.Group)" />
    <div v-if="!items.length" class="q-empty">暂无主动检测记录</div>
  </section>
</template>
