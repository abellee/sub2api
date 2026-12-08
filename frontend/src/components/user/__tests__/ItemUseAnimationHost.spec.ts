import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { reactive } from 'vue'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import ItemUseAnimationHost from '../ItemUseAnimationHost.vue'
import ItemUseAnimation from '../ItemUseAnimation.vue'
import { CLOSE_USER_ITEMS_EVENT, ITEM_EFFECT_COMPLETED_EVENT } from '@/utils/itemAnimation'

const state = vi.hoisted(() => ({ auth: { user: { id: 2 } as { id: number } | null, refreshUser: vi.fn() }, fetch: vi.fn(), items: vi.fn(), points: vi.fn() }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => state.auth }))
vi.mock('@/api/inventory', () => ({ fetchItemEffects: state.fetch }))
vi.mock('@/composables/useUserItems', () => ({ refreshUserItems: state.items }))
vi.mock('@/composables/useUserPoints', () => ({ refreshUserPoints: state.points }))
const global = { stubs: { ItemUseAnimation: { props: ['asset', 'label', 'target'], emits: ['arrived', 'complete'], template: '<div />' } } }
const receipt = (id: string) => ({ id, user_id: 2, item_id: 7, name: 'Balance', kind: 'grant_balance', value: '0.10', cover_asset: 'cover', animation_asset: `use-${id}`, target: 'balance', completed_at: new Date().toISOString() })
function receive(value: unknown) { window.dispatchEvent(new CustomEvent(ITEM_EFFECT_COMPLETED_EVENT, { detail: value })) }
function setHidden(hidden: boolean) {
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(hidden)
  document.dispatchEvent(new Event('visibilitychange'))
}
enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date('2026-12-09T08:00:00Z'))
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
  localStorage.clear(); vi.clearAllMocks()
  state.auth = reactive({ user: { id: 2 }, refreshUser: vi.fn().mockResolvedValue({}) })
  state.fetch.mockResolvedValue([])
})
afterEach(() => { vi.restoreAllMocks(); vi.useRealTimers() })
it('queues completed effects, deduplicates socket and poll replays, and refreshes only on arrival', async () => {
  const wrapper = mount(ItemUseAnimationHost, { global }); await flushPromises()
  receive(receipt('one')); await flushPromises()
  receive(receipt('one')); receive(receipt('two')); await flushPromises()
  expect(wrapper.getComponent(ItemUseAnimation).props('label')).toBeUndefined()
  expect(state.auth.refreshUser).not.toHaveBeenCalled()
  wrapper.getComponent(ItemUseAnimation).vm.$emit('arrived'); await flushPromises()
  expect(state.auth.refreshUser).toHaveBeenCalledOnce()
  expect(state.items).toHaveBeenCalledWith(true)
  wrapper.getComponent(ItemUseAnimation).vm.$emit('complete'); await flushPromises()
  wrapper.getComponent(ItemUseAnimation).vm.$emit('complete'); await flushPromises()
  expect(wrapper.findComponent(ItemUseAnimation).exists()).toBe(false)
  receive(receipt('one')); await flushPromises()
  expect(wrapper.findComponent(ItemUseAnimation).exists()).toBe(false)
  wrapper.unmount()
  state.fetch.mockResolvedValue([receipt('one'), receipt('two')])
  const reloaded = mount(ItemUseAnimationHost, { global }); await flushPromises()
  expect(reloaded.findComponent(ItemUseAnimation).exists()).toBe(false)
})
it('rejects foreign, stale and invalid receipts and clears playing effects when identity changes', async () => {
  const wrapper = mount(ItemUseAnimationHost, { global }); await flushPromises()
  receive({ ...receipt('foreign'), user_id: 99999 })
  receive({ ...receipt('old'), completed_at: new Date(Date.now() - 1_000_000).toISOString() })
  receive({ ...receipt('invalid'), target: '.wallet' })
  await flushPromises()
  expect(wrapper.findComponent(ItemUseAnimation).exists()).toBe(false)
  receive(receipt('valid')); await flushPromises()
  expect(wrapper.findComponent(ItemUseAnimation).exists()).toBe(true)
  state.auth.user = null; await flushPromises()
  expect(wrapper.findComponent(ItemUseAnimation).exists()).toBe(false)
})

it('refreshes silent effects without rendering animations, closing dialogs or delaying a playing effect', async () => {
  const close = vi.fn(); window.addEventListener(CLOSE_USER_ITEMS_EVENT, close)
  try {
    const wrapper = mount(ItemUseAnimationHost, { global }); await flushPromises()
    receive({ ...receipt('silent'), target: 'none', animation_asset: '' }); await flushPromises()
    expect(wrapper.findComponent(ItemUseAnimation).exists()).toBe(false)
    expect(state.auth.refreshUser).toHaveBeenCalledOnce()
    expect(close).not.toHaveBeenCalled()
    receive({ ...receipt('silent'), target: 'none' }); await flushPromises()
    expect(state.auth.refreshUser).toHaveBeenCalledOnce()
    receive(receipt('flying')); await flushPromises()
    expect(close).toHaveBeenCalledOnce()
    receive({ ...receipt('silent-during-flight'), target: 'none' }); await flushPromises()
    expect(wrapper.getComponent(ItemUseAnimation).props('target')).toBe('balance')
    expect(close).toHaveBeenCalledOnce()
  } finally { window.removeEventListener(CLOSE_USER_ITEMS_EVENT, close) }
})

