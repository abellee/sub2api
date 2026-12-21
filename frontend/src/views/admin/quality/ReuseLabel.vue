<script setup lang="ts">
import type { Live } from '@/api/admin/quality'
import { fmt, reuse } from './analysis'
defineProps<{ live?: Live }>()
</script>
<template>
  <small title="同一会话本轮读缓存量除以上轮输入量，逐轮取平均。输入缩短时跳过。">
    本组历史复用 {{ fmt(reuse(live), '%', 2) }}<template v-if="live?.ReuseSamples"> · {{ live.ReuseSamples }} 次</template>
  </small>
</template>
