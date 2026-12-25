<script setup lang="ts">
import { computed, ref } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { date, type LossReport, type MonitorRow } from '@/api/admin/quality'

const props = defineProps<{ group: string; minutes: number; rows: MonitorRow[]; report?: LossReport }>()
const opened = ref(false)
const losses = computed(() => {
  const members = new Map(props.rows.flatMap(r => r.Members.map(a => [a.ID, a.Name] as const)))
  return (props.report?.Accounts ?? []).filter(a => members.has(a.Account)).map(a => ({ ...a, name: members.get(a.Account) }))
})
const total = computed(() => losses.value.reduce((sum, a) => sum + a.Difference, 0))
const amount = new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD', maximumFractionDigits: 14 })
</script>

<template>
  <div class="q-line text-sm">
    <small v-if="!report">倒挂待检测</small>
    <small v-else-if="report.Failed" class="bad" role="alert">倒挂检测失败，等待重试</small>
    <template v-else>
      <button v-if="losses.length" class="rounded-lg bg-red-50 px-3 py-1.5 font-semibold text-red-700 underline underline-offset-4 dark:bg-red-950/40 dark:text-red-300"
        aria-haspopup="dialog" @click="opened = true">倒挂账号 {{ losses.length }}</button>
      <small v-else>暂无倒挂账号</small>
      <small>近 {{ minutes }} 分钟 · 截至 {{ date(report.Through) }}</small>
    </template>
    <BaseDialog v-if="opened && report" :show="opened" :title="group + ' · 倒挂账号'" width="wide" @close="opened = false">
      <div class="quality-page q-stack text-sm">
        <p v-if="report.Failed" class="bad" role="alert">倒挂检测失败，等待重试</p>
        <template v-else>
          <div class="q-between">
            <span>{{ date(report.Through - minutes * 60) }} 至 {{ date(report.Through) }}（北京时间）</span>
            <strong class="bad">{{ losses.length }} 个账号 · 合计倒挂 {{ amount.format(total) }}</strong>
          </div>
          <div class="divide-y divide-gray-200 dark:divide-dark-700">
            <div v-for="a in losses" :key="a.Account" class="grid grid-cols-2 items-center gap-3 py-3 tabular-nums sm:grid-cols-[2fr_1fr_1fr_1fr_1fr]">
              <b class="col-span-2 break-all sm:col-span-1">{{ a.name }} #{{ a.Account }}</b>
              <div><small>请求数</small>{{ a.Requests }}</div>
              <div><small>用户实收</small>{{ amount.format(a.Revenue) }}</div>
              <div><small>账号成本</small>{{ amount.format(a.Cost) }}</div>
              <div><small>倒挂金额</small><b class="bad">{{ amount.format(a.Difference) }}</b></div>
            </div>
          </div>
          <small>仅统计本组内账号总成本高于用户实收的账号，按倒挂金额从高到低排列。</small>
        </template>
      </div>
    </BaseDialog>
  </div>
</template>
