import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import AirdropParticipants from '../airdrop/AirdropParticipants.vue'
import Pagination from '@/components/common/Pagination.vue'
import type { LotteryClient } from '@/api/lotteryClient'

const fetch = vi.hoisted(() => vi.fn())
vi.mock('@/api/airdrop', () => ({ listAirdropParticipants: fetch }))
enableAutoUnmount(afterEach)
beforeEach(() => vi.resetAllMocks())
const client = {} as LotteryClient
const global = { stubs: { Pagination: true } }
const user = { user_id: 2, email: 'user2@example.test', notes: '测试备注', search_count: 25, win_count: 2 }

it('shows the email beside notes, counts searches and wins, and paginates by 20 users', async () => {
  fetch.mockResolvedValueOnce({ items: [user], total: 21 }).mockResolvedValueOnce({ items: [{ ...user, notes: '', win_count: 0 }], total: 21 })
  const wrapper = mount(AirdropParticipants, { props: { airdropId: 8, client }, global })
  await flushPromises()
  expect(fetch).toHaveBeenCalledWith(client, 8, 1)
  expect(wrapper.get('.participants-identity').text()).toContain(user.email)
  expect(wrapper.get('.participants-note').text()).toBe(user.notes)
  expect(wrapper.findAll('tbody td').map(cell => cell.text())).toEqual([`${user.email}${user.notes}`, '25', '2'])
  expect(wrapper.getComponent(Pagination).props('pageSize')).toBe(20)
  wrapper.getComponent(Pagination).vm.$emit('update:page', 2)
  await flushPromises()
  expect(fetch).toHaveBeenLastCalledWith(client, 8, 2)
  expect(wrapper.find('.participants-note').exists()).toBe(false)
  expect(wrapper.findAll('tbody td')[2].text()).toBe('0')
})

it('retries failures and displays an empty list without old rows', async () => {
  fetch.mockRejectedValueOnce(new Error('网络中断')).mockResolvedValueOnce({ items: [], total: 0 })
  const wrapper = mount(AirdropParticipants, { props: { airdropId: 8, client }, global })
  await flushPromises()
  expect(wrapper.get('[role="alert"]').text()).toContain('网络中断')
  await wrapper.get('[role="alert"] button').trigger('click')
  await flushPromises()
  expect(wrapper.text()).toContain('暂无用户完成搜寻')
  expect(wrapper.find('table').exists()).toBe(false)
})

it('discards a stale response after selecting another airdrop', async () => {
  let resolveFirst!: (result: unknown) => void
  fetch.mockImplementationOnce(() => new Promise(resolve => { resolveFirst = resolve })).mockResolvedValueOnce({ items: [{ ...user, email: 'current@example.test' }], total: 1 })
  const wrapper = mount(AirdropParticipants, { props: { airdropId: 8, client }, global })
  await wrapper.setProps({ airdropId: 9 })
  await flushPromises()
  resolveFirst({ items: [user], total: 1 })
  await flushPromises()
  expect(wrapper.text()).toContain('current@example.test')
  expect(wrapper.text()).not.toContain('user2@example.test')
})
