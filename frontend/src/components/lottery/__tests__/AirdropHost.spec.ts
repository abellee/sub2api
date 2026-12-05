import { afterEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import AirdropHost from '../AirdropHost.vue'
import type { LotteryClient } from '@/api/lotteryClient'

const api = vi.hoisted(() => ({ activeAirdrops: vi.fn(), claimAirdrop: vi.fn(), refreshUserItems: vi.fn() }))
vi.mock('@/api/airdrop', () => api)
vi.mock('@/composables/useUserItems', () => ({ refreshUserItems: api.refreshUserItems }))
enableAutoUnmount(afterEach)
afterEach(() => { vi.useRealTimers(); vi.clearAllMocks() })
const run = { id: 8, name: 'Lucky drop', starts_at: '2026-12-05T00:00:00Z', ends_at: '2026-12-05T00:00:10Z' }
const client = {} as LotteryClient
const global = { stubs: { Teleport: true } }
it('expires using synchronized server time even when the computer clock differs', async () => {
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'performance'] })
  vi.setSystemTime(new Date('2030-01-01T00:00:00Z'))
  api.activeAirdrops.mockResolvedValue({ airdrops: [run], server_time: run.starts_at })
  const wrapper = mount(AirdropHost, { props: { client, runs: [run], serverTime: run.starts_at }, global }); await flushPromises()
  expect(wrapper.find('[data-testid="airdrop-animation"]').exists()).toBe(true)
  await vi.advanceTimersByTimeAsync(11000)
  expect(wrapper.find('[data-testid="airdrop-animation"]').exists()).toBe(false)
  expect(api.claimAirdrop).not.toHaveBeenCalled()
})
it('clicks once, shows an immediate result and removes the claimed drop', async () => {
  api.activeAirdrops.mockResolvedValue({ airdrops: [run], server_time: run.starts_at })
  api.claimAirdrop.mockResolvedValue({ run_id: 8, won: true, name: 'Shield', quantity: 2 })
  const wrapper = mount(AirdropHost, { props: { client, runs: [run], serverTime: run.starts_at }, global }); await flushPromises()
  await wrapper.get('[aria-label="领取Lucky drop空投"]').trigger('click'); await flushPromises()
  expect(api.claimAirdrop).toHaveBeenCalledTimes(1)
  expect(api.claimAirdrop).toHaveBeenCalledWith(client, 8)
  expect(wrapper.get('[data-testid="airdrop-result"]').text()).toContain('Shield ×2')
  expect(wrapper.find('[data-testid="airdrop-animation"]').exists()).toBe(false)
  expect(api.refreshUserItems).toHaveBeenCalledWith(true)
})
