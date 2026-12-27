import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount, RouterLinkStub } from '@vue/test-utils'
import { nextTick, reactive, ref } from 'vue'
import AppSidebar from '../AppSidebar.vue'

const auth = reactive({ isAdmin: true, isDeveloper: false, isSimpleMode: true })
const app = reactive({
  siteName: 'TokenFree',
  sidebarCollapsed: false,
  sidebarScrollTop: 0,
  publicSettingsLoaded: true,
  cachedPublicSettings: {
    available_channels_enabled: true,
    channel_monitor_visible: true,
    channel_monitor_enabled: true
  }
})

vi.mock('@/api/domains', () => ({ domains: { access: vi.fn() } }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/stores/userMenu', () => ({
  useUserMenuStore: () => ({ config: { sections: [], hidden_items: [] }, load: vi.fn().mockResolvedValue(undefined) })
}))
vi.mock('@/composables/useMenuStatus', () => ({
  useMenuStatus: () => ({ lotteryVisible: ref(false), taskVisible: ref(false) })
}))
vi.mock('@/composables/useTheme', () => ({ useTheme: () => ({ isDark: ref(false), setTheme: vi.fn() }) }))
vi.mock('@/components/payment/PaymentChannelLogos.vue', () => ({ default: { template: '<span />' } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('@/stores', () => ({
  useAppStore: () => app,
  useAuthStore: () => auth,
  useRemoteWidgetsStore: () => reactive({ sideVisible: ref(false), sideHasIcon: ref(false) }),
  useOnboardingStore: () => ({}),
  useAdminSettingsStore: () => ({ customMenuItems: [], fetch: vi.fn() })
}))
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: auth.isDeveloper ? '/admin/groups' : '/admin/channels/monitor' }),
  useRouter: () => ({})
}))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/components/common/VersionBadge.vue', () => ({ default: { template: '<span />' } }))

enableAutoUnmount(afterEach)

function renderLinks() {
  const wrapper = mount(AppSidebar, { global: { stubs: { RouterLink: RouterLinkStub } } })
  return () => wrapper.findAllComponents(RouterLinkStub).map((link) => link.props('to'))
}

describe('channel navigation', () => {
  beforeEach(() => {
    auth.isAdmin = true
    auth.isDeveloper = false
    auth.isSimpleMode = true
    app.cachedPublicSettings = { available_channels_enabled: true, channel_monitor_visible: true, channel_monitor_enabled: true }
    vi.stubGlobal('matchMedia', () => ({ matches: false }))
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it.each([true, false])('honors both public switches independently in simple mode (admin=%s)', async (isAdmin) => {
    auth.isAdmin = isAdmin
    const links = renderLinks()
    expect(links()).toContain('/available-channels')
    expect(links()).toContain('/monitor')
    expect(links().includes('/admin/channels/monitor')).toBe(isAdmin)
    expect(links()).not.toContain('/admin/channels/pricing')
    expect(links()).not.toContain('/subscriptions')

    app.cachedPublicSettings.channel_monitor_enabled = false
    await nextTick()
    expect(links()).toContain('/available-channels')
    expect(links()).not.toContain('/monitor')
    expect(links()).not.toContain('/admin/channels/monitor')

    app.cachedPublicSettings = { available_channels_enabled: false, channel_monitor_visible: true, channel_monitor_enabled: true }
    await nextTick()
    expect(links()).not.toContain('/available-channels')
    expect(links()).toContain('/monitor')
    expect(links().includes('/admin/channels/monitor')).toBe(isAdmin)
  })

  it('respects the user monitor allow-list even when the feature is enabled', () => {
    auth.isAdmin = false
    app.cachedPublicSettings.channel_monitor_visible = false
    expect(renderLinks()()).not.toContain('/monitor')
  })

  it.each([true, false])('hides developer restrictions in either layout (simple=%s)', (simple) => {
    auth.isSimpleMode = simple
    auth.isDeveloper = true
    const paths = renderLinks()()
    expect(paths).toContain('/admin/usage')
    expect(paths).toContain('/admin/groups')
    for (const path of ['/admin/accounts', '/admin/channels/pricing', '/admin/channels/monitor', '/admin/channels/visibility', '/admin/payment-service', '/admin/orders', '/admin/redeem', '/admin/promo-codes']) {
      expect(paths).not.toContain(path)
    }
  })

  it('keeps one copy of each link in the full admin sidebar', () => {
    auth.isSimpleMode = false
    const links = renderLinks()
    for (const path of ['/available-channels', '/monitor', '/admin/channels/monitor', '/admin/channels/pricing']) {
      expect(links().filter((link) => link === path)).toHaveLength(1)
    }
  })
})
