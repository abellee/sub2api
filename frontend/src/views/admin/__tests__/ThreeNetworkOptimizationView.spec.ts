import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ThreeNetworkOptimizationView from '../ThreeNetworkOptimizationView.vue'
import type { ThreeNetworkStatus } from '@/api/admin/threeNetworkOptimization'

const { getStatus, save, showError, showSuccess } = vi.hoisted(() => ({ getStatus: vi.fn(), save: vi.fn(), showError: vi.fn(), showSuccess: vi.fn() }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<slot />' } }))
vi.mock('@/api/admin/threeNetworkOptimization', () => ({
  threeNetworkOptimizationAPI: { status: getStatus, save },
  defaultThreeNetworkNotifications: () => ({
    warning_threshold_gib: 200,
    direct: { warning: { browser: false, group: false, body: '' }, starting: { browser: false, group: false, body: '' }, completed: { browser: false, group: false, body: '' } },
    optimized: { warning: { browser: false, group: false, body: '' }, starting: { browser: false, group: false, body: '' }, completed: { browser: false, group: false, body: '' } }
  })
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key, locale: { value: 'en' } }) }))

const status = (): ThreeNetworkStatus => ({
  domain: 'cn.dontblockme.men', interval_minutes: 5, direct_threshold_gib: 100, api_key_configured: true, dns_configured: true,
  quota: { total_bytes: 2000 * 2 ** 30, used_bytes: 1550.65 * 2 ** 30, remaining_bytes: 449.35 * 2 ** 30, next_reset_at: '2026-12-21T02:42:18+08:00' },
  mode: 'optimized', last_checked_at: '2026-12-09T00:00:00Z', next_check_at: '2026-12-09T00:05:00Z', last_switched_at: null, waiting_for_reset: false, last_error: '',
  notifications: {
    warning_threshold_gib: 200,
    direct: { warning: { browser: false, group: false, body: '' }, starting: { browser: false, group: false, body: '' }, completed: { browser: false, group: false, body: '' } },
    optimized: { warning: { browser: false, group: false, body: '' }, starting: { browser: false, group: false, body: '' }, completed: { browser: false, group: false, body: '' } }
  }, notifications_configured: true, notification_error: ''
})
let wrapper: VueWrapper | undefined
async function render() {
  wrapper = mount(ThreeNetworkOptimizationView, { global: { stubs: {
    BaseDialog: { props: ['show', 'title'], emits: ['close'], template: '<div v-if="show" role="dialog"><slot /><slot name="footer" /></div>' },
    Icon: true
  } } })
  await flushPromises()
  return wrapper
}
beforeEach(() => {
  vi.useFakeTimers()
  vi.clearAllMocks()
  getStatus.mockResolvedValue(status())
  save.mockResolvedValue(status())
})
afterEach(() => { wrapper?.unmount(); wrapper = undefined; vi.useRealTimers() })

