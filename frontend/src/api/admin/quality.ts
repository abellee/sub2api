import { apiClient } from '../client'
export const probeMetrics: Record<string, string> = {
  first: '首字中位 · ms',
  tail: '首字长尾 · ms',
  duration: '平均总耗时 · ms',
  cache: '续轮缓存率 · %',
  reuse: '历史缓存沿用率 · %',
  keep: '缓存持久性 · %',
  success: '请求成功率 · %',
  speed: '输出速度 · TPS',
  candy: '糖果测试 · %',
  dubias: 'Dubias 指纹匹配率 · %',
  inflation: 'Token 膨胀 · 倍',
  minReuse: '最低历史复用率 · %',
  firstSpread: '有效首字波动 · ms',
  visibleSpread: '可见首字波动 · ms',
  cacheSpread: '续轮缓存率波动 · 百分点',
  reuseSpread: '历史复用率波动 · 百分点',
  speedSpread: '输出速度波动 · t/s',
}
export const metrics = probeMetrics
export const activeOnly = new Set(['visibleSpread', 'keep', 'candy', 'dubias', 'inflation'])
export const admissionLabels = {
  checking: '检测中',
  joining: '正在入组',
  joined: '已入组',
  rejected: '未通过',
  failed: '写入失败',
}
export interface Scheme {
  Name: string
  Weights: Record<string, number>
  Bounds: Record<string, [number, number]>
  Gates: Record<string, number>
  Disabled: string[]
}
export interface Mix {
  Real: number
  Active: number
  Load: number
}
export const defaultMix = (): Mix => ({ Real: 60, Active: 30, Load: 10 })
export interface RoutingRule {
  Metric: string
  Threshold: number
}
export interface RoutingPolicy {
  Match?: '' | 'priority' | 'all' | 'any'
  InterveneOnPass?: boolean
  Enabled: boolean
  Minutes: number
  Passes: number
  Failures: number
  Consecutive: boolean
  Fixed: boolean
  Rules: RoutingRule[]
}
export const defaultRoutingPolicy = (): RoutingPolicy => ({
  Enabled: false,
  Minutes: 5,
  Passes: 3,
  Failures: 2,
  Fixed: false,
  Consecutive: false,
  Rules: [
    { Metric: 'cache', Threshold: 70 },
    { Metric: 'first', Threshold: 5 },
  ],
})
export interface RoutingCount {
  Passes: number
  Failures: number
  Last: number | null
  At: number
}
export interface RoutingDecision {
  Start: number
  End: number
  Counts: RoutingCount[] | null
  Combined?: RoutingCount
  Intervene: boolean
  Priority: number
  Reason: 'pass' | 'fail' | 'pending' | 'empty' | 'unavailable'
}
export interface Plan {
  Dubias?: boolean
  Routing?: RoutingPolicy
  TrialMinutes: number
  TrialPasses: number
  PassiveOnly?: boolean
  Mix?: Mix
  Group: number
  Model: string
  Protocol: string
  Scheme: string
  Candy: string
  Effort: string
  Enabled: boolean
  Route: boolean
  Adaptive: boolean
  ExcludeLow: boolean
  Accounts: number[]
  Min: number
  WindowMinutes: number
  Max: number
  Streak: number
  Factor: number
  Recovery: number
  Rounds: number
  Tokens: number
  Delay: number
  Hold: number
  Pass: number
  High: number
  Boost: number
  DailyLimit: number
  Prices: number[]
  Budget: number
}
export interface ErrorStats {
 GroupTotal?: number
 GroupFailed?: number
 Stage: number
 Until: number
 Total: number
 Failed: number
 Samples: number
 Wins: number
 History: string[]
 Last?: boolean
}
export const errorDefaults = {
 GroupMaxPercent: 0,
 Enabled: false, Gradual: true, KeepLast: true,
 WindowSeconds: 60, Consecutive: 3, MinSamples: 10, ErrorPercent: 50, CooldownSeconds: 60,
 TrialSeconds: 10, FirstConcurrency: 1, FirstSuccesses: 3, BackoffSamples: 5, BackoffPercent: 80,
 Steps: [
  { Samples: 10, SuccessPercent: 90, ConcurrencyPercent: 10, PriorityPercent: 25 },
  { Samples: 20, SuccessPercent: 95, ConcurrencyPercent: 30, PriorityPercent: 50 },
  { Samples: 20, SuccessPercent: 95, ConcurrencyPercent: 60, PriorityPercent: 75 },
 ],
}
export interface LossReport {
  Through: number
  Failed: boolean
  Accounts: { Account: number; Requests: number; Revenue: number; Cost: number; Difference: number }[] | null
}
export interface MonitorPlan {
  GroupCacheMin: number
  GroupFirstMaxSeconds: number
  Loss: { Minutes: number; Interval: number }
  Errors: typeof errorDefaults
  TimedCache: { Minutes: number; MinSamples: number; Low: number; Stop: number }
  RetryDubias?: boolean
  OAuthFirst?: boolean
  Group: number
  Enabled: boolean
  Model: string
  Protocol: 'chat' | 'responses'
  Minutes: number
  CacheLowPercent: number
  CacheStopPercent: number
  FirstLowPercent: number
  FirstStopPercent: number
  CacheMin: number
  CacheStop: number
  FirstMaxSeconds: number
  FirstStopSeconds: number
  RestoreMinutes: number
  RetestMinutes: number
}
export const monitorDefaults = {
  GroupCacheMin: 0, GroupFirstMaxSeconds: 0,
  Loss: { Minutes: 60, Interval: 5 },
  Errors: errorDefaults,
  TimedCache: { Minutes: 10, MinSamples: 20, Low: 0, Stop: 0 },
  RetryDubias: false,
  OAuthFirst: false,
  CacheLowPercent: 80, CacheStopPercent: 80, FirstLowPercent: 80, FirstStopPercent: 80,
  CacheStop: 0, FirstMaxSeconds: 0, FirstStopSeconds: 0, RestoreMinutes: 30, RetestMinutes: 5,
}
export function monitorPlanError(p: MonitorPlan) {
  const e = p.Errors
  if ([p.GroupCacheMin, e.GroupMaxPercent].some(v => !Number.isFinite(v) || v < 0 || v > 100)) return '分组缓存率和报错率须为 0～100%'
  if (!Number.isFinite(p.GroupFirstMaxSeconds) || p.GroupFirstMaxSeconds < 0) return '分组首字耗时须为非负数'
  const invalid = (n: number, max: number, min=1) => !Number.isInteger(n) || n < min || n > max
  if ([e.WindowSeconds,e.CooldownSeconds,e.TrialSeconds].some(n=>invalid(n,86400))) return '统计、冷却和试运行间隔须为 1～86400 秒'
  if ([e.Consecutive,e.MinSamples,e.FirstConcurrency,e.FirstSuccesses,e.BackoffSamples].some(n=>invalid(n,10000))) return '次数和并发须为 1～10000 的整数'
  if ([e.ErrorPercent,e.BackoffPercent].some(n=>invalid(n,100))) return '报错率和回退成功率须为 1～100 的整数'
  for (const [i,step] of e.Steps.entries()) {
    const prev=e.Steps[i-1]
    if (invalid(step.Samples,10000,e.BackoffSamples) || invalid(step.SuccessPercent,100,e.BackoffPercent)) return '晋级样本数和成功率不能低于回退条件，最多 10000 次、100%'
    if (invalid(step.PriorityPercent,100,(prev?.PriorityPercent ?? 0)+1) || invalid(step.ConcurrencyPercent,100,prev?.ConcurrencyPercent ?? 1)) return '优先级恢复比例须递增，并发比例不能降低，范围为 1～100%'
  }
  if (!p.Model.trim()) return '请填写监测模型'
  if (invalid(p.Loss.Minutes, 10080)) return '倒挂统计窗口须为 1～10080 的整数分钟'
  if (invalid(p.Loss.Interval, 10080, 0)) return '倒挂检测间隔须为 0～10080 的整数分钟'
  const w = p.TimedCache
  if (invalid(w.Minutes, 1440)) return '缓存时间窗须为 1～1440 的整数分钟'
  if (invalid(w.MinSamples, 1000000)) return '最少续轮请求数须为 1～1000000 的整数'
  if ([w.Low, w.Stop].some((v) => !Number.isFinite(v) || v < 0 || v > 100)) return '时间窗缓存率须为 0～100%'
  if (w.Low > 0 && w.Stop >= w.Low) return '时间窗的停调阈值须低于降级阈值'
  if ([p.Minutes, p.RestoreMinutes, p.RetestMinutes].some((v) => !Number.isInteger(v) || v < 1 || v > 10080))
    return '监测、恢复和复检间隔须为 1～10080 的整数分钟'
  if ([p.CacheLowPercent, p.CacheStopPercent, p.FirstLowPercent, p.FirstStopPercent].some((v) => !Number.isInteger(v) || v < 1 || v > 100))
    return '异常占比须为 1～100 的整数'
  if ([p.CacheMin, p.CacheStop].some((v) => !Number.isFinite(v) || v < 0 || v > 100))
    return '缓存率须为 0～100%'
  if (p.CacheMin > 0 && p.CacheStop >= p.CacheMin) return '缓存率的停调阈值须低于降级阈值'
  if ([p.FirstMaxSeconds, p.FirstStopSeconds].some((v) => !Number.isFinite(v) || v < 0))
    return '首字耗时须为非负数'
  if (p.FirstStopSeconds > 0 && p.FirstStopSeconds <= p.FirstMaxSeconds) return '首字耗时的停调阈值须高于降级阈值'
  return ''
}
interface MonitorWindow {
  Values: number[] | null
  Low: number
  Stop: number
}
export interface MonitorRow extends Point {
  GroupTraffic?: { Through: number; Samples: number; Rate: number; FirstSamples: number; FirstMS: number; SourceSamples: number; SourceRate: number; SourceFirstMS: number }
  TemporaryUntil?: Record<number, number>
  Name: string
  Members: {
    ID: number
    Name: string
    Note: string
    Ratings?: Record<string, { Score: number; Outputs: number; Failures: number; Through: number }>
  }[]
  TrialFocused?: boolean
  Plan: MonitorPlan
  Upstream: string
  Issue: string
  Last?: Result | null
  Cache?: {
    Samples: number; Minutes: number; Rate: number; Peak: number
    FirstMS: number; FirstSamples: number; FirstMinutes: number; BestFirstMS: number
  } | null
  Next: number
  Warning?: boolean
  History?: { Through: number; Samples: number; Rate: number }
  AccountFirst?: Record<number, {
    Window: MonitorWindow
    Average: number
    RestoreAt: number
    TrialSince: number
    Reason: string
  }> | null
  VerifyFirst?: boolean
  Trial?: { EarlySamples?: number; ExtraPercent?: number; FirstSamples?: number; FirstMS?: number; Through: number; Samples: number; Rate: number; Unrestricted: boolean; Switched?: number; Unidentified?: number } | null
  RetryTrial?: boolean
  TrafficThrough?: number
  TimedCache?: { Through: number; Samples: number; Rate: number; Other?: { Samples: number; Rate: number } }
  CacheWindow: MonitorWindow
  FirstWindow: MonitorWindow
  ObserveSince: number
  RestoreAt: number
  Reason: string
  Paused: boolean
  Demoted: boolean
  Running: boolean
  Note: string
}
export interface Config {
  Monitors?: MonitorPlan[]
  PauseRouting?: boolean
  GroupRouting?: Record<number, RoutingPolicy>
  Revision: number
  Plans: Plan[]
  Schemes: Scheme[]
  Digest: {
    Enabled: boolean
    Hour: number
    Days: number
    Minimum: number
    Groups: number[]
    Webhook: string
    AIModel: string
    AI: boolean
    SlowMS: number
    LowCache: number
    LowSuccess: number
  }
}
export interface Point {
  Group: number
  Account: number
  Model: string
  Protocol: string
}
export interface Grade {
  Coverage?: number
  Reliability?: number
  Score: number
  Known: boolean
  Excluded: boolean
  Reason: string
  Parts: Record<string, number>
}
export interface SampleRange {
  N: number
  Min: number
  Max: number
  MinRound?: number
  MaxRound?: number
}
export type VariationKey = 'First' | 'Visible' | 'Cache' | 'Reuse' | 'Speed'
export type Variation = Record<VariationKey, SampleRange>
export interface Result extends Point, Grade {
  Admission?: keyof typeof admissionLabels
  AdmissionNote?: string
  Variation?: Variation
  ReuseSamples?: number
  MinReuse?: number
  ID: string
  Name: string
  At: number
  Candy: string
  Scheme: string
  Revision: number
  Data: Record<string, number>
  Owner: string
  Error: string
  Calls: number
  Input: number
  Read: number
  Output: number
  Cost: number
  Unpriced: boolean
  Dubias?: {
    Retry?: string
    Expected: string
    ExpectedRank: number
    BuiltAt: string
    Status: string
    Calls: number
    Used: number
    Samples?: { parsed_numbers: number; minimum_numbers: number; accepted: boolean }[] | null
    Candidates: { Model: string; Probability: number | null }[] | null
  }
  Turns: {
    Reuse?: number
    First: number
    Duration: number
    Visible: number
    Input: number
    Read: number
    Output: number
    Rate: number
    Owner: string
    Error: string
  }[]
}
export interface Live {
  Variation?: Variation
  ReuseSamples?: number
  ReuseSum?: number
  N: number
  Failures: number
  Client: number
  Unknown: number
  Platform: number
  First: number
  Tail: number
  Input: number
  Read: number
  Slow: number
  Retries: number
}
export interface Evidence {
  AsOf: number
  Windows: number[]
  Sources: number[]
  Minutes: number
  Effective: number
  SameModel: number
  Confidence: number
  Comparable: number
  Followups: number
  Limited: number
  Interrupted: number
  Alert: boolean
  Metrics: Partial<Record<string, number>>
  Parts?: Record<string, number>
}
export interface Recommendation {
  Action: 'use' | 'backup' | 'pause' | 'observe'
  Label: string
  Basis: string
  Priority: number
}
export interface Row extends Point, Grade {
  Trial?: { Passes: number; Since: number; Note: string }
  ActiveMetrics?: Record<string, number>
  Recommendation?: Recommendation
  Evidence?: Evidence
  Load?: { Current: number; Capacity: number; Waiting: number } | null
  Shares?: number[]
  LoadScore?: number
  Inactive?: boolean
  PassiveOnly?: boolean
  Provisional?: boolean
  Name: string
  Last: Result | null
  Real: Live
  Active: number
  RealScore: number
  RealKnown: boolean
  ActiveKnown: boolean
  Next: number
  Interval: number
  Hits: number
  Running: boolean
  ActiveSamples: number
  WindowStart?: number
  Reference?: Grade | null
  Routed: boolean
  Notice: string
}
export interface Advice extends Point {
  Recommendation?: Recommendation
  ID: string
  Day: string
  Text: string
  Action: string
  Status: string
  Before: Grade
  After: Grade
  Changed: number
}
export interface Summary extends Point {
  RealGrade?: Grade
  CandyCalls?: number
  Errors?: number
  Runs: number
  Calls: number
  Input: number
  Read: number
  Output: number
  Unknown: number
  Wrong: number
  Cost: number
  Score: number
  Standard: number
  Scored: number
  Real: Live
  Last: Result | null
}
export interface Report {
  Budget?: number
  Unlimited?: number
  Day: string
  AI: string
  Delivery: string
  Entries: Summary[]
  Advice: Advice[]
  Total: Summary
}
export interface State {
  Monitors?: MonitorRow[]
  Losses?: Record<number, LossReport>
  Routing?: Record<string, RoutingDecision>
  Config: Config
  Defaults: Config
  Plan: Plan
  Rows: Row[]
  Results: Result[]
  Reports: Report[]
  Actions: Advice[]
  Synced: number
  Local: boolean
  Running: Record<string, boolean>
}
export interface Sample extends Point {
  At: number
  Score: number
  Active: number
  Real: number
  Known: boolean
  ActiveKnown: boolean
  RealKnown: boolean
  Excluded: boolean
  ActiveSamples: number
}
export interface DiagnosisOptions {
  minutes: number
  cache: number
  first: number
  error: number
}
export interface Contributor {
  ID: number
  Samples: number
  Weight: number
  Value: number
  Without: number | null
  Matched: number
  Worse: number
  Gap: number
}
export interface DiagnosisMetric {
  Value: number | null
  Samples: number
  Weight: number
  Breach: boolean
  Conclusion: string
  Accounts: Contributor[] | null
  Users: Contributor[] | null
}
export interface GroupDiagnosis {
  End: number
  Cache: DiagnosisMetric
  First: DiagnosisMetric
  Error: DiagnosisMetric
  Success: number
  Provider: number
  Client: number
  Platform: number
  Unknown: number
  Canceled: number
  Recovered: number
  Followups: number
  Switched: number
  NoSession: number
  FollowCache: number | null
  ColdFirst: number | null
  WarmFirst: number | null
  ColdSamples: number
  WarmSamples: number
}
export interface Measurements {
  From: number
  Until: number
  Real: Live
  Metrics: Record<string, number>
  ActiveMetrics: Record<string, number>
  ActiveSamples: number
  Last: Result | null
}
const pointParams = (p: Point) => ({ group: p.Group, account: p.Account, model: p.Model, protocol: p.Protocol })
export const quality = {
  async restoreMonitor(Group: number, Account: number, Minutes: number) {
    return (await apiClient.post<{ Until: number }>('/admin/quality/monitor-restore', { Group, Account, Minutes })).data
  },
  async errorStats(group:number,account?:number) {
    const path='/admin/quality/monitor-errors'
    type Rows = Record<number,ErrorStats>
    return account ? (await apiClient.post<Rows>(path+'/reset',null,{params:{group,account}})).data : (await apiClient.get<Rows>(path,{params:{group}})).data
  },
  async measurements(point: Point, minutes: number, signal: AbortSignal) {
    return (
      await apiClient.get<Measurements>('/admin/quality/measurements', {
        params: { ...pointParams(point), minutes },
        signal,
      })
    ).data
  },
  async diagnose(group: number, options: DiagnosisOptions, signal: AbortSignal) {
    return (
      await apiClient.get<GroupDiagnosis>('/admin/quality/diagnosis', {
        params: { group, ...options },
        signal,
      })
    ).data
  },
  async read() {
    return (await apiClient.get<State>('/admin/quality/state')).data
  },
  async saveMonitor(Group: number, Before?: MonitorPlan, Plan?: MonitorPlan) {
    return (await apiClient.put<Config>('/admin/quality/monitor', { Group, Before, Plan })).data
  },
  async save(c: Config) {
    return (await apiClient.put<Config>('/admin/quality/config', c)).data
  },
  async series(point: Point) {
    return (
      await apiClient.get<Sample[]>('/admin/quality/series', {
        params: pointParams(point),
      })
    ).data
  },
  async post<T>(action: string, value: unknown) {
    return (await apiClient.post<T>('/admin/quality/' + action, value)).data
  },
}
export function normalized(s: Scheme) {
  const enabled = Object.keys(metrics).filter((k) => !s.Disabled.includes(k))
  const positive = enabled.filter((k) => s.Weights[k] > 0)
  const keys = positive.length ? positive : enabled
  const sum = keys.reduce((a, k) => a + s.Weights[k], 0)
  let left = 10000
  for (const [i, k] of keys.entries()) {
    const w =
      i === keys.length - 1
        ? left
        : Math.min(left, Math.round(sum ? (10000 * s.Weights[k]) / sum : 10000 / keys.length))
    s.Weights[k] = w / 100
    left -= w
  }
}
export const date = (n: number) =>
  n
    ? new Date(n * 1000).toLocaleString('zh-CN', {
        timeZone: 'Asia/Shanghai',
        month: '2-digit',
        day: '2-digit',
        hour: '2-digit',
        minute: '2-digit',
      })
    : '—'
