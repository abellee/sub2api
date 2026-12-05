import { afterEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { ref } from 'vue'
import LotteryDrawPanel from '../LotteryDrawPanel.vue'
import type { LotteryClient } from '@/api/lotteryClient'

vi.mock('@/composables/useMenuStatus', () => ({ refreshMenuStatus: vi.fn(), useMenuStatus: () => ({ lotteryVisible: ref(true), menuReady: ref(true) }) }))
vi.mock('@/composables/usePushNotificationTour', () => ({ guidePushIfDisabled: vi.fn() }))
vi.mock('@/composables/useUserPoints', () => ({ refreshUserPoints: vi.fn() }))
enableAutoUnmount(afterEach)
it('disables participation when points are insufficient and identifies item prizes', async () => {
  const activity = { id: 1, name: 'Points lottery', starts_at: new Date(Date.now() - 1000).toISOString(), draws_at: new Date(Date.now() + 60000).toISOString(), phase: 'joining', joined: false, eligible: false, eligible_reason: '积分不足', prizes: [{ id: 7, name: 'Shield', prize_type: 'item', value: 2, stock: 1, granted_count: 0 }] }
  const post = vi.fn()
  const client = { http: { get: vi.fn((path: string) => Promise.resolve({ data: { code: 0, data: path === '/v1/activities' ? { activities: [activity] } : { winners: [] } } })), post } } as unknown as LotteryClient
  const wrapper = mount(LotteryDrawPanel, { props: { client }, global: { stubs: { LotteryFlipCountdown: true, LotteryMarkdownCard: true } } }); await flushPromises()
  const button = wrapper.get('[data-testid="lottery-insufficient-points"]')
  expect(button.text()).toBe('积分不足')
  expect(button.attributes('disabled')).toBeDefined()
  await button.trigger('click'); expect(post).not.toHaveBeenCalled()
  expect(wrapper.text()).toContain('道具')
  expect(wrapper.text()).toContain('×2')
})
