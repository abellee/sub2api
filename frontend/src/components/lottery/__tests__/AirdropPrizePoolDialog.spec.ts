import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { DOMWrapper, enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import AirdropPrizePoolDialog from '../airdrop/AirdropPrizePoolDialog.vue'
import type { LotteryClient } from '@/api/lotteryClient'
const api = vi.hoisted(() => ({ activeAirdrops: vi.fn() }))
vi.mock('@/api/airdrop', async original => ({ ...await original<typeof import('@/api/airdrop')>(), ...api }))
enableAutoUnmount(afterEach)
beforeEach(() => vi.resetAllMocks())
const body = new DOMWrapper(document.body)
const client = {} as LotteryClient
const run = { id: 8, name: 'Current supply', starts_at: '', ends_at: '', prize_pool: [{ item_id: 7, name: 'Shield', quantity: 2, total_quantity: 10, remaining_quantity: 8 }] }
it('refreshes only the selected run, including sold-out and unlimited quantities', async () => {
  api.activeAirdrops.mockResolvedValue({ airdrops: [{ ...run, id: 9, prize_pool: [{ ...run.prize_pool[0], name: 'Other run' }] }, { ...run, prize_pool: [{ ...run.prize_pool[0], remaining_quantity: 6 }] }] })
  mount(AirdropPrizePoolDialog, { props: { client, run } }); await flushPromises()
  expect(body.get('[data-testid="airdrop-prize-pool"]').text()).toContain('剩余 6 件')
  expect(body.get('[data-testid="airdrop-prize-pool"]').text()).not.toContain('Other run')
  api.activeAirdrops.mockResolvedValue({ airdrops: [{ ...run, prize_pool: [{ ...run.prize_pool[0], remaining_quantity: 0 }, { item_id: 9, name: 'Legacy', quantity: 1, total_quantity: null, remaining_quantity: null }] }] })
  await body.get('[data-testid="airdrop-prize-pool"] .btn-secondary').trigger('click'); await flushPromises()
  expect(body.get('[data-testid="airdrop-prize-pool"]').text()).toContain('已发完')
  expect(body.get('[data-testid="airdrop-prize-pool"]').text()).toContain('数量不限')
})
it('reports refresh failure and supports retry without treating cached stock as current', async () => {
  api.activeAirdrops.mockRejectedValueOnce(new Error('offline'))
  mount(AirdropPrizePoolDialog, { props: { client, run } }); await flushPromises()
  expect(body.get('[role="alert"]').text()).toContain('可能是上次的数量')
  api.activeAirdrops.mockResolvedValue({ airdrops: [] })
  await body.get('[data-testid="airdrop-prize-pool"] .btn-secondary').trigger('click'); await flushPromises()
  expect(body.get('[role="alert"]').text()).toContain('已结束或暂不可查看')
  expect(body.find('[data-testid="airdrop-pool-prize"]').exists()).toBe(false)
})
it('keeps preview local and returns focus within the dialog', async () => {
  const wrapper = mount(AirdropPrizePoolDialog, { props: { client, run, preview: true } }); await flushPromises()
  expect(api.activeAirdrops).not.toHaveBeenCalled()
  const back = body.get('[data-testid="airdrop-prize-pool"] .btn-primary')
  ;(back.element as HTMLButtonElement).focus()
  await back.trigger('keydown', { key: 'Tab' })
  expect(document.activeElement).toBe(back.element)
  await back.trigger('click')
  expect(wrapper.emitted('close')).toHaveLength(1)
})
