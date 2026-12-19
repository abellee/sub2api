import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { useThreeNetworkEndpointStore } from '@/stores/threeNetworkEndpoint'

const fetchStatus = vi.hoisted(() => vi.fn())
vi.mock('@/api/threeNetworkOptimization', () => ({ fetchThreeNetworkEndpointStatus: fetchStatus }))

const copyToClipboard = vi.fn().mockResolvedValue(true)

const messages: Record<string, string> = {
  'keys.endpoints.title': 'API 端点',
  'keys.endpoints.default': '默认',
  'keys.endpoints.copied': '已复制',
  'keys.endpoints.copiedHint': '已复制到剪贴板',
  'keys.endpoints.clickToCopy': '点击可复制此端点',
  'keys.endpoints.speedTest': '测速',
  'keys.endpoints.direct': '直连',
  'keys.endpoints.usedTraffic': '已用 {amount}',
  'keys.endpoints.remainingTraffic': '剩余流量',
}

vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({
    t: (key: string, params?: { amount: string }) => (messages[key] ?? key).replace('{amount}', params?.amount ?? ''),
  }),
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({
    copyToClipboard,
  }),
}))

import EndpointPopover from '../EndpointPopover.vue'
enableAutoUnmount(afterEach)
afterEach(() => { vi.useRealTimers(); vi.restoreAllMocks(); vi.unstubAllGlobals() })

