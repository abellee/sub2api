import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import TokenTrendScene from '../TokenTrendScene.vue'
import type { TrendDataPoint } from '@/types'

enableAutoUnmount(afterEach)
vi.mock('vue-i18n', async () => ({ ...await vi.importActual('vue-i18n'), useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('three', async () => ({ ...await vi.importActual('three'), WebGLRenderer: class { constructor() { throw new Error('No WebGL in this test') } } }))
const point = (overrides: Partial<TrendDataPoint> = {}): TrendDataPoint => ({ date: '2026-12-04', requests: 1, input_tokens: 100, output_tokens: 20, cache_creation_tokens: 50, cache_read_tokens: 150, total_tokens: 320, cost: .2, actual_cost: .1, ...overrides })

describe('TokenTrendScene', () => {
  it('shows a dashboard skeleton while loading instead of stale data', async () => {
    const wrapper = mount(TokenTrendScene, { props: { trendData: [point()], loading: true } })
    expect(wrapper.get('.skeleton-trend').attributes('aria-busy')).toBe('true')
    expect(wrapper.findAll('.legend-chips .animate-pulse')).toHaveLength(5)
    expect(wrapper.find('.trend-readout').exists()).toBe(false)
    expect(wrapper.find('.trend-host').exists()).toBe(false)
    await wrapper.setProps({ loading: false })
    expect(wrapper.find('.skeleton-trend').exists()).toBe(false)
    expect(wrapper.get('.trend-readout').text()).toContain('50.0%')
  })

  it('keeps native token values and cache hit rate available without WebGL', async () => {
    const wrapper = mount(TokenTrendScene, { props: { trendData: [point()] } })
    await vi.dynamicImportSettled()
    expect(wrapper.get('.trend-unavailable').text()).toBe('usage.trend3dUnavailable')
    expect(wrapper.findAll('.trend-readout span').map(node => node.text())).toEqual(['2026-12-04', '100', '20', '50', '150', '50.0%'])
    expect(wrapper.findAll('.percent-scale span').map(node => node.text())).toEqual(['100%', '80%', '60%', '40%', '20%', '0%'])
    const button = wrapper.get('.trend-legend button')
    await button.trigger('click')
    expect(button.attributes('aria-pressed')).toBe('false')
    expect(wrapper.findAll('.trend-readout span')[1].isVisible()).toBe(false)
    await button.trigger('click')
    expect(button.attributes('aria-pressed')).toBe('true')
  })

  it('supports keyboard inspection and a zero prompt count', async () => {
    const wrapper = mount(TokenTrendScene, { props: { trendData: [point({ date: 'first', input_tokens: 0, cache_creation_tokens: 0, cache_read_tokens: 0 }), point({ date: 'last' })] } })
    await wrapper.get('.trend-host').trigger('keydown', { key: 'Home' })
    expect(wrapper.get('.trend-readout').text()).toContain('first')
    expect(wrapper.get('.trend-readout').text()).toContain('0.0%')
    await wrapper.get('.trend-host').trigger('keydown', { key: 'ArrowRight' })
    expect(wrapper.get('.trend-readout').text()).toContain('last')
    expect(wrapper.get('.trend-readout').text()).toContain('50.0%')
  })
})
