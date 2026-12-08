import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { DOMWrapper, enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import AirdropHost from '../AirdropHost.vue'
import AirdropArrivalBanner from '../airdrop/AirdropArrivalBanner.vue'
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

it('places the homepage banner below the navigation and opens the same run manifest without HTTP reads or entry', async () => {
  const navigation = document.createElement('nav')
  navigation.className = 'tf-nav-bar'
  vi.spyOn(navigation, 'getBoundingClientRect').mockReturnValue({ bottom: 92 } as DOMRect)
  document.body.append(navigation)
  try {
    const state = { ...run, prize_pool: [{ item_id: 7, name: 'Supply A', quantity: 1, total_quantity: 10, remaining_quantity: 10 }] }
    const wrapper = mount(AirdropHost, { props: { client, runs: [state], serverTime, belowNavigation: true }, global }); await flushPromises()
    const banner = body.get('[data-testid="airdrop-arrival-banner"]')
    expect((banner.element as HTMLElement).style.top).toContain('104px')
    await banner.get('button').trigger('click'); await flushPromises()
    expect(body.get('[data-testid="airdrop-prize-pool"]').text()).toContain('Supply A')
    expect(body.get('[data-testid="airdrop-prize-pool"]').text()).toContain('剩余 10 件')
    await wrapper.setProps({ runs: [{ ...state, prize_pool: [{ ...state.prize_pool[0]!, remaining_quantity: 6 }] }] })
    expect(body.get('[data-testid="airdrop-prize-pool"]').text()).toContain('剩余 6 件')
    await body.get('[data-testid="airdrop-pool-back"]').trigger('click'); await flushPromises()
    expect(body.find('[data-testid="airdrop-prize-pool"]').exists()).toBe(false)
    expect(body.find('[data-testid="airdrop-arrival-banner"]').exists()).toBe(true)
    await wrapper.setProps({ belowNavigation: false }); await flushPromises()
    expect((banner.element as HTMLElement).style.top).toBe('')
    expect(api.activeAirdrops).not.toHaveBeenCalled()
    expect(api.enterAirdrop).not.toHaveBeenCalled()
    expect(api.claimAirdrop).not.toHaveBeenCalled()
  } finally { navigation.remove(); vi.restoreAllMocks() }
})

it('uses a native button for keyboard activation of the entire banner', async () => {
  const wrapper = mount(AirdropArrivalBanner, { props: { remaining: 60 } })
  expect(wrapper.get('button').attributes('aria-haspopup')).toBe('dialog')
  await wrapper.get('button').trigger('click')
  expect(wrapper.emitted('open')).toHaveLength(1)
})

it('receives cancellations and clock updates only from pushes, without polling when visible again', async () => {
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'performance'] })
  const later = { ...run, starts_at: '2026-12-05T01:00:00Z', ends_at: '2026-12-05T02:00:00Z' }
  const wrapper = mount(AirdropHost, { props: { client, runs: [later], serverTime }, global }); await flushPromises()
  await vi.advanceTimersByTimeAsync(60000)
  document.dispatchEvent(new Event('visibilitychange'))
  expect(api.activeAirdrops).not.toHaveBeenCalled()
  expect(body.get('[data-testid="airdrop-arrival-banner"]').text()).toContain('00:59:00')
  await wrapper.setProps({ serverTime: '2026-12-05T00:02:00Z' })
  expect(body.get('[data-testid="airdrop-arrival-banner"]').text()).toContain('00:58:00')
  await body.get('[data-testid="airdrop-arrival-banner"] button').trigger('click'); await flushPromises()
  await wrapper.setProps({ runs: [] })
  expect(body.find('[data-testid="airdrop-prize-pool"]').exists()).toBe(false)
  expect(body.find('[data-testid="airdrop-arrival-banner"]').exists()).toBe(false)
})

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
