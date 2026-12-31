<script setup lang="ts">
import type { MonitorPlan } from '@/api/admin/quality'
const policy = defineModel<MonitorPlan['Errors']>({ required: true })
defineProps<{ recovery: boolean }>()
const stopFields = [
  ['WindowSeconds','统计范围（秒）',86400], ['Consecutive','连续报错次数',10000],
  ['MinSamples','报错率最低请求数',10000], ['ErrorPercent','报错率达到（%）',100],
  ['CooldownSeconds','冷却时间（秒）',86400],
] as const
const recoveryFields = [
 ['FirstConcurrency','第一阶段并发上限',10000], ['FirstSuccesses','第一阶段连续成功次数',10000],
 ['TrialSeconds','试运行间隔（秒）',86400], ['BackoffSamples','回退最低请求数',10000], ['BackoffPercent','成功率低于此值回退（%）',100],
] as const
const stepFields = [['PriorityPercent','优先级恢复（%）'],['ConcurrencyPercent','并发恢复（%）'],['Samples','晋级请求数'],['SuccessPercent','晋级成功率（%）']] as const
</script>
<template>
  <div v-if="!recovery" class="q-stack">
    <label><input v-model="policy.Enabled" type="checkbox" class="q-check" />启用报错自动停调</label>
    <div class="grid gap-4 sm:grid-cols-2">
      <label v-for="[key,title,max] in stopFields" :key="key">{{title}}
        <input v-model.number="policy[key]" type="number" class="input" :aria-label="title" min="1" :max="max" />
      </label>
    </div>
    <label><input v-model="policy.KeepLast" type="checkbox" class="q-check" />保留最后一个可用账号，冷却时最多并发 1 个请求</label>
    <div class="q-note space-y-1">
      <p>每个账号按组统计报错。原组恢复期间，隔离组和无缓组共用原组的并发上限，试运行结果也计入原组。连续报错或报错率达到阈值<template v-if="policy.GroupMaxPercent">，且全组报错率高于 {{ policy.GroupMaxPercent }}%、账号报错率不低于组平均</template>，停止分配新请求，已发出的请求继续执行。冷却从触发时开始。</p>
      <p>统计上游 429、5xx、连接和响应异常。切换账号后分别统计。用户取消、参数错误和本站余额不足不计入。</p>
      <p>关闭最后一个账号保护后，所有账号都可能暂停。原有的限流、禁用和质量停调仍然有效。</p>
    </div>
  </div>
  <div v-else class="q-stack">
    <label><input v-model="policy.Gradual" type="checkbox" class="q-check" />报错冷却结束后，逐步恢复优先级和并发</label>
    <small v-if="!policy.Enabled">本组尚未开启报错自动停调，可先设置恢复参数。</small>
    <small v-if="!policy.Gradual">冷却结束后直接解除报错限制。</small>
    <div class="grid gap-3 sm:grid-cols-3">
      <label v-for="[key,title,max] in recoveryFields" :key="key">{{title}}
        <input v-model.number="policy[key]" type="number" class="input" :aria-label="title" min="1" :max="max" />
      </label>
    </div>
    <div v-if="policy.GroupMaxPercent" class="q-note">试运行成功后优先分配下一次真实请求，仍受并发上限约束。全组报错率不超过 {{ policy.GroupMaxPercent }}% 且本阶段连续成功 {{ policy.FirstSuccesses }} 次，可直接恢复。第一阶段报错时清零连续成功次数，影响分组时重新冷却。</div>
    <div v-else class="q-note">第一阶段优先级最低，报错一次就重新冷却。到达试运行间隔后，优先分配一次真实请求，不额外发起检测。</div>
    <fieldset v-for="(step,i) in policy.Steps" :key="i" class="grid min-w-0 grid-cols-2 gap-3 rounded-xl border border-gray-200 px-4 pb-4 pt-2 dark:border-dark-700 sm:grid-cols-4">
      <legend class="px-1 font-semibold">第 {{i+2}} 阶段</legend>
      <label v-for="[key,title] in stepFields" :key="key">{{title}}
        <input v-model.number="step[key]" type="number" class="input" :aria-label="'阶段'+(i+2)+title" min="1" :max="key==='Samples'?10000:100" />
      </label>
    </fieldset>
    <small>优先级恢复比例表示按原优先级参与调度的概率，其余请求先选正常账号。并发不低于第一阶段且不超过账号上限。每阶段按最近指定次数计算成功率，达标晋级，低于回退条件退一级。第四阶段通过后解除报错限制。</small>
  </div>
</template>
