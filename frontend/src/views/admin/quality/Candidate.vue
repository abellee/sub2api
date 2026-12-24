<script setup lang="ts">
import { computed, ref, shallowRef } from 'vue'
import { avg, fmt } from './analysis'
import { variationMetrics, isCache, spread, type Limits } from './variation'
import { probeEstimate } from './detection'
import { quality, probeMetrics, copy, type State, type Result } from '@/api/admin/quality'
import accountsAPI from '@/api/admin/accounts'
import { getDetectionModels } from '@/api/admin/iqDetection'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import PlanFields from './PlanFields.vue'
import HistoryItem from './HistoryItem.vue'
const props = defineProps<{ state: State; groups: { id: number; name: string }[] }>(),
  emit = defineEmits<{ refresh: [] }>()
const schemeNames = computed(() => props.state.Config.Schemes.map((s) => s.Name))
const initialScheme = ['新账号筛选', props.state.Plan.Scheme].find((name) => schemeNames.value.includes(name))
const app = useAppStore(),
  plan = ref({ ...copy(props.state.Plan), Scheme: initialScheme ?? schemeNames.value[0] ?? '', Dubias: true }),
  url = ref(''),
  keys = shallowRef(''),
  name = ref(''),
  minimum = ref<number | ''>(''),
  limits = ref<Limits>({}),
  pending = ref(false),
  concurrency = ref(1),
  priority = ref(1),
  rate = ref(1)
