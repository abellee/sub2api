import { mount } from '@vue/test-utils'
import { reactive } from 'vue'
import { describe, expect, it, vi } from 'vitest'
import { defaultMix, editable, metrics, type Row, type Config, type State } from '@/api/admin/quality'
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
  it('按计划分别排名，排除停用账号，低样本仍排真实名次', () => {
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
      [undefined, 2],
      [1, 1],
    ])
    const w = mount(TrafficComparison, { props: { rows, name: String } })
    expect(w.text()).toContain('比主动排名低 1 位')
    expect(w.text()).toContain('0.0%')
  })
  it('合格线只标色，综合排名包含零分，按维度重排时保留综合名次和无数据账号', async () => {
    const rows = [
      {
        ...row,
        pass: 70,
        Score: 70,
        Provisional: true,
        Evidence: { ...row.Evidence!, SameModel: 1, Metrics: { first: 400 } },
      },
      {
        ...row,
        pass: 70,
        Account: 2,
        Score: 0,
        RealScore: 0,
        Evidence: { ...row.Evidence!, Metrics: { first: 200 } },
      },
      {
        ...row,
        pass: 70,
        Account: 3,
        Known: false,
        ActiveKnown: false,
        RealKnown: false,
        Evidence: undefined,
      },
    ]
    expect(compareRanks(rows).map((v) => v.rank)).toEqual([1, 2, undefined])
    expect(compareRanks(rows, 'first').map((v) => v.r.Account)).toEqual([2, 1, 3])
    const w = mount(TrafficComparison, { props: { rows, name: String } })
    const scores = w.findAll('strong')
    expect(scores[0].classes()).toContain('text-emerald-600')
    expect(scores[1].classes()).toContain('text-red-600')
    expect(scores[1].text()).toContain('0.0')
    expect(w.text()).toContain('暂无评分')
    expect(w.text()).toContain('样本较少')
    await w.get('select').setValue('first')
    expect(w.get('tbody tr').text()).toContain('综合排名 #2')
  })
  it('按本组历史复用率排序，零命中排在未知之前', () => {
    const rows = [
      row,
      { ...row, Account: 2, Real: { ...row.Real, ReuseSum: 0, ReuseSamples: 1 } },
      { ...row, Account: 3, Real: { ...row.Real, ReuseSum: 190, ReuseSamples: 2 } },
    ]
    expect(compareRanks(rows, 'reuse').map((v) => v.r.Account)).toEqual([3, 2, 1])
    const w = mount(TrafficComparison, { props: { rows, name: String } })
    expect(w.text()).toContain('本组历史复用 95.00% · 2 次')
  })
  it('波动小的排在前面，样本不足和旧数据不排名', async () => {
    function entry(id: number, n: number, max: number) {
      const range = { N: n, Min: 60, Max: max }
      const Variation = { First: range, Cache: range, Reuse: range, Speed: range, Visible: range }
      return { ...row, Account: id, Real: { ...row.Real, Variation } }
    }
    const rows = [row, entry(2, 2, 95), entry(3, 4, 60), entry(4, 1, 60)]
    for (const k of ['First', 'Cache', 'Reuse', 'Speed'] as const)
      expect(compareRanks(rows, k).map((v) => [v.r.Account, v.rank])).toEqual([
        [3, 1],
        [2, 2],
        [1, undefined],
        [4, undefined],
      ])
    const w = mount(TrafficComparison, { props: { rows, name: String } })
    await w.get('select').setValue('Cache')
    expect(w.get('tbody tr').text()).toContain('续轮缓存率 0.00 百分点')
    expect(w.text()).toContain('样本不足')
  })
  it('首轮缺少缓存时显示零分，并保留缺少实测值的标记', () => {
    const first = {
      ...row,
      Evidence: { ...row.Evidence!, Metrics: { first: 300 }, Parts: { first: 100, cache: 0 } },
    }
    const w = mount(TrafficComparison, { props: { rows: [first], name: String } })
    expect(w.get('details').text()).toContain('续轮缓存率 · 无数据，按 0.0 分')
    expect(w.get('details').text()).toContain('首字中位 · 100.0 分')
  })
  it('评分方案可调整五项波动及复用率，标出计分来源', async () => {
    const scheme = {
      Name: '测试方案',
      Weights: Object.fromEntries(Object.keys(metrics).map((k) => [k, k === 'first' ? 100 : 0])),
      Bounds: Object.fromEntries(Object.keys(metrics).map((k) => [k, [0, 100]])),
    }
    const config = reactive(editable({ Plans: [], Schemes: [scheme], Digest: {} } as unknown as Config))
    const w = mount(Strategies, {
      props: { config, state: { Defaults: config } as State, groups: [], section: 'score', index: 0 },
    })
    for (const k of [
      'firstSpread',
      'visibleSpread',
      'cacheSpread',
      'reuseSpread',
      'speedSpread',
      'reuse',
      'minReuse',
    ]) {
      const field = w.get('input[aria-label="' + metrics[k] + '权重"]')
      await field.setValue('2')
      expect(config.Schemes[0].Weights[k]).toBe(2)
    }
    await w.get('input[aria-label="首字中位 · ms权重"]').setValue('86')
    expect(w.text()).toContain('合计 100.00%')
    expect(w.text()).toContain('读缓存量占上轮输入的比例')
    expect(w.text()).toContain('仅主动检测')
    expect(w.text()).toContain('越小越好')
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
