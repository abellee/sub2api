import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import StudioCandleScene from '../StudioCandleScene.vue'
import type { StudioGroupCard } from '../useStudioGroupCards'
import type { MonitorCoverage } from '@/api/channelMonitorV2'
vi.mock('vue-i18n', async () => ({ ...await vi.importActual('vue-i18n'), useI18n: () => ({ t: (key: string) => key, locale: { value: 'zh' } }) }))
vi.mock('three', async () => ({ ...await vi.importActual('three'), WebGLRenderer: class { constructor() { throw new Error('No WebGL in test') } } }))
enableAutoUnmount(afterEach)
const coverage = { requested_start: '2026-12-04T00:00:00Z', requested_end: '2026-12-04T00:10:00Z', bucket_seconds: 300 } as MonitorCoverage
const card = (id: number): StudioGroupCard => ({
  key: `openai:${id}`, groupId: id, platform: 'openai', label: `OpenAI group ${id}`, buckets: [{
    bucket_start: coverage.requested_start, health: {}, metrics: { success_rate: 1, error_rate: 0, ttft: { p50_ms: 2000 }, sync_cache_rate: .9, stream_cache_rate: .8 },
    candle: { open: 70, high: 95, low: 40, close: 90, sample_seconds: 60, low_sample: true },
  }],
} as unknown as StudioGroupCard)
describe('3D channel scene', () => {
  it('keeps values and keyboard selection usable without WebGL', async () => {
    const wrapper = mount(StudioCandleScene, { props: { cards: [card(9), card(2)], coverage, loading: false } })
    await flushPromises()
    expect(wrapper.get('.candle-scene-message').text()).toContain('channelMonitorV2.candles.unavailable')
    expect(wrapper.findAll('.candle-track')[0].text()).toContain('OpenAI group 2')
    expect(wrapper.get('.candle-values').text()).toContain('95.0')
    expect(wrapper.get('.candle-low-sample').exists()).toBe(true)
    await wrapper.get('.candle-host').trigger('keydown', { key: 'ArrowRight' })
    expect(wrapper.get('.candle-missing').text()).toBe('channelMonitorV2.matrix.noTraffic')
    await wrapper.get('.candle-host').trigger('keydown', { key: 'ArrowDown' })
    expect(wrapper.get('.candle-selected-heading').text()).toContain('OpenAI group 9')
    const clients = wrapper.find('.candle-readout-footer button')
    await clients.trigger('click')
    expect(wrapper.emitted('clients')?.[0][0]).toMatchObject({ groupId: 9 })
  })
  it('replaces the plot with a skeleton while loading', () => {
    const wrapper = mount(StudioCandleScene, { props: { cards: [], coverage: null, loading: true } })
    expect(wrapper.get('.candle-skeleton').attributes('aria-busy')).toBe('true')
    expect(wrapper.find('.candle-host').exists()).toBe(false)
    expect(wrapper.find('.candle-readout').exists()).toBe(false)
  })
  it('supports a fullscreen fallback and closes it with Escape', async () => {
    const wrapper = mount(StudioCandleScene, { props: { cards: [card(2)], coverage, loading: false } })
    await wrapper.findAll('.candle-tools button')[2].trigger('click')
    expect(wrapper.classes()).toContain('scene-expanded')
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await flushPromises()
    expect(wrapper.classes()).not.toContain('scene-expanded')
  })
})
