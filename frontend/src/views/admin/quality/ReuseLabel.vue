<script setup lang="ts">
import { computed } from 'vue'
import type { Live, VariationKey } from '@/api/admin/quality'
import { fmt, reuse } from './analysis'
import VariationDetails from './VariationDetails.vue'
import { spread, liveMetrics } from './variation'
const props = defineProps<{ live?: Live; focus?: VariationKey }>()
const summary = computed(() => liveMetrics.filter((m) =>
  props.focus ? m.key === props.focus : m.key === 'First' || m.key === 'Reuse',
))
</script>
<template>
  <small title="同一会话本轮读缓存量除以上轮输入量，逐轮取平均。输入缩短时跳过。">
    本组历史复用 {{ fmt(reuse(live), '%', 2) }}<template v-if="live?.ReuseSamples"> · {{ live.ReuseSamples }} 次</template>
  </small>
  <details v-if="live?.Variation">
    <summary class="text-xs">
      波动
      <span v-for="m in summary" :key="m.key">
        · {{ m.label }} {{ fmt(spread(live?.Variation?.[m.key]), ' ' + m.unit, m.digits) }}
      </span>
    </summary>
    <VariationDetails :values="live.Variation" live />
  </details>
</template>
