<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { Sample } from '@/api/admin/quality'
const props = defineProps<{ samples: Sample[]; title: string; synced?: number; passiveOnly?: boolean }>()
const source = ref<'Score' | 'Active' | 'Real'>('Score')
watch(() => props.passiveOnly, (passive) => {
  source.value = passive ? 'Real' : 'Score'
}, { immediate: true })
const last = computed(() => props.samples.at(-1))
const start = computed(() => Math.floor((props.synced || last.value?.At || 0) / 300) * 300 - 35 * 300)
const candles = computed(() => {
  const buckets = new Map<number, Sample[]>()
  for (const sample of props.samples) {
    const known = source.value === 'Score' ? sample.Known : source.value === 'Real' ? sample.RealKnown : sample.ActiveKnown
    if (!known || sample.At < start.value) continue
    const key = Math.floor(sample.At / 300) * 300
    const list = buckets.get(key) || []
    list.push(sample)
    buckets.set(key, list)
  }
  return [...buckets.entries()]
    .sort(([a], [b]) => a - b)
    .slice(-36)
    .map(([at, values]) => {
      values.sort((a, b) => a.At - b.At)
      const scores = values.map((v) => v[source.value])
      return {
        at,
        open: scores[0],
        close: scores[scores.length - 1],
        high: Math.max(...scores),
        low: Math.min(...scores),
        count: values.length,
        excluded: values.some((v) => v.Excluded),
      }
    })
})
const left = 54, top = 18, width = 920, height = 220
const y = (value: number) => top + height * (100 - value) / 100
const step = width / 36
const x = (index: number) => left + ((candles.value[index].at - start.value) / 300 + 0.5) * step
const bodyTop = (c: { open: number; close: number }) => y(Math.max(c.open, c.close))
const bodyHeight = (c: { open: number; close: number }) => Math.max(2, Math.abs(y(c.open) - y(c.close)))
const label = (at: number) => new Date(at * 1000).toLocaleTimeString('zh-CN', { timeZone: 'Asia/Shanghai', hour: '2-digit', minute: '2-digit' })
</script>
<template>
  <div class="q-stack">
    <div class="q-between">
      <div><h3>实时检测 K 线</h3><small>{{ title }} · 每 5 分钟一根，最近 3 小时</small></div>
      <div class="q-line">
        <select v-model="source" class="input w-auto pr-9" aria-label="K 线指标">
          <option value="Score">综合分</option>
          <option value="Active">主动分</option>
          <option value="Real">真实分</option>
        </select>
        <template v-if="last">
        <span>综合 {{ last.Known ? last.Score.toFixed(1) : '—' }}</span>
        <span>主动 {{ last.ActiveKnown ? last.Active.toFixed(1) : '—' }}</span>
        <span>真实 {{ last.RealKnown ? last.Real.toFixed(1) : '—' }}</span>
        </template>
      </div>
    </div>
    <p class="text-gray-500 dark:text-gray-400">实体表示首尾分数，竖线表示最高和最低分。空白处无有效评分，悬停可查看详情。</p>
    <div v-if="candles.length" class="w-full overflow-x-auto">
      <svg viewBox="0 0 1000 290" role="img" :aria-label="title + '实时检测 K 线'" class="min-w-[640px] w-full">
        <g v-for="v in [0, 50, 100]" :key="v">
          <line :x1="left" :x2="left + width" :y1="y(v)" :y2="y(v)" stroke="currentColor" opacity=".14" />
          <text x="8" :y="y(v) + 4" fill="currentColor" opacity=".65" font-size="12">{{ v }}</text>
        </g>
        <g v-for="(c, i) in candles" :key="c.at">
          <title>{{ label(c.at) }} · 开 {{ c.open.toFixed(1) }} · 高 {{ c.high.toFixed(1) }} · 低 {{ c.low.toFixed(1) }} · 收 {{ c.close.toFixed(1) }} · {{ c.count }} 次评分{{ c.excluded ? ' · 曾触发排除' : '' }}</title>
          <rect :x="x(i) - step / 2" :y="top" :width="step" :height="height" fill="transparent" />
          <line :x1="x(i)" :x2="x(i)" :y1="y(c.high)" :y2="y(c.low)" :stroke="c.close >= c.open ? '#16a36a' : '#dc4b4b'" stroke-width="2" />
          <rect :x="x(i) - Math.max(3, step * .24)" :y="bodyTop(c)" :width="Math.max(6, step * .48)" :height="bodyHeight(c)" :fill="c.close >= c.open ? '#16a36a' : '#dc4b4b'" :opacity="c.excluded ? .55 : .9" />
        </g>
        <text v-for="i in 6" :key="i" :x="left + ((i - 1) * 6 + 0.5) * step" y="264" fill="currentColor" opacity=".7" text-anchor="middle" font-size="13">{{ label(start + (i - 1) * 1800) }}</text>
      </svg>
    </div>
    <div v-else class="q-empty">
      <template v-if="source === 'Active' && passiveOnly">当前仅采集真实流量，主动检测已关闭。</template>
      <template v-else-if="source === 'Score' && samples.some((s) => s.At >= start && s.RealKnown)">
        最近 3 小时暂无综合分。
        <button type="button" class="good underline" @click="source = 'Real'">查看真实分</button>
      </template>
      <template v-else>最近 3 小时内该指标没有有效评分。</template>
    </div>
    <div v-if="candles.length" class="q-line text-xs text-gray-500 dark:text-gray-400"><span class="good">收盘高于或等于开盘</span><span class="bad">收盘低于开盘</span></div>
  </div>
</template>
