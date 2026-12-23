import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import Candidate from './Candidate.vue'
import { quality, type State, type Variation } from '@/api/admin/quality'

vi.mock('@/api/client', () => ({ apiClient: {} }))
vi.mock('@/api/admin/accounts', () => ({ default: {} }))
vi.mock('@/api/admin/iqDetection', () => ({}))
const showError = vi.hoisted(() => vi.fn())
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError }) }))

afterEach(() => { vi.restoreAllMocks() })

const sample: Variation = {
  First: { N: 3, Min: 120, Max: 520, MinRound: 2, MaxRound: 3 },
  Visible: { N: 3, Min: 150, Max: 600 },
  Speed: { N: 3, Min: 35, Max: 55 },
  Reuse: { N: 2, Min: 90, Max: 99 },
  Cache: { N: 2, Min: 80, Max: 93 },
}

async function prepare(variation?: Variation, rounds = 3, minimum?: number, samples = 0) {
  vi.spyOn(window, 'confirm').mockReturnValue(true)
  const post = vi.spyOn(quality, 'post').mockResolvedValue('job')
  const state = {
    Plan: { Rounds: rounds, Protocol: 'responses', Candy: 'off', Pass: 70, High: 90, Model: 'm', Prices: [0, 0, 0] },
    Config: { Plans: [], Schemes: [] },
    Rows: [],
    Results: [{
      ID: 'job', Known: true, Score: 95, Cost: 0,
      Data: { cache: 94.5, reuseSpread: 9 }, Parts: { reuseSpread: 70 },
      Turns: Array.from({ length: rounds }, () => ({})), MinReuse: minimum,
      ReuseSamples: samples, Variation: variation,
    }],
  } as unknown as State
  const w = mount(Candidate, { props: { state, groups: [] } })
  await w.get('input[placeholder="供应商 / 线路"]').setValue('test')
  await w.get('input[type=url]').setValue('https://example.invalid')
  await w.get('textarea').setValue('fixture')
  return { w, post }
}

it.each([true, false])('独立检测默认勾选 Dubias，确认次数与提交选项一致 %s', async (enabled) => {
  const { w, post } = await prepare()
  const checkbox = w.findAll('label').find((l) => l.text() === 'Dubias 指纹检测')!.get('input')
  expect(checkbox.element.checked).toBe(true)
  if (!enabled) await checkbox.setValue(false)
  await w.get('button.btn-primary').trigger('click')
  await flushPromises()
  expect(window.confirm).toHaveBeenCalledWith(expect.stringContaining(enabled ? '最多 6 次' : '最多 3 次'))
  expect(post.mock.calls[0][1]).toMatchObject({ Job: { Plan: { Dubias: enabled } } })
})

describe('即时检测历史复用筛选', () => {
  it.each([
    ['90', 89, 2, '最低历史复用率低于 90%'],
    ['90', 90, 2, '加入账号管理'],
    ['90', 99, 1, '历史复用样本不全'],
    ['', undefined, 0, '加入账号管理'],
  ] as const)('要求 %s，最低 %s，有效 %s 轮', async (floor, minimum, samples, expected) => {
    const { w, post } = await prepare(undefined, 3, minimum, samples)
    const input = w.get('input[placeholder="选填，例如 90"]')
    await input.setValue(floor)
    await w.get('button.btn-primary').trigger('click')
    await flushPromises()
    expect(post).toHaveBeenCalledTimes(1)
    await input.setValue('100')
    expect(w.get('article').text()).toContain(expected)
    if (expected !== '加入账号管理') expect(w.text()).not.toContain('加入账号管理')
  })
})

describe('波动上限', () => {
  it.each([
    ['有效首字', '400', '加入账号管理'],
    ['可见首字', '449', '可见首字波动 450 ms 超过上限'],
    ['历史复用率', '8', '历史复用率波动 9.00 百分点 超过上限'],
    ['续轮缓存率', '0', '续轮缓存率波动 13.00 百分点 超过上限'],
    ['输出速度', '10', '输出速度波动 20.0 t/s 超过上限'],
  ])('比较%s波动，保存提交时的上限', async (label, limit, expected) => {
    const { w, post } = await prepare(sample)
    const field = w.get('input[aria-label="' + label + '波动上限"]')
    await field.setValue(limit)
    await w.get('button.btn-primary').trigger('click')
    await flushPromises()
    await field.setValue('')
    expect(post).toHaveBeenCalledTimes(1)
    const result = w.get('article')
    expect(result.text()).toContain(expected)
    expect(result.get('details').text()).toContain('520 ms（第 3 轮）')
    const comparison = result.findAll('table').at(-1)!
    expect(comparison.text()).toContain('70.0 分')
    expect(comparison.text()).not.toContain('本组平均历史复用率')
    expect(comparison.findAll('tr').filter((r) => r.text().includes('历史复用率波动'))).toHaveLength(1)
    if (expected !== '加入账号管理') expect(result.text()).not.toContain('加入账号管理')
  })
  it('仅两轮时不能筛选缓存波动，提交前提示', async () => {
    const { w, post } = await prepare(sample, 2)
    await w.get('input[aria-label="历史复用率波动上限"]').setValue('5')
    await w.get('button.btn-primary').trigger('click')
    expect(post).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith(expect.stringContaining('至少 3 轮'))
  })
  it('读数不足时不按零波动放行', async () => {
    const { w } = await prepare({ ...sample, Cache: { N: 1, Min: 90, Max: 90 } })
    await w.get('input[aria-label="续轮缓存率波动上限"]').setValue('8')
    await w.get('button.btn-primary').trigger('click')
    await flushPromises()
    expect(w.get('article').text()).toContain('续轮缓存率波动样本不全')
    expect(w.text()).not.toContain('加入账号管理')
  })
})
