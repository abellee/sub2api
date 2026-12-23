<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { Sample } from '@/api/admin/quality'
import { scoreColor } from './analysis'
import { timeOfDay } from './detection'

const props = defineProps<{
  samples: Sample[]
  title: string
  synced?: number
  passiveOnly?: boolean
  pass?: number
}>()
const metrics = { Score: '综合分', Active: '主动分', Real: '真实分' }
const source = ref<keyof typeof metrics>('Score')
watch(
  () => props.passiveOnly,
  (passive) => {
    source.value = passive ? 'Real' : 'Score'
  },
  { immediate: true },
)

const candles = computed(() => {
  const key = source.value
  const known = { Score: 'Known', Active: 'ActiveKnown', Real: 'RealKnown' } as const
  const since = (props.synced || 0) - 3 * 3600
  const samples = props.samples.filter((s) => s.At > since && s[known[key]]).sort((a, b) => a.At - b.At)
  return samples.map((s, i) => {
    const close = s[key]
    const open = i ? samples[i - 1][key] : close
    return { at: s.At, open, close, color: scoreColor(close, props.pass) }
  })
})
const selected = ref<number>()
const readout = computed(() => candles.value.find((c) => c.at === selected.value) ?? candles.value.at(-1))
// 按实际时间排布，两个采样之间的空档保留为空白。
const sampleSeconds = 30
const slotWidth = 10
const start = computed(() => candles.value[0]?.at ?? 0)
const span = computed(() => (candles.value.at(-1)?.at ?? 0) - start.value)
const chartWidth = computed(() => 64 + (span.value / sampleSeconds) * slotWidth + 'px')
const barWidth = computed(() =>
  span.value ? 'min(32px, ' + (100 * sampleSeconds) / span.value + '%)' : '32px',
)
const x = (at: number) => (span.value ? ((at - start.value) / span.value) * 100 : 50)
const ticks = computed(() => {
  if (!span.value) return [start.value]
  const steps = Math.max(2, Math.ceil(span.value / 600))
  return Array.from({ length: steps + 1 }, (_, i) => start.value + Math.round((span.value * i) / steps))
})
</script>
<template>
  <div class="q-stack q-kline">
    <div class="q-between">
      <div class="q-line">
        <h3>实时检测 K 线</h3>
        <small v-if="passiveOnly">真实分</small>
        <select v-else v-model="source" class="input pr-9" aria-label="K 线指标">
          <option v-for="(label, key) in metrics" :key="key" :value="key">{{ label }}</option>
        </select>
        <small v-if="pass != null">合格线 {{ pass }} 分</small>
      </div>
      <div v-if="readout" class="q-line">
        <small>{{ readout.at === candles.at(-1)?.at ? '最新' : '' }} {{ timeOfDay(readout.at) }}</small>
        <strong :class="readout.color">{{ readout.close.toFixed(1) }} 分</strong>
      </div>
    </div>
    <div
      v-if="candles.length"
      class="grid grid-cols-[1.75rem_minmax(0,1fr)] pt-2 text-xs text-gray-500 dark:text-gray-400"
    >
      <div class="relative h-48">
        <span
          v-for="v in [0, 25, 50, 75, 100]"
          :key="v"
          class="absolute right-0 -translate-y-1/2"
          :style="{ top: 100 - v + '%' }"
          >{{ v }}</span
        >
      </div>
      <div
        class="overflow-x-auto overscroll-x-contain"
        dir="rtl"
        tabindex="0"
        role="region"
        aria-label="实时检测 K 线，可左右滚动查看近 3 小时"
        @pointerleave="selected = undefined"
      >
        <div dir="ltr" class="px-8" :style="{ minWidth: chartWidth }">
          <div class="relative h-48" role="img" :aria-label="title + '实时检测 K 线 · ' + metrics[source]">
            <div
              v-for="v in [0, 25, 50, 75, 100]"
              :key="v"
              class="absolute inset-x-0 border-t border-current opacity-20"
              :style="{ top: 100 - v + '%' }"
            ></div>
            <div
              v-for="c in candles"
              :key="c.at"
              class="absolute inset-y-0 flex -translate-x-1/2 justify-center hover:bg-gray-400/10"
              :class="c.color"
              :style="{ left: x(c.at) + '%', width: barWidth }"
              :title="timeOfDay(c.at) + ' · ' + c.close.toFixed(1) + ' 分'"
              @pointerenter="selected = c.at"
              @pointerdown="selected = c.at"
            >
              <span
                class="absolute w-2/3 bg-current"
                :style="{ bottom: Math.min(c.open, c.close) + '%', height: Math.abs(c.close - c.open) + '%' }"
              ></span>
              <span
                class="absolute h-0.5 w-4/5 bg-current"
                :style="{ bottom: 'clamp(0px, ' + c.close + '%, 100% - 2px)' }"
              ></span>
            </div>
          </div>
          <div class="relative mt-3 h-6">
            <span
              v-for="at in ticks"
              :key="at"
              class="absolute -translate-x-1/2 whitespace-nowrap"
              :style="{ left: x(at) + '%' }"
              >{{ timeOfDay(at) }}</span
            >
          </div>
        </div>
      </div>
    </div>
    <div v-else class="q-empty">最近 3 小时暂无{{ metrics[source] }}。</div>
  </div>
</template>
