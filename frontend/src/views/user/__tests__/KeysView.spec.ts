import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { nextTick, ref } from 'vue'
import type { StudioGroupCard } from '@/features/channel-monitor-v2-studio/useStudioGroupCards'

import type { ApiKey, Group } from '@/types'
import { keysAPI } from '@/api'
import KeysView from '../KeysView.vue'
import { inflationMonitorAPI } from '@/api/inflationMonitor'

vi.mock('@/api/inflationMonitor', async importOriginal => ({ ...await importOriginal<typeof import('@/api/inflationMonitor')>(), inflationMonitorAPI: { summaries: vi.fn().mockResolvedValue([]), history: vi.fn() } }))
const channelCards = ref<StudioGroupCard[]>([])
const channelVisible = ref(true)
const channelV2 = ref(true)
vi.mock('@/features/channel-monitor-v2-studio/useStudioGroupCards', () => ({
  useStudioGroupCards: () => ({
    groupCards: channelCards,
    coverage: ref(null),
    healthThresholds: ref(null),
    showThroughput: ref(false),
  }),
}))
vi.mock('@/utils/featureFlags', () => ({
  isChannelMonitorV2Mode: () => channelV2.value,
  isChannelMonitorVisibleToUser: () => channelVisible.value,
}))

let intersectionCallback: IntersectionObserverCallback
let endpointCallback: IntersectionObserverCallback
const reachEnd = async () => {
  intersectionCallback([{ isIntersecting: true } as IntersectionObserverEntry], {} as IntersectionObserver)
  await flushPromises()
}

const {
  listKeys,
  updateKey,
  getPublicSettings,
  getDashboardApiKeysUsage,
  getAvailableGroups,
  getGroupModels,
  getUserGroupRates,
  getUsageTierProgress,
  getGroupRecommendations,
  getGroupCategories,
  showError,
  showSuccess,
  copyToClipboard,
  isCurrentStep,
  nextStep,
} = vi.hoisted(() => ({
  listKeys: vi.fn(),
  updateKey: vi.fn(),
  getPublicSettings: vi.fn(),
  getDashboardApiKeysUsage: vi.fn(),
  getAvailableGroups: vi.fn(),
  getGroupModels: vi.fn(),
  getUserGroupRates: vi.fn(),
  getUsageTierProgress: vi.fn(),
  getGroupRecommendations: vi.fn(),
  getGroupCategories: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
  copyToClipboard: vi.fn(),
  isCurrentStep: vi.fn(),
  nextStep: vi.fn(),
}))

const messages: Record<string, string> = {
  'common.actions': 'Actions',
  'common.name': 'Name',
  'common.refresh': 'Refresh',
  'common.status': 'Status',
  'keys.apiKey': 'API Key',
  'keys.totalKeys': '{count} keys',
  'keys.allGroups': 'All Groups',
  'keys.allStatus': 'All Status',
  'keys.columnSettings': 'Column Settings',
  'keys.createKey': 'Create API Key',
  'keys.created': 'Created',
  'keys.expiresAt': 'Expires',
  'keys.group': 'Group',
  'keys.requiredProtocolTag': '仅限{protocol}协议',
  'keys.blockedClientTag': '排除客户端：{client}',
  'keys.id': 'ID',
  'keys.currentConcurrency': 'Current Concurrency',
  'keys.lastUsedAt': 'Last Used',
  'keys.lastUsedIP': 'Last Used IP',
  'keys.rateLimitColumn': 'Rate Limit',
  'keys.searchPlaceholder': 'Search name or key...',
  'keys.status.active': 'Active',
  'keys.status.expired': 'Expired',
  'keys.status.inactive': 'Inactive',
  'keys.status.quota_exhausted': 'Quota exhausted',
  'keys.usage': 'Usage',
  'keys.today': 'Today',
  'keys.total': 'Last 30d',
  'keys.todayUsageScale': 'Share of this key’s ${amount}',
  'keys.usageScale': 'Highest {period} ${amount}',
}

vi.mock('@/api', () => ({
  keysAPI: {
    list: listKeys,
    create: vi.fn(),
    update: updateKey,
    delete: vi.fn(),
    toggleStatus: vi.fn(),
  },
  authAPI: {
    getPublicSettings,
  },
  usageAPI: {
    getDashboardApiKeysUsage,
  },
  userGroupsAPI: {
    getAvailable: getAvailableGroups,
    getModels: getGroupModels,
    getUserGroupRates,
    getUsageTierProgress,
    getRecommendations: getGroupRecommendations,
    getCategories: getGroupCategories,
  },
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError,
    showSuccess,
  }),
}))

vi.mock('@/stores/onboarding', () => ({
  useOnboardingStore: () => ({
    isCurrentStep,
    nextStep,
  }),
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({
    copyToClipboard,
  }),
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      locale: { value: 'en' },
      t: (key: string, params?: Record<string, unknown>) => {
        const text = messages[key] ?? key
        return text.replace(/\{(\w+)\}/g, (_, name) => String(params?.[name] ?? ''))
      },
    }),
  }
})

const createApiKey = (): ApiKey => ({
  id: 1,
  user_id: 1,
  key: 'sk-test-key',
  name: 'test-key',
  group_id: null,
  status: 'active',
  ip_whitelist: [],
  ip_blacklist: [],
  last_used_at: null,
  last_used_ip: null,
  quota: 0,
  quota_used: 0,
  expires_at: null,
  created_at: '2026-06-27T00:00:00Z',
  updated_at: '2026-06-27T00:00:00Z',
  current_concurrency: 3,
  rate_limit_5h: 0,
  rate_limit_1d: 0,
  rate_limit_7d: 0,
  usage_5h: 0,
  usage_1d: 0,
  usage_7d: 0,
  window_5h_start: null,
  window_1d_start: null,
  window_7d_start: null,
  reset_5h_at: null,
  reset_1d_at: null,
  reset_7d_at: null,
})

const StudioLayoutStub = {
  template: '<div><header><slot name="filters" /></header><slot /></div>',
}

const KeyCardGridStub = {
  name: 'KeyCardGrid',
  props: { columns: Array, data: Array, selectedKeys: Array, loading: Boolean, bulkMode: Boolean },
  emits: ['update:selectedKeys'],
  template: `
    <div>
      <div data-test="columns">{{ columns.map((col) => col.key).join(',') }}</div>
      <div data-test="columns-meta">{{ JSON.stringify(columns.map((col) => ({ key: col.key, sortable: !!col.sortable }))) }}</div>
      <slot v-if="bulkMode && selectedKeys.length" name="selection-actions" />
      <div v-for="row in data" :key="row.id">
        <div
          v-if="columns.some((col) => col.key === 'id')"
          data-test="key-id"
        >
          <slot name="cell-id" :value="row.id" :row="row" />
        </div>
        <div data-test="key-header">
          <slot name="cell-status" :row="row" />
          <slot name="cell-expires_at" :row="row" />
          <slot name="cell-name" :value="row.name" :row="row" />
          <slot name="card-tags" :row="row" />
        </div>
        <div v-if="columns.some((col) => col.key === 'group')" data-test="key-group">
          <slot name="cell-group" :row="row" />
        </div>
        <slot v-if="columns.some((col) => col.key === 'group')" name="after-field-group" :row="row" />
        <slot name="cell-actions" :row="row" />
        <slot name="card-overlay" :row="row" />
        <div data-test="current-concurrency">
          <slot name="cell-current_concurrency" :value="row.current_concurrency" :row="row" />
        </div>
        <slot name="cell-key" :row="row" />
        <div data-test="usage">
          <slot name="cell-usage" :row="row" />
        </div>
        <div
          v-if="columns.some((col) => col.key === 'last_used_ip')"
          data-test="last-used-ip"
        >
          <slot name="cell-last_used_ip" :value="row.last_used_ip" :row="row" />
        </div>
      </div>
      <slot name="empty" />
    </div>
  `,
}

const SelectStub = {
  name: 'Select',
  props: ['modelValue', 'options'],
  emits: ['update:modelValue'],
  template: '<select :value="modelValue" @change="$emit(\'update:modelValue\', $event.target.value)"></select>',
}

const SearchInputStub = {
  name: 'SearchInput',
  props: ['modelValue'],
  emits: ['update:modelValue', 'search'],
  template: '<input :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />',
}

const IconStub = {
  props: ['name'],
  template: '<span data-test="icon">{{ name }}</span>',
}