it('keeps current dialogs open while a bottom-right effect plays', async () => {
  const close = vi.fn(); window.addEventListener(CLOSE_USER_ITEMS_EVENT, close)
  try {
    const wrapper = mount(ItemUseAnimationHost, { global }); await flushPromises()
    receive({ ...receipt('corner'), target: 'bottom_right' }); await flushPromises()
    expect(wrapper.getComponent(ItemUseAnimation).props('target')).toBe('bottom_right')
    expect(close).not.toHaveBeenCalled()
    wrapper.getComponent(ItemUseAnimation).vm.$emit('arrived'); await flushPromises()
    expect(state.auth.refreshUser).toHaveBeenCalledOnce()
    expect(close).not.toHaveBeenCalled()
  } finally { window.removeEventListener(CLOSE_USER_ITEMS_EVENT, close) }
})

it('drops hidden effects and rejects delayed socket and poll replays after returning to the tab', async () => {
  const close = vi.fn(); window.addEventListener(CLOSE_USER_ITEMS_EVENT, close)
  try {
    const wrapper = mount(ItemUseAnimationHost, { global }); await flushPromises()
    setHidden(true)
    vi.setSystemTime(Date.now() + 1000)
    const background = receipt('background')
    receive(background)
    receive({ ...receipt('background-silent'), target: 'none' })
    await flushPromises()
    expect(wrapper.findComponent(ItemUseAnimation).exists()).toBe(false)
    expect(state.auth.refreshUser).not.toHaveBeenCalled()
    expect(close).not.toHaveBeenCalled()
    state.fetch.mockResolvedValue([background])
    vi.setSystemTime(Date.now() + 1000)
    setHidden(false); await flushPromises()
    receive(background); await flushPromises()
    expect(wrapper.findComponent(ItemUseAnimation).exists()).toBe(false)
    receive(receipt('fresh')); await flushPromises()
    expect(wrapper.getComponent(ItemUseAnimation).props('asset')).toBe('use-fresh')
  } finally { window.removeEventListener(CLOSE_USER_ITEMS_EVENT, close) }
})

it('cancels the playing and waiting effects when hidden and never resumes that queue', async () => {
  const wrapper = mount(ItemUseAnimationHost, { global }); await flushPromises()
  const playing = receipt('playing'), waiting = receipt('waiting')
  receive(playing); await flushPromises()
  receive(waiting); await flushPromises()
  setHidden(true); await flushPromises()
  expect(wrapper.findComponent(ItemUseAnimation).exists()).toBe(false)
  vi.setSystemTime(Date.now() + 1000)
  state.fetch.mockResolvedValue([playing, waiting])
  setHidden(false); window.dispatchEvent(new Event('focus')); await flushPromises()
  expect(wrapper.findComponent(ItemUseAnimation).exists()).toBe(false)
})

it('does not replay the recent history on initial load or when an in-flight poll returns after a tab switch', async () => {
  const historical = receipt('history')
  vi.setSystemTime(Date.now() + 1000)
  let resolve!: (value: ReturnType<typeof receipt>[]) => void
  state.fetch.mockReturnValueOnce(new Promise<ReturnType<typeof receipt>[]>(done => { resolve = done }))
  const wrapper = mount(ItemUseAnimationHost, { global }); await flushPromises()
  receive(historical); await flushPromises()
  expect(wrapper.findComponent(ItemUseAnimation).exists()).toBe(false)
  setHidden(true)
  const background = receipt('late-poll')
  vi.setSystemTime(Date.now() + 1000)
  setHidden(false)
  resolve([historical, background]); await flushPromises()
  expect(wrapper.findComponent(ItemUseAnimation).exists()).toBe(false)
})

it('keeps only the latest waiting animation during a burst and deduplicates discarded effects', async () => {
  const wrapper = mount(ItemUseAnimationHost, { global }); await flushPromises()
  receive(receipt('playing')); await flushPromises()
  for (let i = 0; i < 50; i++) receive(receipt(`burst-${i}`))
  await flushPromises()
  expect(wrapper.getComponent(ItemUseAnimation).props('asset')).toBe('use-playing')
  wrapper.getComponent(ItemUseAnimation).vm.$emit('complete'); await flushPromises()
  expect(wrapper.getComponent(ItemUseAnimation).props('asset')).toBe('use-burst-49')
  wrapper.getComponent(ItemUseAnimation).vm.$emit('complete'); await flushPromises()
  for (let i = 0; i < 50; i++) receive(receipt(`burst-${i}`))
  await flushPromises()
  expect(wrapper.findComponent(ItemUseAnimation).exists()).toBe(false)
})

it('discards an animation that expires while waiting and delayed deliveries older than ten seconds', async () => {
  const wrapper = mount(ItemUseAnimationHost, { global }); await flushPromises()
  receive(receipt('playing')); await flushPromises()
  const stale = receipt('delayed')
  receive(receipt('waiting')); await flushPromises()
  vi.setSystemTime(Date.now() + 10_001)
  wrapper.getComponent(ItemUseAnimation).vm.$emit('complete'); await flushPromises()
  receive(stale); await flushPromises()
  expect(wrapper.findComponent(ItemUseAnimation).exists()).toBe(false)
  receive(receipt('fresh')); await flushPromises()
  expect(wrapper.getComponent(ItemUseAnimation).props('asset')).toBe('use-fresh')
})

it('keeps a fresh waiting effect when the visible tab merely regains window focus', async () => {
  const wrapper = mount(ItemUseAnimationHost, { global }); await flushPromises()
  receive(receipt('playing')); await flushPromises()
  receive(receipt('waiting')); await flushPromises()
  vi.setSystemTime(Date.now() + 1000)
  window.dispatchEvent(new Event('focus')); await flushPromises()
  wrapper.getComponent(ItemUseAnimation).vm.$emit('complete'); await flushPromises()
  expect(wrapper.getComponent(ItemUseAnimation).props('asset')).toBe('use-waiting')
})
