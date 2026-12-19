import {
  same,
  type Live,
  type Summary,
  type Row,
  type Report,
  type Advice,
  type Point,
} from '@/api/admin/quality'
export const percent = (a: number, b: number) => (b ? (100 * a) / b : undefined)
export const success = (v: Live) => percent(v.N, v.N + v.Failures)
export const cache = (v: Live) => percent(v.Read, v.Input)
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
      if (e.Known) g.scores.push(e.Score)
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
  if (e.Last?.Data?.fingerprint === 0) items.push('指纹或模型变化')
  if (e.Last?.Similar?.length) items.push('指纹相似 #' + e.Last.Similar.join('、#'))
  if (e.Last && e.Last.Data?.inflation > 1.3) items.push('Token 膨胀 ' + fmt(e.Last.Data.inflation, ' 倍', 2))
  if (e.Real.Slow) items.push('首字超 30 秒 ' + e.Real.Slow + ' 次')
  if (e.Real.Failures) items.push('上游失败 ' + e.Real.Failures + ' 次')
  return items
}

export const minSameModel = 5
export function compareRanks(rows: Row[]) {
  const groups = new Map<string, Row[]>()
  for (const r of rows) {
    if (r.Inactive) continue
    const key = JSON.stringify([r.Group, r.Model, r.Protocol])
    const list = groups.get(key) ?? []
    list.push(r)
    groups.set(key, list)
  }
  return [...groups.values()].flatMap((group) => {
    const ranked = (key: 'Active' | 'RealScore', available: (r: Row) => boolean) => {
      const list = group.filter(available).sort((a, b) => b[key] - a[key])
      const ranks = new Map<number, number>()
      list.forEach((r, i) => {
        if (!ranks.has(r[key])) ranks.set(r[key], i + 1)
      })
      return (r: Row) => (available(r) ? ranks.get(r[key]) : undefined)
    }
    const active = ranked('Active', (r) => r.ActiveKnown && !r.PassiveOnly)
    const real = ranked('RealScore', (r) => r.RealKnown && (r.Evidence?.SameModel ?? 0) >= minSameModel)
    return group.map((r) => ({ r, active: active(r), real: real(r) }))
  })
}
export function confidence(row: Row) {
  const e = row.Evidence
  if (!e?.Effective) return '无样本'
  if (e.SameModel < minSameModel) return '样本不足'
  return e.Confidence >= 0.99 ? '高' : e.Confidence >= 0.5 ? '中' : '低'
}
