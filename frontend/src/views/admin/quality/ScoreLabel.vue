<script setup lang="ts">
import { computed } from 'vue'
import type { Row } from '@/api/admin/quality'
const props = defineProps<{ row: Row }>()
const status = computed(() => {
  const r = props.row
  if (r.Excluded || r.Recommendation?.Action === 'pause') return '异常'
  if (r.Provisional || r.Recommendation?.Action === 'observe') return '观察中'
  if (r.Recommendation?.Action === 'backup' || r.Evidence?.Alert || r.Score < 50) return '偏弱'
  return r.Score >= 90 && (r.Reliability ?? 0) >= 0.6 ? '优秀' : '正常'
})
</script>
<template>
  <strong
    v-if="row.Known"
    :class="
      status === '异常'
        ? 'bad'
        : status === '观察中'
          ? 'text-slate-500'
          : status === '偏弱'
            ? 'text-amber-600'
            : 'good'
    "
  >
    {{ row.Score.toFixed(1) }}<span class="ml-1 text-xs font-normal">{{ status }}</span>
  </strong>
  <small v-else>{{ row.Excluded ? '异常' : '暂无评分' }}</small>
</template>
