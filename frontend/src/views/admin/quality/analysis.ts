import {
  same,
  type Live,
  type Summary,
  type Row,
  type Report,
  type Advice,
  type Point,
} from '@/api/admin/quality'
import { spread } from './variation'

export const percent = (a: number, b: number) => (b ? (100 * a) / b : undefined)
export const success = (v: Live) => percent(v.N, v.N + v.Failures)
export const cache = (v: Live) => percent(v.Read, v.Input)
export const reuse = (v?: Live) =>
  v?.ReuseSamples && v.ReuseSum != null ? v.ReuseSum / v.ReuseSamples : undefined
export const first = (v: Live) => (v.N ? v.First / 1000 : undefined)
export const fmt = (n?: number, unit = '', digits = 1) => (n == null ? '—' : n.toFixed(digits) + unit)
export const delta = (n?: number, b?: number, unit = '') =>
  n == null || b == null ? '—' : (n > b ? '+' : '') + fmt(n - b, unit)
export const avg = (values: (number | undefined)[]) => {
  const nums = values.filter((v): v is number => v != null)
  return nums.length ? nums.reduce((a, b) => a + b, 0) / nums.length : undefined
}
export const realGrade = (v?: Summary) => (v?.RealGrade?.Known ? v.RealGrade.Score : undefined)
export const standard = (v?: Summary) => (v?.Scored ? v.Standard : undefined)
export function grouped(entries: (Summary | Row)[]) {
  const groups = new Map<
    number,
    {
      id: number
      accounts: Set<number>
      scores: number[]
      norm: number[]
      traffic: number[]
      real: Live
      wrong: number
    }
  >()
  for (const e of entries) {
    const g = groups.get(e.Group) ?? {
      id: e.Group,
      accounts: new Set<number>(),
      scores: [] as number[],
      norm: [] as number[],
      traffic: [] as number[],
      real: {
        N: 0,
        Failures: 0,
        First: 0,
        Tail: 0,
        Client: 0,
        Platform: 0,
        Unknown: 0,
        Slow: 0,
        Retries: 0,
        Input: 0,
        Read: 0,
      },
      wrong: 0,
    }
    g.accounts.add(e.Account)
    if ('Scored' in e) {
      if (e.RealGrade?.Known) g.traffic.push(e.RealGrade.Score)
      if (e.Scored) {
        g.scores.push(e.Score)
        g.norm.push(e.Standard)
      }
      g.wrong += e.Wrong
    } else {
      if (e.Known && !e.Provisional) g.scores.push(e.Score)
      if (e.Last?.Candy === 'wrong') g.wrong++
    }
    const v = e.Real
    for (const k of [
      'N',
      'Failures',
      'Client',
      'Platform',
      'Unknown',
      'Slow',
      'Retries',
      'Input',
      'Read',
    ] as const)
      g.real[k] += v[k]
    g.real.First += v.N * v.First
    groups.set(e.Group, g)
  }
  return [...groups.values()]
    .map((g) => {
      if (g.real.N) g.real.First /= g.real.N
      return {
        ...g,
        score: avg(g.scores),
        realScore: avg(g.traffic),
        rank: avg(g.norm.length ? g.norm : g.scores),
      }
    })
    .sort((a, b) => (b.rank ?? -1) - (a.rank ?? -1))
}
export function dayOf(at: number) {
  return new Date((at + 28800) * 1000).toISOString().slice(0, 10)
}
export function daysTo(day: string, n: number) {
  return new Date(Date.parse(day) - 86400000 * n).toISOString().slice(0, 10)
}
export function suggestions(reports: Report[], actions: Advice[]) {
  const byID = new Map(reports.flatMap((r) => r.Advice).map((a) => [a.ID, a]))
  for (const a of actions) byID.set(a.ID, a)
  return [...byID.values()].sort((a, b) => b.Day.localeCompare(a.Day) || b.Changed - a.Changed)
}
export function entry(d: Report | undefined, p: Point) {
  return d?.Entries.find((e) => same(e, p))
}
export function effect(reports: Report[], a: Advice) {
  const before = entry(
    reports.find((r) => r.Day === a.Day),
    a,
  )
  const after = reports
    .filter((d) => d.Day > dayOf(a.Changed))
    .map((d) => ({ day: d.Day, item: entry(d, a) }))
    .find((v) => v.item && (v.item.Scored || v.item.Real.N + v.item.Real.Failures))
  return { before, after: after?.item, day: after?.day }
}
export function anomalies(e: Summary) {
  const items: string[] = []
  if (e.Wrong) items.push('糖果答错 ' + e.Wrong + ' 次')
  if (e.Errors) items.push('检测错误 ' + e.Errors + ' 次')
  else if (e.Last?.Error) items.push(e.Last.Error)
  if (e.Last?.Data?.fingerprint === 0) items.push('模型与指纹综合核验未通过')
  if (e.Last?.Similar?.length) items.push('指纹相似 #' + e.Last.Similar.join('、#'))
  if (e.Last && e.Last.Data?.inflation > 1.3) items.push('Token 膨胀 ' + fmt(e.Last.Data.inflation, ' 倍', 2))
  if (e.Real.Slow) items.push('首字超 30 秒 ' + e.Real.Slow + ' 次')
  if (e.Real.Failures) items.push('上游失败 ' + e.Real.Failures + ' 次')
  return items
}

