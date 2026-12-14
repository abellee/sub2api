import { useEventBus } from '@vueuse/core'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { ref } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import { useAuthStore } from '@/stores/auth'
import AirdropRewardModal from '../airdrop/AirdropRewardModal.vue'
import LotteryWinModal from '../LotteryWinModal.vue'
import type { WinnerRecord } from '@/api/lottery'
import ItemGrantModal from '@/components/user/ItemGrantModal.vue'
import AirdropHost from '../AirdropHost.vue'
import { createMemoryHistory, createRouter } from 'vue-router'

const mocks = vi.hoisted(() => ({
  lotteryCheck: vi.fn(), taskCheck: vi.fn(), sync: vi.fn(), enqueueWin: vi.fn(), refreshMenu: vi.fn(),
  refreshItems: vi.fn(), openResource: vi.fn(), win: null as { value: WinnerRecord | null } | null,
}))
vi.mock('@/api/lotteryClient', () => ({ createDefaultLotteryClient: () => ({ wsURL: 'ws://localhost' }) }))
vi.mock('@/composables/useLotteryPrompt', () => ({
  useLotteryPrompt: () => ({ check: mocks.lotteryCheck, promptedIds: () => [], acknowledge: vi.fn() }),
}))
vi.mock('@/composables/useTaskPrompt', () => ({
  useTaskPrompt: () => ({ check: mocks.taskCheck, promptedIds: () => [], acknowledge: vi.fn() }),
}))
vi.mock('@/composables/useLotteryWinPrompt', () => {
  const current = ref<WinnerRecord | null>(null); mocks.win = current
  return { LOTTERY_WIN_EVENT: 'lottery-win', useLotteryWinPrompt: () => ({ current, sync: mocks.sync, enqueue: mocks.enqueueWin, acknowledge: vi.fn(() => { current.value = null }) }) }
})
vi.mock('@/composables/useMenuStatus', () => ({ refreshMenuStatus: mocks.refreshMenu }))
vi.mock('@/composables/useUserItems', () => ({ refreshUserItems: mocks.refreshItems }))
vi.mock('@/composables/userResourceEvents', () => ({ openUserResource: mocks.openResource }))

import LotteryPromptHost from '../LotteryPromptHost.vue'

let sockets: FakeSocket[] = []
class FakeSocket {
  static OPEN = 1
  static CONNECTING = 0
  readyState = FakeSocket.CONNECTING
  onopen: (() => void) | null = null
  onclose: (() => void) | null = null
  onmessage: ((event: { data: string }) => void) | null = null
  onerror: (() => void) | null = null
  constructor() { sockets.push(this) }
  open() { this.readyState = FakeSocket.OPEN; this.onopen?.() }
  close() { this.readyState = 3; this.onclose?.() }
  send = vi.fn(() => { window.setTimeout(() => this.message({ type: 'pong' }), 0) })
  message(data: unknown) { this.onmessage?.({ data: JSON.stringify(data) }) }
}

