<script setup lang="ts">
import type { Recommendation } from '@/api/admin/quality'
import type { Detection } from './detection'

defineProps<{ usage?: Recommendation; status: Detection }>()
</script>
<template>
  <template v-if="usage">
    <b :class="{ good: usage.Action === 'use', bad: usage.Action === 'pause', 'text-amber-600': usage.Action === 'backup' }">
      {{ usage.Label }}<span v-if="usage.Priority"> · 第 {{ usage.Priority }} 位</span>
    </b>
    <small class="min-w-36">{{ status.previous ? '上轮结果 · ' : '' }}{{ usage.Basis }}</small>
  </template>
  <small v-else>{{ status.phase === 'late' ? '同步延迟，暂不推荐' : '等待同步' }}</small>
</template>