export const score = (r?: Grade | null) => (r?.Known ? r.Score.toFixed(1) : '—')
export const verdict: Record<string, string> = {
  off: '未启用',
  wrong: '答错',
  pass: '通过',
  unknown: '无法判定',
}
export const same = (a: Point, b: Point) =>
  a.Group === b.Group && a.Account === b.Account && a.Model === b.Model && a.Protocol === b.Protocol
export const copy = <T>(v: T): T => JSON.parse(JSON.stringify(v))
export function editable(c: Config) {
  const v = copy(c)
  v.Plans ??= []
  v.Monitors = (v.Monitors ?? []).map((p) => {
    const plan = Object.assign(copy(monitorDefaults), p)
    plan.Errors.GroupMaxPercent ??= 0
    return plan
  })
  v.Digest.Groups ??= []
  for (const p of v.Plans) {
    p.Accounts ??= []
    p.Mix ??= defaultMix()
    p.PassiveOnly ??= false
    p.TrialPasses ||= 3
    p.TrialMinutes ||= 5
    p.Min ??= 30
    p.WindowMinutes ??= 5
  }
  for (const s of v.Schemes) {
    s.Disabled ??= []
    s.Gates ??= {}
    for (const k in metrics) s.Gates[k] ??= 0
  }
  return v
}