const secrets = new Map<string, string>()
interface CandidateJob {
  id: string
  url: string
  group: number
  pass: number
  minimum: number | ''
  limits: Limits
  busy: boolean
  added?: number
}
const jobs = ref<CandidateJob[]>([])
const results = computed(() =>
  jobs.value.map((job) => {
    const item = props.state.Results.find((r) => r.ID === job.id)
    return { job, item, failure: item && failedCheck(item, job) }
  }),
)
function peers(item: Result) {
  return props.state.Rows.filter(
    (r) =>
      !r.Inactive &&
      !r.PassiveOnly &&
      r.Group === item.Group &&
      r.Model === item.Model &&
      r.Protocol === item.Protocol &&
      r.Last?.Known &&
      !r.Last.Error,
  )
}
function saveReport(item: Result) {
  const url = URL.createObjectURL(new Blob([JSON.stringify(item, null, 2)], { type: 'application/json' }))
  const a = document.createElement('a')
  a.href = url
  a.download = 'quality-' + item.ID + '.json'
  a.click()
  URL.revokeObjectURL(url)
}
function failedCheck(r: Result, job: CandidateJob) {
  if (!r.Turns?.length || r.Error || r.Turns.some((t) => t.Error)) return '检测未完成'
  if (job.minimum !== '') {
    if (r.MinReuse == null || r.ReuseSamples !== r.Turns.length - 1) return '历史复用样本不全，无法确认每轮达标'
    if (r.MinReuse < job.minimum) return '最低历史复用率低于 ' + job.minimum + '%'
  }
  for (const { key, label, unit, digits } of variationMetrics) {
    const limit = job.limits[key]
    if (limit == null || limit === '') continue
    const range = r.Variation?.[key]
    const value = spread(range)
    if (value == null || range?.N !== r.Turns.length - Number(isCache(key)))
      return label + '波动样本不全，无法确认达标'
    if (value - limit > 1e-9)
      return label + '波动 ' + fmt(value, ' ' + unit, digits) + ' 超过上限 ' + limit + ' ' + unit
  }
  if (r.Excluded && probeMetrics[r.Reason]) return probeMetrics[r.Reason].split(' · ')[0] + '未通过'
  if (!r.Known || r.Excluded || r.Score < job.pass) return '未通过或结果不完整'
  return ''
}
function usePlan(i: number) {
  plan.value = { ...copy(props.state.Config.Plans[i]), PassiveOnly: false, Dubias: plan.value.Dubias }
}
function candidateEndpoint(raw: string) {
  const address = raw.replace(/^[\s\u200b\u2060]+|[\s\u200b\u2060]+$/gu, '')
  if (!/^https:\/\/[^/]/i.test(address) || /[\s\\?#\u200b\u2060]/u.test(address)) return
  try {
    const parsed = new URL(address)
    if (parsed.username || parsed.password) return
    const path = parsed.pathname.replace(/\/+$/, '').replace(/\/v1\/(?:responses|chat\/completions)$/, '/v1')
    return parsed.origin + path
  } catch {
    return
  }
}
async function start() {
  const list = [...new Set(keys.value.trim().split(/\s+/).filter(Boolean))]
  if (!name.value || !plan.value.Model) {
    app.showError('请填写账号名称和模型')
    return
  }
  const endpoint = candidateEndpoint(url.value)
  if (!endpoint) {
    app.showError('请填写完整的 HTTPS 接口地址，不要包含账号密码、空格、查询参数或 # 片段')
    return
  }
  if (!list.length || list.length > 3) {
    app.showError('请填写 1 至 3 个上游 API Key')
    return
  }
  if (!schemeNames.value.includes(plan.value.Scheme)) {
    app.showError('评分方案已失效，请重新选择评分方案')
    return
  }
  const p = copy(plan.value)
  const estimate = probeEstimate(p, list.length)
  if (!estimate) {
    app.showError('对话轮次应为正整数')
    return
  }
  const floor = minimum.value
  if (floor !== '' && (p.Rounds < 2 || floor < 0 || floor > 100)) {
    app.showError('筛选历史复用率需要至少 2 轮，最低值应为 0～100%')
    return
  }
  const caps = { ...limits.value }
  for (const { key, label } of variationMetrics) {
    const cap = caps[key]
    if (cap == null || cap === '') continue
    const rounds = isCache(key) ? 3 : 2
    if (p.Rounds < rounds || !Number.isFinite(cap) || cap < 0 || (isCache(key) && cap > 100)) {
      app.showError(
        label + '波动需要至少 ' + rounds + ' 轮，上限' + (isCache(key) ? '应为 0～100 个百分点' : '不能为负数'),
      )
      return
    }
  }
  p.Accounts = []
  p.Enabled = false
  p.Route = false
  const base = name.value
  if (
    !window.confirm(
      '将直接调用 ' +
        endpoint +
        '，合计最多 ' +
        estimate.calls +
        ' 次。' +
        (p.Dubias ? '每个账号含 3 次 Dubias 指纹请求。' : '') +
        '每个账号轮间共等待 ' +
        estimate.wait +
        ' 秒，另计上游响应时间。' +
        (estimate.cost == null
          ? '采购价未填全，可能产生费用。'
          : '按普通输入和最大输出估算共 $' + estimate.cost.toFixed(4) + '，以实际用量为准。') +
        '继续？',
    )
  )
    return
  pending.value = true
  try {
    const iq = p.Candy === 'off' ? undefined : await getDetectionModels()
    for (const [i, key] of list.entries()) {
      const id = await quality.post<string>('instant', {
        URL: endpoint,
        Key: key,
        Prompt: iq?.candy_prompt,
        Answer: iq?.candy_answer,
        Job: { Name: list.length === 1 ? base : base + '-' + (i + 1), Plan: p },
      })
      secrets.set(id, key)
      jobs.value.unshift({
        id,
        url: endpoint,
        group: p.Group,
        pass: p.Pass,
        minimum: floor,
        limits: caps,
        busy: false,
      })
      keys.value = list.slice(i + 1).join('\n')
    }
  } catch (e) {
    app.showError(extractApiErrorMessage(e, '检测启动失败'))
  } finally {
    pending.value = false
    emit('refresh')
  }
}
async function add(j: CandidateJob, r: Result) {
  if (!j.group || !secrets.has(j.id) || failedCheck(r, j)) return
  if (
    !window.confirm(
      '将 ' + r.Name + ' 导入生产账号管理，分组 #' + j.group + '，仅映射 ' + r.Model + '。确认写入？',
    )
  )
    return
  j.busy = true
  try {
    const a = await accountsAPI.create({
      name: r.Name,
      platform: 'openai',
      type: 'apikey',
      credentials: { api_key: secrets.get(j.id), base_url: j.url, model_mapping: { [r.Model]: r.Model } },
      group_ids: [j.group],
      priority: priority.value,
      concurrency: concurrency.value,
      rate_multiplier: rate.value,
    })
    j.added = a.id
    secrets.delete(j.id)
    app.showSuccess('已加入账号管理')
  } catch (e) {
    app.showError(extractApiErrorMessage(e, '导入失败，请核对账号列表'))
  } finally {
    j.busy = false
  }
}
function clear() {
  secrets.clear()
  jobs.value = []
  keys.value = ''
}
</script>
<template>
  <div class="q-stack">
    <section class="card q-stack p-4 sm:p-6">
      <div class="q-between">
        <h2>独立检测 · 单个或批量</h2>
        <button class="btn btn-secondary" :disabled="pending" @click="clear">清空本页密钥</button>
      </div>
      <p>
        每行一个密钥，最多三个。独立检测的结果不参与现有账号排名和使用建议。密钥只用于本次检测和手动导入，离开页面后无法从记录恢复。请勿填写生产用户的调用密钥。
      </p>
      <div class="q-grid">
        <label>
          账号名称
          <input class="input" v-model.trim="name" placeholder="供应商 / 线路" />
        </label>
        <label>
          接口地址
          <input class="input" type="url" placeholder="https://api.example.com/v1" v-model.trim="url" />
          <small>支持 HTTPS 域名或以 /v1 结尾的地址，按所选接口补全路径。</small>
        </label>
        <label>
          参考计划
          <select
            class="input pr-9"
            :value="-1"
            @change="usePlan(Number(($event.target as HTMLSelectElement).value))"
          >
            <option :value="-1" disabled>载入已保存参数</option>
            <option v-for="(p, i) in state.Config.Plans" :key="i" :value="i">
              #{{ p.Group }} / {{ p.Model }} / {{ p.Protocol }}
            </option>
          </select>
        </label>
        <label>
          目标分组
          <select class="input pr-9" v-model="plan.Group">
            <option :value="0">独立检测</option>
            <option v-for="g in groups" :key="g.id" :value="g.id">{{ g.name }}</option>
          </select>
        </label>
      </div>
      <label>
        上游 API Key
        <textarea
          class="input"
          autocomplete="off"
          spellcheck="false"
          rows="3"
          :disabled="pending"
          v-model="keys"
          placeholder="每行一个，上限 3 个"
        />
      </label>
      <PlanFields v-model="plan" :schemes="state.Config.Schemes" />
      <div class="q-note q-stack">
        <div>
          <b>接入前筛选 · 选填</b>
          <p>
            波动取最高值减最低值。首字和速度至少测 2 轮，缓存跳过首轮，至少测 3
            轮。历史复用率用本轮读缓存量除以上轮输入量。
          </p>
          <small
            >例如复用率从 98% 降到 90%，波动为 8
            个百分点。波动按评分方案计分。填写上限后，该项还须样本完整且达标才能导入。</small
          >
        </div>
        <div class="q-grid">
          <label>
            每轮最低历史复用率 · %
            <input
              v-model.number="minimum"
              class="input"
              type="number"
              min="0"
              max="100"
              step="any"
              placeholder="选填，例如 90"
            />
          </label>
          <label v-for="m in variationMetrics" :key="m.key">
            {{ m.label }}波动上限 · {{ m.unit }}
            <input
              v-model.number="limits[m.key]"
              class="input"
              type="number"
              min="0"
              step="any"
              :max="isCache(m.key) ? 100 : undefined"
              :aria-label="m.label + '波动上限'"
              placeholder="不限"
            />
          </label>
        </div>
      </div>
      <div class="q-between">
        <p>开启 Dubias 后，可在检测记录中查看模型排名和参考概率。</p>
        <button class="btn btn-primary" :disabled="pending" @click="start">
          {{ pending ? '提交中…' : '开始检测' }}
        </button>
      </div>
    </section>
    <section class="card q-stack p-4 sm:p-6" v-if="jobs.length">
      <h2>本次检测</h2>
      <div class="q-grid">
        <label>
          导入并发
          <input class="input" type="number" min="1" v-model.number="concurrency" />
        </label>
        <label>
          优先级
          <input class="input" type="number" min="1" v-model.number="priority" />
        </label>
        <label>
          计费倍率
          <input class="input" type="number" min="0" step="0.01" v-model.number="rate" />
        </label>
      </div>
      <article class="card min-w-0 p-4" v-for="{ item, job, failure } in results" :key="job.id">
        <template v-if="item">
          <HistoryItem :item="item" :group="job.url" />
          <details>
            <summary>查看同组对比与报告</summary>
            <div class="q-between">
              <h3>分组对比 · {{ peers(item).length }} 个参考账号</h3>
              <button class="btn btn-secondary" @click="saveReport(item)">保存检测报告</button>
            </div>
            <p v-if="!peers(item).length">同组同模型、同接口暂无有效检测样本。</p>
            <div class="table-container">
              <table class="table whitespace-nowrap">
                <thead>
                  <tr>
                    <th>指标</th>
                    <th>新账号</th>
                    <th>单项得分</th>
                    <th>参考账号最近一次均值</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="(label, k) in probeMetrics" :key="k">
                    <td>{{ label }}</td>
                    <td>{{ fmt(item.Data?.[k], '', 2) }}</td>
                    <td>
                      <span v-if="item.Known && item.Parts?.[k] != null" :class="{ bad: item.Reason === k }">
                        {{ item.Data?.[k] == null ? '无数据，按 ' : '' }}{{ fmt(item.Parts[k], ' 分') }}
                      </span>
                      <span v-else>—</span>
                    </td>
                    <td>{{ fmt(avg(peers(item).map((r) => r.Last?.Data?.[k])), '', 2) }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <p>Dubias 只对参考库中的模型排序，结果供核对。</p>
          </details>
          <div class="q-line">
            <span v-if="job.minimum !== ''">每轮历史复用率要求 ≥ {{ job.minimum }}%</span>
            <template v-for="m in variationMetrics" :key="m.key">
              <span v-if="job.limits[m.key] != null && job.limits[m.key] !== ''">
                {{ m.label }}波动 ≤ {{ job.limits[m.key] }} {{ m.unit }}
              </span>
            </template>
            <strong v-if="job.added" class="good">已导入 #{{ job.added }}</strong>
            <template v-else-if="!failure">
              <b class="good">通过</b>
              <select class="input pr-9" v-model="job.group">
                <option :value="0">选择导入分组</option>
                <option v-for="g in groups" :key="g.id" :value="g.id">{{ g.name }}</option>
              </select>
              <button class="btn btn-secondary" :disabled="job.busy || !job.group" @click="add(job, item)">
                加入账号管理
              </button>
            </template>
            <b v-else class="bad">{{ failure }}</b>
          </div>
        </template>
        <p v-else>{{ state.Running[job.id] === false ? '结果保存失败' : '检测中，等待各轮返回…' }}</p>
      </article>
    </section>
  </div>
</template>
