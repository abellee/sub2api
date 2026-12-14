<script setup lang="ts">
import type { checkRewards, EmberRewards } from './rewards'

const rewards = defineModel<EmberRewards>({ required: true })
const props = defineProps<{ summary: ReturnType<typeof checkRewards> }>()
function addRange() {
  const min = (Math.round(Math.max(0, ...rewards.value.ranges.map(r => r.max)) * 100) + 1) / 100
  rewards.value.ranges.push({ min, max: min, probability: Math.max(0, props.summary.empty) })
}
</script>

<template>
  <fieldset class="space-y-4 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
    <legend class="px-1 text-sm font-medium">余额奖励</legend>
    <div class="flex flex-wrap items-center gap-x-4 gap-y-2">
      <label class="w-full sm:w-48"><span class="input-label">本期发放上限（$）</span>
        <input v-model.number="rewards.budget" class="input" type="number" min="0.01" step="0.01" required />
      </label>
      <p class="flex-1 text-xs leading-5 text-gray-500 dark:text-gray-400">本期所有用户共用，下一期重新计算。<br />剩余额度不足所中档位的最低金额时，该次为空箱。</p>
    </div>
    <div class="space-y-2">
      <div class="range-row text-xs text-gray-500 dark:text-gray-400">
        <span>最低金额（$）</span><span>最高金额（$）</span><span>概率（%）</span>
      </div>
      <div v-for="(range, i) in rewards.ranges" :key="i" class="range-row">
        <input v-model.number="range.min" class="input" type="number" :aria-label="`第${i+1}档最低金额`" min="0.01" step="0.01" required />
        <input v-model.number="range.max" class="input" type="number" :aria-label="`第${i+1}档最高金额`" min="0.01" step="0.01" required />
        <input v-model.number="range.probability" class="input" type="number" :aria-label="`第${i+1}档概率`" min="0.0001" max="100" step="0.0001" required />
        <button type="button" class="text-sm text-red-600 disabled:opacity-40" :aria-label="`删除第${i+1}档`"
          :disabled="rewards.ranges.length === 1" @click="rewards.ranges.splice(i, 1)">删除</button>
      </div>
    </div>
    <div class="flex flex-wrap items-center justify-between gap-2">
      <button type="button" class="btn btn-sm btn-secondary" @click="addRange">添加区间</button>
      <span class="text-sm tabular-nums" aria-live="polite">中奖 {{ summary.chance }}%<span v-if="summary.empty >= 0" class="ml-3 text-gray-500">空箱 {{ summary.empty }}%</span></span>
    </div>
    <p v-if="summary.error" role="alert" class="text-sm text-red-600">{{ summary.error }}</p>
    <p class="text-xs leading-5 text-gray-500 dark:text-gray-400">每次最多中一档，在区间内按分等概率抽取。最低和最高金额相同即为固定奖励，未分配的概率为空箱。</p>
  </fieldset>
</template>

<style scoped>
.range-row { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)) 2.5rem; align-items: center; gap: .625rem; }
@media (max-width: 540px) {
  .range-row { grid-template-columns: repeat(3, minmax(0, 1fr)) 2rem; gap: .375rem; }
  .range-row .input { min-width: 0; padding-inline: .375rem; }
}
</style>
