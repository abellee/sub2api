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
const receipt = (id: string) => ({ id, user_id: 2, item_id: 7, name: 'Balance', kind: 'grant_balance', value: '0.10', cover_asset: 'cover', animation_asset: 'use', target: 'balance', completed_at: new Date().toISOString() })
function receive(value: unknown) { window.dispatchEvent(new CustomEvent(ITEM_EFFECT_COMPLETED_EVENT, { detail: value })) }
enableAutoUnmount(afterEach)
beforeEach(() => {
  localStorage.clear(); vi.clearAllMocks()
  state.auth = reactive({ user: { id: 2 }, refreshUser: vi.fn().mockResolvedValue({}) })
  state.fetch.mockResolvedValue([])
})
it('queues completed effects, deduplicates socket and poll replays, and refreshes only on arrival', async () => {
  const wrapper = mount(ItemUseAnimationHost, { global }); await flushPromises()
  receive(receipt('one')); receive(receipt('one')); receive(receipt('two')); await flushPromises()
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
