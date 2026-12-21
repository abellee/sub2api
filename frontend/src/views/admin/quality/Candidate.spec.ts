import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import Candidate from './Candidate.vue'
import { quality, type State } from '@/api/admin/quality'

vi.mock('@/api/client', () => ({ apiClient: {} }))
vi.mock('@/api/admin/accounts', () => ({ default: {} }))
vi.mock('@/api/admin/iqDetection', () => ({}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn() }) }))

afterEach(() => { vi.restoreAllMocks() })

describe('即时检测历史复用筛选', () => {
  it.each([
    ['90', 89, 2, '最低历史复用率低于 90%'],
    ['90', 90, 2, '加入账号管理'],
    ['90', 99, 1, '历史复用样本不全'],
    ['', undefined, 0, '加入账号管理'],
  ] as const)('要求 %s，最低 %s，有效 %s 轮', async (floor, minimum, samples, expected) => {
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    const post = vi.spyOn(quality, 'post').mockResolvedValue('job')
    const state = {
      Plan: { Rounds: 3, Protocol: 'responses', Candy: 'off', Pass: 70, High: 90, Model: 'm', Prices: [0, 0, 0] },
      Config: { Plans: [], Schemes: [] },
      Rows: [],
      Results: [{
        ID: 'job', Known: true, Score: 95, Cost: 0, Data: { cache: 94.5 },
        Turns: [{}, {}, {}], MinReuse: minimum, ReuseSamples: samples,
      }],
    } as unknown as State
    const w = mount(Candidate, { props: { state, groups: [] } })
    await w.get('input[placeholder="供应商 / 线路"]').setValue('test')
    await w.get('input[type=url]').setValue('https://example.invalid')
    await w.get('textarea').setValue('fixture')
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
