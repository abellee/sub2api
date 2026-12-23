import { mount, flushPromises } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { quality, type State } from '@/api/admin/quality'
import Admission from './Admission.vue'

vi.mock('@/api/client', () => ({ apiClient: {} }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
afterEach(() => {
  vi.restoreAllMocks()
})

describe('自动入组', () => {
  it('只从已保存的主动计划选择目标，确认后提交一次并清空密钥', async () => {
    const p = {
      Enabled: true,
      Group: 2,
      Protocol: 'responses',
      Model: 'm',
      Rounds: 1,
      Delay: 0,
      Prices: [0, 0, 0],
      Pass: 70,
      TrialMinutes: 5,
      TrialPasses: 3,
    }
    const state = {
      Config: {
        Revision: 8,
        Plans: [p, { ...p, Group: 3, PassiveOnly: true }, { ...p, Group: 4, Enabled: false }],
      },
      Results: [],
    } as unknown as State
    const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValue(true)
    const post = vi.spyOn(quality, 'post').mockResolvedValue('job')
    const view = mount(Admission, { props: { state, group: 2, name: String } })
    expect(view.findAll('option')).toHaveLength(1)
    await view.get('input[placeholder="供应商 / 线路"]').setValue('unit')
    await view.get('input[type=url]').setValue('https://example.invalid')
    const key = view.get<HTMLInputElement>('input[type=password]')
    await key.setValue('unit-key')
    await view.get('form').trigger('submit')
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining('7 次请求，含 3 次 Dubias'))
    expect(post).not.toHaveBeenCalled()
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(post).toHaveBeenCalledWith(
      'admit',
      expect.objectContaining({ Group: 2, Model: 'm', Revision: 8, Key: 'unit-key' }),
    )
    expect(post).toHaveBeenCalledTimes(1)
    expect(key.element.value).toBe('')
    expect(view.emitted('refresh')).toHaveLength(1)
  })
})
