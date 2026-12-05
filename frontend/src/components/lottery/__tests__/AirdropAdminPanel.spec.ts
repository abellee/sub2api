import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { ref } from 'vue'
import AirdropAdminPanel from '../AirdropAdminPanel.vue'
import type { LotteryClient } from '@/api/lotteryClient'

const api = vi.hoisted(() => ({ listAdminAirdrops: vi.fn(), saveAirdrop: vi.fn(), deleteAirdrop: vi.fn(), fetchManagedItems: vi.fn() }))
vi.mock('@/api/airdrop', async original => ({ ...await original<typeof import('@/api/airdrop')>(), ...api }))
vi.mock('@/api/pointsShop', () => ({ fetchManagedItems: api.fetchManagedItems }))
vi.mock('@/composables/useTheme', () => ({ useTheme: () => ({ isDark: ref(false) }) }))
enableAutoUnmount(afterEach)
beforeEach(() => vi.resetAllMocks())
const global = { stubs: { BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' }, AConfigProvider: { template: '<div><slot /></div>' }, ATimePicker: true, ADatePicker: true } }

it('loads the item library even when the airdrop list fails', async () => {
  api.listAdminAirdrops.mockRejectedValue(new Error('Request failed with status code 404'))
  api.fetchManagedItems.mockResolvedValue([{ id: 7, name: 'Shield' }])
  const wrapper = mount(AirdropAdminPanel, { props: { client: {} as LotteryClient }, global })
  await flushPromises()
  expect(wrapper.text()).toContain('空投列表加载失败')
  expect(wrapper.text()).not.toContain('暂无空投。')
  await wrapper.findAll('button').find(b => b.text() === '新增空投')!.trigger('click')
  await wrapper.get('[aria-label="空投道具"]').setValue('7')
  expect(wrapper.get('[aria-label="空投道具"]').element).toHaveProperty('value', '7')
  expect(wrapper.get('[aria-label="空投道具"]').text()).toContain('Shield')
})

it('keeps the airdrop list when the item library fails and retries the library separately', async () => {
  api.listAdminAirdrops.mockResolvedValue({ airdrops: [{ id: 1, name: 'Daily drop', enabled: true, mode: 'daily', start_time: '09:00', end_time: '18:00', stay_seconds: 60, prizes: [] }] })
  api.fetchManagedItems.mockRejectedValueOnce(new Error('Network error')).mockResolvedValueOnce([{ id: 7, name: 'Shield' }])
  const wrapper = mount(AirdropAdminPanel, { props: { client: {} as LotteryClient }, global })
  await flushPromises()
  expect(wrapper.text()).toContain('Daily drop')
  await wrapper.findAll('button').find(b => b.text() === '新增空投')!.trigger('click')
  expect(wrapper.get('[role="alert"]').text()).toContain('道具库加载失败')
  await wrapper.findAll('button').find(b => b.text() === '重试加载道具')!.trigger('click')
  await flushPromises()
  expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  expect(wrapper.get('[aria-label="空投道具"]').text()).toContain('Shield')
  expect(api.listAdminAirdrops).toHaveBeenCalledTimes(1)
  expect(api.fetchManagedItems).toHaveBeenCalledTimes(2)
})
it('configures multiple items, chance, lifetime and independent notification channels', async () => {
  api.listAdminAirdrops.mockResolvedValue({ airdrops: [] })
  api.fetchManagedItems.mockResolvedValue([{ id: 7, name: 'Shield' }, { id: 8, name: 'Bonus' }])
  api.saveAirdrop.mockResolvedValue({ id: 1 })
  const client = {} as LotteryClient
  const wrapper = mount(AirdropAdminPanel, { props: { client }, global: { stubs: { BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' }, AConfigProvider: { template: '<div><slot /></div>' }, ATimePicker: true, ADatePicker: true } } }); await flushPromises()
  await wrapper.findAll('button').find(b => b.text() === '新增空投')!.trigger('click')
  await wrapper.get('[aria-label="空投名称"]').setValue('Daily drop')
  await wrapper.get('[aria-label="空投道具"]').setValue('7')
  await wrapper.get('[aria-label="空投道具数量"]').setValue('2')
  await wrapper.get('[aria-label="空投中奖概率"]').setValue('60')
  await wrapper.get('[aria-label="空投停留时长"]').setValue('30')
  await wrapper.get('[aria-label="开始浏览器通知"]').setValue(true)
  await wrapper.get('[aria-label="消失群通知"]').setValue(true)
  await wrapper.findAll('button').find(b => b.text() === '添加道具')!.trigger('click')
  const second = wrapper.findAll('[data-testid="airdrop-prize-row"]')[1]!
  await second.get('select').setValue('8')
  await second.get('[aria-label="空投中奖概率"]').setValue('50')
  await wrapper.get('form').trigger('submit'); expect(api.saveAirdrop).not.toHaveBeenCalled()
  await second.get('[aria-label="空投中奖概率"]').setValue('30')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveAirdrop).toHaveBeenCalledWith(client, expect.objectContaining({ name: 'Daily drop', mode: 'daily', stay_seconds: 30, notify_start: ['browser'], notify_end: ['group'], prizes: [{ item_id: 7, name: 'Shield', quantity: 2, probability: 600000 }, { item_id: 8, name: 'Bonus', quantity: 1, probability: 300000 }] }))
})
