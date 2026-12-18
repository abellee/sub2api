<script setup lang="ts">
import { computed } from 'vue'
import type { Row, Summary } from '@/api/admin/quality'
import { grouped, fmt, first, cache, delta } from './analysis'
import Attribution from './Attribution.vue'
const props = defineProps<{
  rows: Row[] | Summary[]
  previous?: Summary[]
  daily?: boolean
  name: (id: number) => string
}>()
const list = computed(() => grouped(props.rows))
const prev = computed(() => grouped(props.previous || []))
</script>
<template>
  <p>
    {{
      daily
        ? '按统一方案排名，每个账号、模型和接口组合等权。'
        : '按当前方案的综合分排名，各分组权重可能不同。'
    }}
    未评分的分组不参与排名。
  </p>
  <div v-if="list.length" class="table-container">
    <table class="table whitespace-nowrap">
      <thead>
        <tr>
          <th>排名 / 分组</th>
          <th>账号数</th>
          <th>{{ daily ? '主动 / 统一分' : '综合分' }}</th>
          <th v-if="daily">统一分较前日</th>
          <th>真实首字 / 缓存</th>
          <th>真实成功率</th>
          <th>糖果答错</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="(g, i) in list" :key="g.id">
          <td>{{ g.rank == null ? '—' : i + 1 }} · {{ name(g.id) }}</td>
          <td>{{ g.accounts.size }}</td>
          <td>
            {{ fmt(g.score) }}<template v-if="daily"> / {{ fmt(g.rank) }}</template>
          </td>
          <td v-if="daily">{{ delta(g.rank, prev.find((p) => p.id === g.id)?.rank) }}</td>
          <td>{{ fmt(first(g.real), 's') }} / {{ fmt(cache(g.real), '%') }}</td>
          <td><Attribution :live="g.real" /></td>
          <td>{{ g.wrong }}</td>
        </tr>
      </tbody>
    </table>
  </div>
  <p v-else class="q-empty">暂无可排名的分组。</p>
</template>
