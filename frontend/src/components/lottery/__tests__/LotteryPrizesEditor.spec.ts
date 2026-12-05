import { afterEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { reactive } from 'vue'
import LotteryPrizesEditor from '../LotteryPrizesEditor.vue'
import type { PrizeDraft } from '@/api/lottery'

const api = vi.hoisted(() => ({ fetchManagedItems: vi.fn() }))
vi.mock('@/api/pointsShop', () => api)
enableAutoUnmount(afterEach)
it('selects an item from the library, uses its name and configures only its quantity', async () => {
  api.fetchManagedItems.mockResolvedValue([{ id: 7, name: 'Shield', status: 'active' }])
  const prizes = reactive<PrizeDraft[]>([{ name: 'old', prize_type: 'balance', value: 1, weight: 0, stock: 1, codesText: '' }])
  const wrapper = mount(LotteryPrizesEditor, { props: { modelValue: prizes } })
  await wrapper.findAll('.select-trigger')[0]!.trigger('click')
  await wrapper.findAll('[role="option"]').find(o => o.text() === '道具')!.trigger('click'); await flushPromises()
  await wrapper.get('[aria-label="选择奖品道具"]').setValue('7')
  await wrapper.get('[aria-label="每份道具数量"]').setValue('3')
  expect(prizes[0]).toMatchObject({ name: 'Shield', item_id: 7, value: 3, prize_type: 'item' })
  expect(wrapper.find('input[placeholder="奖品名称"]').exists()).toBe(false)
  expect(wrapper.find('[aria-label="奖品面额"]').exists()).toBe(false)
  expect(api.fetchManagedItems).toHaveBeenCalledWith(true)
})
