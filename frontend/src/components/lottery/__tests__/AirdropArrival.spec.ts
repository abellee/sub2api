import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { DOMWrapper, enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import AirdropHost from '../AirdropHost.vue'
import type { LotteryClient } from '@/api/lotteryClient'

const api = vi.hoisted(() => ({ activeAirdrops: vi.fn(), enterAirdrop: vi.fn(), claimAirdrop: vi.fn() }))
vi.mock('@/api/airdrop', async original => ({ ...await original<typeof import('@/api/airdrop')>(), ...api }))
vi.mock('vue-i18n', async original => ({ ...await original<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
const body = new DOMWrapper(document.body)
const serverTime = '2026-12-05T00:00:00Z'
const run = { id: 8, name: 'Supply', starts_at: '2026-12-05T00:00:10Z', ends_at: '2026-12-05T00:05:00Z' }
const client = {} as LotteryClient
const global = { stubs: { AirdropEffect: true } }
beforeEach(() => { vi.clearAllMocks(); localStorage.setItem('airdrop_music_no_prompt_0', '1') })
afterEach(() => { localStorage.clear(); sessionStorage.clear(); vi.useRealTimers() })

it('counts down to the nearest arrival using server time, then replaces the banner with the invitation', async () => {
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'performance'] })
  vi.setSystemTime(new Date('2030-01-01T00:00:00Z'))
  const later = { ...run, id: 9, starts_at: '2026-12-05T00:01:00Z' }
  api.activeAirdrops.mockResolvedValue({ airdrops: [later, run], server_time: serverTime })
  const wrapper = mount(AirdropHost, { props: { client, runs: [later, run], serverTime }, global }); await flushPromises()
  expect(body.get('[data-testid="airdrop-arrival-banner"]').text()).toContain('00:00:10')
  expect(body.get('[data-testid="airdrop-arrival-banner"]').text()).toContain('空投补给箱将于')
  expect(body.find('[data-testid="airdrop-invite-dialog"]').exists()).toBe(false)
  expect(wrapper.emitted('active')?.at(-1)).toEqual([false])
  await vi.advanceTimersByTimeAsync(3000)
  expect(body.get('[data-testid="airdrop-arrival-banner"]').text()).toContain('00:00:07')
  await vi.advanceTimersByTimeAsync(7000)
  expect(body.find('[data-testid="airdrop-arrival-banner"]').exists()).toBe(false)
  expect(body.find('[data-testid="airdrop-invite-dialog"]').exists()).toBe(true)
  expect(api.enterAirdrop).not.toHaveBeenCalled()
  expect(api.claimAirdrop).not.toHaveBeenCalled()
})

it('removes a cancelled event and never announces expired or invalid schedules', async () => {
  const wrapper = mount(AirdropHost, { props: { client, runs: [run], serverTime, preview: true }, global }); await flushPromises()
  expect(body.find('[data-testid="airdrop-arrival-banner"]').exists()).toBe(true)
  await wrapper.setProps({ runs: [] })
  expect(body.find('[data-testid="airdrop-arrival-banner"]').exists()).toBe(false)
  await wrapper.setProps({ runs: [{ ...run, ends_at: serverTime }, { ...run, id: 10, starts_at: 'invalid' }] })
  expect(body.find('[data-testid="airdrop-arrival-banner"]').exists()).toBe(false)
})

it('waits for a valid server clock and resynchronizes after a server update', async () => {
  const wrapper = mount(AirdropHost, { props: { client, runs: [run], preview: true }, global }); await flushPromises()
  expect(body.find('[data-testid="airdrop-arrival-banner"]').exists()).toBe(false)
  await wrapper.setProps({ serverTime })
  expect(body.get('[data-testid="airdrop-arrival-banner"]').text()).toContain('00:00:10')
  await wrapper.setProps({ serverTime: '2026-12-05T00:00:06Z' })
  expect(body.get('[data-testid="airdrop-arrival-banner"]').text()).toContain('00:00:04')
})
