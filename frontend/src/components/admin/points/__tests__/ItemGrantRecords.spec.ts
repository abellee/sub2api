import { afterEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import ItemGrantRecords from '../ItemGrantRecords.vue'
import Pagination from '@/components/common/Pagination.vue'

const fetch = vi.hoisted(() => vi.fn())
vi.mock('@/api/inventory', () => ({ fetchItemGrantRecords: fetch }))
enableAutoUnmount(afterEach)
afterEach(() => vi.resetAllMocks())
const global = { stubs: { Pagination: true } }
const record = { id: 1, user_id: 2, email: 'user2@example.test', notes: '测试备注', name: '强心针', quantity: 1, created_at: '2026-12-07T01:00:00Z' }

it('shows notes beneath email and fetches the next 20-record page', async () => {
  fetch.mockResolvedValueOnce({ items: [record], total: 21 }).mockResolvedValueOnce({ items: [{ ...record, id: 2, notes: '' }], total: 21 })
  const wrapper = mount(ItemGrantRecords, { global }); await flushPromises()
  const user = wrapper.get('tbody td')
  expect(user.get('div').text()).toBe(record.email)
  expect(user.get('p').text()).toBe(record.notes)
  expect(wrapper.getComponent(Pagination).props('pageSize')).toBe(20)
  wrapper.getComponent(Pagination).vm.$emit('update:page', 2); await flushPromises()
  expect(fetch).toHaveBeenLastCalledWith(2, undefined, undefined)
  expect(wrapper.get('tbody td').find('p').exists()).toBe(false)
})

it('scopes records to the selected airdrop and retries a failed request', async () => {
  fetch.mockRejectedValueOnce(new Error('网络中断')).mockResolvedValueOnce({ items: [], total: 0 })
  const wrapper = mount(ItemGrantRecords, { props: { airdropId: 8 }, global }); await flushPromises()
  expect(wrapper.get('[role="alert"]').text()).toContain('网络中断')
  await wrapper.get('[role="alert"] button').trigger('click'); await flushPromises()
  expect(fetch).toHaveBeenLastCalledWith(1, 8, undefined)
  expect(wrapper.text()).toContain('暂无发放记录')
})
