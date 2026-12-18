<script setup lang="ts">
import type { Live } from '@/api/admin/quality'
import { fmt, success } from './analysis'
defineProps<{ live: Live }>()
</script>
<template>
  <div>
    <b>{{ fmt(success(live), '%') }}</b>
    · {{ live.N }} / {{ live.N + live.Failures }}
    <small>
      上游失败 {{ live.Failures }} · 客户端 {{ live.Client }} · 平台 {{ live.Platform }} · 未知
      {{ live.Unknown }}
    </small>
  </div>
</template>
