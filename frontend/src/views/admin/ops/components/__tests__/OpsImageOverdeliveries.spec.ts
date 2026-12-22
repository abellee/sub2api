import { describe, expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import OpsImageOverdeliveries from '../OpsImageOverdeliveries.vue'
import { opsAPI } from '@/api/admin/ops'

vi.mock('@/api/admin/ops', () => ({ opsAPI: { listImageOverdeliveries: vi.fn() } }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string) => key })
}))

describe('OpsImageOverdeliveries', () => {
  it('filters by the upstream account and shows the task and cost estimate', async () => {
    const list = vi.mocked(opsAPI.listImageOverdeliveries)
    list.mockResolvedValue({
      accounts: [{ account_id: 7, name: 'Image provider', requests: 1, excess: 3, estimated_cost: 0.024 }],
      items: [{ id: 1, account_id: 7, group_id: 98, user_id: 2, request_id: 'media_task_settle:mtask_fixture',
        model: 'draw', created_at: '2026-12-22T01:00:00Z', requested: 1, returned: 4, billed: 1, excess: 3, estimated_cost: 0.024 }]
    })
    const wrapper = mount(OpsImageOverdeliveries, {
      props: { timeRange: '24h', platform: 'openai', groupId: 98 }, global: { stubs: { Pagination: true } }
    })
    await flushPromises()
    expect(wrapper.get('tbody').text()).toContain('mtask_fixture')
    expect(wrapper.get('tbody').text()).toContain('$0.024000')
    await wrapper.get('select').setValue('7')
    await flushPromises()
    expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ time_range: '24h', platform: 'openai', group_id: 98, account_id: 7, page: 1 }))
    await wrapper.setProps({ groupId: 99 })
    await flushPromises()
    expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ group_id: 99, account_id: undefined }))
    wrapper.unmount()
  })
})
