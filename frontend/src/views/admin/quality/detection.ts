import type { Plan, Row } from '@/api/admin/quality'

export function probeEstimate(p: Plan, count = 1) {
  if (!Number.isSafeInteger(p.Rounds) || p.Rounds < 1) return
  const candy = p.Candy !== 'off'
  const dubias = p.Dubias ? 3 : 0
  const calls = count * (p.Rounds + Number(candy) + dubias)
  const wait = p.Rounds > 2 ? (p.Rounds - 2) * p.Delay + p.Hold : (p.Rounds - 1) * p.Delay
  const [input, , output] = p.Prices
  // Match the plan reservation, using the maximum candy prompt length before submission.
  const tokens = p.Rounds * (p.Tokens + 256 + (p.Rounds - 1) * 1100) + (candy ? 32768 + 128 : 0) + dubias * 1024
  const cost = input > 0 && output > 0
    ? count * (tokens * input + (p.Rounds * 2048 + (Number(candy) + dubias) * 8192) * output) / 1e6
    : undefined
  return { calls, wait, cost }
}

export const planKey = (p: Pick<Plan, 'Group' | 'Model' | 'Protocol'>) =>
  JSON.stringify([p.Group, p.Model, p.Protocol])

const clock = new Intl.DateTimeFormat('zh-CN', {
  timeZone: 'Asia/Shanghai', hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23',
})
export const timeOfDay = (at: number) => clock.format(at * 1000)

export function detection(row: Row, plan: Plan | undefined, synced: number, now: number) {
  const start = row.WindowStart || 0
  const end = start + (plan?.WindowMinutes || 0) * 60
  const asOf = row.Evidence?.AsOf || 0
  // 间隔为零时，上一轮的结束时间也是下一轮的开始时间。
  const closingSample = asOf === start && row.Reference && (row.ActiveSamples || row.Evidence?.Effective || row.RealKnown)
  const previous = !!asOf && (asOf < start || !!closingSample)
  let phase: 'off' | 'pending' | 'late' | 'waiting' | 'closing' | 'collecting'
  if (!plan?.Enabled) phase = 'off'
  else if (!synced || !start) phase = 'pending'
  else if (now - synced >= 90) phase = 'late'
  else if (now < start) phase = 'waiting'
  else if (now >= end) phase = 'closing'
  else phase = 'collecting'

  const label = {
    off: '计划已关闭',
    pending: '等待同步',
    late: '同步延迟',
    waiting: '等待下一轮',
    closing: '本轮汇总中',
    collecting: '真实流量采集中',
  }[phase]
  const probing = row.Running && !row.PassiveOnly && phase !== 'late' && phase !== 'off' && phase !== 'pending'
  return { phase, label, start, end, asOf, previous, probing }
}

export type Detection = ReturnType<typeof detection>
