import { describe, it, expect, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { suggestions, grouped, success, cache, effect, daysTo } from './analysis'
import type { State, Report, Advice, Summary } from '@/api/admin/quality'
import Daily from './Daily.vue'
import AdviceList from './AdviceList.vue'
vi.mock('@/api/client', () => ({ apiClient: {} }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({}) }))
const point = { Group: 2, Account: 11, Model: 'test', Protocol: 'responses' }
const base = {
  ...point,
  Runs: 1,
  Calls: 2,
  Scored: 1,
  Score: 90,
  Standard: 82,
  Cost: 2,
  Wrong: 1,
  Unknown: 0,
  Real: {
    N: 9,
    Failures: 1,
    Client: 40,
    Platform: 2,
    Unknown: 3,
    Input: 30,
    Read: 0,
    First: 500,
    Tail: 800,
    Slow: 0,
    Retries: 0,
  },
} as Summary
const a = {
  ...point,
  ID: 'a',
  Day: '2026-12-10',
  Text: '待复核',
  Status: 'pending',
  Changed: 0,
  Action: 'candy',
} as Advice
const d = { Day: a.Day, Entries: [base], Total: base, Advice: [a], Budget: 10, CandyCalls: 1 } as Report
const accepted = { ...a, Status: 'accepted', Changed: Date.parse('2026-12-11T10:00:00Z') / 1000 }
const state = { Reports: [d], Actions: [], Local: true } as State
const name = () => '测试分组'
describe('质量日报和建议', () => {
  it('合并日报待办与处理记录，按相同接口和采纳后的完整日比较', () => {
    expect(suggestions([d], [])).toEqual([a])
    expect(suggestions([d], [accepted])).toEqual([accepted])
    const sameDay = { ...d, Day: '2026-12-11' },
      other = { ...d, Day: '2026-12-13', Entries: [{ ...base, Protocol: 'chat' }] }
    expect(effect([other, sameDay, d], accepted).after).toBeUndefined()
    expect(effect([other, { ...d, Day: '2026-12-12' }, sameDay, d], accepted).day).toBe('2026-12-12')
    expect(daysTo('2026-01-01', 1)).toBe('2025-12-31')
  })
  it('零缓存和全部上游失败均保留零值，无可计请求不计分', () => {
    const [g] = grouped([base, { ...base, Scored: 0, Real: { ...base.Real, N: 0, Failures: 10 } }])
    expect(g.rank).toBe(82)
    expect(g.accounts.size).toBe(1)
    expect(success(g.real)).toBe(45)
    expect(cache(g.real)).toBe(0)
    expect(success({ ...g.real, N: 0 })).toBe(0)
    expect(success({ ...g.real, N: 0, Failures: 0 })).toBeUndefined()
  })
  it('有样本时切换日报七项并核对结果', async () => {
    const w = mount(Daily, {
      props: { state, name, config: { Webhook: '', Groups: [] } as State['Config']['Digest'], groups: [] },
    })
    for (const [label, result] of Object.entries({
      每日总结: '90.0%',
      分组排名: '82.0',
      账号变化: '无前日样本',
      异常分析: '待复核',
      调度效果: '100.0%',
      检测成本: '20.0%',
      历史日报: a.Day,
    })) {
      await w
        .findAll('button')
        .find((b) => b.text() === label)!
        .trigger('click')
      expect(w.text()).toContain(result)
    }
  })
  it('仅真实流量的日报按本组真实分排名', async () => {
    const item = { ...base, Scored: 0, Runs: 0, RealGrade: { Known: true, Score: 86.7 } }
    const data = { ...state, Reports: [{ ...d, Total: item, Entries: [item] }] } as State
    const w = mount(Daily, {
      props: {
        state: data,
        name,
        config: { Webhook: '', Groups: [] } as State['Config']['Digest'],
        groups: [],
      },
    })
    expect(w.text()).toContain('86.7')
    await w
      .findAll('button')
      .find((b) => b.text() === '分组排名')!
      .trigger('click')
    expect(w.text()).toContain('按真实均分排名')
    expect(w.text()).toContain('86.7')
  })
  it('建议可查看、采纳和追踪，显示正确基准日', async () => {
    const w = mount(AdviceList, { props: { state, name, day: '' } })
    expect(w.text()).toContain(a.Text)
    await w.setProps({
      state: { ...state, Actions: [accepted], Reports: [{ ...d, Day: '2026-12-13', Advice: [] }, d] },
    })
    await w
      .findAll('button')
      .find((b) => b.text().startsWith('采纳后表现'))!
      .trigger('click')
    expect(w.text()).toContain('2026-12-13')
    expect(w.text()).toContain('90.0%')
  })
})