const push = vi.fn()
const mountView = async () => {
  const wrapper = mount(KeysView, {
    global: {
      mocks: { $router: { push } },
      stubs: {
        StudioLayout: StudioLayoutStub,
        KeyCardGrid: KeyCardGridStub,
        KeyInflationHistory: { props: ['keyId'], template: '<div data-test="inflation-detail">{{ keyId }}</div>' },
        Transition: { inheritAttrs: false, props: ['name'], template: '<slot />' },
        StudioGroupStatusCard: {
          name: 'StudioGroupStatusCard',
          props: ['card', 'faceCoverage', 'showThroughput', 'healthThresholds'],
          template: '<div data-test="channel-detail">{{ card.label }} {{ card.successRate }}</div>',
        },
        BaseDialog: {
          props: ['show', 'title'],
          emits: ['close'],
          template: '<div v-if="show" role="dialog"><button data-test="close-dialog" @click="$emit(\'close\')">Close</button><slot /><slot name="footer" /></div>',
        },
        ConfirmDialog: true,
        EmptyState: true,
        Select: SelectStub,
        SearchInput: SearchInputStub,
        Icon: IconStub,
        UseKeyModal: true,
        BulkEditKeysModal: true,
        EndpointPopover: {
          name: 'EndpointPopover',
          template: '<div data-test="endpoint-popover" />',
        },
        GroupBadge: true,
        GroupOptionItem: true,
        Teleport: true,
      },
    },
  })
  await flushPromises()
  await nextTick()
  return wrapper
}

const visibleColumnKeys = (wrapper: VueWrapper) =>
  wrapper.get('[data-test="columns"]').text().split(',').filter(Boolean)

const visibleColumnMeta = (wrapper: VueWrapper): Array<{ key: string; sortable: boolean }> =>
  JSON.parse(wrapper.get('[data-test="columns-meta"]').text())

const getButtonByText = (wrapper: VueWrapper, text: string) => {
  const button = wrapper.findAll('button').find((item) => item.text().includes(text))
  if (!button) {
    throw new Error(`Button not found: ${text}`)
  }
  return button
}