describe('ThreeNetworkOptimizationView', () => {
  it('shows cached quota, the active route and the threshold', async () => {
    const view = await render()
    expect(view.text()).toContain('2,000 GiB')
    expect(view.text()).toContain('1,550.65 GiB')
    expect(view.text()).toContain('449.35 GiB')
    expect(view.get('[data-test="mode"]').text()).toBe('admin.threeNetwork.optimized')
    expect(view.get('[data-test="threshold"]').text()).toBe('100 GiB')
    expect(view.get('a').attributes('href')).toBe('https://cn.dontblockme.men')
    expect(save).not.toHaveBeenCalled()
  })

  it('opens settings, saves changes, and clears the secret when closed', async () => {
    const view = await render()
    await view.get('[data-test="settings"]').trigger('click')
    expect(view.find('[role="dialog"]').exists()).toBe(true)
    await view.get('input[type="password"]').setValue('kiwi-secret')
    const inputs = view.findAll('input[type="number"]')
    await inputs[0]!.setValue(10)
    await inputs[1]!.setValue(80)
    save.mockResolvedValue({ ...status(), interval_minutes: 10, direct_threshold_gib: 80 })
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(save).toHaveBeenCalledWith({ api_key: 'kiwi-secret', interval_minutes: 10, direct_threshold_gib: 80, notifications: status().notifications })
    expect(view.find('[role="dialog"]').exists()).toBe(false)
    expect(view.get('[data-test="threshold"]').text()).toBe('80 GiB')
    await view.get('[data-test="settings"]').trigger('click')
    expect((view.get('input[type="password"]').element as HTMLInputElement).value).toBe('')
    expect(view.get('input[type="password"]').attributes('placeholder')).toBe('admin.threeNetwork.keyConfigured')
    expect(showSuccess).toHaveBeenCalledOnce()
  })

  it('keeps the dialog and existing configuration when saving fails', async () => {
    const view = await render()
    await view.get('[data-test="settings"]').trigger('click')
    await view.findAll('input[type="number"]')[1]!.setValue(80)
    save.mockRejectedValue(new Error('failed'))
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(view.find('[role="dialog"]').exists()).toBe(true)
    expect(view.get('[data-test="threshold"]').text()).toBe('100 GiB')
    expect(showError).toHaveBeenCalledOnce()
  })

  it('saves independent channels and content for each direction and stage', async () => {
    const view = await render()
    await view.get('[data-test="settings"]').trigger('click')
    await view.get('[data-test="warning-threshold"]').setValue(250)
    await view.get('[data-test="direct-warning-browser"]').setValue(true)
    await view.get('[data-test="direct-warning-body"]').setValue('流量即将不足')
    await view.get('[data-test="direct-starting-group"]').setValue(true)
    await view.get('[data-test="direct-starting-body"]').setValue('开始切直连')
    await view.get('[data-test="optimized-starting-browser"]').setValue(true)
    await view.get('[data-test="optimized-completed-group"]').setValue(true)
    await view.get('[data-test="optimized-completed-body"]').setValue('三网优化已恢复')
    expect(status().notifications.direct.warning.browser).toBe(false)
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(save.mock.calls[0]![0].notifications).toEqual({
      warning_threshold_gib: 250,
      direct: { warning: { browser: true, group: false, body: '流量即将不足' }, starting: { browser: false, group: true, body: '开始切直连' }, completed: { browser: false, group: false, body: '' } },
      optimized: { warning: { browser: false, group: false, body: '' }, starting: { browser: true, group: false, body: '' }, completed: { browser: false, group: true, body: '三网优化已恢复' } }
    })
  })

  it('removes time inputs and keeps canceled notice edits out of saved settings', async () => {
    getStatus.mockResolvedValue({ ...status(), notification_error: '通知服务连接失败', notifications_configured: false })
    const view = await render()
    expect(view.text()).toContain('通知服务连接失败')
    await view.get('[data-test="settings"]').trigger('click')
    expect(view.find('[data-test="direct-lead"]').exists()).toBe(false)
    expect(view.find('[data-test="optimized-lead"]').exists()).toBe(false)
    expect(view.find('[data-test="optimized-warning-browser"]').exists()).toBe(false)
    expect(view.get('[data-test="warning-threshold"]').attributes('min')).toBe('0.01')
    expect(view.text()).toContain('admin.threeNetwork.configureNotifications')
    await view.get('[data-test="direct-warning-browser"]').setValue(true)
    expect(view.get('[data-test="warning-threshold"]').attributes('min')).toBe('100.01')
    await view.findAll('button').find(button => button.text() === 'common.cancel')!.trigger('click')
    await view.get('[data-test="settings"]').trigger('click')
    expect((view.get('[data-test="direct-warning-browser"]').element as HTMLInputElement).checked).toBe(false)
    expect(save).not.toHaveBeenCalled()
  })

  it('shows the half-hour reset wait and retains stale data when a poll fails', async () => {
    getStatus.mockResolvedValue({ ...status(), mode: 'direct', waiting_for_reset: true })
    const view = await render()
    expect(view.get('[data-test="waiting"]').text()).toBe('admin.threeNetwork.waitingReset')
    expect(view.get('[data-test="mode"]').text()).toBe('admin.threeNetwork.direct')
    getStatus.mockRejectedValueOnce(new Error('offline'))
    await vi.advanceTimersByTimeAsync(15000)
    expect(view.text()).toContain('admin.threeNetwork.pollFailed')
    expect(view.text()).toContain('449.35 GiB')
    await vi.advanceTimersByTimeAsync(15000)
    expect(view.text()).not.toContain('admin.threeNetwork.pollFailed')
    const signal = getStatus.mock.calls[0]![0] as AbortSignal
    view.unmount(); wrapper = undefined
    expect(signal.aborted).toBe(true)
    const calls = getStatus.mock.calls.length
    await vi.advanceTimersByTimeAsync(30000)
    expect(getStatus).toHaveBeenCalledTimes(calls)
  })

  it('offers setup without fabricating quota when no key is configured', async () => {
    getStatus.mockResolvedValue({ ...status(), api_key_configured: false, dns_configured: false, quota: null, mode: 'unknown' })
    const view = await render()
    expect(view.text()).toContain('admin.threeNetwork.configureKey')
    expect(view.text()).toContain('admin.threeNetwork.configureDNS')
    expect(view.text()).not.toContain('2,000 GiB')
    await view.get('[data-test="settings"]').trigger('click')
    expect(view.get('input[type="password"]').attributes('required')).toBeDefined()
  })
})
