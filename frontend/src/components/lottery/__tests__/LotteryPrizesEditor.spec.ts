import { afterEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { reactive } from 'vue'
import LotteryPrizesEditor from '../LotteryPrizesEditor.vue'
import type { PrizeDraft } from '@/api/lottery'
import type { ManagedItem } from '@/api/pointsShop'

const api = vi.hoisted(() => ({ fetchManagedItems: vi.fn(), pointsAssetURL: (id: string) => `/assets/${id}` }))
vi.mock('@/api/pointsShop', () => api)
enableAutoUnmount(afterEach)
it('edits an explicit 0.0001% probability without exposing relative weights', async () => {
  const prizes = reactive<(PrizeDraft & { probability?: number })[]>([{ name: 'Rare', item_id: 7, prize_type: 'item', value: 1, weight: 1, stock: 1, codesText: '' }])
  const wrapper = mount(LotteryPrizesEditor, { props: { modelValue: prizes, probability: true, instant: true, availableItems: [] } })
  expect(wrapper.find('[aria-label="奖品权重"]').exists()).toBe(false)
  await wrapper.get('[aria-label="奖品中奖概率"]').setValue('0.0001')
  expect(prizes[0]!.probability).toBe(1)
  await wrapper.get('[aria-label="奖品中奖概率"]').setValue('0')
  expect(prizes[0]!.probability).toBe(0)
})
it('edits each prize decay independently and defaults new prizes to zero', async () => {
  const prizes = reactive<(PrizeDraft & { repeat_win_decay_percent?: number })[]>([
    { name: 'A', item_id: 7, prize_type: 'item', value: 1, weight: 0, stock: 1, codesText: '' },
    { name: 'B', item_id: 8, prize_type: 'item', value: 1, weight: 0, stock: 1, codesText: '', repeat_win_decay_percent: 75 }
  ])
  const wrapper = mount(LotteryPrizesEditor, { props: { modelValue: prizes, probability: true, instant: true, itemOnly: true, availableItems: [] } })
  const inputs = wrapper.findAll('[aria-label="奖品中奖后概率降低比例"]')
  expect(inputs[0]!.element).toHaveProperty('value', '0')
  await inputs[0]!.setValue('12.5')
  expect(prizes.map(p => p.repeat_win_decay_percent)).toEqual([12.5, 75])
  await inputs[1]!.setValue('0')
  expect(prizes.map(p => p.repeat_win_decay_percent)).toEqual([12.5, 0])
  await inputs[0]!.setValue('')
  expect(prizes[0]!.repeat_win_decay_percent).toBeNaN()
  await wrapper.findAll('button').find(button => button.text() === '+ 添加奖品')!.trigger('click')
  expect(wrapper.findAll('[aria-label="奖品中奖后概率降低比例"]')[2]!.element).toHaveProperty('value', '0')
})
it('uses the selected item cover and name, with only total quantity and weight', async () => {
  api.fetchManagedItems.mockResolvedValue([{ id: 7, name: 'Shield', cover_asset: 'shield-cover', status: 'active' }])
  const prizes = reactive<PrizeDraft[]>([{ name: 'old', prize_type: 'balance', value: 1, weight: 0, stock: 1, codesText: '' }])
  const wrapper = mount(LotteryPrizesEditor, { props: { modelValue: prizes } })
  await wrapper.findAll('.select-trigger')[0]!.trigger('click')
  await wrapper.findAll('[role="option"]').find(o => o.text() === '道具')!.trigger('click'); await flushPromises()
  await wrapper.get('[aria-label="选择奖品道具"]').setValue('7')
  await wrapper.get('[aria-label="奖池道具数量"]').setValue('3')
  await wrapper.get('[aria-label="奖品权重"]').setValue('2')
  expect(prizes[0]).toMatchObject({ name: 'Shield', item_id: 7, value: 1, stock: 3, weight: 2, prize_type: 'item' })
  expect(wrapper.get('img').attributes('src')).toBe('/assets/shield-cover')
  expect(wrapper.text()).toContain('Shield')
  expect(wrapper.findAll('input[type="number"]')).toHaveLength(2)
  expect(wrapper.find('[aria-label="每份道具数量"]').exists()).toBe(false)
  expect(wrapper.find('input[placeholder="奖品名称"]').exists()).toBe(false)
  expect(wrapper.find('[aria-label="奖品面额"]').exists()).toBe(false)
  expect(api.fetchManagedItems).toHaveBeenCalledWith(true)
})

it('preserves the total count of an older prize when switching to one item per winner', async () => {
  api.fetchManagedItems.mockResolvedValue([{ id: 7, name: 'Shield', cover_asset: 'shield-cover' }])
  const prizes = reactive<PrizeDraft[]>([{ name: 'Old name', prize_type: 'item', item_id: 7, value: 3, weight: 4, stock: 2, codesText: '' }])
  const wrapper = mount(LotteryPrizesEditor, { props: { modelValue: prizes } })
  await flushPromises()
  expect(prizes[0]).toMatchObject({ value: 1, stock: 6, weight: 4 })
  expect(wrapper.get('[aria-label="奖池道具数量"]').element).toHaveProperty('value', '6')
  expect(wrapper.text()).toContain('Shield')
})

it('only adds items and hides prize types for airdrops', async () => {
  const prizes = reactive<PrizeDraft[]>([])
  const wrapper = mount(LotteryPrizesEditor, { props: { modelValue: prizes, itemOnly: true, availableItems: [{ id: 7, name: 'Supply' }] as ManagedItem[] } })
  await wrapper.findAll('button').find(button => button.text() === '+ 添加奖品')!.trigger('click')
  expect(prizes[0]).toMatchObject({ prize_type: 'item', value: 1, stock: 1 })
  expect(wrapper.find('.select-trigger').exists()).toBe(false)
  expect(wrapper.find('[aria-label="奖品面额"]').exists()).toBe(false)
  await wrapper.get('[aria-label="选择奖品道具"]').setValue('7')
  expect(prizes[0]).toMatchObject({ prize_type: 'item', item_id: 7, name: 'Supply' })
})
