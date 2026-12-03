import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import type { MonitorMetric } from '@/api/channelMonitorV2'
import StudioMonitorSummary from '../StudioMonitorSummary.vue'

vi.mock('vue-i18n', async () => ({ ...await vi.importActual('vue-i18n'), useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
const metrics = { request_count: 20, success_rate: .94, error_rate: .06, sync_cache_rate: .9, stream_cache_rate: .4, ttft: { p50_ms: 1000, avg_ms: 9000 } } as MonitorMetric

describe('global monitor summary', () => {
  it('uses global success, split cache rates, and the actual average TTFT', () => {
    const wrapper = mount(StudioMonitorSummary, { props: { metrics, loading: false } })
    expect(wrapper.findAll('strong').map(x => x.text())).toEqual(['94.0%', '40.0%', '90.0%', '9.0s'])
    expect(wrapper.findAll('strong')[0].classes().join(' ')).toContain('amber')
    expect(wrapper.findAll('strong')[1].classes().join(' ')).toContain('red')
  })
  it('distinguishes absent data from real zero rates and shows a loading skeleton', async () => {
    const wrapper = mount(StudioMonitorSummary, { props: { loading: true } })
    expect(wrapper.attributes('aria-busy')).toBe('true')
    expect(wrapper.findAll('strong')).toHaveLength(0)
    await wrapper.setProps({ loading: false })
    expect(wrapper.findAll('strong').map(x => x.text())).toEqual(['—', '—', '—', '—'])
    await wrapper.setProps({ metrics: { ...metrics, success_rate: 0, sync_cache_rate: 0, stream_cache_rate: 0, ttft: { ...metrics.ttft, avg_ms: null } } })
    expect(wrapper.findAll('strong').map(x => x.text())).toEqual(['0.00%', '0.00%', '0.00%', '—'])
  })
})
