<script setup lang="ts">
import { computed } from 'vue'
import { useTimestamp } from '@vueuse/core'
import type { Row } from '@/api/admin/quality'
import { minSameModel } from './analysis'
import { timeOfDay, type Detection } from './detection'

const props = defineProps<{ row: Row; status: Detection }>()
const timestamp = useTimestamp({ interval: 1000 })
const now = computed(() => Math.floor(timestamp.value / 1000))
const collecting = computed(() => props.status.phase === 'collecting')
const remaining = computed(() => {
  const seconds = Math.max(0, (collecting.value ? props.status.end : props.status.start) - now.value)
  const parts = [Math.floor(seconds / 60) % 60, seconds % 60]
  if (seconds >= 3600) parts.unshift(Math.floor(seconds / 3600))
  return parts.map((n) => String(n).padStart(2, '0')).join(':')
})
const sameModel = computed(() => props.row.Evidence?.SameModel ?? 0)
</script>

<template>
  <div class="q-note space-y-2" :class="{ warn: status.phase === 'late' }">
    <div class="q-between">
      <div class="q-line">
        <strong class="inline-flex items-center gap-2" :class="{ good: collecting }">
          <span class="h-2 w-2 rounded-full bg-current"></span>{{ status.label }}
        </strong>
        <span v-if="collecting">{{ timeOfDay(status.start) }} – {{ timeOfDay(status.end) }}</span>
        <span v-else-if="status.phase === 'waiting'">下轮 {{ timeOfDay(status.start) }} 开始</span>
        <span v-if="status.probing" class="good">主动对话中</span>
        <span v-else-if="!row.PassiveOnly && row.Notice" class="bad">主动检测 · {{ row.Notice }}</span>
      </div>
      <b v-if="collecting">本轮剩余 {{ remaining }}</b>
      <b v-else-if="status.phase === 'waiting'">距下轮 {{ remaining }}</b>
    </div>
    <progress
      v-if="collecting"
      aria-label="本轮检测进度"
      class="block h-1.5 w-full overflow-hidden rounded-full accent-primary-600"
      :max="status.end - status.start"
      :value="now - status.start"
    />
    <div v-if="status.asOf && status.start" class="q-line text-xs leading-5">
      <span v-if="status.previous">上轮结果</span>
      <span>统计至 {{ timeOfDay(status.asOf) }}</span>
      <span>本组有效请求 {{ row.Real.N + row.Real.Failures }} 次</span>
      <span v-if="!row.PassiveOnly">主动样本 {{ row.ActiveSamples }} 次</span>
      <span>同模型折算 {{ Number(sameModel.toFixed(2)) }} 次</span>
      <span v-if="row.PassiveOnly && !row.Known && sameModel < minSameModel">
        满 {{ minSameModel }} 次才计算综合分
      </span>
    </div>
    <small v-if="collecting && (status.previous || !row.Evidence?.Effective)">
      等待本轮有效流量，约每 30 秒更新一次。
    </small>
  </div>
</template>
