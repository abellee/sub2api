import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, expect, it, vi } from 'vitest'
import { getIdleTrialBalances, recoverIdleTrials, type IdleTrialBalances } from '@/api/admin/users'
import IdleTrialBalance from '../IdleTrialBalance.vue'

vi.mock('@/api/admin/users', () => ({ getIdleTrialBalances: vi.fn(), recoverIdleTrials: vi.fn() }))
const fetchBalances = vi.mocked(getIdleTrialBalances)
const summary: IdleTrialBalances = { day: '2026-12-14', counted_at: '2026-12-13T16:10:00Z', recovered_at: null, recovered_amount: '0', recovered_count: 0, pool_balance: '30.00', total_balance: '21.00000001', total: 21, page: 0, page_size: 20, items: [] }
const user = (id: number) => ({ last_used_at: null, last_used_precision: 'none' as const, recovered: false, user_id: id, email: `${id}@example.test`, username: `u${id}`, balance: '1.00000000' })
function mountBalance() {
  return mount(IdleTrialBalance, { global: { stubs: {
    BaseDialog: { props: ['show'], template: '<div v-if="show" role="dialog"><slot/><slot name="footer"/><button class="close" @click="$emit(\'close\')"/></div>' },
    Pagination: { props: ['pageSize', 'showPageSizeSelector'], template: '<button class="next" @click="$emit(\'update:page\', 2)">{{pageSize}}/{{showPageSizeSelector}}</button>' }
  } } })
}
beforeEach(() => { fetchBalances.mockReset(); vi.mocked(recoverIdleTrials).mockReset() })

it('先查合计，点击明细再按每页 20 人取数，保留小数和全站合计', async () => {
  fetchBalances.mockResolvedValueOnce(summary)
    .mockResolvedValueOnce({ ...summary, page: 1, items: Array.from({ length: 20 }, (_, i) => user(i + 1)) })
    .mockResolvedValueOnce({ ...summary, page: 2, items: [{ ...user(21), balance: '1.00000001' }] })
  const view = mountBalance()
  await flushPromises()
  expect(fetchBalances.mock.calls[0][0]).toBeUndefined()
  expect(view.get('strong').text()).toBe('$21.00000001')
  expect(view.find('[role=dialog]').exists()).toBe(false)
  await view.get('button').trigger('click')
  await flushPromises()
  expect(view.findAll('tbody tr')).toHaveLength(20)
  expect(view.get('.next').text()).toBe('20/false')
  await view.get('.next').trigger('click')
  await flushPromises()
  expect(fetchBalances.mock.calls.map(([p]) => p)).toEqual([undefined, 1, 2])
  expect(view.findAll('tbody tr')).toHaveLength(1)
  expect(view.get('tbody').text()).toContain('21@example.test')
  expect(view.get('tbody').text()).toContain('$1.00000001')
  expect(view.get('strong').text()).toBe('$21.00000001')
  await view.get('.close').trigger('click')
  expect(view.text()).not.toContain('@example.test')
  view.unmount()
})

it('区分请求失败和零余额，支持重试和空明细', async () => {
  fetchBalances.mockRejectedValueOnce(new Error('Offline'))
    .mockResolvedValue({ ...summary, total_balance: '0', total: 0 })
  const view = mountBalance()
  await flushPromises()
  expect(view.get('[role=alert]').text()).toContain('加载失败')
  expect(view.text()).not.toContain('$0.00')
  await view.get('button').trigger('click')
  await flushPromises()
  expect(view.get('strong').text()).toBe('$0.00')
  await view.get('button').trigger('click')
  await flushPromises()
  expect(view.get('[role=dialog]').text()).toContain('暂无符合条件的用户')
  view.unmount()
})

it('取消不扣款，确认只提交一次，成功后刷新入池金额和每位用户的结果', async () => {
  const settled = { ...summary, recovered_at: '2026-12-14T02:00:00Z', recovered_amount: '20', recovered_count: 20, pool_balance: '50' }
  fetchBalances.mockResolvedValueOnce(summary).mockResolvedValueOnce(settled)
    .mockResolvedValueOnce({ ...settled, items: [{ ...user(1), recovered: true }, user(2)] })
  let finish!: () => void
  vi.mocked(recoverIdleTrials).mockReturnValueOnce(new Promise<void>(resolve => { finish = resolve }))
  const view = mountBalance()
  const button = (text: string) => view.findAll('button').find(b => b.text() === text)!
  await flushPromises()
  expect(view.text()).toContain('00:10')
  expect(view.text()).toContain('$30.00')
  await button('回收').trigger('click')
  expect(view.get('[role=dialog]').text()).toContain('$21.00000001')
  await button('取消').trigger('click')
  expect(recoverIdleTrials).not.toHaveBeenCalled()
  await button('回收').trigger('click')
  await button('确认回收').trigger('click')
  expect(button('回收中…').element.disabled).toBe(true)
  expect(vi.mocked(recoverIdleTrials).mock.calls).toEqual([[summary.day]])
  finish()
  await flushPromises()
  expect(view.get('[role=status]').text()).toContain('跳过 1 人')
  expect(view.text()).toContain('$50.00')
  expect(button('已回收').element.disabled).toBe(true)
  await button('明细').trigger('click')
  await flushPromises()
  expect(view.get('tbody').text()).toContain('已回收')
  expect(view.get('tbody').text()).toContain('已跳过')
  view.unmount()
})

it('过期批次重新读取统计，不自动提交新批次', async () => {
  fetchBalances.mockResolvedValueOnce(summary).mockResolvedValueOnce({ ...summary, day: '2026-12-15', total: 0, total_balance: '0' })
  vi.mocked(recoverIdleTrials).mockRejectedValueOnce(new Error('stale'))
  const view = mountBalance()
  await flushPromises()
  await view.findAll('button')[1].trigger('click')
  await view.get('.btn-danger').trigger('click')
  await flushPromises()
  expect(view.get('[role=alert]').text()).toContain('回收未确认')
  expect(view.findAll('button')[1].element.disabled).toBe(true)
  expect(vi.mocked(recoverIdleTrials).mock.calls).toEqual([[summary.day]])
  view.unmount()
})


it('按北京时间和记录精度展示最近使用时间，旧批次与无记录分开显示', async () => {
  const at = '2026-08-16T14:15:48.000Z'
  fetchBalances.mockResolvedValueOnce(summary).mockResolvedValueOnce({ ...summary, page: 1, items: [
    { ...user(1), last_used_at: at, last_used_precision: 'second' },
    { ...user(2), last_used_at: at, last_used_precision: 'hour' },
    { ...user(3), last_used_at: at, last_used_precision: 'day' },
    user(4), { ...user(5), last_used_precision: '' }
  ] })
  const view = mountBalance()
  await flushPromises()
  await view.get('button').trigger('click')
  await flushPromises()
  expect(view.get('[role=dialog]').text()).toContain('2026/11/29 00:10:00')
  expect(view.findAll('tbody tr').map(row => row.findAll('td')[1].text())).toEqual([
    '2026/08/16 22:15:48', '2026/08/16 22 时段', '2026/08/16', '暂无使用记录', '本批未记录'
  ])
  view.unmount()
})
