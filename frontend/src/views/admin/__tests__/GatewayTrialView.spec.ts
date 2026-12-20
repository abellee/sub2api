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
    expect(wrapper.findAll('input[type="radio"]')).toHaveLength(1)
    expect(wrapper.get('input.input').attributes('disabled')).toBeDefined()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.put).toHaveBeenCalledWith('/admin/gateway-trial', { mode: 'users', users: [2] })
    await wrapper.get('[data-test="rollback"]').trigger('click')
    await flushPromises()
    expect(confirm).toHaveBeenCalledTimes(1)
    expect(api.put).toHaveBeenLastCalledWith('/admin/gateway-trial', { mode: 'builtin' })
  })
  it('keeps rollback available without a healthy candidate', async () => {
    api.get.mockResolvedValue({ data: { mode: 'builtin', restricted: true, ready: false, reason: 'expired' } })
    const wrapper = view()
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('expired')
    expect(wrapper.get('button[type="submit"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-test="rollback"]').attributes('disabled')).toBeUndefined()
  })
})
