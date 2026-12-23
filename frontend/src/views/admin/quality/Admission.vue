<script setup lang="ts">
import { computed, ref } from 'vue'
import { quality, type State } from '@/api/admin/quality'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import { planKey, probeEstimate } from './detection'
import HistoryItem from './HistoryItem.vue'

const props = defineProps<{ state: State; name: (id: number) => string; group: number }>()
const emit = defineEmits<{ refresh: []; configure: [] }>()
const app = useAppStore()
const selected = ref('')
const options = computed(() => props.state.Config.Plans?.filter((p) => p.Enabled && !p.PassiveOnly) ?? [])
const plan = computed(
  () =>
    options.value.find((p) => planKey(p) === selected.value) ??
    options.value.find((p) => p.Group === props.group) ??
    options.value[0],
)
const latest = computed(() => props.state.Results.filter((r) => r.Admission).slice(0, 12))
const account = ref('')
const url = ref('')
const key = ref('')
const concurrency = ref(1)
const priority = ref(1)
const rate = ref(1)
const pending = ref(false)
async function submit() {
  const p = plan.value
  if (!p || pending.value) return
  const estimate = probeEstimate({ ...p, Dubias: true, Candy: 'score', Rounds: Math.max(3, p.Rounds), Hold: p.Hold || 120 })
  if (
    !estimate ||
    !window.confirm(
      '将向 ' +
        url.value +
        ' 发起最多 ' +
        estimate.calls +
        ' 次请求，含 3 次 Dubias 指纹请求，可能产生费用。通过后自动创建账号，加入「' +
        props.name(p.Group) +
        '」，仅映射 ' +
        p.Model +
        '，随后按计划持续复测。继续？',
    )
  )
    return
  pending.value = true
  try {
    await quality.post('admit', {
      Group: p.Group,
      Model: p.Model,
      Protocol: p.Protocol,
      Revision: props.state.Config.Revision,
      Name: account.value,
      URL: url.value,
      Key: key.value,
      Concurrency: concurrency.value,
      Priority: priority.value,
      RateMultiplier: rate.value,
    })
    key.value = ''
    app.showSuccess('已开始检测，可离开页面')
    emit('refresh')
  } catch (e) {
    app.showError(extractApiErrorMessage(e, '提交失败，请先核对检测记录'))
  } finally {
    pending.value = false
  }
}
</script>
<template>
  <form class="card q-stack p-4 sm:p-6" @submit.prevent="submit">
    <h2>新账号入组</h2>
    <div v-if="state.Local" class="q-note">本地预览只支持独立检测。</div>
    <div v-else-if="!plan" class="q-between q-note">
      先为目标分组启用主动检测，入组后沿用同一计划。
      <button type="button" class="btn btn-secondary" @click="emit('configure')">配置检测计划</button>
    </div>
    <template v-else>
      <div class="q-grid">
        <label
          >目标分组和计划
          <select
            class="input pr-9"
            aria-label="入组计划"
            :value="planKey(plan)"
            @change="selected = ($event.target as HTMLSelectElement).value"
          >
            <option v-for="p in options" :key="planKey(p)" :value="planKey(p)">
              {{ name(p.Group) }} · {{ p.Model }} / {{ p.Protocol }}
            </option>
          </select>
        </label>
        <label
          >账号名称<input
            class="input"
            required
            maxlength="100"
            v-model.trim="account"
            placeholder="供应商 / 线路"
        /></label>
        <label
          >接口地址<input class="input" required type="url" v-model.trim="url" placeholder="https://…/v1"
        /></label>
        <label
          >上游 API Key<input
            class="input"
            required
            type="password"
            v-model.trim="key"
            autocomplete="new-password"
        /></label>
      </div>
      <p>按「{{ plan.Scheme }}」检测十项，至少 {{ plan.Pass }} 分。数据须完整，糖果题、Dubias 指纹及单项要求均须通过。未收录或无法判定的模型不会自动入组。</p>
      <details>
        <summary>入组设置和费用</summary>
        <div class="q-grid">
          <label>并发<input class="input" type="number" required min="1" v-model.number="concurrency" /></label>
          <label>优先级<input class="input" type="number" required min="1" v-model.number="priority" /></label>
          <label
            >计费倍率<input class="input" type="number" required min="0" step="0.01" v-model.number="rate"
          /></label>
        </div>
        <p>
          每次检测包含 3 次 Dubias 请求、糖果题和 {{ Math.max(3, plan.Rounds) }} 轮对话，末轮等待
          {{ plan.Hold || 120 }} 秒。与常规监测共用每日调用次数和预算。指定账号的计划会将新号加入名单。
        </p>
      </details>
      <div class="q-between">
        <small
          >入组后每 {{ plan.TrialMinutes }} 分钟复测，连续 {{ plan.TrialPasses }} 次通过后转为正式账号。</small
        >
        <button type="submit" class="btn btn-primary" :disabled="pending">
          {{ pending ? '提交中…' : '检测并自动入组' }}
        </button>
      </div>
    </template>
  </form>
  <section v-if="latest.length" class="card q-stack p-4 sm:p-6">
    <h2>最近入组检测</h2>
    <HistoryItem v-for="r in latest" :key="r.ID" :item="r" :group="name(r.Group)" />
  </section>
</template>
