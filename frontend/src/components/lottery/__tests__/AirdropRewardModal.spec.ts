import { afterEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import AirdropRewardModal from '../airdrop/AirdropRewardModal.vue'
import AirdropBattleDialog from '../airdrop/AirdropBattleDialog.vue'
import ItemGrantModal from '@/components/user/ItemGrantModal.vue'
import type { LotteryClient } from '@/api/lotteryClient'
import type { ManagedItem } from '@/api/pointsShop'
import { OPEN_USER_RESOURCE_EVENT } from '@/composables/userResourceEvents'

vi.mock('vue-i18n', async original => ({ ...await original<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
const global = { stubs: { PointsAssetPreview: { props: ['asset', 'animation', 'fallbackAsset'], template: '<div data-testid="item-art" :data-asset="asset" :data-animation="animation" :data-fallback="fallbackAsset" />' } } }
const item = { id: 7, name: 'Token护盾', description: '抵扣请求消费', cover_asset: 'cover', general_animation_asset: 'general', quantity: 99, status: 'active', effect: { kind: 'usage_credit', credit: '2', min_percent: 10, exhaust_percent: 5 }, usage_scope: { models: ['test-model'] } }
it('uses the same received-item modal and configured animation as item management', async () => {
  const wrapper = mount(AirdropRewardModal, { props: { reward: { name: item.name, quantity: 3, item: item as ManagedItem }, preview: true, presentation: 'lottery' }, global })
  expect(wrapper.getComponent(ItemGrantModal).props('preview')).toBe(true)
  expect(wrapper.get('[data-testid="item-art"]').attributes()).toMatchObject({ 'data-asset': 'general', 'data-animation': 'true', 'data-fallback': 'cover' })
  expect(wrapper.find('[data-testid="lottery-win-svg"]').exists()).toBe(false)
  expect(wrapper.get('[data-testid="item-grant-result"]').text()).toContain('Token护盾 ×3')
  expect(wrapper.get('[data-testid="item-grant-properties"]').text()).toContain('$2.00')
  await wrapper.findAll('[role="tab"]')[1]!.trigger('click')
  expect(wrapper.get('[data-testid="item-scope-summary"]').text()).toContain('test-model')
})
it('looks up the awarded item in the current user inventory and keeps the awarded quantity', async () => {
  const get = vi.fn().mockResolvedValueOnce({ data: { code: 0, data: { items: [{ ...item, id: 99 }], total: 101 } } }).mockResolvedValueOnce({ data: { code: 0, data: { items: [item], total: 101 } } })
  const client = { http: { get } } as unknown as LotteryClient
  const wrapper = mount(AirdropRewardModal, { props: { reward: { item_id: 7, name: item.name, quantity: 2 }, client }, global })
  await flushPromises()
  expect(get).toHaveBeenNthCalledWith(2, '/v1/me/items', { params: { page: 2, page_size: 100 } })
  expect(wrapper.getComponent(AirdropBattleDialog).props('reward')).toMatchObject({ item_id: 7, quantity: 2, general_animation_asset: 'general' })
  expect(wrapper.get('[data-testid="item-art"]').attributes('data-asset')).toBe('general')
  const view = vi.fn(); window.addEventListener(OPEN_USER_RESOURCE_EVENT, view)
  await wrapper.get('[data-testid="airdrop-found-dialog"] button').trigger('click')
  expect(wrapper.emitted('close')).toHaveLength(1)
  expect(view.mock.calls[0][0].detail).toBe('items')
  window.removeEventListener(OPEN_USER_RESOURCE_EVENT, view)
})
it('keeps confirmed supplies visible if artwork cannot be loaded and ignores late data after closing', async () => {
  let finish: (value: unknown) => void = () => {}
  const get = vi.fn().mockRejectedValueOnce(new Error('offline')).mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
  const client = { http: { get } } as unknown as LotteryClient
  const wrapper = mount(AirdropRewardModal, { props: { reward: { item_id: 7, name: item.name, quantity: 2 }, client }, global })
  await flushPromises()
  expect(wrapper.get('[data-testid="airdrop-found-item"]').text()).toContain('Token护盾 ×2')
  await wrapper.setProps({ reward: { item_id: 7, name: item.name, quantity: 1 } })
  await wrapper.setProps({ reward: null })
  finish({ data: { code: 0, data: { items: [item], total: 1 } } }); await flushPromises()
  expect(wrapper.findComponent(AirdropBattleDialog).exists()).toBe(false)
})

it('uses the cover when no general animation exists and forwards retry', async () => {
 const wrapper=mount(AirdropRewardModal,{props:{reward:{name:item.name,quantity:1,item:{...item,general_animation_asset:''} as ManagedItem},canRetry:true,wins:1,maxWins:2},global})
 expect(wrapper.get('[data-testid="item-art"]').attributes()).toMatchObject({'data-asset':'cover','data-animation':'false'})
 await wrapper.findAll('button').find(button=>button.text() === '继续搜寻')!.trigger('click')
 expect(wrapper.emitted('retry')).toHaveLength(1)
})
