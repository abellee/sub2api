import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import StudioCandleScene from '../StudioCandleScene.vue'
import type { StudioGroupCard } from '../useStudioGroupCards'
import { getCacheClients } from '@/api/channelMonitorV2'
import type { MonitorCoverage } from '@/api/channelMonitorV2'
vi.mock('vue-i18n', async () => ({ ...await vi.importActual('vue-i18n'), useI18n: () => ({ t: (key: string) => key, locale: { value: 'zh' } }) }))
vi.mock('three', async () => ({ ...await vi.importActual('three'), WebGLRenderer: class { constructor() { throw new Error('No WebGL in test') } } }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isAdmin: false }) }))
vi.mock('@/api/channelMonitorV2', () => ({ getCacheClients: vi.fn().mockResolvedValue({ coverage: {}, items: [] }) }))
enableAutoUnmount(afterEach)
afterEach(() => { vi.useRealTimers(); vi.mocked(getCacheClients).mockClear() })
const coverage = { requested_start: '2026-12-04T00:00:00Z', requested_end: '2026-12-04T00:10:00Z', bucket_seconds: 300 } as MonitorCoverage
const card = (id: number): StudioGroupCard => ({
  key: `openai:${id}`, groupId: id, platform: 'openai', brandLabel: 'OpenAI', label: `OpenAI group ${id}`, buckets: [{
    bucket_start: coverage.requested_start, health: { overall: 'healthy' }, metrics: { success_rate: 1, error_rate: 0, ttft: { p50_ms: 2000 }, sync_cache_rate: .9, stream_cache_rate: .8 },
    candle: { open: 70, high: 95, low: 40, close: 90, sample_seconds: 60, low_sample: true },
  }],
} as unknown as StudioGroupCard)
describe('3D channel scene', () => {
  it('colors available success and latency by their thresholds even when overall samples are low', async () => {
    const data = card(2)
    data.buckets[0].health.overall = 'unknown'
    data.buckets[0].metrics.success_rate = .94
    data.buckets[0].metrics.error_rate = .06
    data.buckets[0].metrics.ttft.p50_ms = 15000
    const wrapper = mount(StudioCandleScene, { props: { cards: [data], coverage, loading: false, range: '90m', thresholds: { warning_error_rate: .05, critical_error_rate: .2, warning_ttft_ms: 10000, critical_ttft_ms: 20000 } } })
    await wrapper.get('.candle-host').trigger('keydown', { key: 'Home' })
    const numbers = wrapper.findAll('.candle-details dd')
    expect(numbers[0].text()).toBe('94.0%')
    expect(numbers[0].classes().join(' ')).toContain('amber')
    expect(numbers[1].text()).toBe('15.0s')
    expect(numbers[1].classes().join(' ')).toContain('amber')
    expect(wrapper.find('.candle-tracks .plot-client-details').exists()).toBe(false)
    expect(wrapper.find('.candle-stage .plot-client-details').exists()).toBe(true)
  })
  it('only selects hovered group names and removes client details after leaving', async () => {
    vi.useFakeTimers()
    const wrapper = mount(StudioCandleScene, { props: { cards: [card(9), card(2)], coverage, loading: false, range: '90m' } })
    await flushPromises()
    expect(wrapper.find('.candle-readout').exists()).toBe(false)
    expect(wrapper.find('.cache-clients-panel').exists()).toBe(false)
    expect(wrapper.findAll('.track-brand-section')).toHaveLength(1)
    expect(wrapper.find('.track-number').exists()).toBe(false)
    const name = wrapper.findAll('.candle-track')[0]
    expect(name.text()).toContain('OpenAI group 2')
    await name.trigger('pointerenter')
    expect(name.attributes('aria-pressed')).toBe('false')
    expect(name.classes()).toContain('highlighted')
    expect(wrapper.find('.cache-clients-panel').exists()).toBe(true)
    expect(wrapper.find('.candle-readout').exists()).toBe(false)
    await vi.advanceTimersByTimeAsync(180)
    expect(getCacheClients).toHaveBeenCalledTimes(1)
    await name.trigger('pointerleave')
    await vi.advanceTimersByTimeAsync(121)
    expect(wrapper.find('.cache-clients-panel').exists()).toBe(false)
    expect(name.attributes('aria-pressed')).toBe('false')
  })
  it('keeps click selection after leaving and restores it after another row is hovered', async () => {
    vi.useFakeTimers()
    const wrapper = mount(StudioCandleScene, { props: { cards: [card(2), card(9)], coverage, loading: false, range: '90m' } })
    const [first, second] = wrapper.findAll('.candle-track')
    await first.trigger('click')
    expect(first.attributes('aria-pressed')).toBe('true')
    await first.trigger('pointerleave')
    await vi.advanceTimersByTimeAsync(121)
    expect(first.classes()).toContain('selected')
    expect(wrapper.find('.cache-clients-panel').text()).toContain('OpenAI group 2')
    await second.trigger('pointerenter')
    expect(second.classes()).toContain('highlighted')
    expect(second.attributes('aria-pressed')).toBe('false')
    expect(first.attributes('aria-pressed')).toBe('true')
    await second.trigger('pointerleave')
    await vi.advanceTimersByTimeAsync(121)
    expect(first.classes()).toContain('highlighted')
    expect(second.classes()).not.toContain('highlighted')
    expect(wrapper.find('.cache-clients-panel').text()).toContain('OpenAI group 2')
    await second.trigger('click')
    expect(first.attributes('aria-pressed')).toBe('false')
    expect(second.attributes('aria-pressed')).toBe('true')
    await wrapper.setProps({ cards: [card(2)] })
    expect(wrapper.find('.cache-clients-panel').exists()).toBe(false)
  })
  it('keeps four colored interval metrics keyboard-accessible without WebGL', async () => {
    const wrapper = mount(StudioCandleScene, { props: { cards: [card(9), card(2)], coverage, loading: false, range: '90m' } })
    await flushPromises()
    expect(wrapper.get('.candle-scene-message').text()).toContain('channelMonitorV2.candles.unavailable')
    await wrapper.get('.candle-host').trigger('keydown', { key: 'Home' })
    expect(wrapper.findAll('.candle-details dd')).toHaveLength(4)
    expect(wrapper.findAll('.candle-details dd').map(x => x.text())).toEqual(['100.0%', '2.0s', '90.0%', '80.0%'])
    expect(wrapper.findAll('.candle-details dd')[2].classes().join(' ')).toContain('cyan')
    await wrapper.get('.candle-host').trigger('keydown', { key: 'ArrowRight' })
    expect(wrapper.get('.candle-missing').text()).toBe('channelMonitorV2.matrix.noTraffic')
    await wrapper.get('.candle-host').trigger('keydown', { key: 'ArrowDown' })
    expect(wrapper.get('.candle-selected-heading').text()).toContain('OpenAI group 9')
    await wrapper.get('.candle-host').trigger('pointerleave')
    expect(wrapper.find('.candle-readout').exists()).toBe(false)
  })
  it('replaces the plot with a skeleton while loading', () => {
    const wrapper = mount(StudioCandleScene, { props: { cards: [], coverage: null, loading: true, range: '90m' } })
    expect(wrapper.get('.candle-skeleton').attributes('aria-busy')).toBe('true')
    expect(wrapper.find('.candle-host').exists()).toBe(false)
    expect(wrapper.find('.candle-readout').exists()).toBe(false)
  })
  it('supports a fullscreen fallback and closes it with Escape', async () => {
    const wrapper = mount(StudioCandleScene, { props: { cards: [card(2)], coverage, loading: false, range: '90m' } })
    await wrapper.findAll('.candle-tools button')[2].trigger('click')
    expect(wrapper.classes()).toContain('scene-expanded')
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await flushPromises()
    expect(wrapper.classes()).not.toContain('scene-expanded')
  })
})
