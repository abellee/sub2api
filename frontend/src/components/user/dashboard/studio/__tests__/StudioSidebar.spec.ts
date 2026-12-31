import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { ref } from 'vue'
import StudioSidebar from '../StudioSidebar.vue'
import AppSidebar from '@/components/layout/AppSidebar.vue'
const versionMocks = vi.hoisted(() => ({ isAdmin: false, fetchVersion: vi.fn(), versions: vi.fn(), rollback: vi.fn(), showInfo: vi.fn() }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key === 'nav.teamUnavailable' ? '团队管理暂未开放' : key }) }))
vi.mock('vue-router', () => ({ useRoute: () => ({ path: '/dashboard' }), useRouter: () => ({ push: vi.fn() }) }))
vi.mock('pinia', async (importOriginal) => ({ ...await importOriginal<typeof import('pinia')>(), storeToRefs: (store: unknown) => store }))
const domainAccess = vi.hoisted(() => vi.fn())
vi.mock('@/api/domains', () => ({ domains: { access: domainAccess } }))
vi.mock('@/stores/payment', () => ({ usePaymentStore: () => ({ methodLimits: {}, fetchMethodLimits: vi.fn().mockResolvedValue(undefined) }) }))
vi.mock('@/stores', () => ({
  useAppStore: () => ({ siteName: 'TokenFree', siteVersion: '0.2.19', currentVersion: '0.2.19', buildType: 'release', hasUpdate: false, versionLoading: false, fetchVersion: versionMocks.fetchVersion, publicSettingsLoaded: true, sidebarCollapsed: false, sidebarScrollTop: 0, cachedPublicSettings: { mcp_enabled: false }, setMobileOpen: vi.fn(), showInfo: versionMocks.showInfo }),
  useAuthStore: () => ({ isAdmin: versionMocks.isAdmin, user: { id: 2 } }),
  useAdminSettingsStore: () => ({ fetch: vi.fn(), customMenuItems: [] }), useOnboardingStore: () => ({ isCurrentStep: () => false }),
  useRemoteWidgetsStore: () => ({ sideVisible: ref(false), sideHasIcon: ref(false) })
}))
const appCenterVisible = ref(true)
vi.mock('@/stores/userMenu', () => ({ useUserMenuStore: () => ({ get appCenterVisible() { return appCenterVisible.value }, load: () => Promise.resolve(), config: { sections: [{ id: 'account', title: '账户', items: ['/dashboard', '/keys'] }, { id: 'usage', title: '使用', items: ['/usage'] }], hidden_items: [] } }) }))
vi.mock('@/utils/featureFlags', () => ({ FeatureFlags: {}, makeSidebarFlag: () => () => false, isChannelMonitorVisibleToUser: () => false }))
vi.mock('@/utils/siteBillingMode', () => ({ resolveSiteBillingMode: () => 'recharge_only' }))
vi.mock('@/composables/useMenuStatus', () => ({ useMenuStatus: () => ({ lotteryVisible: ref(false), taskVisible: ref(false), lotteryPhase: ref(''), taskPhase: ref('') }) }))
vi.mock('@/api/payment', () => ({ paymentAPI: { getLimits: vi.fn().mockResolvedValue({ data: { methods: {} } }) } }))
vi.mock('../StudioAccountMenu.vue', () => ({ default: { props: ['expanded'], template: '<button class="account-stub" @click="$emit(\'holdOpen\', true)" />' } }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copied: ref(false), copyToClipboard: vi.fn() }) }))
vi.mock('@/api/admin/system', () => ({ performUpdate: vi.fn(), restartService: vi.fn(), getRollbackVersions: versionMocks.versions, rollback: versionMocks.rollback }))
beforeEach(() => { versionMocks.isAdmin = false; vi.clearAllMocks(); domainAccess.mockResolvedValue({ visible: false }) })
const wrappers: ReturnType<typeof mount>[] = []
afterEach(() => { wrappers.forEach(wrapper => wrapper.unmount()); wrappers.length = 0; vi.useRealTimers() })
describe('StudioSidebar', () => {
  it.each([['management', AppSidebar], ['studio', StudioSidebar]] as const)(
    'toggles App Center after Model Plaza in the %s sidebar without hiding admin controls',
    async (_, component) => {
      for (const isAdmin of [false, true]) {
        versionMocks.isAdmin = isAdmin
        appCenterVisible.value = true
        const wrapper = mount(component, { global: { stubs: { RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } } })
        wrappers.push(wrapper)
        await flushPromises()
        const paths = wrapper.findAll('.sidebar-nav a').map(link => link.attributes('href'))
        expect(paths).toContain('/model-plaza')
        expect(paths.indexOf('/app-center')).toBe(paths.indexOf('/model-plaza') + 1)
        expect(paths.indexOf('/redeem')).toBeGreaterThan(paths.indexOf('/app-center'))
        appCenterVisible.value = false
        await flushPromises()
        expect(wrapper.find('a[href="/app-center"]').exists()).toBe(false)
        expect(wrapper.find('a[href="/admin/app-catalog"]').exists()).toBe(isAdmin)
        appCenterVisible.value = true
      }
    },
  )

  it.each([['management', AppSidebar], ['studio', StudioSidebar]] as const)(
    'shows only the user domain link for an allowed account in the %s sidebar',
    async (_, component) => {
      domainAccess.mockResolvedValue({ visible: true })
      const wrapper = mount(component, { global: { stubs: { RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } } })
      wrappers.push(wrapper)
      await flushPromises()
      expect(wrapper.find('a[href="/domains"]').exists()).toBe(true)
      expect(wrapper.find('a[href="/admin/domains"]').exists()).toBe(false)
    }
  )
  it.each([['management', AppSidebar], ['studio', StudioSidebar]] as const)(
    'checks admin-only links and the team management entry in the %s sidebar',
    async (_, component) => {
      for (const isAdmin of [false, true]) {
        versionMocks.isAdmin = isAdmin
        const wrapper = mount(component, { global: { stubs: { RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } } })
        wrappers.push(wrapper)
        await flushPromises()
        expect(wrapper.find('.sidebar-nav a[href="/admin/r2-buckets"]').exists()).toBe(isAdmin)
        expect(wrapper.find('.sidebar-nav a[href="/admin/payment-service"]').exists()).toBe(isAdmin)
        expect(wrapper.find('.sidebar-nav a[href="/admin/domains"]').exists()).toBe(isAdmin)
        expect(wrapper.find('.sidebar-nav a[href="/admin/ipv6"]').exists()).toBe(isAdmin)
        expect(wrapper.find('.sidebar-nav a[href="/domains"]').exists()).toBe(isAdmin)
        expect(wrapper.findAll('.sidebar-nav a[href="/admin/quality"]')).toHaveLength(isAdmin ? 1 : 0)
        const profile = wrapper.get('.sidebar-nav a[href="/profile"]')
        expect(wrapper.findAll('.sidebar-nav a[href="/settings/mcp"]')).toHaveLength(1)
        const team = wrapper.findAll('.sidebar-nav button').find(button => button.text() === 'nav.teamManagement')!
        expect(profile.element.nextElementSibling).toBe(team.element)
        await team.trigger('click')
        expect(versionMocks.showInfo).toHaveBeenLastCalledWith('团队管理暂未开放')
      }
    },
  )
  it.each([['management', AppSidebar], ['studio', StudioSidebar]] as const)(
    'shows the admin personal dashboard alongside the management dashboard in the %s sidebar',
    async (_, component) => {
      versionMocks.isAdmin = true
      const wrapper = mount(component, { global: { stubs: {
        VersionBadge: true,
        RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
      } } })
      wrappers.push(wrapper)
      await flushPromises()
      expect(wrapper.findAll('.sidebar-nav a[href="/admin/dashboard"]')).toHaveLength(1)
      expect(wrapper.findAll('.sidebar-nav a[href="/dashboard"]')).toHaveLength(1)
      expect(wrapper.findAll('.sidebar-nav a[href="/admin/media-service"]')).toHaveLength(1)
      expect(wrapper.findAll('.sidebar-nav a[href="/admin/three-network-optimization"]')).toHaveLength(1)
      expect(wrapper.findAll('.sidebar-nav a[href="/media-library"]')).toHaveLength(1)
      expect(wrapper.findAll('.sidebar-nav a[href="/points-shop"]')).toHaveLength(1)
      expect(wrapper.findAll('.sidebar-nav a[href="/item-center"]')).toHaveLength(1)
      const personalSection = wrapper.findAll('.sidebar-section').find(section => section.find('a[href="/dashboard"]').exists())
      expect(personalSection?.find('.sidebar-section-title').text()).toBe('账户')
      expect(personalSection?.find('a[href="/dashboard"]').exists()).toBe(true)
    },
  )
  it('keeps the original admin version panel and its rollback version list', async () => {
    versionMocks.isAdmin = true
    versionMocks.versions.mockResolvedValue({ versions: [{ version: '0.2.18', published_at: '2026-10-30' }] })
    const wrapper = mount(StudioSidebar, { global: { stubs: { RouterLink: { template: '<a><slot /></a>' } } } })
    wrappers.push(wrapper)
    await wrapper.find('.sidebar-header').trigger('focusin')
    await wrapper.find('.version-info-trigger').trigger('click')
    expect(wrapper.find('.sidebar-version').text()).toContain('version.rollback')
    const rollbackButton = wrapper.findAll('.sidebar-version button').find(button => button.text().includes('version.rollback'))!
    await rollbackButton.trigger('click')
    await flushPromises()
    expect(versionMocks.versions).toHaveBeenCalledOnce()
    expect(wrapper.find('.sidebar-version').text()).toContain('v0.2.18')
    expect(versionMocks.rollback).not.toHaveBeenCalled()
  })
  it('hides the entire version entry from ordinary users', async () => {
    const wrapper = mount(StudioSidebar, { global: { stubs: { RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } } })
    wrappers.push(wrapper)
    await wrapper.find('.sidebar-header').trigger('focusin')
    expect(wrapper.find('.sidebar-version').exists()).toBe(false)
    expect(wrapper.find('.version-info-trigger').exists()).toBe(false)
    expect(versionMocks.fetchVersion).not.toHaveBeenCalled()
    expect(wrapper.find('a[href="/admin/media-service"]').exists()).toBe(false)
    expect(wrapper.find('a[href="/admin/three-network-optimization"]').exists()).toBe(false)
    expect(wrapper.find('a[href="/points-shop"]').exists()).toBe(true)
    expect(wrapper.find('a[href="/item-center"]').exists()).toBe(true)
  })
  it('stays expanded after pointer and focus leave and preserves configured sections', async () => {
    vi.useFakeTimers()
    const wrapper = mount(StudioSidebar, { global: { stubs: { RouterLink: { template: '<a><slot /></a>' } } } })
    wrappers.push(wrapper)
    const account = wrapper.findComponent({ name: 'StudioAccountMenu' })
    expect(account.props('expanded')).toBe(true)
    expect(wrapper.find('aside').classes()).toContain('w-64')
    expect(wrapper.find('.sidebar-label-collapsed').exists()).toBe(false)
    expect(wrapper.findAll('.sidebar-section-title').map(item => item.text())).toContain('账户')
    expect(wrapper.findAll('.sidebar-section-title').map(item => item.text())).toContain('使用')
    await wrapper.find('.account-stub').trigger('focusin')
    expect(account.props('expanded')).toBe(true)
    await wrapper.find('.sidebar-nav').trigger('mouseenter')
    expect(account.props('expanded')).toBe(true)
    expect(wrapper.find('aside').classes()).toContain('studio-sidebar-expanded')
    await wrapper.find('aside').trigger('mouseleave')
    await vi.advanceTimersByTimeAsync(1000)
    expect(account.props('expanded')).toBe(true)
    await wrapper.find('.sidebar-header').trigger('focusin')
    expect(account.props('expanded')).toBe(true)
    await wrapper.find('aside').trigger('focusout', { relatedTarget: null })
    expect(account.props('expanded')).toBe(true)
    expect(wrapper.find('aside').classes()).toContain('studio-sidebar-expanded')
    expect(wrapper.find('.sidebar-label-collapsed').exists()).toBe(false)
  })
})
