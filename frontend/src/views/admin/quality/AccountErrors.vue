<script setup lang="ts">
import { computed, ref } from 'vue'
import { date, type MonitorPlan, type MonitorRow, type ErrorStats } from '@/api/admin/quality'
import BaseDialog from '@/components/common/BaseDialog.vue'
import type { GroupErrors } from './useGroupErrors'

const props = defineProps<{ policy: MonitorPlan['Errors']; members: MonitorRow['Members']; stats: GroupErrors; until: (id: number) => number }>()
const emit = defineEmits<{ restore: [member: MonitorRow['Members'][number]] }>()
const opened = ref(false)
const accounts = computed(() => props.members.map(a => ({ ...a, stats: props.stats.data[a.ID] })))
const summary = computed(() => {
  let total = 0, failed = 0, limited = 0, waiting = 0
  for (const { stats } of accounts.value) {
    if (!stats) { waiting++; continue }
    total += stats.Total
    failed += stats.Failed
    if (stats.Stage) limited++
  }
  return { total, failed, limited, waiting }
})
function errors(failed: number, total: number) {
  return failed + ' 次报错' + (total ? ' (' + (100 * failed / total).toFixed(1) + '%)' : '')
}
function progress(s: ErrorStats) {
  if (s.Stage === -1) return (s.Last ? '最后账号 · 单并发' : '冷却中') + ' · ' + Math.max(0, s.Until - props.stats.now) + ' 秒'
  if (!s.Stage) return '正常'
  if (s.Stage === 1) {
    const priority = props.policy.GroupMaxPercent ? '优先试运行' : '最低优先级'
    return `阶段 1 · ${priority} · 连续成功 ${s.Wins}/${props.policy.FirstSuccesses}`
  }
  const step = props.policy.Steps[s.Stage - 2]
  return '阶段 ' + s.Stage + ' · 成功 ' + s.Wins + '/' + s.Samples + ' · 晋级需 ' + step.Samples + ' 次，成功率 ≥ ' + step.SuccessPercent + '%'
}
</script>
<template>
  <div>
    <small>账号报错 · 近 {{ policy.WindowSeconds }} 秒</small>
    <small v-if="stats.failed" class="bad">更新失败，稍后重试</small>
    <b v-else-if="summary.waiting === members.length">等待同步</b>
    <button v-if="summary.waiting < members.length" class="text-left font-bold underline decoration-dotted underline-offset-4"
      :class="{ bad: summary.failed || summary.limited }" aria-haspopup="dialog" @click="opened = true">
      {{ errors(summary.failed, summary.total) }}
    </button>
    <small v-if="summary.waiting < members.length">
      {{ summary.total }} 次请求<span v-if="summary.waiting"> · {{ summary.waiting }} 个待同步</span>
      <span v-if="summary.limited" class="bad"> · {{ summary.limited }} 个受限</span>
    </small>
    <BaseDialog v-if="opened" :show="opened" :title="'账号报错 · 近 ' + policy.WindowSeconds + ' 秒'" width="wide" @close="opened = false">
      <div class="quality-page space-y-3 text-sm">
        <small v-if="stats.failed" class="bad" role="alert">状态更新失败，稍后自动刷新。</small>
        <div v-for="a in accounts" :key="a.ID" class="rounded-lg border border-gray-200 px-4 py-3 dark:border-dark-700">
          <div class="grid items-center gap-2 md:grid-cols-[1fr_1fr_1.5fr_auto]">
            <b class="break-all">{{ a.Name }} #{{ a.ID }}</b>
            <template v-if="a.stats">
              <span>{{ a.stats.Total }} 次请求 · {{ errors(a.stats.Failed, a.stats.Total) }}</span>
              <span :class="{ bad: a.stats.Stage !== 0 }">{{ progress(a.stats) }}</span>
              <div v-if="a.stats.Stage" class="flex flex-wrap items-center gap-2">
                <span v-if="until(a.ID)">临时恢复至 {{ date(until(a.ID)) }}</span>
                <button v-else class="btn btn-sm btn-secondary" @click="opened = false; emit('restore', a)">临时恢复</button>
                <button class="btn btn-sm btn-secondary" :disabled="stats.busy" @click="stats.load(a.ID)">解除报错限制</button>
              </div>
            </template>
            <small v-else>等待同步</small>
          </div>
          <details v-if="a.stats?.History?.length" class="mt-2">
            <summary>报错与恢复记录</summary>
            <small v-for="(line, i) in a.stats.History" :key="i">{{ date(Number(line.split(' ')[0])) }} · {{ line.slice(line.indexOf(' ') + 1) }}</small>
          </details>
        </div>
      </div>
    </BaseDialog>
  </div>
</template>