export const minSameModel = 5
export type ComparisonRow = Row & { pass?: number }
export function scoreColor(score: number, pass?: number) {
  if (pass == null) return 'text-slate-500 dark:text-slate-400'
  return score >= pass ? 'text-emerald-600 dark:text-emerald-400' : 'text-red-600 dark:text-red-400'
}
export const variationDimensions = {
  First: '本组首字波动',
  Cache: '本组续轮缓存率波动',
  Reuse: '本组历史复用率波动',
  Speed: '本组输出速度波动',
}
export const dimensions = {
  score: '综合分',
  real: '真实分',
  active: '主动分',
  first: '首字耗时',
  tail: '首字长尾',
  duration: '平均总耗时',
  cache: '续轮缓存',
  reuse: '本组历史上下文复用率',
  success: '成功率',
  speed: '输出速度',
  load: '负载分',
  ...variationDimensions,
}
export type Dimension = keyof typeof dimensions
export function compareRanks(rows: ComparisonRow[], dimension: Dimension = 'score') {
  const groups = new Map<string, ComparisonRow[]>()
  for (const r of rows) {
    if (r.Inactive) continue
    const key = JSON.stringify([r.Group, r.Model, r.Protocol])
    const list = groups.get(key) ?? []
    list.push(r)
    groups.set(key, list)
  }
  return [...groups.values()].flatMap((group) => {
    const ranked = (value: (r: Row) => number | undefined, lower = false) => {
      const values = group.map(value).filter((v): v is number => v != null)
      values.sort((a, b) => (lower ? a - b : b - a))
      const ranks = new Map<number, number>()
      values.forEach((v, i) => {
        if (!ranks.has(v)) ranks.set(v, i + 1)
      })
      return (r: Row) => {
        const v = value(r)
        return v == null ? undefined : ranks.get(v)
      }
    }
    const score = ranked((r) => (r.Known && !r.Provisional ? r.Score : undefined))
    const active = ranked((r) => (r.ActiveKnown && !r.PassiveOnly ? r.Active : undefined))
    const real = ranked((r) => (r.RealKnown ? r.RealScore : undefined))
    const rankings = { score, active, real }
    function rankBy(key: Dimension) {
      switch (key) {
        case 'score':
        case 'active':
        case 'real':
          return rankings[key]
        case 'reuse':
          return ranked((r) => reuse(r.Real))
        case 'load':
          return ranked((r) => (r.Load && r.Known && !r.PassiveOnly ? r.LoadScore : undefined))
        case 'First':
        case 'Cache':
        case 'Reuse':
        case 'Speed':
          return ranked((r) => spread(r.Real?.Variation?.[key]), true)
        default:
          return ranked(
            (r) => r.Evidence?.Metrics?.[key],
            key === 'first' || key === 'tail' || key === 'duration',
          )
      }
    }
    const rank = rankBy(dimension)
    return group
      .map((r) => ({ r, score: score(r), active: active(r), real: real(r), rank: rank(r) }))
      .sort(
        (a, b) =>
          (a.rank ?? Infinity) - (b.rank ?? Infinity) || (a.score ?? Infinity) - (b.score ?? Infinity),
      )
  })
}
export function confidence(row: Row) {
  const e = row.Evidence
  if (!e?.Effective) return '无样本'
  if (!e.SameModel && e.Sources?.[3]) return '仅其他模型成功率'
  if (e.SameModel < minSameModel) return '样本较少'
  return e.Confidence >= 0.99 ? '高' : e.Confidence >= 0.5 ? '中' : '低'
}