describe('EndpointPopover', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    copyToClipboard.mockResolvedValue(true)
    setActivePinia(createPinia())
    fetchStatus.mockReset().mockResolvedValue({ mode: 'unknown', quota: null, resumes_at: null, server_time: new Date().toISOString() })
  })

  it('在桌面端保留地址说明和复制提示', () => {
    const wrapper = mount(EndpointPopover, {
      props: {
        apiBaseUrl: 'https://default.example.com/v1',
        customEndpoints: [
          {
            name: '备用线路',
            endpoint: 'https://backup.example.com/v1',
            description: '自定义说明',
          },
        ],
      },
    })

    expect(wrapper.text()).toContain('自定义说明')
    expect(wrapper.text()).toContain('点击可复制此端点')
    expect(wrapper.find('[role="button"]').attributes('title')).toBeUndefined()
    expect(wrapper.find('[title="自定义说明"]').exists()).toBe(false)
  })

  it('tabs all desktop endpoints only while the full row cannot fit next to the actions', async () => {
    vi.stubGlobal('requestAnimationFrame', (callback: FrameRequestCallback) => callback(0))
    let resize: ResizeObserverCallback
    vi.stubGlobal('ResizeObserver', class {
      constructor(callback: ResizeObserverCallback) { resize = callback }
      observe = vi.fn()
      disconnect = vi.fn()
    })
    const wrapper = mount(EndpointPopover, { props: {
      apiBaseUrl: 'https://default.example.com',
      customEndpoints: [
        { name: '三网优化', endpoint: 'https://fast.example.com', description: '' },
        { name: '生图/视频', endpoint: 'https://media.example.com', description: '' },
      ],
    } })
    await flushPromises()
    const row = wrapper.get('.endpoint-list').element
    const width = vi.spyOn(row.parentElement!, 'getBoundingClientRect')
    vi.spyOn(row, 'getBoundingClientRect').mockImplementation(() => ({ width: row.classList.contains('endpoint-tabbed') ? 450 : 960 } as DOMRect))
    async function fit(space: number) {
      width.mockReturnValue({ width: space } as DOMRect)
      resize([], {} as ResizeObserver)
      await flushPromises()
    }
    await fit(960)
    expect(wrapper.findAll('.endpoint-url')).toHaveLength(3)
    await fit(959)
    expect(wrapper.findAll('[role=tab]')).toHaveLength(3)
    await wrapper.findAll('[role=tab]')[2].trigger('click')
    await fit(900)
    expect(wrapper.get('[role=tabpanel] .endpoint-url').text()).toBe('https://media.example.com')
    await fit(990)
    expect(wrapper.find('[role=tablist]').exists()).toBe(false)
    expect(wrapper.findAll('.endpoint-url')).toHaveLength(3)
    await fit(800)
    expect(wrapper.get('[role=tab][aria-selected=true]').text()).toBe('生图/视频')
  })

  it('switches the mobile address, copy action and speed test together', async () => {
    const media = window.matchMedia('(min-width: 1024px)')
    vi.spyOn(window, 'matchMedia').mockReturnValue({ ...media, matches: false })
    const primary = 'https://default.example.com/v1'
    const backup = 'https://backup.example.com/v1'
    const wrapper = mount(EndpointPopover, { props: {
      apiBaseUrl: primary,
      customEndpoints: [{ name: '备用线路', endpoint: backup, description: '自定义说明' }],
    } })
    const tabs = wrapper.findAll('[role="tab"]')
    expect(tabs.map(tab => tab.text())).toEqual(['默认', '备用线路'])
    expect(tabs[0].attributes('aria-selected')).toBe('true')
    expect(wrapper.findAll('.endpoint-url')).toHaveLength(1)
    expect(wrapper.get('.endpoint-url').text()).toBe(primary)
    await tabs[1].trigger('click')
    expect(tabs[0].attributes('aria-selected')).toBe('false')
    expect(tabs[1].attributes('aria-selected')).toBe('true')
    expect(wrapper.get('[role="tabpanel"]').attributes('aria-labelledby')).toBe(tabs[1].attributes('id'))
    expect(wrapper.get('.endpoint-url').text()).toBe(backup)
    expect(wrapper.get('a').attributes('href')).toBe('https://www.tcptest.cn/http/' + encodeURIComponent(backup))
    await wrapper.get('.endpoint-address button').trigger('click')
    expect(copyToClipboard).toHaveBeenCalledWith(backup, '已复制')
    await tabs[1].trigger('keydown', { key: 'ArrowRight' })
    expect(wrapper.get('.endpoint-url').text()).toBe(primary)
    await tabs[0].trigger('keydown', { key: 'End' })
    expect(wrapper.get('.endpoint-url').text()).toBe(backup)
    await wrapper.setProps({ customEndpoints: [] })
    expect(wrapper.find('[role="tablist"]').exists()).toBe(false)
    expect(wrapper.get('.endpoint-url').text()).toBe(primary)
  })

  it('uses the first custom tab without a default and shows traffic only on its own tab', async () => {
    const media = window.matchMedia('(min-width: 1024px)')
    vi.spyOn(window, 'matchMedia').mockReturnValue({ ...media, matches: false })
    fetchStatus.mockResolvedValue({ mode: 'optimized', quota: { total_bytes: 2000, used_bytes: 500, remaining_bytes: 1500 }, server_time: new Date().toISOString() })
    const wrapper = mount(EndpointPopover, { props: { apiBaseUrl: '', customEndpoints: [
      { name: '普通线路', endpoint: 'https://primary.example.com', description: '' },
      { name: '快速线路', endpoint: 'https://fast.example.com', description: '', three_network_optimization: true },
    ] } })
    await flushPromises()
    const [primary, fast] = wrapper.findAll('[role=tab]')
    expect(primary.text()).toBe('普通线路')
    expect(fast.text()).toContain('快速线路')
    expect(wrapper.get('.endpoint-url').text()).toBe('https://primary.example.com')
    expect(fast.get('[role=progressbar]').text()).toBe('已用 500 Bytes')
    expect(fast.get('[role=progressbar]').attributes('aria-valuenow')).toBe('25')
    expect(fast.get('[role=progressbar]').attributes('title')).toContain('剩余流量')
    await fast.trigger('click')
    expect(wrapper.get('.endpoint-url').text()).toBe('https://fast.example.com')
    expect(wrapper.find('[role=tabpanel] [role=progressbar]').exists()).toBe(false)
    await primary.trigger('click')
    expect(fast.find('[role=progressbar]').exists()).toBe(true)
    useThreeNetworkEndpointStore().status = { mode: 'direct', quota: null, resumes_at: null, server_time: new Date().toISOString() }
    await flushPromises()
    expect(fast.text()).toContain('直连')
    expect(fast.find('[data-testid=network-recovery]').exists()).toBe(true)
    expect(wrapper.find('[role=progressbar]').exists()).toBe(false)
  })

  it('点击 URL 后会复制并切换为已复制提示', async () => {
    const wrapper = mount(EndpointPopover, {
      props: {
        apiBaseUrl: 'https://default.example.com/v1',
        customEndpoints: [],
      },
    })

    await wrapper.find('[role="button"]').trigger('click')
    await flushPromises()

    expect(copyToClipboard).toHaveBeenCalledWith('https://default.example.com/v1', '已复制')
    expect(wrapper.text()).toContain('已复制到剪贴板')
    expect(wrapper.find('button[aria-label="已复制到剪贴板"]').exists()).toBe(true)
  })

  it('only loads route status for marked endpoints and keeps the configured name with remaining traffic', async () => {
    const wrapper = mount(EndpointPopover, { props: { apiBaseUrl: '', customEndpoints: [{ name: '快速线路', endpoint: 'https://cn.example.com', description: '' }] } })
    expect(fetchStatus).not.toHaveBeenCalled()
    fetchStatus.mockResolvedValue({ mode: 'optimized', quota: { total_bytes: 2000 * 1024 ** 3, remaining_bytes: 1500 * 1024 ** 3 }, resumes_at: null, server_time: new Date().toISOString() })
    await wrapper.setProps({ customEndpoints: [{ name: '快速线路', endpoint: 'https://cn.example.com', description: '', three_network_optimization: true }] })
    await flushPromises()
    expect(wrapper.get('.endpoint-name').text()).toBe('快速线路')
    expect(wrapper.get('[role="progressbar"]').attributes('aria-valuenow')).toBe('75')
    expect(wrapper.get('[data-testid="network-quota"]').text()).toBe('1.46 TB')
    expect(fetchStatus).toHaveBeenCalledOnce()
    wrapper.unmount()
    const next = mount(EndpointPopover, { props: { apiBaseUrl: '', customEndpoints: [{ name: '快速线路', endpoint: 'https://cn.example.com', description: '', three_network_optimization: true }] } })
    expect(next.find('[data-testid="network-quota"]').exists()).toBe(true)
    expect(fetchStatus).toHaveBeenCalledOnce()
  })

  it('shows direct mode and changes days to hours on the recovery date without changing the URL', async () => {
    vi.useFakeTimers()
    const reset = new Date(2026, 11, 12, 12)
    vi.setSystemTime(new Date(2026, 11, 9, 20))
    fetchStatus.mockImplementation(async () => ({ mode: 'direct', quota: null, resumes_at: reset.toISOString(), server_time: new Date().toISOString() }))
    const wrapper = mount(EndpointPopover, { props: { apiBaseUrl: '', customEndpoints: [
      { name: '快速线路', endpoint: 'https://cn.example.com', description: '', three_network_optimization: true },
      { name: '普通线路', endpoint: 'https://other.example.com', description: '' },
    ] } })
    await flushPromises()
    expect(wrapper.findAll('.endpoint-name').map(el => el.text())).toEqual(['直连', '普通线路'])
    expect(wrapper.get('[data-testid="network-recovery"]').text()).toBe('3d')
    vi.setSystemTime(new Date(2026, 11, 12, 8))
    await vi.advanceTimersByTimeAsync(60_000); await flushPromises()
    expect(wrapper.get('[data-testid="network-recovery"]').text()).toBe('4h')
    await wrapper.find('[role="button"]').trigger('click'); await flushPromises()
    expect(copyToClipboard).toHaveBeenCalledWith('https://cn.example.com', '已复制')
    expect(wrapper.find('[role="progressbar"]').exists()).toBe(false)
    vi.setSystemTime(reset.getTime() + 60_000)
    await vi.advanceTimersByTimeAsync(60_000); await flushPromises()
    expect(wrapper.get('[data-testid="network-recovery"]').text()).toBe('0h')
    const store = useThreeNetworkEndpointStore()
    store.status = { mode: 'optimized', quota: { total_bytes: 100, remaining_bytes: 100, used_bytes: 0, next_reset_at: reset.toISOString() }, resumes_at: null, server_time: new Date().toISOString() }
    await flushPromises()
    expect(wrapper.findAll('.endpoint-name')[0].text()).toBe('快速线路')
    expect(wrapper.find('[data-testid="network-recovery"]').exists()).toBe(false)
  })

  it('keeps endpoint names and links usable when status is unavailable', async () => {
    fetchStatus.mockRejectedValue(new Error('offline'))
    const wrapper = mount(EndpointPopover, { props: { apiBaseUrl: '', customEndpoints: [{ name: '快速线路', endpoint: 'https://cn.example.com', description: '', three_network_optimization: true }] } })
    await flushPromises()
    expect(wrapper.get('.endpoint-name').text()).toBe('快速线路')
    expect(wrapper.find('[role="progressbar"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="network-recovery"]').exists()).toBe(false)
  })
})
