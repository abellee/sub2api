import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent, ref } from 'vue'
import StudioAccountMenu from '../StudioAccountMenu.vue'
import StudioMetricChart from '../StudioMetricChart.vue'
import UserPointsHost from '@/components/user/UserPointsHost.vue'
import { setUserItemsIdentity, updateUserItems } from '@/composables/useUserItems'

const mocks = vi.hoisted(() => ({ memberBound: false, getCode: vi.fn(), error: vi.fn(), balance: 286.5, simpleMode: false, logout: vi.fn(), push: vi.fn(), copy: vi.fn(), feature: vi.fn(() => false), mobile: vi.fn(), replay: vi.fn(), setTheme: vi.fn(), info: vi.fn() }))
vi.mock('@/api/user', () => ({ getChatGroupBindingCode: mocks.getCode }))
vi.mock('@/components/user/PointsModal.vue', () => ({ default: { props: ['show', 'userId'], emits: ['close', 'loaded'], template: '<div v-if="show" class="points-modal-stub"><button @click="$emit(\'close\')">close</button></div>' } }))
vi.mock('@/components/user/UserItemsModal.vue', () => ({ default: { props: ['show', 'userId'], emits: ['close'], template: '<div v-if="show" class="items-modal-stub"><button @click="$emit(\'close\')">close</button></div>' } }))
vi.mock('@/composables/usePushNotificationTour', () => ({ OPEN_USER_MENU_EVENT: 'open-user-menu', PUSH_TOUR_UNLOCK_EVENT: 'push-tour-unlock', OPEN_QQ_GROUP_EVENT: 'open-qq-group', CLOSE_QQ_GROUP_EVENT: 'close-qq-group' }))
vi.mock('@/components/common/AnnouncementBell.vue', () => ({ default: { template: '<button aria-label="announcements" />' } }))
vi.mock('@/components/common/SubscriptionProgressMini.vue', () => ({ default: { template: '<div />' } }))
vi.mock('@/components/common/PushNotificationToggle.vue', () => ({ default: { template: '<button data-tour="push-notification-toggle" />' } }))
vi.mock('../StudioLocaleMenu.vue', () => ({ default: { template: '<button aria-label="language" />' } }))
vi.mock('../StudioPopover.vue', () => ({ default: { props: ['anchor', 'side'], template: '<div><slot /></div>' } }))
vi.mock('vue-router', () => ({ useRouter: () => ({ push: mocks.push }), useRoute: () => ({ path: '/dashboard' }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('pinia', () => ({ storeToRefs: (store: unknown) => store }))
vi.mock('@/stores', () => ({
  useAppStore: () => ({ docUrl: 'https://example.com/docs', contactInfo: 'support', setMobileOpen: mocks.mobile, showInfo: mocks.info, showError: mocks.error }),
  useAuthStore: () => ({ user: { id: 2, chat_group_bound: mocks.memberBound, username: 'Demo', role: 'user', balance: mocks.balance, frozen_balance: 63.5 }, logout: mocks.logout, isAdmin: false, isSimpleMode: mocks.simpleMode }),
  useOnboardingStore: () => ({ replay: mocks.replay }),
  useRemoteWidgetsStore: () => ({ headerConfig: ref({ qq: { groupName: 'QQ', groupNumber: '123', qrUrl: '/qq.png' }, telegram: { groupName: 'Telegram', link: 'https://t.me/demo', qrUrl: '/tg.png' } }) })
}))
vi.mock('@/api/inventory', () => ({ fetchInventory: vi.fn().mockResolvedValue({ total_quantity: 0 }) }))
vi.mock('@/composables/useLotterySocketStatus', () => ({ useLotterySocketStatus: () => ({ status: ref('idle') }) }))
vi.mock('@/composables/useTheme', () => ({ useTheme: () => ({ isDark: ref(false), setTheme: mocks.setTheme }) }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: mocks.copy }) }))
vi.mock('@/utils/featureFlags', () => ({ FeatureFlags: {}, isFeatureFlagEnabled: mocks.feature }))
const wrappers: ReturnType<typeof mount>[] = []
const Shell = defineComponent({ components: { StudioAccountMenu, UserPointsHost }, props: { expanded: Boolean }, emits: ['holdOpen'], template: '<div><StudioAccountMenu :expanded="expanded" @hold-open="$emit(\'holdOpen\', $event)" /><UserPointsHost /></div>' })
function render(expanded = true) {
  const wrapper = mount(Shell, { props: { expanded }, attachTo: document.body, global: { stubs: {
    Teleport: true,
    RouterLink: { props: ['to'], template: '<a :href="to" @click.prevent><slot /></a>' }, Icon: true, QqBrandIcon: true,
    StudioPopover: { props: ['anchor', 'side'], template: '<div><slot /></div>' },
    AnnouncementBell: { template: '<button aria-label="announcements" />' },
    StudioLocaleMenu: { template: '<button aria-label="language" />' },
    PushNotificationToggle: { template: '<button data-tour="push-notification-toggle" />' }, SubscriptionProgressMini: true
  } } })
  wrappers.push(wrapper)
  return wrapper
}
beforeEach(() => { vi.clearAllMocks(); mocks.getCode.mockReset().mockResolvedValue({ binding_code: 'private-binding-code' }); mocks.memberBound = false; mocks.balance = 286.5; mocks.simpleMode = false; window.matchMedia = vi.fn().mockReturnValue({ matches: false }) })
afterEach(() => { wrappers.forEach(wrapper => wrapper.unmount()); wrappers.length = 0; setUserItemsIdentity(null) })
describe('StudioAccountMenu', () => {
  it('opens the binding dialog from the icon beside the username and closes settings', async () => {
    const wrapper = render()
    expect(wrapper.get('.studio-account-name strong').text()).toBe('Demo')
    await wrapper.get('.studio-settings').trigger('click')
    expect(wrapper.get('.studio-settings-menu').isVisible()).toBe(true)
    await wrapper.get('.studio-account-name .qq-member-button').trigger('click')
    await flushPromises()
    expect(wrapper.get('.studio-settings-menu').isVisible()).toBe(false)
    expect(wrapper.get('[role="dialog"]').text()).toContain('common.qqGroupBinding.hiddenHint')
    expect(mocks.getCode).toHaveBeenCalledWith(false)
    expect(wrapper.html()).not.toContain('private-binding-code')
  })
  it('uses server membership status and copies a refreshed binding code after reset', async () => {
    mocks.memberBound = true
    const wrapper = render()
    expect(wrapper.get('.qq-member-button').classes()).toContain('is-bound')
    await wrapper.get('.qq-member-button').trigger('click'); await flushPromises()
    await wrapper.get('.qq-binding-code-row button').trigger('click')
    expect(mocks.copy).toHaveBeenCalledWith('private-binding-code', 'common.qqGroupBinding.copied')
    mocks.getCode.mockResolvedValueOnce({ binding_code: 'reset-private-code' })
    await wrapper.get('.qq-binding-footer button').trigger('click'); await flushPromises()
    expect(mocks.getCode).toHaveBeenLastCalledWith(true)
    await wrapper.get('.qq-binding-code-row button').trigger('click')
    expect(mocks.copy).toHaveBeenLastCalledWith('reset-private-code', 'common.qqGroupBinding.copied')
    expect(wrapper.html()).not.toContain('reset-private-code')
  })
  it('opens the shared points dialog from the daily check-in entrance', async () => {
    const wrapper = render()
    expect(wrapper.find('.daily-checkin-entry').exists()).toBe(false)
    expect(wrapper.find('.studio-user-card .studio-checkin').exists()).toBe(false)
    expect(wrapper.find('.studio-utilities + .studio-checkin + .studio-user-card').exists()).toBe(true)
    expect(wrapper.get('.studio-checkin').classes()).toEqual(expect.arrayContaining(['btn', 'btn-primary', 'btn-sm']))
    await wrapper.get('.studio-checkin').trigger('click')
    expect(wrapper.findAll('.points-modal-stub')).toHaveLength(1)
    expect(wrapper.find('.studio-checkin').exists()).toBe(true)
    window.dispatchEvent(new CustomEvent('open-user-resource', { detail: 'points' }))
    await wrapper.vm.$nextTick()
    expect(wrapper.findAll('.points-modal-stub')).toHaveLength(1)
    await wrapper.get('.points-modal-stub button').trigger('click')
    expect(wrapper.find('.studio-checkin').exists()).toBe(true)
  })
  it('opens points and inventory dialogs from the balance card values', async () => {
    const sidebar = render()
    const card = mount(StudioMetricChart, { props: { kind: 'balance', value: 75 }, global: { stubs: { RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } } })
    wrappers.push(card)
    await card.find('.balance-points button').trigger('click')
    expect(sidebar.find('.points-modal-stub').exists()).toBe(true)
    expect(sidebar.findAll('.points-modal-stub')).toHaveLength(1)
    await sidebar.find('.points-modal-stub button').trigger('click')
    await card.find('.balance-items button').trigger('click')
    expect(sidebar.find('.items-modal-stub').exists()).toBe(true)
    expect(sidebar.find('.points-modal-stub').exists()).toBe(false)
    sidebar.unmount()
    mocks.info.mockClear()
    await card.find('.balance-items button').trigger('click')
    expect(mocks.info).not.toHaveBeenCalled()
  })
  it('makes each icon and value one button and opens the points dialog from the icon', async () => {
    const wrapper = render()
    const buttons = wrapper.findAll('.studio-resource-button')
    expect(buttons).toHaveLength(2)
    expect(buttons[0].element.tagName).toBe('BUTTON')
    expect(buttons[0].text()).toBe('—')
    expect(buttons[0].attributes('aria-haspopup')).toBe('dialog')
    expect(wrapper.find('.points-modal-stub').exists()).toBe(false)
    await buttons[0].find('img').trigger('click')
    expect(wrapper.find('.points-modal-stub').exists()).toBe(true)
    await wrapper.find('.points-modal-stub button').trigger('click')
    expect(wrapper.find('.points-modal-stub').exists()).toBe(false)
    await buttons[1].trigger('click')
    expect(wrapper.find('.items-modal-stub').exists()).toBe(true)
  })
  it.each([0, 4.99, 5, 9.99, 10, 10.01])('colors available balance at the warning thresholds: %s', amount => {
    mocks.balance = amount
    const wrapper = render()
    const recharge = wrapper.find('.wallet-recharge')
    expect(recharge.exists()).toBe(amount < 10)
    if (amount < 10) {
      expect(recharge.attributes('href')).toBe('/purchase')
      expect(wrapper.find('.wallet-heading .wallet-recharge').exists()).toBe(true)
      expect(wrapper.find('.wallet-heading .wallet-label').text()).toBe('common.availableBalance')
    }
    const available = wrapper.find('.wallet-available strong')
    expect(available.classes().includes('balance-warning')).toBe(amount >= 5 && amount < 10)
    expect(available.classes().includes('balance-critical')).toBe(amount < 5)
    expect(wrapper.find('.wallet-frozen strong').classes()).not.toContain('balance-warning')
    expect(wrapper.find('.wallet-frozen strong').classes()).not.toContain('balance-critical')
  })

  it('hides recharge in simple mode', () => {
    mocks.balance = 4
    mocks.simpleMode = true
    expect(render().find('.wallet-recharge').exists()).toBe(false)
  })

  it('keeps recharge inaccessible while collapsed and closes the mobile sidebar on click', async () => {
    mocks.balance = 4
    const wrapper = render(false)
    expect(wrapper.find('.studio-wallet').attributes()).toHaveProperty('inert')
    await wrapper.setProps({ expanded: true })
    expect(wrapper.find('.studio-wallet').attributes()).not.toHaveProperty('inert')
    await wrapper.find('.wallet-recharge').trigger('click')
    expect(mocks.mobile).toHaveBeenCalledWith(false)
  })

  it('closes every flyout immediately when the sidebar collapses, without moving focus', async () => {
    window.matchMedia = vi.fn().mockReturnValue({ matches: true })
    const wrapper = render()
    for (const selector of ['.studio-settings', '[aria-label="加入 QQ 群"]']) {
      await wrapper.setProps({ expanded: true })
      await wrapper.find(selector).trigger('mouseenter')
      expect(wrapper.find('.studio-settings-menu').isVisible() || wrapper.find('.studio-community').exists()).toBe(true)
      const focused = document.activeElement
      await wrapper.find('.studio-account').trigger('mouseleave')
      await wrapper.setProps({ expanded: false })
      expect(wrapper.find('.studio-settings-menu').isVisible()).toBe(false)
      expect(wrapper.find('.studio-community').exists()).toBe(false)
      expect(wrapper.find('.studio-theme-menu').exists()).toBe(false)
      expect(document.activeElement).toBe(focused)
    }
  })
  it('shows wallet, frozen funds, points and identity directly, and opens only settings on click', async () => {
    const wrapper = render()
    expect(wrapper.find('.studio-user-card').text()).toContain('$286.50')
    expect(wrapper.find('.wallet-frozen').text()).toContain('$63.50')
    expect(wrapper.find('.studio-points').isVisible()).toBe(true)
    expect(wrapper.find('.studio-account-label').text()).toContain('Demo')
    expect(wrapper.find('.studio-settings-menu').isVisible()).toBe(false)
    await wrapper.find('.studio-avatar').trigger('mouseenter')
    expect(wrapper.find('.studio-settings-menu').isVisible()).toBe(false)
    await wrapper.find('.studio-settings').trigger('click')
    expect(wrapper.find('.studio-settings-menu').isVisible()).toBe(true)
    expect(wrapper.findAllComponents({ name: 'SubscriptionProgressMini' })).toHaveLength(0)
    await wrapper.find('.studio-account').trigger('keydown', { key: 'Escape' })
    expect(wrapper.find('.studio-settings-menu').isVisible()).toBe(false)
  })
  it('keeps collapsed quick access in the requested order with a single announcement entry', async () => {
    const wrapper = render(false)
    const details = ['.studio-wallet', '.studio-points', '.studio-checkin', '.studio-account-label', '.studio-settings']
    for (const selector of details) {
      expect(wrapper.find(selector).attributes('aria-hidden')).toBe('true')
      expect(wrapper.find(selector).attributes()).toHaveProperty('inert')
    }
    const tools = wrapper.find('.studio-utilities').findAll('button, a')
    expect(tools.map(item => item.attributes('aria-label'))).toEqual(['announcements', 'nav.darkMode', '加入 QQ 群', '加入 Telegram', 'language'])
    await wrapper.setProps({ expanded: true })
    for (const selector of details) {
      expect(wrapper.find(selector).attributes('aria-hidden')).toBe('false')
      expect(wrapper.find(selector).attributes()).not.toHaveProperty('inert')
    }
    expect(wrapper.findAll('[aria-label="announcements"]')).toHaveLength(1)
    expect(wrapper.find('.studio-utilities').findAll('button, a').map(item => item.attributes('aria-label'))).toEqual(['announcements', 'nav.darkMode', '加入 QQ 群', '加入 Telegram', 'language'])
  })
  it('keeps community panels reachable and switches theme directly without a flyout', async () => {
    vi.useFakeTimers()
    window.matchMedia = vi.fn().mockReturnValue({ matches: true })
    const wrapper = render(false)
    await wrapper.find('[aria-label="加入 QQ 群"]').trigger('mouseenter')
    expect(wrapper.find('.studio-community').exists()).toBe(true)
    await wrapper.find('.studio-account').trigger('mouseleave')
    await vi.advanceTimersByTimeAsync(100)
    await wrapper.find('.studio-community').trigger('mouseenter')
    await vi.advanceTimersByTimeAsync(200)
    expect(wrapper.find('.studio-community').exists()).toBe(true)
    await wrapper.find('.studio-avatar').trigger('mouseenter')
    expect(wrapper.find('.studio-settings-menu').isVisible()).toBe(true)
    expect(wrapper.find('.studio-community').exists()).toBe(false)
    await wrapper.find('[aria-label="nav.darkMode"]').trigger('mouseenter')
    expect(wrapper.find('.studio-theme-menu').exists()).toBe(false)
    expect(mocks.setTheme).not.toHaveBeenCalled()
    await wrapper.find('[aria-label="nav.darkMode"]').trigger('click')
    expect(mocks.setTheme).toHaveBeenCalledWith('dark')
    expect(wrapper.find('.studio-settings-menu').isVisible()).toBe(false)
    expect(wrapper.find('.studio-theme-menu').exists()).toBe(false)
    await wrapper.find('.studio-account').trigger('mouseleave')
    await vi.advanceTimersByTimeAsync(200)
    await wrapper.find('.studio-announcement').trigger('mouseenter')
    expect(wrapper.find('.studio-announcement-preview').exists()).toBe(false)
    expect(wrapper.find('.studio-theme-menu').exists()).toBe(false)
    vi.useRealTimers()
  })
  it.each([false, true])('opens both community panels beside the sidebar when expanded is %s', async (expanded) => {
    window.matchMedia = vi.fn().mockReturnValue({ matches: true })
    const wrapper = render(expanded)
    for (const name of ['加入 QQ 群', '加入 Telegram']) {
      await wrapper.find(`[aria-label="${name}"]`).trigger('mouseenter')
      expect(wrapper.findComponent('.studio-community').props('side')).toBe('right')
      const panel = wrapper.get('.studio-community')
      expect(panel.attributes('aria-label')).toBe(name)
      expect(panel.find('header').exists()).toBe(false)
      expect(panel.findAll('button')).toHaveLength(1)
      expect(panel.get('button').attributes('aria-label')).toMatch(/^复制/)
      expect(panel.get('img').attributes('alt')).toContain('二维码')
    }
  })
  it('links directly to each community and keeps hover details and copying available', async () => {
    window.matchMedia = vi.fn().mockReturnValue({ matches: true })
    const wrapper = render()
    await wrapper.find('[aria-label="加入 QQ 群"]').trigger('mouseenter')
    const qq = wrapper.find('[aria-label="加入 QQ 群"]')
    expect(qq.element.tagName).toBe('A')
    expect(qq.attributes('href')).toBe(wrapper.find('.studio-community-link').attributes('href'))
    expect(qq.attributes('target')).toBe('_blank')
    expect(wrapper.find('.studio-community').text()).toContain('123')
    await wrapper.find('[aria-label="复制QQ群号"]').trigger('click')
    expect(mocks.copy).toHaveBeenCalledWith('123', '群号已复制')
    await wrapper.find('[aria-label="加入 Telegram"]').trigger('mouseenter')
    const telegram = wrapper.find('[aria-label="加入 Telegram"]')
    expect(telegram.element.tagName).toBe('A')
    expect(telegram.attributes('href')).toBe(wrapper.find('.studio-community-link').attributes('href'))
    expect(telegram.attributes('target')).toBe('_blank')
    expect(wrapper.find('.studio-community-link').attributes('href')).toBe('https://t.me/demo')
    await wrapper.get('[aria-label="复制Telegram群组链接"]').trigger('click')
    expect(mocks.copy).toHaveBeenLastCalledWith('https://t.me/demo', 'Telegram 群组链接已复制')
    expect(wrapper.find('.studio-settings-menu').isVisible()).toBe(false)
    document.body.click()
    await wrapper.vm.$nextTick()
    expect(wrapper.find('.studio-community').exists()).toBe(false)
  })
  it('keeps the notification guide visible and locked until the guide releases it', async () => {
    const wrapper = render()
    window.dispatchEvent(new Event('open-user-menu'))
    await wrapper.vm.$nextTick()
    expect(wrapper.emitted('holdOpen')).toEqual([[true]])
    expect(wrapper.find('.studio-settings-menu').isVisible()).toBe(true)
    document.body.click()
    await wrapper.find('.studio-account').trigger('keydown', { key: 'Escape' })
    expect(wrapper.find('.studio-settings-menu').isVisible()).toBe(true)
    window.dispatchEvent(new Event('push-tour-unlock'))
    document.body.click()
    await wrapper.vm.$nextTick()
    expect(wrapper.find('.studio-settings-menu').isVisible()).toBe(false)
    window.dispatchEvent(new Event('open-qq-group'))
    await wrapper.vm.$nextTick()
    expect(wrapper.find('.studio-community').exists()).toBe(true)
    window.dispatchEvent(new Event('close-qq-group'))
    await wrapper.vm.$nextTick()
    expect(wrapper.find('.studio-community').exists()).toBe(false)
  })
  it('still redirects to login if logout fails', async () => {
    mocks.logout.mockRejectedValueOnce(new Error('offline'))
    const errorLog = vi.spyOn(console, 'error').mockImplementation(() => {})
    const wrapper = render()
    await wrapper.find('.studio-settings').trigger('click')
    await wrapper.find('.studio-logout').trigger('click')
    expect(mocks.logout).toHaveBeenCalledOnce()
    expect(mocks.push).toHaveBeenCalledWith('/login')
    errorLog.mockRestore()
  })
})

it('shows the same item total below the icons in the dashboard and account menu', async () => {
  setUserItemsIdentity(2)
  updateUserItems(15, 2)
  const sidebar = render()
  const card = mount(StudioMetricChart, { props: { kind: 'balance', value: 75 } })
  wrappers.push(card)
  expect(sidebar.findAll('.studio-resource-button')[1].get('strong').text()).toBe('15')
  expect(card.get('.balance-items strong').text()).toBe('15')
  updateUserItems(0, 2)
  await sidebar.vm.$nextTick()
  expect(sidebar.findAll('.studio-resource-button')[1].get('strong').text()).toBe('0')
  expect(card.get('.balance-items strong').text()).toBe('0')
})