describe('user KeysView column settings', () => {
  beforeEach(() => {
    localStorage.clear()
    vi.mocked(inflationMonitorAPI.summaries).mockResolvedValue([])
    channelCards.value = []
    channelVisible.value = true
    channelV2.value = true
    vi.stubGlobal('IntersectionObserver', class {
      constructor(callback: IntersectionObserverCallback, options: IntersectionObserverInit) {
        if (options.rootMargin === '320px') intersectionCallback = callback
        else endpointCallback = callback
      }
      observe = vi.fn()
      disconnect = vi.fn()
    })

    listKeys.mockReset()
    updateKey.mockReset()
    vi.mocked(keysAPI.create).mockReset()
    getPublicSettings.mockReset()
    getDashboardApiKeysUsage.mockReset()
    getAvailableGroups.mockReset()
    getUserGroupRates.mockReset()
    getUsageTierProgress.mockReset()
    getGroupRecommendations.mockReset()
    getGroupCategories.mockReset()
    showError.mockReset()
    showSuccess.mockReset()
    copyToClipboard.mockReset()
    isCurrentStep.mockReset()
    nextStep.mockReset()

    listKeys.mockResolvedValue({
      items: [createApiKey()],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    getPublicSettings.mockResolvedValue({})
    getDashboardApiKeysUsage.mockResolvedValue({ stats: {} })
    getAvailableGroups.mockResolvedValue([])
    getUserGroupRates.mockResolvedValue({})
    getUsageTierProgress.mockResolvedValue({})
    getGroupRecommendations.mockResolvedValue([])
    getGroupCategories.mockResolvedValue({ categories: [], assignments: {} })
    isCurrentStep.mockReturnValue(false)
  })

  it('shows usage tiers under the key group and in the create group card', async () => {
    const group = { id: 27, name: 'Tier group', platform: 'openai', rate_multiplier: 1, subscription_type: 'standard', description: '' } as Group
    listKeys.mockResolvedValue({ items: [{ ...createApiKey(), group_id: 27, group }], total: 1, page: 1, page_size: 20, pages: 1 })
    getAvailableGroups.mockResolvedValue([group])
    getUsageTierProgress.mockResolvedValue({ 27: [{ source_group_id: 27, source_group_name: 'Tier group', models: [], tiers: [{ daily_tokens: 10, consecutive_days: 2, max_missed_days: 3, rate_multiplier: 0.8 }], excluded: false, stage: 0, streak: 1, missed: 0, today_tokens: 5, today_qualified: false, promoted_today: false }] })
    const wrapper = await mountView()
    expect(wrapper.findAll('[data-test="tier-progress"]')).toHaveLength(1)
    await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
    await flushPromises()
    expect(wrapper.findAll('[data-test="tier-progress"]')).toHaveLength(2)
    wrapper.unmount()
  })

  it('shows the group inflation statistic and opens history for the clicked key', async () => {
    vi.mocked(inflationMonitorAPI.summaries).mockResolvedValue([{ group_id: 27, rate: 22, aggregation: 'median', yellow_threshold: 10, red_threshold: 20, measured_at: null }])
    listKeys.mockResolvedValue({ items: [{ ...createApiKey(), group_id: 27 }, { ...createApiKey(), id: 2, group_id: 32 }], total: 2, page: 1, page_size: 20, pages: 1 })
    const wrapper = await mountView()
    const button = wrapper.get('.key-inflation-status')
    expect(button.get('.key-inflation-value').text()).toBe('inflationMonitor.severe')
    expect(button.get('[aria-hidden="true"]').text()).toBe('infoCircle')
    expect(wrapper.get('[data-field="inflation"] dt').text()).toBe('inflationMonitor.degree')
    expect(wrapper.get('[data-field="inflation"] dd .key-inflation-status').exists()).toBe(true)
    expect(wrapper.get('[data-test="key-group"]').find('.key-inflation-status').exists()).toBe(false)
    expect(wrapper.find('.key-actions .key-inflation-status').exists()).toBe(false)
    expect(button.classes()).toContain('critical')
    expect(wrapper.findAll('.key-inflation-status')).toHaveLength(1)
    await button.trigger('click')
    expect(wrapper.get('[data-test="inflation-detail"]').text()).toBe('1')
    expect(wrapper.get('.key-card-close').element.parentElement).toBe(wrapper.get('.key-channel-panel').element)
    expect(wrapper.get('.key-card-scroll').find('.key-card-close').exists()).toBe(false)
    await wrapper.get('.key-card-close').trigger('click')
    expect(wrapper.find('[data-test="inflation-detail"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('shows only values and opens the matching group inside the selected card', async () => {
    channelCards.value = [
      { groupId: 27, key: 'openai:27', label: 'Same name', successLabel: 'Success', successRate: '99%', ttftLabel: 'TTFT', ttft: '0.8s', cacheLabel: 'Cache' },
      { groupId: 32, key: 'openai:32', label: 'Same name', successLabel: 'Success', successRate: '88%', ttftLabel: 'TTFT', ttft: '1.2s', cacheLabel: 'Cache', cacheRate: '70%' },
    ] as StudioGroupCard[]
    listKeys.mockResolvedValue({
      items: [{ ...createApiKey(), group_id: 32 }, { ...createApiKey(), id: 2, group_id: 27 }, { ...createApiKey(), id: 3 }, { ...createApiKey(), id: 4, group_id: 32 }],
      total: 4, page: 1, page_size: 20, pages: 1,
    })
    const wrapper = await mountView()
    const buttons = wrapper.findAll('.key-channel-status')
    expect(buttons).toHaveLength(3)
    expect(buttons[1].attributes('title')).toBe('Success\nTTFT')
    expect(buttons[1].findAll('strong').map(el => el.text())).toEqual(['99%', '0.8s'])
    expect(buttons[0].text()).toContain('88%')
    expect(buttons[0].text()).not.toMatch(/Success|TTFT|Cache/)
    expect(buttons[0].attributes('title')).toBe('Success\nTTFT\nCache')
    expect(buttons[0].findAll('strong').map(el => el.text())).toEqual(['88%', '1.2s', '70%'])
    expect(buttons[0].element).toBe(wrapper.get('.key-actions').element.lastElementChild)
    await buttons[0].trigger('click')
    expect(wrapper.get('[data-test="channel-detail"]').text()).toBe('Same name 88%')
    expect(wrapper.findAll('.key-channel-overlay')).toHaveLength(1)
    expect(wrapper.get('.key-channel-overlay').element.parentElement).toBe(buttons[0].element.parentElement?.parentElement)
    expect(wrapper.get('.key-channel-panel').attributes('role')).toBe('dialog')
    expect(wrapper.find('.key-channel-panel header').exists()).toBe(false)
    expect(wrapper.findComponent({ name: 'StudioGroupStatusCard' }).props('showThroughput')).toBe(false)
    await wrapper.get('.key-channel-overlay').trigger('click')
    expect(wrapper.find('[data-test="channel-detail"]').exists()).toBe(false)
    await buttons[1].trigger('click')
    await wrapper.get('.key-channel-overlay').trigger('click')
    expect(wrapper.find('[data-test="channel-detail"]').exists()).toBe(false)
    await buttons[1].trigger('click')
    expect(wrapper.get('[data-test="channel-detail"]').text()).toBe('Same name 99%')
    await wrapper.get('.key-channel-panel').trigger('keydown', { key: 'Escape' })
    expect(wrapper.find('[data-test="channel-detail"]').exists()).toBe(false)
    await buttons[1].trigger('click')
    channelVisible.value = false
    await nextTick()
    expect(wrapper.find('.key-channel-status').exists()).toBe(false)
    expect(wrapper.find('[data-test="channel-detail"]').exists()).toBe(false)
    channelVisible.value = true
    channelV2.value = false
    await nextTick()
    expect(wrapper.find('.key-channel-status').exists()).toBe(false)
    wrapper.unmount()
  })

  it('shows the model icon before the card title and all tags directly below it', async () => {
    const group = {
      id: 1, name: 'OpenAI group', platform: 'openai', rate_multiplier: 0.3,
      required_protocol: 'openai', blocked_user_agents: ' Claude, , cursor, CLAUDE ',
    } as Group
    getAvailableGroups.mockResolvedValue([group])
    getGroupCategories.mockResolvedValue({
      categories: [], assignments: {}, group_caps: { '1': 0.8 },
      group_tags: { '1': [
        { name: '快速', description: '优先处理请求' },
        { name: '稳定', description: '' },
        { name: '支持长上下文', description: '' },
        { name: '完整显示的第四个标签', description: '' },
      ] },
    })
    listKeys.mockResolvedValue({
      items: [{ ...createApiKey(), group_id: 1, group }, createApiKey()], total: 2,
      page: 1, page_size: 20, pages: 1,
    })
    const wrapper = await mountView()
    const cards = wrapper.findAll('[data-test="key-group"]')
    const titles = wrapper.findAll('.key-card-name')
    expect(titles[0].findComponent({ name: 'PlatformIcon' }).props('platform')).toBe('openai')
    expect(titles[0].element.firstElementChild?.classList.contains('key-card-model-icon')).toBe(true)
    expect(titles[0].get('span').text()).toBe('test-key')
    expect(cards[0].findComponent({ name: 'PlatformIcon' }).exists()).toBe(false)
    const headers = wrapper.findAll('[data-test="key-header"]')
    const tags = headers[0].get('.key-group-tags')
    expect(tags.find('.keys-group-cap-tag').exists()).toBe(true)
    expect(tags.findAll('.key-group-custom-tag').map(tag => tag.text()))
      .toEqual(['快速', '稳定', '支持长上下文', '完整显示的第四个标签'])
    expect(tags.get('.key-group-custom-tag').attributes('title')).toBe('优先处理请求')
    expect(tags.get('.key-group-protocol-tag').text()).toBe('仅限OpenAI协议')
    expect(tags.findAll('.key-group-client-tag').map(tag => tag.text()))
      .toEqual(['排除客户端：claude', '排除客户端：cursor'])
    expect(titles[0].element.nextElementSibling).toBe(tags.element)
    expect(cards[0].find('.key-group-tags').exists()).toBe(false)
    expect(headers[1].find('.key-group-tags').exists()).toBe(false)
    expect(titles[1].find('.key-card-model-icon').exists()).toBe(false)
    wrapper.unmount()
  })

  it.each(['image', 'video'])('opens docs and MCP for a %s key', async (group_type) => {
    listKeys.mockResolvedValueOnce({
      items: [{ ...createApiKey(), group_id: 2, group: { id: 2, name: 'Media', platform: 'grok', group_type } }],
      total: 1, page: 1, page_size: 20, pages: 1,
    })
    const wrapper = await mountView()
    const actions = wrapper.get('.key-actions')
    expect(actions.text()).not.toContain('keys.useKey')
    expect(actions.text()).not.toContain('keys.importToCcSwitch')
    for (const [title, icon, name] of [['nav.docs', 'book', 'CreativeDocs'], ['MCP', 'mcp', 'MCP']]) {
      const button = actions.get('button[title="' + title + '"]')
      expect(button.get('[data-test="icon"]').text()).toBe(icon)
      await button.trigger('click')
      expect(push).toHaveBeenLastCalledWith({ name })
    }
    wrapper.unmount()
  })

  it.each([
    { platform: 'openai', choice: 'codexHttp', app: 'codex', webSocket: false },
    { platform: 'openai', choice: 'codexWebSocket', app: 'codex', webSocket: true },
    { platform: 'antigravity', choice: 'geminiCli', app: 'gemini', webSocket: undefined },
  ])('imports a $platform key to CC Switch after choosing $choice', async ({ platform, choice, app, webSocket }) => {
    listKeys.mockResolvedValueOnce({
      items: [{ ...createApiKey(), group_id: 1, group: { id: 1, name: 'Test group', platform } }],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    const wrapper = await mountView()
    const open = vi.spyOn(window, 'open').mockReturnValue(null)

    try {
      const importButton = getButtonByText(wrapper, 'keys.importToCcSwitch')
      await importButton.trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(true)
      await wrapper.get('[data-test="close-dialog"]').trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
      expect(open).not.toHaveBeenCalled()

      await importButton.trigger('click')
      await getButtonByText(wrapper, `keys.ccsClientSelect.${choice}`).trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
      expect(open).toHaveBeenCalledTimes(1)
      expect(open).toHaveBeenCalledWith(expect.stringMatching(/^ccswitch:\/\/v1\/import\?/), '_self')
      const params = new URL(open.mock.calls[0][0] as string).searchParams
      expect(params.get('app')).toBe(app)

      if (webSocket === undefined) {
        expect(params.get('endpoint')).toBe(`${window.location.origin}/antigravity`)
        expect(params.has('config')).toBe(false)
      } else {
        const { config } = JSON.parse(atob(params.get('config') || '')) as { config: string }
        const [, provider] = config.split('[model_providers.sub2api]\n')
        expect(provider).toContain(`\nsupports_websockets = ${webSocket}\n`)
        expect(provider).toContain(`base_url = "${window.location.origin}"`)
        expect(provider).toContain('experimental_bearer_token = "sk-test-key"')
      }
    } finally {
      open.mockRestore()
      wrapper.unmount()
    }
  })

  it.each([
    { choice: 'claudeCode', app: 'claude' },
    { choice: 'codexHttp', app: 'codex' },
    { choice: 'geminiCli', app: 'gemini' },
  ])('imports a composite key to CC Switch as $app after choosing $choice', async ({ choice, app }) => {
    listKeys.mockResolvedValueOnce({
      items: [{ ...createApiKey(), group_id: 1, group: { id: 1, name: 'Composite group', platform: 'composite' } }],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    const wrapper = await mountView()
    const open = vi.spyOn(window, 'open').mockReturnValue(null)

    try {
      await getButtonByText(wrapper, 'keys.importToCcSwitch').trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(true)
      expect(open).not.toHaveBeenCalled()
      const dialogText = wrapper.get('[role="dialog"]').text()
      expect(dialogText).toContain('keys.ccsClientSelect.claudeCode')
      expect(dialogText).toContain('keys.ccsClientSelect.codexHttp')
      expect(dialogText).toContain('keys.ccsClientSelect.geminiCli')
      expect(dialogText).not.toContain('keys.ccsClientSelect.codexWebSocket')

      await getButtonByText(wrapper, `keys.ccsClientSelect.${choice}`).trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
      expect(open).toHaveBeenCalledTimes(1)
      const params = new URL(open.mock.calls[0][0] as string).searchParams
      expect(params.get('app')).toBe(app)

      if (app === 'claude' || app === 'gemini') {
        expect(params.get('endpoint')).toBe(window.location.origin)
        expect(params.has('config')).toBe(false)
      } else {
        const { config } = JSON.parse(atob(params.get('config') || '')) as { config: string }
        const [, provider] = config.split('[model_providers.sub2api]\n')
        expect(provider).toContain('\nsupports_websockets = false\n')
        expect(provider).toContain(`base_url = "${window.location.origin}"`)
      }
    } finally {
      open.mockRestore()
      wrapper.unmount()
    }
  })

  it.each([
    { initialStatus: 'quota_exhausted', status: 'active', formStatus: 'active' },
    { initialStatus: 'inactive', status: 'inactive', formStatus: 'inactive' },
    { initialStatus: 'active', status: 'active', formStatus: 'inactive' },
  ] as const)('syncs quota reset from $initialStatus to $status with form status $formStatus', async ({ initialStatus, status, formStatus }) => {
    const key: ApiKey = {
      ...createApiKey(), group_id: 1, quota: 10, quota_used: 10,
      status: initialStatus,
    }
    listKeys.mockResolvedValueOnce({ items: [key], total: 1, page: 1, page_size: 20, pages: 1 })
    updateKey.mockResolvedValue({ ...key, status, quota_used: 0 })
    const wrapper = await mountView()
    await getButtonByText(wrapper, 'common.edit').trigger('click')
    // 编辑模式与创建一致：额度/限速等区块在「更多设置」折叠区内，先展开
    await getButtonByText(wrapper, 'keys.moreSettings').trigger('click')
    await wrapper.get('[data-tour="key-form-name"]').setValue('Unsaved name')
    const statusSwitch = wrapper.get('button[role="switch"][aria-label="keys.statusLabel"]')
    if (statusSwitch.attributes('aria-checked') === 'true') await statusSwitch.trigger('click')
    await wrapper.get('button[title="keys.resetQuotaUsed"]').trigger('click')
    const confirmation = wrapper.findAllComponents({ name: 'ConfirmDialog' })
      .find((dialog) => dialog.props('title') === 'keys.resetQuotaTitle')!
    confirmation.vm.$emit('confirm')
    await flushPromises()

    expect(updateKey).toHaveBeenNthCalledWith(1, key.id, { reset_quota: true })
    expect(wrapper.findComponent({ name: 'KeyCardGrid' }).props('data')[0])
      .toMatchObject({ status, quota_used: 0 })
    expect(statusSwitch.attributes('aria-checked')).toBe(String(formStatus === 'active'))
    expect((wrapper.get('[data-tour="key-form-name"]').element as HTMLInputElement).value)
      .toBe('Unsaved name')

    await wrapper.get('#key-form').trigger('submit')
    await flushPromises()
    expect(updateKey).toHaveBeenNthCalledWith(2, key.id, expect.objectContaining({ name: 'Unsaved name', status: formStatus }))
    wrapper.unmount()
  })

  it.each(['active', 'inactive'] as const)('saves the edited status switch from %s', async (status) => {
    const nextStatus = status === 'active' ? 'inactive' : 'active'
    const key = { ...createApiKey(), group_id: 1, status }
    listKeys.mockResolvedValueOnce({ items: [key], total: 1, page: 1, page_size: 20, pages: 1 })
    updateKey.mockResolvedValue({ ...key, status: nextStatus })
    const wrapper = await mountView()
    await getButtonByText(wrapper, 'common.edit').trigger('click')
    const statusSwitch = wrapper.get('button[role="switch"][aria-label="keys.statusLabel"]')
    expect(statusSwitch.attributes('aria-checked')).toBe(String(status === 'active'))
    await statusSwitch.trigger('click')
    expect(statusSwitch.attributes('aria-checked')).toBe(String(nextStatus === 'active'))
    expect(updateKey).not.toHaveBeenCalled()
    await wrapper.get('#key-form').trigger('submit')
    await flushPromises()
    expect(updateKey).toHaveBeenCalledWith(key.id, expect.objectContaining({ status: nextStatus }))
    wrapper.unmount()
  })

  it('uses the default API key columns with low-frequency columns hidden', async () => {
    const wrapper = await mountView()

    expect(visibleColumnKeys(wrapper)).toEqual([
      'name',
      'key',
      'group',
      'current_concurrency',
      'usage',
      'expires_at',
      'status',
      'created_at',
      'actions',
    ])
    expect(visibleColumnKeys(wrapper)).not.toContain('rate_limit')
    expect(visibleColumnKeys(wrapper)).not.toContain('last_used_at')
    expect(visibleColumnKeys(wrapper)).not.toContain('last_used_ip')
    expect(visibleColumnKeys(wrapper)).not.toContain('id')
  })

  it('opens bulk editing with only selected visible keys', async () => {
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'KeyCardGrid' })
    await wrapper.get('.keys-bulk-toggle').trigger('click')
    table.vm.$emit('update:selectedKeys', [1, 99])
    await nextTick()
    await wrapper.get('[data-test="bulk-edit-keys"]').trigger('click')
    const modal = wrapper.findComponent({ name: 'BulkEditKeysModal' })
    expect(modal.props('show')).toBe(true)
    expect(modal.props('selectedKeys').map((key: ApiKey) => key.id)).toEqual([1])
    wrapper.unmount()
  })

  it('clears selection on filter changes', async () => {
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'KeyCardGrid' })
    await wrapper.get('.keys-bulk-toggle').trigger('click')
    table.vm.$emit('update:selectedKeys', [1])
    await nextTick()
    wrapper.findComponent({ name: 'SearchInput' }).vm.$emit('search')
    await flushPromises()
    expect(table.props('selectedKeys')).toEqual([])
    expect(wrapper.find('[data-test="bulk-edit-keys"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('removes successful keys from the selection and refreshes the table', async () => {
    listKeys.mockResolvedValue({
      items: [createApiKey(), { ...createApiKey(), id: 2, name: 'Second' }],
      total: 2, pages: 1
    })
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'KeyCardGrid' })
    await wrapper.get('.keys-bulk-toggle').trigger('click')
    table.vm.$emit('update:selectedKeys', [1, 2])
    await nextTick()
    await wrapper.get('[data-test="bulk-edit-keys"]').trigger('click')
    wrapper.findComponent({ name: 'BulkEditKeysModal' }).vm.$emit('updated', [1])
    await flushPromises()
    expect(listKeys).toHaveBeenCalledTimes(2)
    expect(table.props('selectedKeys')).toEqual([2])
    wrapper.unmount()
  })

  it('drops keys that are no longer visible after a refresh', async () => {
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'KeyCardGrid' })
    await wrapper.get('.keys-bulk-toggle').trigger('click')
    table.vm.$emit('update:selectedKeys', [1])
    await nextTick()
    listKeys.mockResolvedValue({ items: [], total: 0, pages: 0 })
    await wrapper.get('button[title="Refresh"]').trigger('click')
    await flushPromises()
    expect(table.props('selectedKeys')).toEqual([])
    wrapper.unmount()
  })

  it('shows a hidden column when toggled and persists the preference', async () => {
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await getButtonByText(wrapper, 'Rate Limit').trigger('click')
    await nextTick()

    expect(visibleColumnKeys(wrapper)).toContain('rate_limit')
    expect(localStorage.getItem('api-key-hidden-columns')).toBe(
      JSON.stringify(['id', 'last_used_at', 'last_used_ip'])
    )
    expect(localStorage.getItem('api-key-column-settings-version')).toBe('3')
  })

  it('shows the API key ID column when toggled', async () => {
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await getButtonByText(wrapper, 'ID').trigger('click')
    await nextTick()

    expect(visibleColumnKeys(wrapper)).toContain('id')
    expect(wrapper.get('[data-test="key-id"]').text()).toBe('#1')
    expect(visibleColumnMeta(wrapper).find((column) => column.key === 'id')?.sortable).toBe(false)
  })

  it('shows the last used IP column when toggled', async () => {
    listKeys.mockResolvedValueOnce({
      items: [{ ...createApiKey(), last_used_ip: '203.0.113.10' }],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await getButtonByText(wrapper, 'Last Used IP').trigger('click')
    await nextTick()

    expect(visibleColumnKeys(wrapper)).toContain('last_used_ip')
    expect(wrapper.get('[data-test="last-used-ip"]').text()).toBe('203.0.113.10')
  })

  it('restores column preferences from localStorage on mount', async () => {
    localStorage.setItem('api-key-hidden-columns', JSON.stringify(['group', 'created_at']))
    localStorage.setItem('api-key-column-settings-version', '1')

    const wrapper = await mountView()

    expect(visibleColumnKeys(wrapper)).toEqual([
      'name',
      'key',
      'current_concurrency',
      'usage',
      'rate_limit',
      'expires_at',
      'status',
      'last_used_at',
      'actions',
    ])
    expect(localStorage.getItem('api-key-hidden-columns')).toBe(
      JSON.stringify(['group', 'created_at', 'last_used_ip', 'id'])
    )
    expect(localStorage.getItem('api-key-column-settings-version')).toBe('3')
  })

  it('does not include always-visible columns in the toggleable menu', async () => {
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await nextTick()

    const columnMenuText = wrapper.get('.studio-column-menu').text()
    expect(columnMenuText).toContain('API Key')
    expect(columnMenuText).toContain('ID')
    expect(columnMenuText).toContain('Current Concurrency')
    expect(columnMenuText).toContain('Rate Limit')
    expect(columnMenuText).toContain('Last Used IP')
    expect(columnMenuText).not.toContain('Name')
    expect(columnMenuText).not.toContain('Actions')
  })

  it('starts secondary loads once, after the cards render, and aborts on unmount', async () => {
    let complete!: (value: unknown) => void
    listKeys.mockReturnValueOnce(new Promise(resolve => { complete = resolve }))
    vi.mocked(inflationMonitorAPI.summaries).mockClear()
    const wrapper = await mountView()
    const loads = [getPublicSettings, getAvailableGroups, getGroupRecommendations, getUserGroupRates,
      getGroupCategories, getUsageTierProgress, inflationMonitorAPI.summaries]
    for (const load of [...loads, getDashboardApiKeysUsage]) expect(load).not.toHaveBeenCalled()
    const seen: string[] = []
    getPublicSettings.mockImplementationOnce(async () => {
      seen.push(wrapper.get('.key-card-title').text())
      return {}
    })
    complete({ items: [createApiKey()], total: 1, pages: 1 })
    await flushPromises()
    expect(seen).toEqual(['test-key'])
    expect(getDashboardApiKeysUsage).toHaveBeenCalledOnce()
    await wrapper.get('button[title="Refresh"]').trigger('click')
    await flushPromises()
    for (const load of loads) expect(load).toHaveBeenCalledOnce()
    expect(getDashboardApiKeysUsage).toHaveBeenCalledTimes(2)
    const request = getPublicSettings.mock.calls[0][0]
    expect(request.adapter).toBeTypeOf('function')
    wrapper.unmount()
    expect(request.signal.aborted).toBe(true)
  })

  it('shows select-all beside bulk mode and clears selection when leaving', async () => {
    listKeys.mockResolvedValue({ items: [createApiKey(), { ...createApiKey(), id: 2 }], total: 2, pages: 1 })
    const wrapper = await mountView()
    const table = wrapper.getComponent({ name: 'KeyCardGrid' })
    const toggle = wrapper.get('.keys-bulk-toggle')
    expect(toggle.attributes('aria-pressed')).toBe('false')
    expect(wrapper.find('.keys-select-all').exists()).toBe(false)
    await toggle.trigger('click')
    expect(toggle.attributes('aria-pressed')).toBe('true')
    const all = wrapper.get('.keys-summary-actions .keys-select-all input')
    table.vm.$emit('update:selectedKeys', [1])
    await nextTick()
    expect((all.element as HTMLInputElement).indeterminate).toBe(true)
    await all.setValue(true)
    expect(table.props('selectedKeys')).toEqual([1, 2])
    await all.setValue(false)
    expect(table.props('selectedKeys')).toEqual([])
    await all.setValue(true)
    await toggle.trigger('click')
    expect(table.props('selectedKeys')).toEqual([])
    expect(wrapper.find('.keys-select-all').exists()).toBe(false)
    wrapper.unmount()
  })

  it('copies the original from the masked text and only shows expiry for dated keys', async () => {
    const key = 'sk-demo-private-value-4321'
    listKeys.mockResolvedValue({ items: [
      { ...createApiKey(), key, name: '' },
      { ...createApiKey(), id: 2, expires_at: '2026-01-01T00:00:00Z', status: 'expired' }
    ], total: 2, pages: 1 })
    copyToClipboard.mockResolvedValue(true)
    const wrapper = await mountView()
    expect(wrapper.html()).not.toContain(key)
    expect(wrapper.get('.key-copy code').text()).toBe('sk-dem...4321')
    await wrapper.get('.key-copy code').trigger('click')
    expect(copyToClipboard).toHaveBeenCalledWith(key, 'keys.copied')
    expect(wrapper.find('.key-copied').exists()).toBe(true)
    expect(wrapper.findAll('.key-expiry')).toHaveLength(1)
    expect(wrapper.get('.key-expiry').attributes('title')).toContain('Expires')
    expect(wrapper.get('.key-status[data-status="expired"]').attributes('title')).toBe('Expired')
    expect(wrapper.get('.key-concurrency').attributes('title')).toBe('Current Concurrency')
    wrapper.unmount()
  })

  it('renders the current concurrency value', async () => {
    const wrapper = await mountView()

    expect(wrapper.get('[data-test="current-concurrency"]').text()).toBe('3')
  })

  it('uses plain card fields without sorting controls', async () => {
    const wrapper = await mountView()
    expect(visibleColumnMeta(wrapper).every(column => !column.sortable)).toBe(true)
    expect(listKeys).toHaveBeenLastCalledWith(1, 20, { sort_by: 'created_at', sort_order: 'desc' }, expect.anything())
  })

  it('loads recommendation and endpoint placeholders independently of the key list', async () => {
    let finishSettings!: (value: unknown) => void
    let finishRates!: (value: unknown) => void
    getPublicSettings.mockReturnValueOnce(new Promise(resolve => { finishSettings = resolve }))
    getAvailableGroups.mockResolvedValue([{ id: 1, name: 'Example', platform: 'openai', rate_multiplier: 1 }])
    getGroupRecommendations.mockResolvedValue([{ group_id: 1, reason: 'Recommended', rating: 5 }])
    getUserGroupRates.mockReturnValueOnce(new Promise(resolve => { finishRates = resolve }))
    const wrapper = await mountView()
    const recommendations = '[data-test="recommendations-skeleton"]'
    const endpoints = '[data-test="endpoints-skeleton"]'
    expect(wrapper.find(recommendations).exists()).toBe(true)
    expect(wrapper.find(endpoints).exists()).toBe(true)
    expect(wrapper.find('button.recommended-group-mini-card').exists()).toBe(false)
    finishSettings({ api_base_url: 'https://api.example.com' })
    await flushPromises()
    expect(wrapper.find(endpoints).exists()).toBe(false)
    expect(wrapper.find('[data-test="endpoint-popover"]').exists()).toBe(true)
    expect(wrapper.find(recommendations).exists()).toBe(true)
    finishRates({ 1: 0.25 })
    await flushPromises()
    expect(wrapper.find(recommendations).exists()).toBe(false)
    const card = wrapper.get('button.recommended-group-mini-card')
    expect(card.text()).toContain('0.25x')
    expect(card.get('.justify-self-end').text()).toBe('5⭐')
    wrapper.unmount()
  })

  it('clears both placeholders when no recommendations or addresses are available', async () => {
    const wrapper = await mountView()
    expect(wrapper.find('.keys-recommendations').exists()).toBe(false)
    expect(wrapper.find('.keys-endpoint-skeleton').exists()).toBe(false)
    expect(wrapper.find('[data-test="endpoint-popover"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('shows the endpoint background only after scrolling past its anchor', async () => {
    getPublicSettings.mockResolvedValue({ api_base_url: 'https://api.example.com' })
    const wrapper = await mountView()
    const row = wrapper.get('[data-test="keys-filter-row"]')
    expect(row.classes()).not.toContain('is-stuck')
    for (const bottom of [-1, 0, 1200]) {
      endpointCallback([{ boundingClientRect: { bottom } } as IntersectionObserverEntry], {} as IntersectionObserver)
      await nextTick()
      expect(row.classes().includes('is-stuck')).toBe(bottom < 0)
    }
    wrapper.unmount()
  })

  it('places controls in the header and the total opposite the endpoints', async () => {
    getPublicSettings.mockResolvedValue({
      api_base_url: 'https://api.example.com/v1',
      custom_endpoints: [],
    })
    const wrapper = await mountView()

    const row = wrapper.get('[data-test="keys-filter-row"]')
    expect(row.findComponent({ name: 'SearchInput' }).exists()).toBe(false)
    expect(row.get('[data-test="endpoint-popover"]').exists()).toBe(true)
    expect(row.get('[data-test="keys-total"]').text()).toBe('1 keys')
    const header = wrapper.get('header')
    expect(header.findComponent({ name: 'SearchInput' }).exists()).toBe(true)
    expect(header.findAllComponents({ name: 'Select' })).toHaveLength(2)
    expect(header.get('button[title="Refresh"]').exists()).toBe(true)
    expect(header.get('button[title="Column Settings"]').exists()).toBe(true)
    expect(header.find('[data-tour="keys-create-btn"]').exists()).toBe(false)
    const actions = row.get('.keys-summary-actions')
    expect(actions.element.children[0]).toBe(row.get('[data-test="keys-total"]').element)
    const group = actions.get('.keys-action-group')
    expect(group.element.children[0]).toBe(row.get('[data-tour="keys-create-btn"]').element)
    expect(group.element.children[1]).toBe(group.get('.keys-action-divider').element)
    expect(group.element.children[2]).toBe(group.get('.keys-bulk-toggle').element)
  })

  describe('infinite scrolling', () => {
    it('appends pages once, deduplicates keys and retains selected cards', async () => {
      listKeys.mockResolvedValueOnce({ items: [createApiKey()], total: 3, pages: 2 })
      let resolvePage!: (value: unknown) => void
      listKeys.mockReturnValueOnce(new Promise(resolve => { resolvePage = resolve }))
      const wrapper = await mountView()
      const cards = wrapper.findComponent({ name: 'KeyCardGrid' })
      await wrapper.get('.keys-bulk-toggle').trigger('click')
      cards.vm.$emit('update:selectedKeys', [1])
      await reachEnd()
      await reachEnd()
      expect(listKeys).toHaveBeenCalledTimes(2)
      expect(listKeys.mock.calls[1]?.slice(0, 2)).toEqual([2, 20])
      resolvePage({ items: [createApiKey(), { ...createApiKey(), id: 2 }], total: 3, pages: 2 })
      await flushPromises()
      expect(cards.props('data').map((key: ApiKey) => key.id)).toEqual([1, 2])
      expect(cards.props('selectedKeys')).toEqual([1])
      await reachEnd()
      expect(listKeys).toHaveBeenCalledTimes(2)
      wrapper.unmount()
    })

    it('rejects a stale page after filters change and cancels it on unmount', async () => {
      listKeys.mockResolvedValueOnce({ items: [createApiKey()], total: 2, pages: 2 })
      const wrapper = await mountView()
      let resolvePage!: (value: unknown) => void
      listKeys.mockReturnValueOnce(new Promise(resolve => { resolvePage = resolve }))
      await reachEnd()
      const pageSignal = listKeys.mock.calls[1]?.[3].signal
      listKeys.mockResolvedValueOnce({ items: [{ ...createApiKey(), id: 9 }], total: 1, pages: 1 })
      wrapper.findComponent({ name: 'SearchInput' }).vm.$emit('update:modelValue', 'new')
      wrapper.findComponent({ name: 'SearchInput' }).vm.$emit('search')
      await flushPromises()
      expect(pageSignal.aborted).toBe(true)
      resolvePage({ items: [{ ...createApiKey(), id: 2 }], total: 2, pages: 2 })
      await flushPromises()
      expect(wrapper.findComponent({ name: 'KeyCardGrid' }).props('data').map((key: ApiKey) => key.id)).toEqual([9])
      const latestSignal = listKeys.mock.calls[2]?.[3].signal
      wrapper.unmount()
      expect(latestSignal.aborted).toBe(true)
    })

    it('retains loaded cards after a page fails and retries the same page', async () => {
      listKeys.mockResolvedValueOnce({ items: [createApiKey()], total: 2, pages: 2 })
      const wrapper = await mountView()
      listKeys.mockRejectedValueOnce(new Error('offline'))
      await reachEnd()
      expect(wrapper.findComponent({ name: 'KeyCardGrid' }).props('data')).toHaveLength(1)
      listKeys.mockResolvedValueOnce({ items: [{ ...createApiKey(), id: 2 }], total: 2, pages: 2 })
      await wrapper.get('[data-test="keys-retry-more"]').trigger('click')
      await flushPromises()
      expect(listKeys.mock.calls[2]?.[0]).toBe(2)
      expect(wrapper.findComponent({ name: 'KeyCardGrid' }).props('data')).toHaveLength(2)
      wrapper.unmount()
    })

    it('merges slow usage responses from multiple pages without cancelling earlier usage', async () => {
      listKeys.mockResolvedValueOnce({ items: [createApiKey()], total: 2, pages: 2 })
      let resolveFirst!: (value: unknown) => void
      getDashboardApiKeysUsage.mockReturnValueOnce(new Promise(resolve => { resolveFirst = resolve }))
      const wrapper = await mountView()
      const usageSignal = getDashboardApiKeysUsage.mock.calls[0]?.[1].signal
      listKeys.mockResolvedValueOnce({ items: [{ ...createApiKey(), id: 2 }], total: 2, pages: 2 })
      getDashboardApiKeysUsage.mockResolvedValueOnce({ stats: { 2: { today_actual_cost: 2, total_actual_cost: 4 } } })
      await reachEnd()
      expect(usageSignal.aborted).toBe(false)
      resolveFirst({ stats: { 1: { today_actual_cost: 1, total_actual_cost: 3 } } })
      await flushPromises()
      const usage = wrapper.findAll('[data-test="usage"]')
      expect(usage[0]?.text()).toContain('$3.0000')
      expect(usage[1]?.text()).toContain('$4.0000')
      wrapper.unmount()
    })
  })

  describe('create group selection', () => {
    const platforms = ['anthropic', 'openai', 'kimi', 'zhipu', 'deepseek', 'minimax', 'gemini', 'grok', 'antigravity', 'composite', 'opencode_go', 'typesafe']
    const availableGroups = platforms.map((platform, index) => ({
      id: index + 1,
      name: `Shared group ${index + 1}`,
      platform,
      rate_multiplier: 1,
      subscription_type: 'standard',
    }))
    const groupRows = (wrapper: VueWrapper) => wrapper.findAll('[data-group-id]')
    const optionIds = (wrapper: VueWrapper) => groupRows(wrapper).map((row) => Number(row.attributes('data-group-id')))
    const selectedGroupIds = (wrapper: VueWrapper) =>
      groupRows(wrapper)
        .filter((row) => row.classes().includes('group-row-selected'))
        .map((row) => Number(row.attributes('data-group-id')))
    const openCreate = async () => {
      const wrapper = await mountView()
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      return wrapper
    }

    beforeEach(() => {
      localStorage.setItem('api-key-group-picker-mode', 'native')
      getAvailableGroups.mockResolvedValue(availableGroups)
    })

    const aggregateField = (wrapper: VueWrapper, id: string) => wrapper.findAllComponents({ name: 'Select' })
      .find(select => select.attributes('id') === 'aggregate-' + id)!

    it('keeps one group and default model per client protocol and drops removed groups', async () => {
      getAvailableGroups.mockResolvedValue([
        availableGroups[0], availableGroups[1], { ...availableGroups[2], platform: 'openai' },
      ])
      const models = [['claude-a', 'claude-b'], ['gpt-a', 'gpt-b'], ['gpt-c']]
      getGroupModels.mockImplementation(async (id: number) => ({ models: models[id - 1] }))
      const wrapper = await openCreate()
      await wrapper.get('[data-group-id="1"]').trigger('click')
      await wrapper.findAll('.key-creation-mode input')[1].setValue(true)
      expect(wrapper.get('.key-creation-mode').text()).toContain('keys.aggregateTesting')
      expect(wrapper.get('.aggregate-members h3').text()).toContain('keys.aggregateTesting')
      const toggle = wrapper.get('#aggregate-protocol-switch')
      expect(toggle.attributes('role')).toBe('switch')
      expect(toggle.attributes('aria-checked')).toBe('false')
      const members = wrapper.findAll('.aggregate-group-option input')
      const field = (id: string) => aggregateField(wrapper, id)
      await members[1].setValue(true)
      expect(getGroupModels).not.toHaveBeenCalled()
      await toggle.trigger('click')
      await flushPromises()
      expect(toggle.attributes('aria-checked')).toBe('true')
      expect(getGroupModels).toHaveBeenCalledWith(2)
      expect(field('default-group').props('modelValue')).toBe(2)
      expect(field('chat_completions').props('modelValue')).toBe(2)
      expect(field('chat_completions-model').props('modelValue')).toBeNull()
      expect(wrapper.findAll('.aggregate-protocol-row code').map(path => path.text()))
        .toEqual(['/v1/chat/completions', '/v1/responses'])
      expect(field('responses').props('modelValue')).toBe(2)
      field('responses-model').vm.$emit('update:modelValue', 'gpt-a')
      field('chat_completions-model').vm.$emit('update:modelValue', 'gpt-b')
      await members[0].setValue(true)
      await members[2].setValue(true)
      await flushPromises()
      expect(field('anthropic').props('options')).toMatchObject([{ value: 1 }])
      expect(field('chat_completions').props('options')).toMatchObject([{ value: 2 }, { value: 3 }])
      expect(field('google')).toBeUndefined()
      field('anthropic-model').vm.$emit('update:modelValue', 'claude-a')
      await toggle.trigger('click')
      expect(wrapper.find('#aggregate-protocol-fields').exists()).toBe(false)
      await toggle.trigger('click')
      expect(getGroupModels).toHaveBeenCalledTimes(3)
      expect(field('chat_completions-model').props('modelValue')).toBe('gpt-b')
      expect(field('responses-model').props('modelValue')).toBe('gpt-a')
      field('chat_completions').vm.$emit('update:modelValue', 3)
      await nextTick()
      expect(field('chat_completions-model').props('options')).toMatchObject([{ value: 'gpt-c' }])
      expect(field('chat_completions-model').props('modelValue')).toBe('gpt-c')
      expect(field('responses').props('modelValue')).toBe(2)
      expect(field('responses-model').props('modelValue')).toBe('gpt-a')
      expect(field('anthropic-model').props('modelValue')).toBe('claude-a')
      await members[2].setValue(false)
      expect(field('chat_completions').props('modelValue')).toBe(2)
      expect(field('chat_completions-model').props('modelValue')).toBeNull()
      await members[1].setValue(false)
      expect(field('chat_completions')).toBeUndefined()
      expect(field('responses')).toBeUndefined()
      expect(field('default-group').props('modelValue')).toBe(1)
      await members[0].setValue(false)
      expect(wrapper.findAll('.aggregate-protocol-row')).toHaveLength(0)
      await wrapper.get('#key-form').trigger('submit')
      expect(keysAPI.create).not.toHaveBeenCalled()
      wrapper.unmount()
    })

    it('splits mixed allowlists by vendor and honors explicit protocol restrictions', async () => {
      getAvailableGroups.mockResolvedValue([
        { ...availableGroups[0], platform: 'composite' },
        { ...availableGroups[1], required_protocol: 'openai' },
      ])
      getGroupModels.mockResolvedValueOnce({ models: ['claude-a', 'models/gemini-pro', 'gpt-*', 'unknown'] })
        .mockResolvedValueOnce({ models: ['claude-compat'] })
      const wrapper = await openCreate()
      await wrapper.findAll('.key-creation-mode input')[1].setValue(true)
      await wrapper.get('#aggregate-protocol-switch').trigger('click')
      expect(wrapper.findAll('.aggregate-protocol-row')).toHaveLength(0)
      const members = wrapper.findAll('.aggregate-group-option input')
      await members[0].setValue(true)
      await flushPromises()
      expect(aggregateField(wrapper, 'anthropic-model').props('options')).toMatchObject([{ value: 'claude-a' }])
      expect(aggregateField(wrapper, 'google-model').props('options')).toMatchObject([{ value: 'models/gemini-pro' }])
      expect(aggregateField(wrapper, 'chat_completions')).toBeUndefined()
      expect(aggregateField(wrapper, 'responses')).toBeUndefined()
      await members[1].setValue(true)
      await flushPromises()
      expect(aggregateField(wrapper, 'chat_completions-model').props('modelValue')).toBe('claude-compat')
      expect(aggregateField(wrapper, 'responses-model').props('modelValue')).toBe('claude-compat')
      expect(aggregateField(wrapper, 'anthropic').props('options')).toMatchObject([{ value: 1 }])
      wrapper.unmount()
    })

    it('ignores late model lists for deselected groups and can retry a failed list', async () => {
      getAvailableGroups.mockResolvedValue(availableGroups.slice(0, 2))
      let resolveModels!: (list: { models: string[] }) => void
      getGroupModels.mockReturnValueOnce(new Promise<{ models: string[] }>(resolve => { resolveModels = resolve }))
        .mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({ models: ['gpt-a'] })
      const wrapper = await openCreate()
      await wrapper.findAll('.key-creation-mode input')[1].setValue(true)
      await wrapper.get('#aggregate-protocol-switch').trigger('click')
      const members = wrapper.findAll('.aggregate-group-option input')
      await members[0].setValue(true)
      await members[0].setValue(false)
      await members[1].setValue(true)
      resolveModels({ models: ['claude-a'] })
      await flushPromises()
      expect(wrapper.findAll('.aggregate-protocol-row')).toHaveLength(0)
      await wrapper.get('#aggregate-protocol-fields button').trigger('click')
      await flushPromises()
      expect(aggregateField(wrapper, 'chat_completions-model').props('modelValue')).toBe('gpt-a')
      expect(aggregateField(wrapper, 'anthropic')).toBeUndefined()
      wrapper.unmount()
    })

    it('marks new groups and their category in the create key dialog', async () => {
      getAvailableGroups.mockResolvedValue([
        { ...availableGroups[0], created_at: new Date(Date.now() - 3600000).toISOString() },
        { ...availableGroups[1], created_at: new Date(Date.now() - 72 * 3600000).toISOString() },
        availableGroups[2],
      ])
      getGroupCategories.mockResolvedValue({
        categories: [{ id: 'older', name: 'Older', sort_order: 1 }, { id: 'recent', name: 'Recent', sort_order: 2 }],
        assignments: { '1': 'recent', '2': 'recent', '3': 'older' },
      })
      const wrapper = await openCreate()
      try {
        const tabs = wrapper.findAll('.group-layout-tab')
        expect(tabs[0].text()).toContain('Recent')
        expect(tabs[0].find('.new-group-badge').exists()).toBe(true)
        expect(tabs[1].find('.new-group-badge').exists()).toBe(false)
        expect(wrapper.find('[data-group-id="1"] .new-group-badge').exists()).toBe(true)
        expect(wrapper.find('[data-group-id="2"] .new-group-badge').exists()).toBe(false)
        await tabs[1].trigger('click')
        expect(wrapper.find('.group-row .new-group-badge').exists()).toBe(false)
      } finally {
        wrapper.unmount()
      }
    })

    it('removes the provider selector and exposes every available group', async () => {
      const wrapper = await openCreate()
      expect(wrapper.find('[data-tour="key-form-provider"]').exists()).toBe(false)
      expect(wrapper.findAll('input[name="key-provider"]')).toHaveLength(0)
      expect([...optionIds(wrapper)].sort((a, b) => a - b)).toEqual([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12])
      expect(wrapper.findAllComponents({ name: 'Select' })[0].props('options')).toHaveLength(14)
    })

    it('keeps the selected group, search and settings when switching panels', async () => {
      const wrapper = await openCreate()
      const fields = wrapper.get('.key-form-fields')
      await fields.get('#key-form-name').setValue('My key')
      const search = fields.get('input[type="search"]')
      await search.setValue(availableGroups[0].name)
      await wrapper.get('[data-group-id="1"]').trigger('click')
      const toggle = wrapper.get('.key-form-actions .more-settings-toggle')
      expect(toggle.attributes('aria-expanded')).toBe('false')
      await toggle.trigger('click')
      expect(toggle.attributes('aria-expanded')).toBe('true')
      await wrapper.get('#key-more-settings [role="switch"]').trigger('click')
      await wrapper.get('#key-more-settings').trigger('keydown', { key: 'Escape' })
      expect(wrapper.find('#key-more-settings').exists()).toBe(false)
      expect(selectedGroupIds(wrapper)).toEqual([1])
      expect((search.element as HTMLInputElement).value).toBe(availableGroups[0].name)
      await toggle.trigger('click')
      expect(wrapper.get('#key-more-settings [role="switch"]').attributes('aria-checked')).toBe('true')
      wrapper.unmount()
    })

    it('explains the allowlist requirement when saving without protocol routing', async () => {
      getAvailableGroups.mockResolvedValue(availableGroups.slice(0, 2))
      vi.mocked(keysAPI.create).mockRejectedValueOnce({ reason: 'AGGREGATE_NO_MODELS' })
      const wrapper = await openCreate()
      await wrapper.get('[data-tour="key-form-name"]').setValue('Dual')
      await wrapper.findAll('.key-creation-mode input')[1].setValue(true)
      await wrapper.get('.aggregate-group-option input').setValue(true)
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(showError).toHaveBeenCalledWith('keys.aggregateAllowlistRequired')
      wrapper.unmount()
    })

    it('creates an aggregate key with independent routes and restores them when editing', async () => {
      const aggregate = {
        group_ids: [1, 2],
        strategy: 'rate' as const,
        protocols: {
          chat_completions: { group_id: 2, default_model: 'gpt-b' },
          responses: { group_id: 1, default_model: 'alias' }
        }
      }
      const key = { ...createApiKey(), name: 'Dual', group_id: 1, aggregate }
      getAvailableGroups.mockResolvedValue(availableGroups.slice(0, 2))
      getGroupModels.mockImplementation(async (id: number) => id === 1
        ? { models: ['alias'], providers: { alias: 'openai' } }
        : { models: ['gpt-a', 'gpt-b'], providers: { 'gpt-a': 'openai', 'gpt-b': 'openai' } })
      vi.mocked(keysAPI.create).mockResolvedValue(key)
      const wrapper = await openCreate()
      await wrapper.get('[data-tour="key-form-name"]').setValue('Dual')
      await wrapper.findAll('.key-creation-mode input')[1].setValue(true)
      const members = wrapper.findAll('.aggregate-group-option input')
      await members[0].setValue(true)
      await members[1].setValue(true)
      aggregateField(wrapper, 'strategy').vm.$emit('update:modelValue', 'rate')
      await wrapper.get('#aggregate-protocol-switch').trigger('click')
      await flushPromises()
      aggregateField(wrapper, 'chat_completions').vm.$emit('update:modelValue', 2)
      await nextTick()
      await wrapper.get('#key-form').trigger('submit')
      expect(keysAPI.create).not.toHaveBeenCalled()
      aggregateField(wrapper, 'chat_completions-model').vm.$emit('update:modelValue', 'gpt-b')
      await nextTick()
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(vi.mocked(keysAPI.create).mock.calls[0][8]).toEqual(aggregate)
      wrapper.unmount()

      listKeys.mockResolvedValueOnce({ items: [key], total: 1, page: 1, page_size: 20, pages: 1 })
      updateKey.mockResolvedValue(key)
      const editor = await mountView()
      await getButtonByText(editor, 'common.edit').trigger('click')
      await flushPromises()
      expect(aggregateField(editor, 'chat_completions-model').props('modelValue')).toBe('gpt-b')
      expect(aggregateField(editor, 'responses-model').props('modelValue')).toBe('alias')
      await editor.get('#key-form').trigger('submit')
      expect(updateKey).toHaveBeenCalledWith(key.id, expect.objectContaining({ group_id: 1, aggregate }))
      editor.unmount()
    })

    it('submits the selected group without a provider step', async () => {
      const wrapper = await openCreate()
      await wrapper.get('[data-tour="key-form-name"]').setValue('My key')
      await wrapper.get('#key-form').trigger('submit')
      expect(keysAPI.create).not.toHaveBeenCalled()
      expect(showError).toHaveBeenCalledWith('keys.groupRequired')

      await wrapper.get('[data-group-id="2"]').trigger('click')
      vi.mocked(keysAPI.create).mockResolvedValue({ ...createApiKey(), group_id: 2 })
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(keysAPI.create).toHaveBeenCalledOnce()
      expect(vi.mocked(keysAPI.create).mock.calls[0].slice(0, 2)).toEqual(['My key', 2])
    })

    it('shows configured protocol and client tags on each group card', async () => {
      getAvailableGroups.mockResolvedValue([
        { ...availableGroups[0], required_protocol: 'anthropic', blocked_user_agents: ' Claude, , cursor, CLAUDE ' },
        { ...availableGroups[1], required_protocol: 'openai', blocked_user_agents: '' },
        { ...availableGroups[6], required_protocol: 'google' },
        { ...availableGroups[2], blocked_user_agents: 'codex' },
        { ...availableGroups[3], required_protocol: '', blocked_user_agents: ' , ' },
      ])
      const wrapper = await openCreate()
      const tags = wrapper.get('[data-group-id="1"] [data-test="group-policy-tags"]')
      expect(tags.text()).toContain('仅限Anthropic协议')
      expect(tags.text()).toContain('排除客户端：claude')
      expect(tags.text()).toContain('排除客户端：cursor')
      expect(tags.findAll('span')).toHaveLength(3)
      expect(wrapper.get('[data-group-id="2"]').text()).toContain('仅限OpenAI协议')
      expect(wrapper.get('[data-group-id="7"]').text()).toContain('仅限Google协议')
      const clientOnly = wrapper.get('[data-group-id="3"] [data-test="group-policy-tags"]')
      expect(clientOnly.text()).toBe('排除客户端：codex')
      expect(wrapper.find('[data-group-id="4"] [data-test="group-policy-tags"]').exists()).toBe(false)
    })

    it('shows group inflation beside model pricing without selecting the group', async () => {
      vi.mocked(inflationMonitorAPI.summaries).mockResolvedValue([
        { group_id: 1, rate: 22, aggregation: 'median', yellow_threshold: 10, red_threshold: 20, measured_at: null },
        { group_id: 2, rate: null, aggregation: 'mean', yellow_threshold: 10, red_threshold: 30, measured_at: null },
        { group_id: 3, rate: 0, aggregation: 'mean', yellow_threshold: 10, red_threshold: 30, measured_at: null },
      ])
      const wrapper = await openCreate()
      const card = wrapper.get('[data-group-id="1"]')
      const badge = card.get('.group-row-footer .group-inflation-tag')
      expect(badge.text()).toBe('inflationMonitor.degree inflationMonitor.severe')
      expect(badge.classes()).toContain('critical')
      expect(badge.element.nextElementSibling).toBe(card.get('.group-pricing-link').element)
      expect(badge.element.parentElement?.classList.contains('shrink-0')).toBe(true)
      expect(wrapper.get('[data-group-id="2"] .group-inflation-tag').text()).toContain('inflationMonitor.notMeasured')
      expect(wrapper.get('[data-group-id="3"] .group-inflation-tag').text()).toContain('inflationMonitor.none')
      expect(wrapper.find('[data-group-id="4"] .group-inflation-tag').exists()).toBe(false)
      await card.get('.group-pricing-link').trigger('click')
      expect(card.classes()).not.toContain('group-row-selected')
    })

    it('shows custom tags beside the cap with descriptions only on hover', async () => {
      getGroupCategories.mockResolvedValue({
        categories: [], assignments: {}, group_caps: { '1': 0.8 },
        group_tags: { '1': [{ name: '快速', description: '优先处理请求' }, { name: '稳定', description: '' }] },
      })
      const wrapper = await openCreate()
      const footer = wrapper.get('[data-group-id="1"] .group-row-footer')
      expect(footer.find('.group-cap-tag').exists()).toBe(true)
      const tags = footer.findAll('[data-test="group-custom-tag"]')
      expect(tags.map(tag => tag.text())).toEqual(['快速', '稳定'])
      expect(tags[0].attributes('title')).toBe('优先处理请求')
      expect(tags[1].attributes('title')).toBeUndefined()
      expect(footer.text()).not.toContain('优先处理请求')
      expect(wrapper.find('[data-group-id="2"] [data-test="group-custom-tag"]').exists()).toBe(false)
    })

    it('shows only the groups returned by the API', async () => {
      getAvailableGroups.mockResolvedValue([availableGroups[5]])
      const wrapper = await openCreate()
      expect(optionIds(wrapper)).toEqual([6])
    })

    it('shows no group options when no groups are available', async () => {
      getAvailableGroups.mockResolvedValue([])
      const wrapper = await openCreate()
      expect(optionIds(wrapper)).toEqual([])
    })

    it('updates group options when groups arrive after opening', async () => {
      let resolveGroups!: (value: typeof availableGroups) => void
      getAvailableGroups.mockReturnValue(new Promise((resolve) => { resolveGroups = resolve }))
      const wrapper = await openCreate()
      resolveGroups([availableGroups[1]])
      await flushPromises()
      expect(optionIds(wrapper)).toEqual([2])
    })

    it('resets the group when reopening create and preserves edit options', async () => {
      const wrapper = await openCreate()
      await wrapper.get('[data-group-id="5"]').trigger('click')
      expect(selectedGroupIds(wrapper)).toEqual([5])
      await wrapper.get('[data-test="close-dialog"]').trigger('click')
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      expect([...optionIds(wrapper)].sort((a, b) => a - b)).toEqual([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12])
      expect(selectedGroupIds(wrapper)).toEqual([])
      await wrapper.get('[data-test="close-dialog"]').trigger('click')
      await getButtonByText(wrapper, 'common.edit').trigger('click')
      expect(wrapper.find('[data-tour="key-form-provider"]').exists()).toBe(false)
      // 编辑模式也使用左右布局分组选择：12 行分组列表
      expect(groupRows(wrapper)).toHaveLength(12)
    })
  })

  describe('usage stats loading', () => {
    it('uses each key’s 30-day cost for today and the largest loaded cost for the 30-day bar', async () => {
      listKeys.mockResolvedValue({
        items: [{ ...createApiKey(), quota: 20, quota_used: 18 }, { ...createApiKey(), id: 2 }],
        total: 2, pages: 1,
      })
      getDashboardApiKeysUsage.mockResolvedValue({ stats: {
        1: { today_actual_cost: 3, total_actual_cost: 15 },
        2: { today_actual_cost: 4.5, total_actual_cost: 7.5 },
      } })
      const wrapper = await mountView()
      const cards = wrapper.findAll('[data-test="usage"]')
      const bars = cards[0].findAll('.key-usage-bar')
      expect(bars).toHaveLength(2)
      expect(bars[0].get('.key-usage-amount').text()).toBe('$3.0000')
      expect(bars[1].get('.key-usage-amount').text()).toBe('$15.0000')
      expect(bars[0].attributes('title')).toBe('Share of this key’s $15.0000')
      expect(bars[1].attributes('title')).toBe('Highest Last 30d $15.0000')
      expect(wrapper.findAll('.key-usage-fill').map(fill => (fill.element as HTMLElement).style.width))
        .toEqual(['20%', '100%', '60%', '50%'])
      expect(cards[0].get('.key-usage-quota').text()).toContain('$18.00 / $20.00')
      expect(cards[1].find('.key-usage-quota').exists()).toBe(false)
      wrapper.unmount()
    })

    it('keeps both amounts visible with empty tracks when all usage is zero', async () => {
      getDashboardApiKeysUsage.mockResolvedValue({ stats: { 1: { today_actual_cost: 0, total_actual_cost: 0 } } })
      const wrapper = await mountView()
      expect(wrapper.findAll('.key-usage-bar')).toHaveLength(2)
      expect(wrapper.findAll('.key-usage-amount').map(amount => amount.text())).toEqual(['$0.0000', '$0.0000'])
      expect(wrapper.find('.key-usage-fill').exists()).toBe(false)
      wrapper.unmount()
    })

    it('renders the key list without waiting for slow usage stats', async () => {
      let resolveUsage!: (value: { stats: Record<string, unknown> }) => void
      getDashboardApiKeysUsage.mockReturnValue(new Promise((resolve) => { resolveUsage = resolve }))
      const wrapper = await mountView()

      const table = wrapper.findComponent({ name: 'KeyCardGrid' })
      expect(table.props('loading')).toBe(false)
      expect(table.props('data')).toHaveLength(1)
      expect(wrapper.find('[data-test="usage-pending"]').exists()).toBe(true)

      resolveUsage({
        stats: { 1: { api_key_id: 1, today_actual_cost: 0.5, total_actual_cost: 12.25 } },
      })
      await flushPromises()
      expect(wrapper.find('[data-test="usage-pending"]').exists()).toBe(false)
      expect(wrapper.get('[data-test="usage"]').text()).toContain('$12.2500')
    })

    it('stops showing usage placeholders when the usage request fails', async () => {
      const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {})
      getDashboardApiKeysUsage.mockRejectedValue(new Error('timeout'))
      const wrapper = await mountView()

      expect(wrapper.find('[data-test="usage-pending"]').exists()).toBe(false)
      const usage = () => wrapper.get('[data-test="usage"]').text()
      expect(usage()).not.toContain('$')
      expect(usage()).toContain('—')

      getDashboardApiKeysUsage.mockResolvedValueOnce({
        stats: { 1: { api_key_id: 1, today_actual_cost: 0, total_actual_cost: 12 } },
      })
      await wrapper.get('button[title="Refresh"]').trigger('click')
      await flushPromises()
      expect(usage()).toContain('$0.0000')
      expect(usage()).toContain('$12.0000')

      await wrapper.get('button[title="Refresh"]').trigger('click')
      await flushPromises()
      expect(usage()).not.toContain('$')
      consoleError.mockRestore()
    })
  })
})