describe('lottery prompt polling', () => {
  let wrapper: ReturnType<typeof mount> | undefined
  let hidden = false

  async function mountHost() {
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', name: 'Home', component: { template: '<div />' } }, { path: '/next', component: { template: '<div />' } }] })
    await router.push('/')
    await router.isReady()
    wrapper = mount(LotteryPromptHost, {
      global: { plugins: [router], stubs: { LotteryWinModal: true, LotteryPromptModal: true, TaskPromptModal: true, ItemGrantModal: true, AirdropRewardModal: true } },
    })
    await flushPromises()
    return router
  }

  beforeEach(() => {
    setActivePinia(createPinia())
    useAuthStore().user = { id: 2 } as never
    vi.useFakeTimers()
    vi.clearAllMocks()
    if (mocks.win) mocks.win.value = null
    mocks.lotteryCheck.mockResolvedValue(null)
    mocks.taskCheck.mockResolvedValue(null)
    mocks.sync.mockResolvedValue(undefined)
    mocks.refreshMenu.mockResolvedValue(undefined)
    localStorage.setItem('auth_token', 'test-token')
    hidden = false
    sockets = []
    vi.spyOn(document, 'hidden', 'get').mockImplementation(() => hidden)
    vi.stubGlobal('WebSocket', FakeSocket)
  })

  afterEach(() => {
    wrapper?.unmount()
    wrapper = undefined
    localStorage.clear()
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
    vi.useRealTimers()
  })

  it('uses live pushes with only a five-minute safety check while connected', async () => {
    await mountHost()
    sockets[0]!.open()
    await flushPromises()
    vi.clearAllMocks()
    await vi.advanceTimersByTimeAsync(120_000)
    expect(mocks.sync).not.toHaveBeenCalled()
    expect(mocks.lotteryCheck).not.toHaveBeenCalled()
    window.dispatchEvent(new Event('focus'))
    expect(mocks.lotteryCheck).not.toHaveBeenCalled()
    sockets[0]!.message({ type: 'lottery_win', winner: { id: 7 } })
    expect(mocks.enqueueWin).toHaveBeenCalledWith({ id: 7 })
    expect(mocks.refreshMenu).toHaveBeenCalledOnce()
    sockets[0]!.message({ type: 'task_prompt', task: { id: 8 } })
    expect(mocks.refreshMenu).toHaveBeenCalledTimes(2)
    await vi.advanceTimersByTimeAsync(180_000)
    expect(mocks.sync).toHaveBeenCalledOnce()
  })

  it('updates the airdrop clock via socket heartbeat and requests missed state over the same socket', async () => {
    const router = await mountHost(); sockets[0]!.open(); await flushPromises()
    const airdrop = wrapper!.getComponent(AirdropHost)
    expect(airdrop.props('belowNavigation')).toBe(true)
    sockets[0]!.message({ type: 'airdrop_state', airdrops: [], server_time: '2026-12-08T00:00:00Z' })
    await flushPromises()
    sockets[0]!.message({ type: 'pong', server_time: '2026-12-08T00:00:25Z' })
    await flushPromises()
    expect(airdrop.props('serverTime')).toBe('2026-12-08T00:00:25Z')
    airdrop.vm.$emit('refresh')
    expect(sockets[0]!.send).toHaveBeenCalledWith(JSON.stringify({ type: 'airdrop_sync' }))
    document.dispatchEvent(new Event('visibilitychange'))
    expect(sockets[0]!.send).toHaveBeenCalledTimes(2)
    await router.push('/next'); await flushPromises()
    expect(airdrop.props('belowNavigation')).toBe(false)
  })

  it('forwards the current scheduled ember eligibility with the correct run id', async () => {
    await mountHost()
    sockets[0]!.open()
    const received = vi.fn()
    const off = useEventBus('ember-runs').on(received)
    try {
      for (const eligible of [false, true]) {
        const run = { id: 42, eligible, starts_at: '2030-01-01T00:00:05Z', draws_at: '2030-01-01T00:01:00Z' }
        sockets[0]!.message({ type: 'airdrop_state', embers: [run], server_time: '2030-01-01T00:00:00Z' })
        expect(received.mock.lastCall?.[0]).toEqual([{ ...run, id: -42 }])
      }
    } finally { off() }
  })

  it('queues received-item pushes once, refreshes inventory and opens My items', async () => {
    await mountHost()
    sockets[0]!.open(); await flushPromises()
    const grant = { id: 1, user_id: 2, item_id: 7, name: 'Shield', description: '', cover_asset: 'cover', general_animation_asset: 'general', quantity: 1, created_at: new Date().toISOString() }
    sockets[0]!.message({ type: 'item_granted', item_grant: grant })
    sockets[0]!.message({ type: 'item_granted', item_grant: grant })
    await flushPromises()
    expect(mocks.refreshItems).toHaveBeenCalledTimes(1)
    expect(mocks.refreshItems).toHaveBeenCalledWith(true)
    expect(wrapper!.getComponent(ItemGrantModal).props('grant')).toEqual(grant)
    wrapper!.getComponent(ItemGrantModal).vm.$emit('view'); await flushPromises()
    expect(mocks.openResource).toHaveBeenCalledWith('items')
    expect(wrapper!.getComponent(ItemGrantModal).props('grant')).toBeNull()
    sockets[0]!.message({ type: 'item_granted', item_grant: grant }); await flushPromises()
    expect(wrapper!.getComponent(ItemGrantModal).props('grant')).toBeNull()
  })

  it('checks once per minute while disconnected and catches up on connection', async () => {
    await mountHost()
    expect(mocks.sync).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(59_999)
    expect(mocks.sync).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(1)
    expect(mocks.sync).toHaveBeenCalledTimes(2)
    sockets[0]!.open()
    await flushPromises()
    expect(mocks.sync).toHaveBeenCalledTimes(3)
    await vi.advanceTimersByTimeAsync(60_000)
    expect(mocks.sync).toHaveBeenCalledTimes(3)
  })

  it('pauses all background checks and resumes on returning to the page', async () => {
    hidden = true
    await mountHost()
    await vi.advanceTimersByTimeAsync(120_000)
    expect(sockets).toHaveLength(0)
    expect(mocks.sync).not.toHaveBeenCalled()
    expect(mocks.lotteryCheck).not.toHaveBeenCalled()
    hidden = false
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(sockets).toHaveLength(1)
    expect(mocks.sync).toHaveBeenCalledOnce()
    expect(mocks.lotteryCheck).toHaveBeenCalledOnce()
    wrapper!.unmount()
    wrapper = undefined
    vi.clearAllMocks()
    document.dispatchEvent(new Event('visibilitychange'))
    await vi.advanceTimersByTimeAsync(120_000)
    expect(mocks.sync).not.toHaveBeenCalled()
    expect(mocks.lotteryCheck).not.toHaveBeenCalled()
  })

  it('retains fallback checks when WebSocket construction fails', async () => {
    vi.stubGlobal('WebSocket', class { constructor() { throw new Error('unavailable') } })
    await mountHost()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(mocks.sync).toHaveBeenCalledTimes(2)
    expect(mocks.lotteryCheck).toHaveBeenCalledTimes(2)
  })
  it('retains the global airdrop host and its state when changing pages', async () => {
    const router = await mountHost()
    sockets[0]!.open(); await flushPromises()
    const airdrop = wrapper!.getComponent(AirdropHost)
    const run = { id: 8, name: 'Supply', starts_at: '2026-12-07T00:00:00Z', ends_at: '2026-12-07T01:00:00Z', minimized: true }
    sockets[0]!.message({ type: 'airdrop_state', airdrops: [run], server_time: run.starts_at }); await flushPromises()
    await router.push('/next'); await flushPromises()
    expect(wrapper!.getComponent(AirdropHost).element).toBe(airdrop.element)
    expect(wrapper!.getComponent(AirdropHost).props('runs')).toEqual([run])
    expect(sockets).toHaveLength(1)
  })

  it('holds socket item notifications during the airdrop and suppresses only its exact receipt', async () => {
    await mountHost()
    sockets[0]!.open(); await flushPromises()
    const airdrop = wrapper!.getComponent(AirdropHost)
    airdrop.vm.$emit('active', true)
    const grant = { id: 42, user_id: 2, item_id: 7, name: 'Shield', quantity: 1, description: '', cover_asset: 'cover', general_animation_asset: '', created_at: new Date().toISOString() }
    sockets[0]!.message({ type: 'item_granted', item_grant: grant }); await flushPromises()
    expect(wrapper!.getComponent(ItemGrantModal).props('grant')).toBeNull()
    airdrop.vm.$emit('claimed', { run_id: 8, won: true, item_id: 7, quantity: 1, grant_id: 42 })
    airdrop.vm.$emit('active', false); await flushPromises()
    expect(wrapper!.getComponent(ItemGrantModal).props('grant')).toBeNull()
    sockets[0]!.message({ type: 'item_granted', item_grant: grant }); await flushPromises()
    expect(wrapper!.getComponent(ItemGrantModal).props('grant')).toBeNull()
    sockets[0]!.message({ type: 'item_granted', item_grant: { ...grant, id: 43 } }); await flushPromises()
    expect(wrapper!.getComponent(ItemGrantModal).props('grant')).toMatchObject({ id: 43 })
  })
  it('uses the existing item animation for lottery wins and suppresses only the matching item receipt', async () => {
    await mountHost(); sockets[0]!.open(); await flushPromises()
    mocks.win!.value = { id: 12, user_id: 2, prize_type: 'item', fulfillment: 'done', item_id: 7, prize_name: 'Supply', value: 2, grant_id: 42 } as WinnerRecord
    await flushPromises()
    expect(wrapper!.findComponent(LotteryWinModal).exists()).toBe(false)
    expect(wrapper!.findAllComponents(AirdropRewardModal).find(component => component.props('presentation') === 'lottery')!.props()).toMatchObject({ presentation: 'lottery', reward: { name: 'Supply', quantity: 2, item_id: 7 } })
    const grant = { id: 42, user_id: 2, item_id: 7, name: 'Supply', quantity: 2, description: '', cover_asset: '', general_animation_asset: '', created_at: new Date().toISOString() }
    sockets[0]!.message({ type: 'item_granted', item_grant: grant }); await flushPromises()
    wrapper!.findAllComponents(AirdropRewardModal).find(component => component.props('presentation') === 'lottery')!.vm.$emit('close'); await flushPromises()
    expect(wrapper!.getComponent(ItemGrantModal).props('grant')).toBeNull()
    sockets[0]!.message({ type: 'item_granted', item_grant: { ...grant, id: 43 } }); await flushPromises()
    expect(wrapper!.getComponent(ItemGrantModal).props('grant')).toMatchObject({ id: 43 })
  })

})
