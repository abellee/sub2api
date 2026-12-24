<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { date, quality, type MonitorPlan, type MonitorRow, type ErrorStats } from '@/api/admin/quality'
const props = defineProps<{ group: number; policy: MonitorPlan['Errors']; rows: MonitorRow[] }>()
const data = ref<Record<number,ErrorStats>>({})
const members = computed(() => props.rows.flatMap(r=>r.Members.map(a=>({...a,stats:data.value[a.ID]}))))
const now = ref(Math.floor(Date.now()/1000))
const failed = ref(false)
const busy = ref(false)
async function load(id?:number){
  if (busy.value || (id && !window.confirm('解除本组对账号 #'+id+' 的报错限制？派生组会同步解除这条限制，其他限制保留。'))) return
  busy.value=true
  try {
    data.value=await quality.errorStats(props.group,id)
    failed.value=false
  } catch { failed.value=true } finally { busy.value=false }
}
function progress(s:ErrorStats){
  if (s.Stage===-1) return (s.Last?'最后账号 · 单并发':'冷却中')+' · '+Math.max(0,s.Until-now.value)+' 秒'
  if (!s.Stage) return '正常'
  if (s.Stage===1) return '阶段 1 · 最低优先级 · 连续成功 '+s.Wins+'/'+props.policy.FirstSuccesses
  const step=props.policy.Steps[s.Stage-2]
  return '阶段 '+s.Stage+' · 成功 '+s.Wins+'/'+s.Samples+' · 晋级需 '+step.Samples+' 次，成功率 ≥ '+step.SuccessPercent+'%'
}
let timer:ReturnType<typeof setInterval>
onMounted(()=>{
  void load()
  timer=setInterval(()=>{
    now.value=Math.floor(Date.now()/1000)
    if (!document.hidden && now.value%5===0) void load()
  },1000)
})
onUnmounted(()=>clearInterval(timer))
</script>
<template>
  <div class="min-w-0 space-y-2">
    <h3>本组账号报错 · 近 {{ policy.WindowSeconds }} 秒</h3>
    <small v-if="failed" class="bad" role="alert">状态更新失败，稍后自动刷新。</small>
    <small v-else-if="!members.length || !Object.keys(data).length">等待网关同步报错设置</small>
    <div v-for="a in members" :key="a.ID" class="rounded-lg border border-gray-200 px-4 py-3 dark:border-dark-700">
      <div class="grid items-center gap-2 md:grid-cols-[1fr_1fr_1.5fr_auto]">
        <b class="break-all">{{a.Name}} #{{a.ID}}</b>
        <template v-if="a.stats">
          <span>{{a.stats.Total}} 次请求 · {{a.stats.Failed}} 次报错 {{ a.stats.Total ? '('+(100*a.stats.Failed/a.stats.Total).toFixed(1)+'%)' : '' }}</span>
          <span :class="{bad:a.stats.Stage!==0}">{{ progress(a.stats) }}</span>
          <button v-if="a.stats.Stage" class="btn btn-sm btn-secondary" :disabled="busy" @click="load(a.ID)">解除报错限制</button>
        </template>
        <small v-else>等待同步</small>
      </div>
      <details v-if="a.stats?.History?.length" class="mt-2">
        <summary>报错与恢复记录</summary>
        <small v-for="(line,i) in a.stats.History" :key="i">{{date(Number(line.split(' ')[0]))}} · {{line.slice(line.indexOf(' ')+1)}}</small>
      </details>
    </div>
  </div>
</template>
