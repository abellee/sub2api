import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { quality, type Plan, type Row, type Sample, type State } from '@/api/admin/quality'
import QualityView from '../QualityView.vue'
import { detection, probeEstimate } from './detection'
import PlanFields from './PlanFields.vue'

vi.mock('@/api/client', () => ({ apiClient: {} }))
vi.mock('@/api/admin/groups', () => ({ default: { getAll: async () => [] } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({}) }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('./Candidate.vue', () => ({ default: { template: '<div />' } }))

const start = 1_800_000_000
const point = { Group: 2, Model: 'test', Protocol: 'responses' }
const plan = { ...point, Enabled: true, WindowMinutes: 5, PassiveOnly: true, Pass: 70 } as Plan
const row = {
  ...point,
  Account: 101,
  Name: '测试',
  WindowStart: start,
  PassiveOnly: true,
  Running: false,
  Real: { N: 2, Failures: 1 },
  RealScore: 80,
  RealKnown: true,
  Known: true,
  Score: 80,
  Provisional: true,
  Evidence: { AsOf: start + 60, SameModel: 3.75, Effective: 3.75 },
} as Row

afterEach(() => {
  vi.restoreAllMocks()
  vi.useRealTimers()
})

describe('账号检测进度', () => {
  it('即时检测和计划允许单轮、10 轮和长对话，分开计算糖果和末轮等待', () => {
    const p = {
      ...plan,
      PassiveOnly: false,
      Rounds: 10,
      Tokens: 2048,
      Delay: 10,
      Hold: 120,
      Candy: 'score',
      Prices: [8, 0.4, 40],
    }
    const w = mount(PlanFields, { props: { modelValue: p, schemes: [] } })
    const input = w
      .findAll('label')
      .find((l) => l.text().includes('对话轮次'))!
      .get('input')
    expect(input.attributes('max')).toBeUndefined()
    expect(input.attributes('min')).toBe('1')
    expect(probeEstimate(p)).toMatchObject({ calls: 11, wait: 200 })
    expect(probeEstimate(p, 3)?.cost).toBeCloseTo((3 * ((23040 + 99000 + 32896) * 8 + 28672 * 40)) / 1e6)
    expect(probeEstimate({ ...p, Rounds: 1, Candy: 'off' })).toMatchObject({ calls: 1, wait: 0 })
    const batch = probeEstimate({ ...p, Dubias: true }, 3)!
    expect(batch).toMatchObject({ calls: 42, wait: 200 })
    expect(batch.cost! - probeEstimate(p, 3)!.cost!).toBeCloseTo((9 * (1024 * 8 + 8192 * 40)) / 1e6, 8)
    expect(probeEstimate({ ...p, Rounds: 2 })?.wait).toBe(10)
    expect(probeEstimate({ ...p, Rounds: 300 })?.calls).toBe(301)
    for (const Rounds of [0, -3, 1.5]) expect(probeEstimate({ ...p, Rounds })).toBeUndefined()
  })

  it('实时建议只列现有账号，按使用顺序展示，筛选后保留顺位，同步延迟时隐藏建议', async () => {
    vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] })
    vi.setSystemTime((start + 60) * 1000)
    const first = {
      ...row,
      Provisional: false,
      Recommendation: { Action: 'use', Label: '优先使用', Priority: 1, Basis: '已达标' },
    }
    const state = {
      Config: { Plans: [plan], Schemes: [], Digest: { Days: 7 } },
      Synced: start + 60,
      Results: [],
      Reports: [],
      Actions: [],
      Running: {},
      Rows: [
        first,
        {
          ...first,
          Account: 102,
          Score: 98,
          Recommendation: { Action: 'backup', Label: '仅作备用', Priority: 2, Basis: '限流' },
        },
        { ...first, Account: 103, Inactive: true },
        { ...first, Account: 0 },
      ],
    } as State
    vi.spyOn(quality, 'read').mockResolvedValue(state)
    vi.spyOn(quality, 'series').mockResolvedValue([])
    const view = mount(QualityView, { global: { stubs: { Icon: true, teleport: true } } })
    try {
      await flushPromises()
      expect(view.get('tbody').text()).toContain('优先使用')
      await view
        .findAll('nav button')
        .find((b) => b.text() === '使用建议')!
        .trigger('click')
      expect(view.findAll('tbody tr')).toHaveLength(2)
      expect(view.get('tbody tr').text()).toContain('#101')
      await view.get('[aria-label="搜索账号"]').setValue('#102')
      expect(view.get('tbody').text()).toContain('仅作备用')
      expect(view.get('tbody').text()).toContain('第 2 位')
      await vi.advanceTimersByTimeAsync(90000)
      expect(view.get('tbody').text()).toContain('同步延迟，暂不推荐')
      expect(view.get('tbody').text()).not.toContain('仅作备用')
    } finally {
      view.unmount()
    }
  })

  it('按每个计划的时长区分采集、汇总、间隔和连续轮次', () => {
    const at = start + 300
    expect(detection(row, plan, at, at).phase).toBe('closing')
    expect(detection(row, { ...plan, WindowMinutes: 30 }, at, at).phase).toBe('collecting')
    const next = { ...row, WindowStart: at + 60, Reference: { Known: false }, Evidence: { AsOf: at } } as Row
    expect(detection(next, plan, at, at)).toMatchObject({ phase: 'waiting', previous: true })
    expect(detection({ ...next, WindowStart: at }, plan, at, at)).toMatchObject({
      phase: 'collecting',
      previous: true,
    })
    expect(
      detection(
        { ...next, RealKnown: false, Evidence: { ...row.Evidence!, AsOf: at + 60, Effective: 0 } },
        plan,
        at + 60,
        at + 60,
      ).previous,
    ).toBe(false)
  })

  it('主动对话和真实采集分别显示，停止同步后不再误报运行', () => {
    const active = { ...row, PassiveOnly: false, Running: true }
    const mixed = { ...plan, PassiveOnly: false }
    expect(detection(active, mixed, start, start)).toMatchObject({ phase: 'collecting', probing: true })
    expect(detection(active, mixed, start, start + 90)).toMatchObject({ phase: 'late', probing: false })
    expect(detection(row, plan, 0, start).phase).toBe('pending')
    expect(detection(row, { ...plan, Enabled: false }, start, start).phase).toBe('off')
  })

  it('查看单个账号的记录后回到概览，原有筛选和观察范围保持不变', async () => {
    const state = {
      Config: { Plans: [plan], Schemes: [], Digest: { Days: 7 } },
      Synced: start,
      Reports: [],
      Results: [],
      Running: {},
      Rows: [row, { ...row, Account: 102, Score: 0 }, { ...row, Account: 103, Inactive: true }],
    } as State
    vi.spyOn(quality, 'read').mockResolvedValue(state)
    vi.spyOn(quality, 'series').mockResolvedValue([])
    const view = mount(QualityView, { global: { stubs: { Icon: true, teleport: true } } })
    try {
      await flushPromises()
      const count = () => view.get('.stat-value').text()
      expect(count()).toBe('2')
      expect(view.findAll('.stat-value')[1].text()).toBe('—')
      const diagnosis = view.findAll('button').find((b) => b.text() === '分组排查')!
      await diagnosis.trigger('click')
      expect(view.get('form').text()).toContain('开始排查')
      expect(view.find('[aria-label="搜索账号"]').exists()).toBe(false)
      expect(view.find('.stat-value').exists()).toBe(false)
      await view.findAll('button').find((b) => b.text() === '账号排名')!.trigger('click')
      expect(view.text()).not.toContain('平均总耗时')
      await view.get('tbody button').trigger('click')
      expect(view.get('[role="dialog"]').text()).toContain('平均总耗时')
      expect(view.get('tbody').text()).not.toContain('平均总耗时')
      expect(view.text()).toContain('报错率')
      expect(count()).toBe('2')
      await view
        .findAll('[role="dialog"] button')
        .find((b) => b.text() === '检测记录')!
        .trigger('click')
      expect(view.find('[role="dialog"]').exists()).toBe(false)
      expect(view.get<HTMLInputElement>('[aria-label="搜索账号"]').element.value).toBe('#101')
      await view.get('nav button').trigger('click')
      expect(count()).toBe('2')
      await view.get('[aria-label="搜索账号"]').setValue('#102')
      expect(count()).toBe('1')
      expect(view.text()).toContain('已筛选，共 2 个')
      await view
        .findAll('button')
        .find((b) => b.text() === '清空筛选')!
        .trigger('click')
      expect(count()).toBe('2')
    } finally {
      view.unmount()
    }
  })

  it('详情弹窗可切换同一账号的计划，关闭后不保留上一计划或继续读取趋势', async () => {
    const other = { ...row, Model: 'another', Score: 90 }
    const state = {
      Config: { Plans: [plan, { ...plan, Model: other.Model }], Schemes: [], Digest: { Days: 7 } },
      Synced: start,
      Reports: [],
      Results: [],
      Running: {},
      Rows: [row, other],
    } as State
    const read = vi.spyOn(quality, 'read').mockResolvedValue(state)
    const series = vi.spyOn(quality, 'series').mockResolvedValue([])
    const view = mount(QualityView, { global: { stubs: { Icon: true, teleport: true } } })
    try {
      await flushPromises()
      const button = view.get('.q-accounts [aria-haspopup="dialog"]')
      await button.trigger('click')
      const select = '[aria-label="切换检测计划"]'
      const options = view.get(select).findAll('option')
      expect(options).toHaveLength(2)
      await view.get(select).setValue(options[0].element.value)
      expect(series).toHaveBeenLastCalledWith(expect.objectContaining({ Model: 'another' }))
      document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
      await flushPromises()
      expect(view.find('[role="dialog"]').exists()).toBe(false)
      expect(document.body.classList.contains('modal-open')).toBe(false)
      read.mockResolvedValue({ ...state, Synced: start + 30 })
      await view.get('header button').trigger('click')
      await flushPromises()
      expect(series).toHaveBeenCalledTimes(2)
      await button.trigger('click')
      expect(series).toHaveBeenLastCalledWith(expect.objectContaining({ Model: 'test' }))
      await view.get('.modal-header button').trigger('click')
      expect(view.find('[role="dialog"]').exists()).toBe(false)
    } finally {
      view.unmount()
    }
  })

  it('概览按账号去重，默认画真实分，倒计时和样本提示随轮次更新', async () => {
    vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] })
    vi.setSystemTime((start + 60) * 1000)
    const state = {
      Config: { Plans: [plan, { ...plan, Group: 3 }], Schemes: [], Digest: { Days: 7 } },
      Synced: start + 60,
      Reports: [],
      Results: [],
      Running: { failed: false },
      Rows: [row, { ...row, Group: 3 }],
    } as State
    const read = vi.spyOn(quality, 'read').mockResolvedValue(state)
    const series = vi
      .spyOn(quality, 'series')
      .mockResolvedValue([{ At: start + 60, Real: 80, RealKnown: true, Known: false } as Sample])
    const view = mount(QualityView, { global: { stubs: { Icon: true, teleport: true } } })
    try {
      await flushPromises()
      expect(view.findAll('.stat-value').at(-1)?.text()).toBe('1')
      expect(series).not.toHaveBeenCalled()
      expect(view.get('[aria-label="筛选分组"]').element).toHaveProperty('value', '2')
      await view.get('[aria-label="筛选分组"]').setValue('3')
      expect(view.findAll('tbody tr')).toHaveLength(1)
      await view.get('tbody button').trigger('click')
      await flushPromises()
      expect(series).toHaveBeenCalledWith(expect.objectContaining({ Group: 3 }))
      expect(view.get('[role="dialog"]').text()).toContain('真实流量采集中')
      expect(view.findAll('.q-accounts tbody tr')).toHaveLength(1)
      expect(view.find('.q-accounts [role="img"]').exists()).toBe(false)
      expect(view.text()).toContain('本轮剩余 04:00')
      expect(view.text()).toContain('本组有效请求 3 次')
      expect(view.text()).toContain('同模型折算 3.75 次')
      expect(view.text()).toContain('样本较少，仅供参考')
      expect(view.text()).toContain('有效评分 0 个')
      expect(view.get('[role="img"] [title]').attributes('title')).toContain('80.0 分')
      await vi.advanceTimersByTimeAsync(1000)
      expect(view.text()).toContain('本轮剩余 03:59')
      expect(read).toHaveBeenCalledTimes(1)
      expect(view.find('[aria-label="K 线指标"]').exists()).toBe(false)

      const at = start + 300
      vi.setSystemTime(at * 1000)
      read.mockResolvedValue({ ...state, Synced: at, Rows: [{ ...row, Group: 3, WindowStart: at + 60 }] })
      series.mockRejectedValueOnce(new Error('offline'))
      await vi.advanceTimersByTimeAsync(1000)
      await view.get('header button').trigger('click')
      await flushPromises()
      expect(view.text()).toContain('距下轮 00:59')
      expect(view.text()).toContain('上轮结果')
      expect(view.findAll('.stat-value').at(-1)?.text()).toBe('0')
      expect(view.get('[role="alert"]').text()).toContain('保留上次结果')
      expect(view.get('[role="img"] [title]').attributes('title')).toContain('80.0 分')
      await view.get('[role="alert"] button').trigger('click')
      await flushPromises()
      expect(view.find('[role="alert"]').exists()).toBe(false)
    } finally {
      view.unmount()
    }
  })
})
