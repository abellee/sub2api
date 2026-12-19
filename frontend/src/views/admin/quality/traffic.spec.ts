import { mount } from '@vue/test-utils'
import { reactive } from 'vue'
import { describe, expect, it, vi } from 'vitest'
import { defaultMix, editable, type Row, type Config, type State } from '@/api/admin/quality'
import Strategies from './Strategies.vue'
import TrafficComparison from './TrafficComparison.vue'
import { compareRanks } from './analysis'
vi.mock('@/api/client', () => ({ apiClient: {} }))
vi.mock('@/api/admin/accounts', () => ({ default: {} }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({}) }))
const row = {
  Group: 94,
  Model: 'm',
  Protocol: 'responses',
  Account: 1,
  Active: 85,
  ActiveKnown: true,
  RealScore: 70,
  RealKnown: true,
  Known: true,
  Score: 77,
  Evidence: {
    AsOf: 300,
    Metrics: { cache: 0 },
    Windows: [1, 2, 3, 7],
    Sources: [1, 3, 3, 0],
    SameModel: 6,
    Effective: 6,
    Confidence: 0.3,
  },
} as Row

describe('真实流量评分', () => {
  it('按计划分别排名，排除停用账号，低样本不排真实名次', () => {
    const rows = [
      row,
      { ...row, Account: 2, RealScore: 90, Active: 72 },
      { ...row, Group: 2 },
      { ...row, Account: 3, Inactive: true },
      { ...row, Account: 4, PassiveOnly: true, Evidence: undefined },
    ]
    expect(compareRanks(rows).map((v) => [v.active, v.real])).toEqual([
      [1, 2],
      [2, 1],
      [undefined, undefined],
      [1, 1],
    ])
    const w = mount(TrafficComparison, { props: { rows, name: String } })
    expect(w.text()).toContain('比主动排名低 1 位')
    expect(w.text()).toContain('0.0%')
  })
  it('旧计划保留主动检测，关闭后保留设置和评估开关，隐藏轮次费用', async () => {
    const config = reactive(
      editable({
        Plans: [{ Group: 94, Enabled: true, Accounts: [1], Min: 5, Prices: [8, 0.4, 40] }],
        Schemes: [],
        Digest: {},
      } as unknown as Config),
    )
    const plan = config.Plans[0]
    expect(plan.Mix).toEqual(defaultMix())
    const w = mount(Strategies, {
      props: { config, state: {} as State, groups: [], section: 'detect', index: 0 },
    })
    const toggle = w
      .findAll('label')
      .find((v) => v.text() === '主动检测')!
      .get('input')
    expect(w.text()).toContain('每日调用上限')
    await toggle.setValue(false)
    expect(plan.PassiveOnly).toBe(true)
    expect(plan.Enabled).toBe(true)
    expect(w.text()).toContain('真实分占 100%')
    expect(w.text()).not.toContain('糖果测试')
    expect(w.text()).not.toContain('每日调用上限')
    await toggle.setValue(true)
    expect(plan.Min).toBe(5)
    expect(plan.Prices).toEqual([8, 0.4, 40])
    expect(plan.Accounts).toEqual([1])
  })
})
