import { expect, it } from 'vitest'
import { checkRewards, createPreviewPool, defaultRewards } from '../rewards'

it('区间包含两端，允许固定金额，不能交叠、超额或多于两位小数', () => {
  const rewards = defaultRewards()
  const first = rewards.ranges[0]
  first.min = first.max
  expect(checkRewards(rewards).error).toBe('')
  first.max = rewards.ranges[1].min
  expect(checkRewards(rewards).error).toContain('重叠')
  first.max = 0.001
  expect(checkRewards(rewards).error).toContain('两位小数')
  first.max = 0.09
  expect(checkRewards(rewards).error).toContain('最低金额')
  first.max = 0.1
  rewards.budget = 2.49
  expect(checkRewards(rewards).error).toContain('超过本期')
  rewards.budget = 0
  expect(checkRewards(rewards).error).toContain('大于 0')
})

it('概率按空投规则逐档独立判定，不要求概率之和为 100%', () => {
  const rewards = defaultRewards()
  rewards.ranges[2].probability = 5.0001
  expect(checkRewards(rewards).error).toBe('')
  rewards.ranges[2].probability = 0.00001
  expect(checkRewards(rewards).error).toContain('四位小数')
  rewards.ranges[2].probability = 0.0001
  expect(checkRewards(rewards)).toEqual({ error: '', chance: 95.0001, empty: null })
  const draw = (ticket: number) => createPreviewPool(rewards, () => ticket).draw()
  expect(draw(0)).toBe(0.01)
  expect(draw(0.7)).toBe(0)
  expect(draw(0.95)).toBe(0)
  expect(draw(0.950001)).toBe(0)
  const ordered = createPreviewPool({ budget: 1, ranges: [{ min: 0.1, max: 0.1, probability: 25 }, { min: 0.2, max: 0.2, probability: 70 }] }, () => 0.5)
  expect(ordered.draw()).toBe(0.2)
})

it('连续预览只在剩余额度内抽取，低于档位下限不再出奖', () => {
  const pool = createPreviewPool({ budget: 0.29, ranges: [{ min: 0.1, max: 0.16, probability: 100 }] }, () => 0.999999)
  expect(pool.remaining).toBe(0.29)
  expect(pool.draw()).toBe(0.16)
  expect(pool.remaining).toBe(0.13)
  expect([pool.draw(), pool.draw()]).toEqual([0.13, 0])
  expect(pool.remaining).toBe(0)
  const fixed = createPreviewPool({ budget: 0.29, ranges: [{ min: 0.1, max: 0.1, probability: 100 }] })
  expect([fixed.draw(), fixed.draw(), fixed.draw()]).toEqual([0.1, 0.1, 0])
  expect(fixed.remaining).toBe(0.09)
})
