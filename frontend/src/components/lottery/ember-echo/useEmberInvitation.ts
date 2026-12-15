import { computed, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue'
import { useEventBus } from '@vueuse/core'
import type { EmberRun } from './EmberArrival.vue'
import { refreshUserItems } from '@/composables/useUserItems'
import { refreshUserPoints } from '@/composables/useUserPoints'
import type { AirdropConfig, AirdropEntryCost } from '@/api/airdrop'
import type { ActivityView, ConditionEvalResult } from '@/api/lottery'
import { unwrap, type LotteryClient } from '@/api/lotteryClient'
import type { EmberReceipt } from './rewards'
import { useAuthStore } from '@/stores/auth'

export type EmberDraft = Omit<AirdropConfig, 'prizes'>
interface Evaluation { eligible: boolean; results: ConditionEvalResult[]; reason?: string }
type EmberActivity = ActivityView & { ember_budget?: number; entry_cost?: AirdropEntryCost; extra_entry_cost?: AirdropEntryCost; ember_version?: string }
interface Invitation { activity: EmberActivity; server_time: string }

export function previewSeconds(draft?: EmberDraft) {
  if (!draft) return 600
  if (draft.timing !== 'fixed') return draft.stay_seconds
  const minutes = (clock: string) => {
    const [hour, minute] = clock.split(':').map(Number)
    return hour * 60 + minute
  }
  const span = minutes(draft.end_time) - minutes(draft.start_time)
  return (span > 0 ? span : span + 1440) * 60
}

export function useEmberInvitation(props: { runId: string; client?: LotteryClient; draft?: EmberDraft }) {
  const auth = useAuthStore()
  const preview = props.runId === 'preview-01'
  const scheduled = /^-[1-9]\d*$/.test(props.runId)
  const receipt = shallowRef<EmberReceipt>()
  const endpoint = scheduled ? `/v1/embers/${props.runId.slice(1)}` : `/v1/activities/${props.runId}/ember`
  const activity = shallowRef<EmberActivity>()
  const assessment = shallowRef<Evaluation>()
  const now = ref(Date.now())
  const start = ref(0), end = ref(preview ? now.value + previewSeconds(props.draft) * 1000 : 0)
  const pending = ref(false), error = ref('')
  const upcoming = computed(() => start.value > now.value)
  const seconds = computed(() => activity.value?.drawn_at ? 0 : Math.max(0, Math.ceil(((upcoming.value ? start.value : end.value) - now.value) / 1000)))
  const reward = computed(() => !!activity.value?.won)
  const match = computed(() => activity.value?.condition_match ?? props.draft?.condition_match ?? 'all')
  const conditions = computed(() => assessment.value?.results ?? [])
  const blocked = computed(() => {
    if (pending.value) return '正在核对参与资格…'
    if (error.value) return error.value
    if (reward.value) return ''
    if (upcoming.value) return '本场尚未开始'
    if (!seconds.value || activity.value?.drawn_at || activity.value?.phase === 'drawn' || activity.value?.phase === 'fulfilled') return '本场已结束'
    if (!assessment.value?.eligible) return assessment.value?.reason || '未满足参与条件'
    return ''
  })
  const simulated = ref(false)
  async function check() {
    if (pending.value) return
    pending.value = true
    error.value = ''
    try {
      const { draft, client } = props
      if (preview) {
        const rules = draft?.conditions ?? []
        const result = rules.length ? await unwrap<Evaluation>(client!.http.post('/v1/admin/ember/preview', {
          conditions: rules, condition_match: match.value
        })) : { eligible: true, results: [] }
        const excluded = draft?.audience === 'users' && !draft.user_ids?.includes(auth.user?.id ?? 0)
        const hidden = draft?.visibility?.mode === 'partial' && !draft.visibility.allowed_emails?.some(email => email.toLowerCase() === auth.user?.email?.toLowerCase())
        assessment.value = excluded || hidden ? { ...result, eligible: false, reason: '当前账号不在本场邀请范围内' } : result
        return
      }
      if (!client || !/^-?[1-9]\d*$/.test(props.runId)) {
        error.value = client ? '场次无效' : '请登录后查看参与资格'
        return
      }
      const { activity: view, server_time } = await unwrap<Invitation>(client.http.get(endpoint))
      const offset = Date.now() - Date.parse(server_time)
      start.value = Date.parse(view.starts_at) + offset
      end.value = Date.parse(view.draws_at) + offset
      activity.value = view
      assessment.value = { eligible: view.joined || view.eligible, reason: view.eligible_reason, results: view.conditions ?? [] }
    } catch (e) {
      console.error('余烬回响资格核对失败', e)
      if (preview) {
        simulated.value = true
        assessment.value = { eligible: true, results: [] }
      } else {
        const status = (e as { status?: number }).status
        error.value = status === 404 || status === 409 ? '本场活动已结束或已停用' : '暂时无法核对本场参与资格'
      }
    } finally {
      now.value = Date.now()
      pending.value = false
    }
  }
  // WS 只提示状态变化。按钮和条件明细始终采用本场邀请接口的核验结果。
  const pushedRun = shallowRef<EmberRun>()
  useEventBus<EmberRun[]>('ember-runs').on(runs => {
    const run = runs.find(item => item.id === Number(props.runId))
    if (run) pushedRun.value = run
  })
  watch([pushedRun, pending], ([run, busy]) => {
    if (!run || busy) return
    pushedRun.value = undefined
    if (receipt.value || reward.value) return
    if (error.value || run.eligible !== assessment.value?.eligible || run.ember_version !== activity.value?.ember_version) void check()
  })
  function tick() {
    const starting = upcoming.value
    now.value = Date.now()
    if (starting && !upcoming.value) void check()
  }
  function onVisibilityChange() {
    tick()
    if (!document.hidden && !preview && live.value && !receipt.value && (scheduled || !assessment.value?.eligible)) void check()
  }
  let timer: number
  onMounted(() => {
    void check()
    timer = window.setInterval(tick, 500)
    document.addEventListener('visibilitychange', onVisibilityChange)
  })
  onUnmounted(() => {
    window.clearInterval(timer)
    document.removeEventListener('visibilitychange', onVisibilityChange)
  })
  async function enter() {
    tick()
    if (blocked.value) return false
    if (scheduled) {
      pending.value = true
      try {
        const { ember_version, entry_cost } = activity.value!
        const query = ember_version ? `?version=${encodeURIComponent(ember_version)}` : ''
        const attempt = `ember-${crypto.randomUUID ? crypto.randomUUID() : `${Date.now()}-${Math.random().toString(36).slice(2)}`}`
        receipt.value = await unwrap<EmberReceipt>(props.client!.http.post(`${endpoint}/open${query}`, undefined, { headers: { 'Idempotency-Key': attempt } }))
        // 回执给出下一次费用，本次扣费仍按提交前的费用刷新。
        if (receipt.value.next_entry_cost) activity.value = { ...activity.value!, entry_cost: receipt.value.next_entry_cost }
        if (entry_cost?.kind === 'points') void refreshUserPoints(true)
        if (entry_cost?.kind === 'item') void refreshUserItems(true)
        if (receipt.value.paid) void auth.refreshUser().catch(e => console.error('余额刷新失败', e))
        return true
      } catch (e) {
        const status = (e as { status?: number }).status
        if (status === 403 || status === 409) {
          pending.value = false
          await check()
        } else error.value = '开启未成功，请重新核对本场状态'
        return false
      } finally { pending.value = false }
    }
    if (!preview && !reward.value) await check()
    return !blocked.value
  }
  const live = computed(() => activity.value?.phase === 'joining' && seconds.value > 0 && !upcoming.value)
  async function leave() {
    tick()
    if (live.value && !receipt.value) await unwrap(props.client!.http.post(`${endpoint}/exit`))
  }
  return { activity, receipt, simulated, check, error, pending, conditions, match, blocked, reward, seconds, upcoming, live, enter, leave }
}
