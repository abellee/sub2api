import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import UsageEffectBadges from '../UsageEffectBadges.vue'
import pointsIcon from '@/assets/icons/points-image-color.svg'
import type { UsageEffect } from '@/api/usageEffects'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string, values?: { id: number }) => values ? `Item #${values.id}` : key }) }))
vi.mock('@/api/pointsShop', () => ({ pointsAssetURL: (id: string) => `/assets/${id}` }))

describe('recorded usage effects', () => {
  it('uses the fixed points icon and the exact item icon and stored discount', () => {
    const effects: UsageEffect[] = [
      { effect_id: 'points', event_id: 'event', kind: 'points', value: '10' },
      { effect_id: 'item', event_id: 'event', kind: 'item', item_id: 7, value: '2' },
      { effect_id: 'cost', event_id: 'event', kind: 'cost', item_id: 8, value: '8折', cost_before: '0.10', cost_after: '0.08' },
    ]
    const wrapper = mount(UsageEffectBadges, { props: { effects, items: {
      7: { id: 7, name: 'Reward', cover_asset: 'reward-cover', active_asset: '' },
      8: { id: 8, name: 'Discount', cover_asset: 'discount-cover', active_asset: 'discount-active' },
    } } })
    expect(wrapper.text()).toContain('+10')
    expect(wrapper.text()).toContain('×2')
    expect(wrapper.text()).toContain('8折')
    expect(wrapper.findAll('img').map(img => img.attributes('src'))).toEqual([pointsIcon, '/assets/reward-cover', '/assets/discount-active'])
  })

  it('keeps the saved result visible if the item metadata is missing', () => {
    const wrapper = mount(UsageEffectBadges, { props: { effects: [{ effect_id: 'cost', event_id: 'e', kind: 'cost', item_id: 8, value: '8折' }], items: {} } })
    expect(wrapper.text()).toContain('Item #8')
    expect(wrapper.text()).toContain('8折')
    expect(wrapper.find('img').exists()).toBe(false)
  })
})
