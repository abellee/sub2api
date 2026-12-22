<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import {
  quality,
  date,
  type GroupDiagnosis,
  type DiagnosisOptions,
  type DiagnosisMetric,
} from '@/api/admin/quality'
import { extractApiErrorMessage } from '@/utils/apiError'
import { fmt } from './analysis'

const props = defineProps<{ group: number; name: string; local: boolean }>()
const key = () => 'quality.diagnosis.' + props.group
const defaults: DiagnosisOptions = { minutes: 30, cache: 70, first: 5, error: 5 }
function restored() {
  try {
    const saved = JSON.parse(localStorage.getItem(key()) || 'null')
    if (
      saved &&
      [5, 30, 360, 1440].includes(saved.minutes) &&
      ['first', 'cache', 'error'].every((k) => Number.isFinite(saved[k]))
    )
      return {
        minutes: saved.minutes,
        cache: saved.cache,
        first: saved.first,
        error: saved.error,
      } as DiagnosisOptions
  } catch {
    /* Preferences are optional. */
  }
  return { ...defaults }
}
const options = ref<DiagnosisOptions>(restored())
const report = ref<GroupDiagnosis>()
const busy = ref(false),
  failure = ref('')
let request: AbortController | undefined
function clear() {
  request?.abort()
  report.value = undefined
  busy.value = false
  failure.value = ''
}
watch(
  () => props.group,
  () => {
    clear()
    options.value = restored()
  },
)
watch(options, clear, { deep: true, flush: 'sync' })
onUnmounted(clear)
async function run() {
  clear()
  const controller = new AbortController()
  request = controller
  busy.value = true
  try {
    const response = await quality.diagnose(props.group, { ...options.value }, controller.signal)
    if (controller.signal.aborted) return
    report.value = response
    try {
      localStorage.setItem(key(), JSON.stringify(options.value))
    } catch {
      /* Browser storage may be unavailable. */
    }
  } catch (e) {
    if (!controller.signal.aborted) failure.value = extractApiErrorMessage(e, '排查失败，请稍后重试')
  } finally {
    if (!controller.signal.aborted) busy.value = false
  }
}
const metrics = computed(() => {
  const d = report.value
  return d
    ? [
        { label: '整体缓存率', key: 'Cache', unit: '%', data: d.Cache },
        { label: '平均首字', key: 'First', unit: ' 秒', data: d.First },
        { label: '报错率', key: 'Error', unit: '%', data: d.Error },
      ]
    : []
})
function breakdown(m: DiagnosisMetric) {
  return [
    { label: '账号', partner: '用户', rows: m.Accounts },
    { label: '用户', partner: '账号', rows: m.Users },
  ]
}
const number = (v: number | null, unit: string) => fmt(v ?? undefined, unit, 2)
</script>
<template>
  <p v-if="local" class="q-empty">请在主站使用分组排查。</p>
  <p v-else-if="!group" class="q-empty">请先选择要排查的分组。</p>
  <div v-else class="q-stack">
    <div class="q-between">
      <h2>{{ name }} · 分组排查</h2>
      <small
        >统计整个分组的 Responses 和 Chat Completions 请求，含没有检测计划的账号。仅在点击排查时查询。</small
      >
    </div>
    <form class="grid items-end gap-3 sm:grid-cols-2 lg:grid-cols-5" @submit.prevent="run">
      <label
        >时间范围
        <select class="input" v-model="options.minutes">
          <option :value="5">近 5 分钟</option>
          <option :value="30">近 30 分钟</option>
          <option :value="360">近 6 小时</option>
          <option :value="1440">近 24 小时</option>
        </select></label
      >
      <label
        >缓存率低于（%）<input
          required
          class="input"
          type="number"
          min="0"
          max="100"
          step="0.01"
          v-model.number="options.cache"
      /></label>
      <label
        >首字高于（秒）<input
          required
          class="input"
          type="number"
          min="0.01"
          max="3600"
          step="0.01"
          v-model.number="options.first"
      /></label>
      <label
        >报错率高于（%）<input
          required
          class="input"
          type="number"
          min="0"
          max="100"
          step="0.01"
          v-model.number="options.error"
      /></label>
      <button class="btn btn-primary" type="submit" :disabled="busy">
        {{ busy ? '正在排查…' : '开始排查' }}
      </button>
    </form>
    <p v-if="failure" role="alert" class="q-note warn">{{ failure }}</p>
    <template v-if="report">
      <small
        >截至 {{ date(report.End) }}（北京时间） ·
        相同分组在此浏览器保留上次排查条件。结论只供排查，不改变调度。</small
      >
      <article
        v-for="{ label, key: kind, unit, data } in metrics"
        :key="kind"
        class="rounded-xl border border-gray-200 p-4 dark:border-dark-700"
      >
        <div class="grid items-center gap-2 sm:grid-cols-[8rem_8rem_1fr]">
          <b>{{ label }}</b>
          <strong
            class="text-lg"
            :class="data.Breach ? 'text-amber-600' : data.Value != null ? 'good' : ''"
            >{{ number(data.Value, unit) }}</strong
          >
          <span>{{ data.Conclusion }}</span>
        </div>
        <details class="mt-3">
          <summary>查看详情</summary>
          <p v-if="kind === 'Cache'">
            按全部输入量加权，含首轮。{{ data.Samples }} 次请求，共 {{ data.Weight.toLocaleString() }} 个输入
            token。可确认续轮 {{ report.Followups }} 次，续轮缓存率
            {{ number(report.FollowCache, '%') }}，其中换过账号 {{ report.Switched }} 次。缺少会话标识
            {{ report.NoSession }} 次。续轮按同用户、密钥、模型、接口在 30 分钟内的同一会话识别。
          </p>
          <p v-else-if="kind === 'First'">
            按 {{ data.Samples }} 次有首字记录的成功流式请求计算平均值。命中缓存
            {{ report.WarmSamples }} 次，平均 {{ number(report.WarmFirst, ' 秒') }}。未命中
            {{ report.ColdSamples }} 次，平均
            {{ number(report.ColdFirst, ' 秒') }}。比较时区分输入长度和缓存是否命中。
          </p>
          <p v-else>
            {{ data.Samples }} 次请求中成功 {{ report.Success }} 次，上游报错
            {{ report.Provider }} 次，用户请求错误 {{ report.Client }} 次，平台错误
            {{ report.Platform }} 次，原因未知 {{ report.Unknown }} 次。另有
            {{ report.Canceled }} 次取消不计入报错率。{{ report.Recovered }} 次重试后成功已计入成功数。
          </p>
          <template v-if="data.Breach">
            <p>
              按超出阈值的总影响列出前 5
              项。“移除后”仅重算整组指标。账号和用户是同一批请求的两种分法，不能相加。
            </p>
            <section v-for="side in breakdown(data)" :key="side.label" class="q-stack">
              <h3>{{ side.label }}维度</h3>
              <div v-if="side.rows?.length" class="table-container">
                <table class="table whitespace-nowrap">
                  <thead>
                    <tr>
                      <th>{{ side.label }}</th>
                      <th>请求数</th>
                      <th>{{ kind === 'Cache' ? '输入量占比' : '请求占比' }}</th>
                      <th>{{ label }}</th>
                      <th>移除后</th>
                      <th>较差 / 可比{{ side.partner }}</th>
                      <th>平均差距</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr v-for="item in side.rows" :key="item.ID">
                      <td>#{{ item.ID }}</td>
                      <td>{{ item.Samples }}</td>
                      <td>{{ fmt((100 * item.Weight) / data.Weight, '%') }}</td>
                      <td>{{ number(item.Value, unit) }}</td>
                      <td>{{ number(item.Without, unit) }}</td>
                      <td>{{ item.Matched ? item.Worse + ' / ' + item.Matched : '无对照' }}</td>
                      <td>
                        {{ item.Matched ? number(item.Gap, kind === 'First' ? ' 秒' : ' 个百分点') : '—' }}
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
              <small v-else>没有可定位的超限{{ side.label }}。</small>
            </section>
            <small
              >同模型、同接口、同请求类型下，比较同一用户用不同账号、同一账号服务不同用户的表现。缓存和首字按输入长度分档，缓存另分确认续轮和其他请求。每侧至少
              3 次才比较。差距为正表示表现较差，缓存相差至少 10 个百分点、首字相差至少阈值的 20% 且不少于 0.5
              秒、报错率相差至少 5 个百分点才记为较差。至少 10 次请求、至少两个且过半对照方表现较差、平均差距达到标准且移除后整组有改善，才提示优先排查。关联不能证明责任。</small
            >
          </template>
        </details>
      </article>
    </template>
  </div>
</template>
