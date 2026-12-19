<script setup lang="ts">
import { computed, ref } from 'vue'
import { quality, date, same, type State, type Advice, type Point } from '@/api/admin/quality'
import { effect, suggestions, fmt, standard, first, cache, success } from './analysis'
import { useAppStore } from '@/stores/app'
const props = defineProps<{ state: State; name: (id: number) => string; day: string }>()
const emit = defineEmits<{ refresh: []; history: [p: Point]; retest: [p: Point]; strategy: [p: Point] }>()
const app = useAppStore(),
  busy = ref(''),
  filter = ref(props.day ? 'all' : 'pending'),
  day = ref(props.day)
const options = { pending: '待处理', accepted: '已采纳', ignored: '已忽略', effect: '效果追踪', all: '全部' }
const actions = computed(() =>
  suggestions(props.state.Reports, props.state.Actions).filter((a) => !day.value || a.Day === day.value),
)
function list(k: string) {
  return actions.value.filter((a) => k === 'all' || a.Status === (k === 'effect' ? 'accepted' : k))
}
const shown = computed(() => list(filter.value).map((a) => ({ a, ...effect(props.state.Reports, a) })))
const expected: Record<string, string> = {
  slow: '缩短首字等待',
  cache: '提高缓存复用率',
  keep: '减少末轮缓存丢失',
  candy: '降低降智风险',
  source: '分散上游风险',
  fingerprint: '减少模型不一致',
  inflation: '核对额外费用',
  fail: '减少上游失败',
  provider: '减少上游中断和限流',
  idle: '提高优质账号利用率',
  traffic: '减少低分账号承载量',
  gap: '减少真实请求失败',
  decline: '定位质量下降原因',
  recovered: '恢复可用容量',
}
async function mark(a: Advice, status: string) {
  busy.value = a.ID
  try {
    await quality.post('advice', { ID: a.ID, Day: a.Day, Status: status })
    emit('refresh')
    app.showSuccess('已更新建议状态')
  } catch {
    app.showError('建议状态保存失败')
  } finally {
    busy.value = ''
  }
}
</script>
<template>
  <section class="card q-stack p-4 sm:p-6">
    <div class="q-between">
      <h2>优化建议</h2>
      <select class="input pr-9" aria-label="筛选建议日期" v-model="day">
        <option value="">所有已加载日期</option>
        <option v-for="d in state.Reports" :key="d.Day">{{ d.Day }}</option>
      </select>
    </div>
    <div class="tabs w-fit max-w-full flex-wrap">
      <button
        class="tab"
        :class="{ 'tab-active': filter === k }"
        v-for="(label, k) in options"
        :key="k"
        :aria-pressed="filter === k"
        @click="filter = k"
      >
        {{ label }} · {{ list(k).length }}
      </button>
    </div>
    <p>
      采纳只记录处理状态。调整策略需单独保存。效果追踪按同分组、账号、模型和接口，对比建议当日与采纳后最近一个有样本的完整日。
    </p>
    <article
      v-for="{ a, before, after, day: afterDay } in shown"
      :key="a.ID"
      class="card min-w-0 p-4 q-stack"
    >
      <div class="q-between">
        <b>{{ name(a.Group) }} · #{{ a.Account }} · {{ a.Model }} / {{ a.Protocol }}</b
        ><small
          >{{ a.Day }} ·
          {{ a.Status === 'accepted' ? '已采纳' : a.Status === 'ignored' ? '已忽略' : '待处理' }}
          {{ date(a.Changed) }}</small
        >
      </div>
      <div>
        {{ a.Text }}
        <p>预期效果 · {{ expected[a.Action] || '改善服务质量' }}</p>
      </div>
      <template v-if="filter === 'effect'"
        ><p v-if="!before || !after">缺少对比样本，请加载历史日报或等待下一份日报。</p>
        <div v-else class="table-container">
          <table class="table whitespace-nowrap">
            <thead>
              <tr>
                <th>日期</th>
                <th>统一分</th>
                <th>首字</th>
                <th>读缓存</th>
                <th>真实成功率</th>
                <th>有效样本</th>
                <th>估算费用</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(e, i) in [before, after]" :key="i">
                <td>{{ i ? afterDay : a.Day }}</td>
                <td>{{ fmt(standard(e)) }}</td>
                <td>{{ fmt(first(e.Real), 's') }}</td>
                <td>{{ fmt(cache(e.Real), '%') }}</td>
                <td>{{ fmt(success(e.Real), '%') }}</td>
                <td>{{ e.Real.N + e.Real.Failures }}</td>
                <td>{{ e.Unknown ? '不完整' : fmt(e.Cost, ' USD', 4) }}</td>
              </tr>
            </tbody>
          </table>
        </div></template
      >
      <div class="q-line">
        <button class="btn btn-secondary" @click="emit('history', a)">查看记录</button
        ><button
          class="btn btn-secondary"
          v-if="
            !state.Local && state.Rows.some((r) => same(r, a) && !r.Inactive && !r.PassiveOnly && !r.Running)
          "
          @click="emit('retest', a)"
        >
          立即复测</button
        ><button class="btn btn-secondary" @click="emit('strategy', a)">调整调度策略</button>
        <template v-if="a.Status === 'pending'"
          ><button class="btn btn-primary" :disabled="!!busy" @click="mark(a, 'accepted')">标记采纳</button
          ><button class="btn btn-secondary" :disabled="!!busy" @click="mark(a, 'ignored')">
            忽略
          </button></template
        ><button class="btn btn-secondary" v-else :disabled="!!busy" @click="mark(a, 'pending')">
          恢复待处理
        </button>
      </div>
    </article>
    <div class="q-empty" v-if="!shown.length">当前分类暂无建议。</div>
    <slot />
  </section>
</template>
