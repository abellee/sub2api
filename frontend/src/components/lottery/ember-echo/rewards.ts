import { ref, type InjectionKey } from 'vue'
import { entryCostText, type AirdropEntryCost } from '@/api/airdrop'

export function emberButtonCost(cost?: AirdropEntryCost) {
  return cost && cost.kind !== 'none' && cost.quantity ? `消耗 ${entryCostText(cost)}` : ''
}

export type PreviewPool = ReturnType<typeof createPreviewPool>
export const previewDrawKey: InjectionKey<() => number> = Symbol('emberPreviewDraw')

export interface EmberReceipt {
  amount_cents: number
  paid: boolean
  draw_count?: number
  wins?: number
  max_searches_per_user?: number
  extra_searches_per_user?: number
  allow_extra_search?: boolean
  max_wins_per_user?: number
  won: boolean
  attempt_id?: string
  next_entry_cost?: AirdropEntryCost
  search_blocked_reason?: string
}
export const emberReceiptKey: InjectionKey<Readonly<{ value: EmberReceipt | undefined }>> = Symbol('emberReceipt')

export interface EmberRewards {
  budget: number
  ranges: { min: number; max: number; probability: number }[]
}

export function defaultRewards(): EmberRewards {
  return {
    budget: 100,
    ranges: [
      { min: 0.01, max: 0.1, probability: 70 },
      { min: 0.11, max: 0.5, probability: 25 },
      { min: 0.51, max: 2.5, probability: 5 }
    ]
  }
}

// 与空投一致，概率精确到 0.0001%。金额按分计算。
const units = (value: number, scale: number) => Math.round(value * scale)
function validUnits(value: number, scale: number) {
  const n = units(value, scale)
  return Number.isSafeInteger(n) && n > 0 && n / scale === value
}

export function checkRewards({ budget, ranges }: EmberRewards) {
  const total = ranges.reduce((sum, r) => sum + units(r.probability, 10000), 0)
  const summary = { chance: total / 10000, empty: null as number | null }
  let error = ''
  if (!validUnits(budget, 100) || budget > 999999999) error = '本期发放上限须大于 0，最多保留两位小数。'
  else if (ranges.length > 100) error = '最多可设置 100 档奖励。'
  else if (!ranges.length) error = '请至少添加一个奖励区间。'
  else if (ranges.some(r => !validUnits(r.min, 100) || !validUnits(r.max, 100))) error = '奖励金额须大于 0，最多保留两位小数。'
  else if (ranges.some(r => r.min > r.max)) error = '最低金额不能高于最高金额。'
  else if (ranges.some(r => r.max > budget)) error = '单次奖励不能超过本期发放上限。'
  else if (ranges.some((r, i) => ranges.slice(0, i).some(other => r.min <= other.max && r.max >= other.min))) error = '金额区间包含两端，不能重叠。'
  else if (ranges.some(r => !validUnits(r.probability, 10000))) error = '每档概率须大于 0，最多保留四位小数。'
  return { ...summary, error }
}

// 同一期预览共用余额；概率按空投规则逐档独立判定，按顺序取首个命中的档位。
export function createPreviewPool(rewards: EmberRewards, random = Math.random) {
  const cents = ref(units(rewards.budget, 100))
  function draw() {
    const ticket = Math.floor(random() * 1000000)
    for (const range of rewards.ranges) {
      if (ticket >= units(range.probability, 10000)) continue
      const min = units(range.min, 100)
      const max = Math.min(units(range.max, 100), cents.value)
      if (max < min) return 0
      const amount = min + Math.floor(random() * (max - min + 1))
      cents.value -= amount
      return amount / 100
    }
    return 0
  }
  return { draw, budget: rewards.budget, get remaining() { return cents.value / 100 } }
}
