import { expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import ItemGrantModal from '../ItemGrantModal.vue'
import type { ItemGrant } from '@/api/inventory'

vi.mock('vue-i18n', async importOriginal => ({ ...await importOriginal<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/api/groups', () => ({ getAvailable: async () => [{ id: 174, name: 'Gemini Ultra' }, { id: 175, name: 'Gemini Flash' }] }))
const grant: ItemGrant = { id: 1, user_id: 2, item_id: 7, name: '护盾', description: '消费抵扣', quantity: 2, cover_asset: 'cover', general_animation_asset: 'general', expires_at: '2026-12-06T00:00:00Z', created_at: '2026-12-05T00:00:00Z', effect: { kind: 'usage_credit', credit: '2.5', min_percent: 10, exhaust_percent: 5 } }
const global = { stubs: { PointsAssetPreview: { props: ['asset', 'animation', 'fallbackAsset'], template: '<div data-testid="art" :data-asset="asset" :data-animation="animation" :data-fallback="fallbackAsset" />' } } }

it('uses the general animation and lottery celebration, showing quantity, expiry and item actions', async () => {
  const wrapper = mount(ItemGrantModal, { props: { grant }, global })
  expect(wrapper.get('[data-testid="lottery-win-confetti"]').findAll('i')).toHaveLength(160)
  expect(wrapper.get('[data-testid="art"]').attributes()).toMatchObject({ 'data-asset': 'general', 'data-animation': 'true', 'data-fallback': 'cover' })
  expect(wrapper.text()).toContain('护盾 ×2')
  expect(wrapper.text()).toContain('common.inventory.expiryTime')
  expect(wrapper.text()).toContain(new Date(grant.expires_at!).toLocaleString())
  expect(wrapper.get('[data-testid="item-grant-properties"]').text()).toContain('$2.50')
  expect(wrapper.get('[data-testid="item-grant-properties"]').text()).toContain('10%')
  expect(wrapper.get('[data-testid="item-grant-properties"]').text()).toContain('5%')
  expect(wrapper.findAll('button')).toHaveLength(4)
  expect(wrapper.find('[data-testid="lottery-win-close"]').exists()).toBe(false)
  expect(wrapper.find('[data-testid="lottery-win-svg"]').exists()).toBe(false)
  await wrapper.get('[data-testid="item-grant-view"]').trigger('click')
  expect(wrapper.emitted('view')).toHaveLength(1)
  await wrapper.get('[data-testid="item-grant-close"]').trigger('click')
  expect(wrapper.emitted('close')).toHaveLength(1)
})

it('falls back to the cover and labels the administrator preview without claiming a real grant', () => {
  const wrapper = mount(ItemGrantModal, { props: { grant: { ...grant, general_animation_asset: '', expires_at: undefined }, preview: true }, global })
  expect(wrapper.get('[data-testid="art"]').attributes()).toMatchObject({ 'data-asset': 'cover', 'data-animation': 'false' })
  expect(wrapper.text()).toContain('common.inventory.receivedPreviewHint')
  expect(wrapper.text()).toContain('common.inventory.permanent')
  expect(wrapper.find('[data-testid="item-grant-view"]').exists()).toBe(false)
  expect(wrapper.findAll('button')).toHaveLength(3)
})

it.each([
  { effect: { kind: 'grant_balance' as const, amount: '0.12345678' }, text: '+$0.12345678' },
  { effect: { kind: 'grant_points' as const, points: 100 }, text: '+100' },
  { effect: { kind: 'grant_item' as const, item_name: '奖励道具', quantity: 3 }, text: '奖励道具 ×3' },
])('shows each configured effect property', ({ effect, text }) => {
  const wrapper = mount(ItemGrantModal, { props: { grant: { ...grant, effect } }, global })
  expect(wrapper.get('[data-testid="item-grant-properties"]').text()).toContain(text)
})

it('shows selected usage restrictions on a separate tab with the reward', async () => {
  const wrapper = mount(ItemGrantModal, { props: { grant: { ...grant, usage_scope: { models: ['neon', 'flash'], request_types: ['stream', 'sync'], billing_modes: ['token', 'image'], group_ids: [174, 175] } } }, global })
  expect(wrapper.find('[data-testid="item-scope-summary"]').exists()).toBe(false)
  await wrapper.findAll('[role="tab"]')[1]!.trigger('click')
  await flushPromises()
  const summary = wrapper.get('[data-testid="item-scope-summary"]').text()
  for (const value of ['neon', 'flash', 'usage.stream', 'usage.sync', 'billingModeToken', 'billingModeImage', 'Gemini Ultra', 'Gemini Flash']) expect(summary).toContain(value)
  expect(summary).not.toContain('#174')
})
