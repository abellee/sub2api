<script setup lang="ts">
import { ref, computed } from 'vue'
import { quality, score, type State, type Config, type Advice, type Point } from '@/api/admin/quality'
import { useAppStore } from '@/stores/app'
import Attribution from './Attribution.vue'
const props = defineProps<{
  state: State
  config: Config['Digest']
  groups: { id: number; name: string }[]
}>()
const emit = defineEmits<{ refresh: []; history: [p: Point]; retest: [p: Point] }>()
const settings = computed(() => props.config),
  day = ref(''),
  report = computed(() => props.state.Reports.find((d) => d.Day === day.value) || props.state.Reports[0]),
  app = useAppStore()
const actions = computed(
  () => report.value?.Advice.map((a) => props.state.Actions.find((v) => v.ID === a.ID) || a) || [],
)
async function mark(a: Advice, status: string) {
  try {
    await quality.post('advice', { ID: a.ID, Day: a.Day, Status: status })
    emit('refresh')
  } catch {
    app.showError('建议状态保存失败')
  }
}
</script>
<template>
  <div class="q-stack">
    <section>
      <details>
        <summary>日报设置 · 北京时间 {{ settings.Hour }} 点汇总前一天</summary>
        <div class="q-line">
          <label>
            <input type="checkbox" v-model="settings.Enabled" />
            每天生成
          </label>
          <label>
            <input type="checkbox" v-model="settings.AI" />
            将统计与建议交给配置的 AI 总结
          </label>
        </div>
        <div class="q-grid">
          <label>
            发送小时
            <input type="number" min="0" max="23" v-model.number="settings.Hour" />
          </label>
          <label>
            保留天数
            <input type="number" min="1" max="730" v-model.number="settings.Days" />
          </label>
          <label>
            最少有效样本
            <input type="number" min="1" v-model.number="settings.Minimum" />
          </label>
          <label>
            首字提醒 · ms
            <input type="number" v-model.number="settings.SlowMS" />
          </label>
          <label>
            低缓存线 · %
            <input type="number" v-model.number="settings.LowCache" />
          </label>
          <label>
            低成功率 · %
            <input type="number" v-model.number="settings.LowSuccess" />
          </label>
          <label v-if="settings.AI">
            AI 模型
            <input v-model.trim="settings.AIModel" />
          </label>
          <label>
            通知渠道
            <select v-model="settings.Webhook">
              <option value="">仅站内</option>
              <option v-for="v in ['webhook', 'wecom', 'telegram', 'email']" :key="v">{{ v }}</option>
            </select>
          </label>
        </div>
        <p>外部渠道须在服务端配置。默认汇总所有检测分组，不含独立新账号检测。</p>
        <div class="q-options">
          <label v-for="g in groups" :key="g.id">
            <input type="checkbox" v-model="settings.Groups" :value="g.id" />
            {{ g.name }}
          </label>
        </div>
      </details>
    </section>
    <section v-if="report">
      <div class="q-between">
        <h2>质量日报</h2>
        <select v-model="day">
          <option value="">最近一天</option>
          <option v-for="d in state.Reports" :key="d.Day">{{ d.Day }}</option>
        </select>
      </div>
      <p>
        {{ report.Day }} · {{ report.Delivery || '站内' }} ·
        真实成功率按账号尝试计算，客户端、平台和未知均不扣分。
      </p>
      <Attribution :live="report.Total.Real" />
      <div class="q-stats">
        <article>
          <small>定时检测 / 请求</small>
          <strong>{{ report.Total.Runs }} / {{ report.Total.Calls }}</strong>
        </article>
        <article>
          <small>主动均分</small>
          <strong>{{ report.Total.Scored ? report.Total.Score.toFixed(1) : '—' }}</strong>
        </article>
        <article>
          <small>糖果答错</small>
          <strong>{{ report.Total.Wrong }}</strong>
        </article>
        <article>
          <small>已知费用 · {{ report.Total.Unknown }} 次不完整</small>
          <strong>${{ report.Total.Cost.toFixed(4) }}</strong>
        </article>
      </div>
      <div v-if="state.Reports.length > 1" class="q-line">
        <span class="q-tag" v-for="d in state.Reports.slice(0, 7).reverse()" :key="d.Day">
          {{ d.Day.slice(5) }} · {{ d.Total.Scored ? d.Total.Standard.toFixed(1) : '—' }}
        </span>
      </div>
      <p v-if="report.AI">{{ report.AI }}</p>
      <h3>优化建议 · {{ actions.length }}</h3>
      <p v-if="!report.Entries.length" class="q-empty">当天没有检测和真实流量样本</p>
      <p v-else-if="!actions.length">当前样本未触发建议条件。</p>
      <article v-for="a in actions" :key="a.ID">
        <b>#{{ a.Account }} · {{ a.Model }} / {{ a.Protocol }} · 分组 {{ a.Group }}</b>
        <p>{{ a.Text }}</p>
        <div class="q-line">
          <button @click="emit('history', a)">查看记录</button>
          <button v-if="!state.Local" @click="emit('retest', a)">复测</button>
          <template v-if="a.Status === 'pending'">
            <button @click="mark(a, 'accepted')">标记采纳</button>
            <button @click="mark(a, 'ignored')">忽略</button>
          </template>
          <template v-else>
            <small>
              {{
                a.Status === 'accepted' ? '已采纳 · ' + score(a.Before) + ' → ' + score(a.After) : '已忽略'
              }}
            </small>
            <button @click="mark(a, 'pending')">撤销</button>
          </template>
        </div>
      </article>
      <div class="q-scroll" v-if="report.Entries.length">
        <table>
          <thead>
            <tr>
              <th>分组 / 账号</th>
              <th>模型</th>
              <th>主动 / 统一均分</th>
              <th>真实成功率</th>
              <th>首字 / 缓存</th>
              <th>检测次数</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(a, i) in report.Entries" :key="i">
              <td>{{ a.Group }} / #{{ a.Account }}</td>
              <td>{{ a.Model }} · {{ a.Protocol }}</td>
              <td>{{ a.Scored ? a.Score.toFixed(1) + ' / ' + a.Standard.toFixed(1) : '—' }}</td>
              <td><Attribution :live="a.Real" /></td>
              <td>
                {{ a.Real.N ? Math.round(a.Real.First) + 'ms' : '—' }} /
                {{ a.Real.Input ? ((a.Real.Read * 100) / a.Real.Input).toFixed(1) + '%' : '—' }}
              </td>
              <td>{{ a.Runs }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
    <section v-else class="q-empty">尚未生成日报</section>
  </div>
</template>
