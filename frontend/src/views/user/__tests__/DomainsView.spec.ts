import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import DomainsView from '../DomainsView.vue'
import DomainsAdminView from '../../admin/DomainsAdminView.vue'
import DomainApplications from '@/components/domains/DomainApplications.vue'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh/domains'

const mocks = vi.hoisted(() => ({
  settings: vi.fn(), save: vi.fn(), list: vi.fn(), apply: vi.fn(), review: vi.fn(), search: vi.fn(), check: vi.fn(),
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
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

function watchScroll() {
  let trigger: () => void
  const disconnect = vi.fn()
  vi.stubGlobal('IntersectionObserver', class {
    constructor(callback: (entries: { isIntersecting: boolean }[]) => void) {
      trigger = () => callback([{ isIntersecting: true }])
    }
    observe = vi.fn()
    disconnect = disconnect
  })
  return { scroll: () => trigger(), disconnect }
}

const settings = {
  configured: false, user_ids: [], visibility: 'selected', account_id: '', suffixes: [],
  fee: '0', multiplier: '1', usd_to_cny_rate: '0', round_up: false
}
const requests = Array.from({ length: 20 }, (_, i) => ({ ...pending, id: 30 - i, domain: 'demo' + i + '.com' }))

describe('domain service', () => {
  it('requests a purchase only after confirming the quoted deduction', async () => {
    mocks.search.mockResolvedValue({ items: [quote, { name: 'other.com', available: false, reason: 'unavailable' }], remaining: [] })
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
  it('saves the rate and clears rounding when USD pricing is restored', async () => {
    mocks.settings.mockResolvedValue({ ...settings, visibility: 'all' })
    mocks.save.mockImplementation(async config => config)
    const wrapper = mount(DomainsAdminView, { global })
    await flushPromises()
    const rate = wrapper.get('input[name=usd_to_cny_rate]')
    const round = wrapper.get('input[name=round_up]')
    expect(round.attributes('disabled')).toBeDefined()
    await rate.setValue('7.2')
    await round.setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.save).toHaveBeenCalledWith(expect.objectContaining({ usd_to_cny_rate: 7.2, round_up: true }), '', false)
    await wrapper.get('button[aria-expanded]').trigger('click')
    await rate.setValue('0')
    expect(round.attributes('disabled')).toBeDefined()
    expect((round.element as HTMLInputElement).checked).toBe(false)
    wrapper.unmount()
  })

  it('shows the quoted CNY deduction in search, confirmation, history and admin review', async () => {
    const prices = { registration: '76.00', renewal: '87.00', usd_to_cny_rate: '7.2', round_up: true }
    const cnyQuote = { ...quote, ...prices }
    mocks.search.mockResolvedValue({ items: [cnyQuote], remaining: [] })
    mocks.apply.mockResolvedValue({ id: 15 })
    mocks.list.mockResolvedValue({ items: [{ ...pending, ...prices }], total: 1 })
    const wrapper = mount(DomainsView, { global })
    await wrapper.get('input').setValue('test')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('article').text()).toContain('¥76')
    expect(wrapper.get('[aria-live=polite] strong').text()).toBe('¥76')
    expect(wrapper.text()).toContain('¥87')
    await wrapper.get('section button.btn-secondary').trigger('click')
    expect(wrapper.get('aside').text()).toContain('扣除 ¥76')
    expect(wrapper.text()).not.toContain('$')
    await wrapper.get('aside .btn-primary').trigger('click')
    await flushPromises()
    expect(mocks.apply).toHaveBeenCalledWith(cnyQuote)
    wrapper.unmount()

    const admin = mount(DomainApplications, { global, props: { admin: true } })
    await flushPromises()
    await admin.get('article .btn-primary').trigger('click')
    expect(admin.get('aside').text()).toContain('扣除 ¥76')
    admin.unmount()
  })

  it('groups complete extensions and only fetches missing prices when the end is visible', async () => {
    const { scroll, disconnect } = watchScroll()
    const uk = { ...quote, name: 'demo.co.uk' }
    mocks.search.mockResolvedValue({ items: [quote], remaining: ['more.com', uk.name] })
    mocks.check.mockResolvedValueOnce([uk]).mockResolvedValueOnce([{ ...quote, name: 'more.com' }])
    const wrapper = mount(DomainsView, { global })
    await wrapper.get('input').setValue('test')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    const select = wrapper.get('select')
    expect(select.text()).toContain('.co.uk')
    expect(mocks.check).not.toHaveBeenCalled()
    await select.setValue('.co.uk')
    await flushPromises()
    expect(mocks.check).toHaveBeenCalledWith([uk.name])
    expect(wrapper.text()).toContain(uk.name)
    expect(wrapper.text()).not.toContain(quote.name)
    await select.setValue('')
    scroll()
    scroll()
    await flushPromises()
    expect(mocks.check).toHaveBeenCalledTimes(2)
    expect(mocks.check).toHaveBeenLastCalledWith(['more.com'])
    expect(wrapper.findAll('h3').map(h => h.text())).toEqual(['.com', '.co.uk'])
    expect(wrapper.text()).toContain('more.com')
    expect(wrapper.text()).not.toContain('加载更多')
    expect(disconnect).toHaveBeenCalled()
    wrapper.unmount()
  })

  it('keeps prior quotes on failure and ignores late results after a new search', async () => {
    const { scroll } = watchScroll()
    const next = { ...quote, name: 'more.com' }
    mocks.search.mockResolvedValue({ items: [quote], remaining: [next.name] })
    let finish!: (items: typeof quote[]) => void
    mocks.check.mockRejectedValueOnce({}).mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    const wrapper = mount(DomainsView, { global })
    await wrapper.get('input').setValue('test')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    scroll()
    await flushPromises()
    expect(wrapper.text()).toContain(quote.name)
    expect(wrapper.get('[role=alert]').text()).toContain('加载更多失败')
    scroll()
    expect(mocks.check).toHaveBeenCalledTimes(1)
    await wrapper.findAll('button').find(b => b.text() === '重试')!.trigger('click')
    expect(mocks.check).toHaveBeenCalledTimes(2)
    await wrapper.get('input').setValue('new')
    mocks.search.mockResolvedValue({ items: [{ ...quote, name: 'new.com' }], remaining: [next.name] })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    finish([next])
    await flushPromises()
    expect(wrapper.text()).toContain('new.com')
    expect(wrapper.text()).not.toContain(next.name)
    wrapper.unmount()
  })

  it('appends requests by status, deduplicates overlaps and retries the failed page', async () => {
    const { scroll } = watchScroll()
    mocks.list.mockResolvedValueOnce({ items: requests, total: 22 })
      .mockRejectedValueOnce(new Error())
      .mockResolvedValueOnce({ items: [requests[19], { ...pending, id: 8, status: 'purchased' }, { ...pending, id: 7, status: 'rejected' }], total: 22 })
    const wrapper = mount(DomainApplications, { global })
    await flushPromises()
    expect(wrapper.find('pagination-stub').exists()).toBe(false)
    scroll()
    scroll()
    await flushPromises()
    expect(mocks.list).toHaveBeenCalledTimes(2)
    expect(wrapper.findAll('article')).toHaveLength(20)
    await wrapper.findAll('button').find(b => b.text() === '重试')!.trigger('click')
    await flushPromises()
    expect(mocks.list).toHaveBeenLastCalledWith(false, 2, '')
    expect(wrapper.findAll('h3').map(h => h.text())).toEqual(['待处理', '已购', '已拒绝'])
    expect(wrapper.findAll('article')).toHaveLength(22)
    expect(wrapper.text()).toContain('已全部加载')
    wrapper.unmount()
  })

  it('discards a late history page after switching status and leaves admin pagination intact', async () => {
    const { scroll } = watchScroll()
    let finish!: (data: unknown) => void
    mocks.list.mockResolvedValueOnce({ items: requests, total: 21 })
      .mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
      .mockResolvedValueOnce({ items: [{ ...pending, status: 'purchased' }], total: 1 })
    const wrapper = mount(DomainApplications, { global })
    await flushPromises()
    scroll()
    await wrapper.findAll('[aria-pressed]').find(b => b.text() === '已购')!.trigger('click')
    await flushPromises()
    finish({ items: [{ ...pending, id: 2, domain: 'old.net' }], total: 21 })
    await flushPromises()
    expect(mocks.list).toHaveBeenLastCalledWith(false, 1, 'purchased')
    expect(wrapper.findAll('article')).toHaveLength(1)
    expect(wrapper.text()).not.toContain('old.net')
    wrapper.unmount()
    mocks.list.mockResolvedValueOnce({ items: requests, total: 21 })
    const admin = mount(DomainApplications, { global, props: { admin: true } })
    await flushPromises()
    expect(admin.find('pagination-stub').exists()).toBe(true)
    expect(admin.find('h3').exists()).toBe(false)
    admin.unmount()
  })

  it('searches by account, adds a user, saves selected visibility and switches to all', async () => {
    vi.useFakeTimers()
    mocks.settings.mockResolvedValue({ ...settings })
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
