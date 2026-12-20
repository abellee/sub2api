import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import GatewayTrialView from '../GatewayTrialView.vue'

const api = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn() }))
vi.mock('@/components/auth/TotpStepUpDialog.vue', () => ({ default: { template: '<div />' } }))
vi.mock('@/api/client', () => ({ apiClient: api }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('vue-i18n', async (original) => ({ ...(await original<typeof import('vue-i18n')>()), useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
afterEach(() => { vi.restoreAllMocks(); vi.clearAllMocks() })
function view() {
  return mount(GatewayTrialView, { global: { stubs: { TotpStepUpDialog: true, AppLayout: { template: '<main><slot /></main>' } } } })
}

describe('Gateway trial', () => {
  it('limits activation to the trial and rolls back without confirmation', async () => {
    api.get.mockResolvedValue({ data: { mode: 'builtin', restricted: true, ready: true } })
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
    const wrapper = view()
    await flushPromises()
    expect(wrapper.findAll('input[type="radio"]')).toHaveLength(3)
    expect(wrapper.find('[data-test="switch-all"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="rollback"]').exists()).toBe(false)
    expect(wrapper.get('[value="canary"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[value="standalone"]').attributes('disabled')).toBeDefined()
    api.get.mockResolvedValue({ data: { mode: 'users', users: [2], restricted: true, ready: true } })
    expect(wrapper.get('input.input').attributes('disabled')).toBeDefined()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.put).toHaveBeenCalledWith('/admin/gateway-trial', { mode: 'users', users: [2] })
    await wrapper.get('[data-test="rollback"]').trigger('click')
    await flushPromises()
    expect(confirm).toHaveBeenCalledTimes(1)
    expect(api.put).toHaveBeenLastCalledWith('/admin/gateway-trial', { mode: 'builtin' })
  })
  it.each([
    ['builtin', 'builtin', ''], ['users', 'mixed', '2'], ['canary', 'mixed', '15%'], ['standalone', 'standalone', '']
  ])('shows the active %s mode independently of the form', async (mode, label, detail) => {
    api.get.mockResolvedValue({ data: { mode, users: [2], percent: 15, restricted: false, ready: true } })
    const wrapper = view()
    await flushPromises()
    expect(wrapper.get('[data-test="current-mode"]').text()).toContain(label)
    if (detail) expect(wrapper.get('section').text()).toContain(detail)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })
  it('shows the triggering request first, preserves plain error text and clears the report on reactivation', async () => {
    const failures = Array.from({ length: 5 }, (_, i) => ({
      request_id: 'req-' + i, client_request_id: 'client-' + i, status: 503, code: 'queue_full',
      raw_error: '<b>busy</b> ' + i, response_body: 'Service unavailable', at: 1000 + i, truncated: i === 4
    }))
    api.get.mockResolvedValueOnce({ data: { mode: 'builtin', ready: true, reason: 'local_errors', rolled_back_at: 1004, failures } })
    const wrapper = view()
    await flushPromises()
    expect(wrapper.findAll('details')).toHaveLength(5)
    const trigger = wrapper.get('details[open]')
    for (const text of ['req-4', 'client-4', 'HTTP 503', 'queue_full', '<b>busy</b> 4', 'Service unavailable', 'truncated']) {
      expect(trigger.text()).toContain(text)
    }
    expect(trigger.find('b').exists()).toBe(false)
    api.get.mockResolvedValueOnce({ data: { mode: 'users', users: [2], ready: true } })
    await wrapper.get('header button').trigger('click')
    await flushPromises()
    expect(wrapper.find('details').exists()).toBe(false)
    expect(wrapper.get('[data-test="current-mode"]').text()).toContain('mixed')
  })
  it('shows the billing request without inventing an HTTP code', async () => {
    api.get.mockResolvedValue({ data: { mode: 'builtin', ready: false, reason: 'billing_conflict', failures: [
      { request_id: 'client:fixture', code: 'usage_billing_request_conflict', raw_error: 'fingerprint conflict', at: 123 }
    ] } })
    const wrapper = view()
    await flushPromises()
    expect(wrapper.get('details').text()).toContain('client:fixture')
    expect(wrapper.get('details').text()).toContain('fingerprint conflict')
    expect(wrapper.get('details').text()).not.toContain('HTTP')
  })
  it('disables activation and hides redundant rollback after expiry', async () => {
    api.get.mockResolvedValue({ data: { mode: 'builtin', restricted: true, ready: false, reason: 'expired' } })
    const wrapper = view()
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('expired')
    expect(wrapper.get('button[type="submit"]').attributes('disabled')).toBeDefined()
    expect(wrapper.find('[data-test="rollback"]').exists()).toBe(false)
    expect(wrapper.get('[data-test="trial"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-test="share"]').text()).toBe('—')
  })
  it('confirms switching all eligible requests and then offers rollback', async () => {
    api.get.mockResolvedValueOnce({ data: { mode: 'builtin', ready: true, restricted: false } })
      .mockResolvedValue({ data: { mode: 'standalone', ready: true, restricted: false } })
    const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
    const wrapper = view()
    await flushPromises()
    const button = wrapper.get('[data-test="switch-all"]')
    await button.trigger('click')
    expect(api.put).not.toHaveBeenCalled()
    await button.trigger('click')
    await flushPromises()
    expect(confirm).toHaveBeenCalledTimes(2)
    expect(api.put).toHaveBeenCalledWith('/admin/gateway-trial', { mode: 'standalone' })
    expect(wrapper.find('[data-test="rollback"]').exists()).toBe(true)
  })
  it('shows real request share separately from user percentage and preserves edits on refresh', async () => {
    const data = { mode: 'canary', percent: 10, ready: true, restricted: false,
      active: 4, total: 30, last_minute: 3, builtin: { active: 9, total: 100, last_minute: 9 } }
    api.get.mockResolvedValue({ data })
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    const wrapper = view()
    await flushPromises()
    expect(wrapper.get('[data-test="traffic-standalone"] [data-test="active"]').text()).toBe('4')
    expect(wrapper.get('[data-test="traffic-builtin"] [data-test="last_minute"]').text()).toBe('9')
    expect(wrapper.get('[data-test="share"]').text()).toBe('25%')
    const input = wrapper.get('input[type="number"]')
    await input.setValue(100)
    expect(wrapper.get('button[type="submit"]').attributes('disabled')).toBeDefined()
    await input.setValue(35)
    await wrapper.get('header button').trigger('click')
    await flushPromises()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.put).toHaveBeenCalledWith('/admin/gateway-trial', { mode: 'canary', percent: 35 })
  })
  it('keeps zero traffic distinct from an unavailable counter', async () => {
    const data = { mode: 'builtin', active: 0, total: 0, ready: true, restricted: false, last_minute: 0 }
    api.get.mockResolvedValueOnce({ data: { ...data, builtin: { last_minute: 0 } } })
      .mockResolvedValueOnce({ data: { ...data, builtin: { last_minute: 3 } } })
      .mockResolvedValueOnce({ data: { ...data, ready: false } })
    const wrapper = view()
    await flushPromises()
    expect(wrapper.get('[data-test="share"]').text()).toBe('—')
    await wrapper.get('header button').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-test="share"]').text()).toBe('0%')
    await wrapper.get('header button').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-test="traffic-standalone"] [data-test="active"]').text()).toBe('—')
  })
})
