import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import DomainsView from '../DomainsView.vue'
import DomainsAdminView from '../../admin/DomainsAdminView.vue'
import DomainApplications from '@/components/domains/DomainApplications.vue'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh/domains'

const mocks = vi.hoisted(() => ({
  settings: vi.fn(), save: vi.fn(), list: vi.fn(), apply: vi.fn(), review: vi.fn(), search: vi.fn(),
  users: vi.fn(), showSuccess: vi.fn(), showError: vi.fn()
}))
vi.mock('@/api/domains', () => ({ domains: mocks }))
vi.mock('@/api/admin', () => ({ adminAPI: { users: { list: mocks.users } } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => mocks }))
vi.mock('@/utils/format', () => ({ formatDateTimeToMinute: () => '12:30' }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('@/components/user/dashboard/studio/DashboardStudioLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

const global = {
  plugins: [createI18n({ legacy: false, locale: 'zh', missingWarn: false, fallbackWarn: false, messages: { zh: { domains: zh } } })],
  stubs: {
    RouterLink: true, Pagination: true, Icon: true,
    BaseDialog: { props: ['show'], template: '<aside v-if="show"><slot/><slot name="footer"/></aside>' }
  }
}
const quote = { name: 'test.com', available: true, registration: '10.50', renewal: '12.00' }
const pending = { id: 15, domain: 'test.com', user_id: 2, email: 'demo@example.org', status: 'pending', can_pay: true, registration: '10.50', renewal: '12.00' }
beforeEach(() => {
  vi.resetAllMocks()
  mocks.list.mockResolvedValue({ items: [], total: 0 })
})
afterEach(() => vi.useRealTimers())
describe('domain service', () => {
  it('requests a purchase only after confirming the quoted deduction', async () => {
    mocks.search.mockResolvedValue([quote, { name: 'other.com', available: false, reason: 'unavailable' }])
    mocks.apply.mockResolvedValue({ id: 15 })
    const wrapper = mount(DomainsView, { global })
    await wrapper.get('input').setValue('test')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.text()).toContain('不可注册')
    await wrapper.get('section button.btn-secondary').trigger('click')
    expect(wrapper.get('aside').text()).toContain('$10.50')
    expect(mocks.apply).not.toHaveBeenCalled()
    await wrapper.get('aside .btn-primary').trigger('click')
    await flushPromises()
    expect(mocks.apply).toHaveBeenCalledWith(quote)
    expect(mocks.list).toHaveBeenLastCalledWith(false, 1, '')
    wrapper.unmount()
  })
  it('searches by account, adds a user, saves selected visibility and switches to all', async () => {
    vi.useFakeTimers()
    mocks.settings.mockResolvedValue({ configured: false, user_ids: [], visibility: 'selected', account_id: '', suffixes: [], fee: '0', multiplier: '1' })
    mocks.users.mockResolvedValue({ items: [{ id: 2, username: 'demo', email: 'demo@example.org' }] })
    mocks.save.mockImplementation(async config => config)
    const wrapper = mount(DomainsAdminView, { global })
    await flushPromises()
    await wrapper.get('input[placeholder="搜索用户名或邮箱后添加"]').setValue('demo')
    await vi.advanceTimersByTimeAsync(350)
    await flushPromises()
    expect(mocks.users).toHaveBeenCalledWith(1, 30, expect.objectContaining({ search: 'demo', role: 'user' }))
    await wrapper.findAll('button').find(b => b.text().includes('demo@example.org'))!.trigger('click')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.save).toHaveBeenCalledWith(expect.objectContaining({ visibility: 'selected', user_ids: [2] }), '', false)
    await wrapper.get('button[aria-expanded]').trigger('click')
    await wrapper.get('input[value="all"]').setValue()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.save).toHaveBeenLastCalledWith(expect.objectContaining({ visibility: 'all' }), '', false)
    wrapper.unmount()
  })
  it('requires a second click to charge and a reason to decline', async () => {
    mocks.list.mockResolvedValue({ items: [pending], total: 1 })
    const wrapper = mount(DomainApplications, { global, props: { admin: true } })
    await flushPromises()
    await wrapper.get('article .btn-primary').trigger('click')
    expect(mocks.review).not.toHaveBeenCalled()
    expect(wrapper.get('aside').text()).toContain('$10.50')
    await wrapper.get('aside .btn-primary').trigger('click')
    await flushPromises()
    expect(mocks.review).toHaveBeenCalledWith(15, 'purchased', '')
    await wrapper.get('article .btn-secondary').trigger('click')
    expect(wrapper.get('aside .btn-danger').attributes('disabled')).toBeDefined()
    await wrapper.get('textarea').setValue('unavailable')
    await wrapper.get('aside .btn-danger').trigger('click')
    await flushPromises()
    expect(mocks.review).toHaveBeenLastCalledWith(15, 'rejected', 'unavailable')
    wrapper.unmount()
  })
})
