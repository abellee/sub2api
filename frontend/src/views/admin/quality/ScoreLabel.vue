<script setup lang="ts">
import { scoreColor, type ComparisonRow } from './analysis'
defineProps<{ row: ComparisonRow }>()
</script>
<template>
  <strong
    v-if="row.Known"
    :class="row.Excluded ? 'bad' : scoreColor(row.Score, row.pass)"
    :title="row.pass == null ? undefined : '合格线 ' + row.pass + ' 分'"
  >
    {{ row.Score.toFixed(1)
    }}<span v-if="row.pass != null" class="ml-1 text-xs font-normal">{{
      row.Provisional ? '暂估' : !row.Excluded && row.Score >= row.pass ? '达标' : '未达标'
    }}</span>
  </strong>
  <small v-else>暂无评分</small>
</template>
