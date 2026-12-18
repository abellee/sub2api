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
}

vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({
    t: (key: string) => messages[key] ?? key,
  }),
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({
    copyToClipboard,
  }),
}))

import EndpointPopover from '../EndpointPopover.vue'
enableAutoUnmount(afterEach)
afterEach(() => { vi.useRealTimers(); vi.restoreAllMocks() })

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
    fetchStatus.mockResolvedValue({ mode: 'optimized', quota: { total_bytes: 2000, remaining_bytes: 1500 }, server_time: new Date().toISOString() })
    const wrapper = mount(EndpointPopover, { props: { apiBaseUrl: '', customEndpoints: [
      { name: '普通线路', endpoint: 'https://primary.example.com', description: '' },
      { name: '快速线路', endpoint: 'https://fast.example.com', description: '', three_network_optimization: true },
    ] } })
    await flushPromises()
    expect(wrapper.findAll('[role="tab"]').map(tab => tab.text())).toEqual(['普通线路', '快速线路'])
    expect(wrapper.get('.endpoint-url').text()).toBe('https://primary.example.com')
    expect(wrapper.find('[role="progressbar"]').exists()).toBe(false)
    await wrapper.findAll('[role="tab"]')[1].trigger('click')
    expect(wrapper.get('[role="progressbar"]').attributes('aria-valuenow')).toBe('75')
    await wrapper.get('[role="tab"]').trigger('click')
    expect(wrapper.find('[role="progressbar"]').exists()).toBe(false)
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
