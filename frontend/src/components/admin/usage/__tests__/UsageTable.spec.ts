const effectApiMocks = vi.hoisted(() => ({ fetchUsageItemMetadata: vi.fn() }))
vi.mock('@/api/usageEffects', () => effectApiMocks)

const ipGeoMocks = vi.hoisted(() => ({
  getEntry: vi.fn(() => ({ status: 'idle' as const })),
  fetchOne: vi.fn(),
  fetchBatch: vi.fn(),
}))

const appStoreMocks = vi.hoisted(() => ({
  showSuccess: vi.fn(),
  showError: vi.fn(),
}))

const accountApiMocks = vi.hoisted(() => ({
  getById: vi.fn(),
}))

const userApiMocks = vi.hoisted(() => ({
  getById: vi.fn(),
}))

vi.mock('@/utils/ipGeoLookup', () => ipGeoMocks)
vi.mock('@/stores/app', () => ({ useAppStore: () => appStoreMocks }))
vi.mock('@/api/admin/accounts', () => ({
  getById: (...args: unknown[]) => accountApiMocks.getById(...args),
}))
vi.mock('@/api/admin/users', () => ({
  getById: (...args: unknown[]) => userApiMocks.getById(...args),
}))

import { describe, expect, it, vi, beforeEach } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { nextTick } from 'vue'

import en from '@/i18n/locales/en/admin/resources'
import zh from '@/i18n/locales/zh/admin/resources'
import enDashboard from '@/i18n/locales/en/dashboard'
import zhDashboard from '@/i18n/locales/zh/dashboard'
import UsageTable from '../UsageTable.vue'

let locale: 'en' | 'zh' = 'en'
const localizedMessages: Record<'en' | 'zh', Record<string, string>> = {
  en: {
    'usage.billedVideoDuration': enDashboard.usage.billedVideoDuration,
    'usage.billedVideoDurationUnknown': enDashboard.usage.billedVideoDurationUnknown,
    'usage.billedVideoDurationHint': enDashboard.usage.billedVideoDurationHint,
    'admin.usage.longContext': en.usage.longContext,
    'admin.usage.longContextPricingTooltip': en.usage.longContextPricingTooltip,
  },
  zh: {
    'usage.billedVideoDuration': zhDashboard.usage.billedVideoDuration,
    'usage.billedVideoDurationUnknown': zhDashboard.usage.billedVideoDurationUnknown,
    'usage.billedVideoDurationHint': zhDashboard.usage.billedVideoDurationHint,
    'admin.usage.longContext': zh.usage.longContext,
    'admin.usage.longContextPricingTooltip': zh.usage.longContextPricingTooltip,
  },
}

const messages: Record<string, string> = {
  'usage.outputTps': 'Output TPS',
  'admin.usage.userDeletedBadge': 'Deleted',
  'usage.costDetails': 'Cost Breakdown',
  'usage.searchCost': 'Search cost (before rate)',
  'usage.cacheTtlOverriddenLabel': 'TTL Override',
  'usage.cacheTtlOverridden5m': 'Billed as 5m',
  'usage.cacheTtlOverridden1h': 'Billed as 1h',
  'admin.usage.inputCost': 'Input Cost',
  'admin.usage.outputCost': 'Output Cost',
  'admin.usage.cacheCreationCost': 'Cache Creation Cost',
  'admin.usage.cacheReadCost': 'Cache Read Cost',
  'usage.inputTokenPrice': 'Input price',
  'usage.outputTokenPrice': 'Output price',
  'usage.perMillionTokens': '/ 1M tokens',
  'usage.serviceTier': 'Service tier',
  'usage.serviceTierPriority': 'Fast',
  'usage.serviceTierUltrafast': 'Ultrafast',
  'usage.serviceTierFlex': 'Flex',
  'usage.serviceTierStandard': 'Standard',
  'usage.rate': 'Rate',
  'usage.accountMultiplier': 'Account rate',
  'usage.original': 'Original',
  'usage.userBilled': 'User billed',
  'usage.accountBilled': 'Account billed',
  'usage.imageUnit': ' images',
  'usage.requestedImages': 'Requested {count}',
  'usage.requestedImagesUnknown': 'Requested count unavailable',
  'usage.imageCount': 'Image count',
  'usage.billedImages': 'Billed images',
  'usage.imageBillingSize': 'Billing size',
  'usage.imageInputSize': 'Input size',
  'usage.imageOutputSize': 'Output size',
  'usage.imageSizeSource': 'Size source',
  'usage.imageSizeBreakdown': 'Size breakdown',
  'usage.imageSizeSourceOutput': 'Upstream output',
  'usage.imageSizeSourceInput': 'Request input',
  'usage.imageSizeSourceDefault': 'Default billing tier',
  'usage.imageSizeSourceLegacy': 'Legacy record',
  'usage.imageSizeSourceMissing': 'Not recorded',
  'usage.imageSizeNotRecorded': 'not recorded',
  'usage.imageSizeLegacyUnstandardized': 'legacy unstandardized',
  'usage.imageSizeUnknown': 'unknown',
  'usage.imageUnitPrice': 'Per-image price',
  'usage.imageTotalPrice': 'Image total price',
  'usage.stream': 'Stream',
  'usage.sync': 'Sync',
  'usage.nativeCompactionV2': 'Compaction',
  'admin.usage.billingModeToken': 'Token',
  'admin.usage.billingModePerRequest': 'Per request',
  'admin.usage.billingModeImage': 'Image',
	'admin.usage.requestIdCopied': 'Request ID copied',
	'admin.usage.upstreamRequestIdCopied': 'Upstream ID copied',
	'keys.copied': 'Copied',
	'keys.copyToClipboard': 'Copy to clipboard',
	'common.copyFailed': 'Copy failed',
	'usage.requestedModel': 'Requested',
	'usage.sentUpstreamModel': 'Sent upstream',
	'usage.upstreamResponseModel': 'Upstream response',
	'usage.modelVariant': 'Possible version variant',
	'usage.modelMismatch': 'Different model',
  'admin.usage.upstreamMultiplier': 'Upstream rate',
  'admin.usage.apiAddress': 'API URL',
}

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params: Record<string, string | number> = {}) => {
        const message = localizedMessages[locale][key] ?? messages[key] ?? key
        return message.replace(/\{(\w+)\}/g, (match, name) => String(params[name] ?? match))
      },
    }),
  }
})

const DataTableStub = {
  props: ['data'],
  template: `
    <div>
      <div v-for="row in data" :key="row.request_id" :data-request-id="row.request_id">
        <slot name="cell-model" :row="row" :value="row.model" />
        <slot name="cell-reasoning_effort" :row="row" :value="row.reasoning_effort" />
        <slot name="cell-billing_mode" :row="row" />
        <slot name="cell-tokens" :row="row" />
        <slot name="cell-latency" :row="row" />
        <slot name="cell-cost" :row="row" />
        <slot name="cell-request_id" :row="row" />
        <slot name="cell-upstream_request_id" :row="row" />
      </div>
    </div>
  `,
}

const baseImageRow = {
  request_id: 'req-admin-image',
  model: 'gpt-image-2',
  actual_cost: 0.4,
  total_cost: 0.4,
  account_rate_multiplier: 1,
  rate_multiplier: 1,
  service_tier: null,
  input_cost: 0,
  output_cost: 0,
  cache_creation_cost: 0,
  cache_read_cost: 0,
  input_tokens: 0,
  output_tokens: 0,
  cache_creation_tokens: 0,
  cache_read_tokens: 0,
  cache_creation_5m_tokens: 0,
  cache_creation_1h_tokens: 0,
  cache_ttl_overridden: false,
  billing_mode: 'image',
  image_count: 2,
  image_size: '2K',
  image_input_size: null,
  image_output_size: null,
  image_size_source: null,
  image_size_breakdown: null,
}

describe('admin UsageTable tooltip', () => {
  it.each([
    ['zh', '计费时长 9.319002 秒', '可能包含参考视频时长', '计费时长未记录'],
    ['en', 'Billed duration 9.319002 s', 'May include reference video duration', 'Billed duration unavailable'],
  ] as const)('shows video billing seconds and the reference video note in %s', async (language, duration, hint, missing) => {
    locale = language
    const video = { ...baseImageRow, model: 'happywan-480p', billing_mode: 'video', requested_image_count: 1 }
    const wrapper = mount(UsageTable, {
      props: {
        data: [
          { ...video, billed_video_seconds: 9.319002 },
          { ...video, request_id: 'legacy' },
          { ...video, request_id: 'token', billing_mode: 'token', image_count: 0, requested_image_count: 0, input_tokens: 123 },
        ], loading: false, columns: [],
      },
      global: { stubs: { DataTable: DataTableStub, EmptyState: true, Icon: true, Teleport: true } },
    })
    const [billed, legacy, token] = wrapper.findAll('[data-request-id]')
    expect(billed.text()).toContain(duration)
    expect(billed.text()).toContain(hint)
    expect(billed.text()).not.toContain('Requested 1')
    expect(legacy.text()).toContain(missing)
    expect(legacy.text()).not.toContain(hint)
    expect(token.text()).toContain('123')
    expect(token.text()).not.toContain(missing)
    await billed.get('.group.relative').trigger('mouseenter')
    await nextTick()
    expect(wrapper.text().split(duration)).toHaveLength(3)
    wrapper.unmount()
  })

  it('keeps output count above the requested count and leaves legacy counts unknown', () => {
    const wrapper = mount(UsageTable, {
      props: {
        data: [{ ...baseImageRow, requested_image_count: 1 }, { ...baseImageRow, request_id: 'legacy' },
          { ...baseImageRow, request_id: 'text', billing_mode: 'token', image_count: 0 }],
        loading: false, columns: [{ key: 'tokens', label: 'Tokens' }],
      },
      global: { stubs: { DataTable: DataTableStub, EmptyState: true, Icon: true, Teleport: true } },
    })
    const [image, legacy, text] = wrapper.findAll('[data-request-id]')
    expect(image.text()).toMatch(/2 images.*Requested 1/)
    expect(legacy.text()).toContain('Requested count unavailable')
    expect(text.text()).not.toContain('Requested')
    wrapper.unmount()
  })

  it.each([1, 2, null])('shows the recorded billed count (%s) independently of requested and returned counts', async (billed) => {
    const row = { ...baseImageRow, requested_image_count: 1, billed_image_count: billed, billing_mode: billed === null ? 'token' : 'image' }
    const wrapper = mount(UsageTable, {
      props: { data: [row], loading: false, columns: [] },
      global: { stubs: { DataTable: DataTableStub, EmptyState: true, Icon: true, Teleport: true } },
    })
    await wrapper.get('.group.relative').trigger('mouseenter')
    await nextTick()
    if (billed === null) expect(wrapper.text()).not.toContain('Billed images')
    else expect(wrapper.text()).toContain('Billed images' + billed + ' images')
    wrapper.unmount()
  })

  it('shows the requested image count when no image was returned', () => {
    const wrapper = mount(UsageTable, {
      props: {
        data: [{ ...baseImageRow, request_id: 'zero-output', image_count: 0, requested_image_count: 1, billing_mode: 'image' }],
        loading: false, columns: [{ key: 'tokens', label: 'Tokens' }],
      },
      global: { stubs: { DataTable: DataTableStub, EmptyState: true, Icon: true, Teleport: true } },
    })
    expect(wrapper.get('[data-request-id="zero-output"]').text()).toMatch(/0 images.*Requested 1/)
    wrapper.unmount()
  })
  it.each([
    [100, 100, 800, '800 (80.00%)'],
    [2, 0, 1, '1 (33.33%)'],
    [0, 0, 1000, '1.0K (100.00%)'],
  ])('shows the cache hit rate beside cached tokens (%i, %i, %i)', (input, created, cached, expected) => {
    const wrapper = mount(UsageTable, {
      props: {
        data: [{ ...baseImageRow, image_count: 0, billing_mode: 'token', input_tokens: input, output_tokens: 500, cache_creation_tokens: created, cache_read_tokens: cached }],
        loading: false,
        columns: [{ key: 'tokens', label: 'Tokens' }],
      },
      global: { stubs: { DataTable: DataTableStub, EmptyState: true, Icon: true, Teleport: true } },
    })
    expect(wrapper.find('.text-sky-600').text()).toBe(expected)
    wrapper.unmount()
  })

  it('shows the two OpenAI cache-write buckets without Anthropic lifetime labels', async () => {
    const row = { ...baseImageRow, image_count: 0, billing_mode: 'token', cache_creation_tokens: 2399, cache_creation_30m_tokens: 9, cache_creation_12h_tokens: 2390 }
    const wrapper = mount(UsageTable, {
      props: { data: [row], loading: false, columns: [] },
      global: { stubs: { DataTable: DataTableStub, EmptyState: true, Icon: true, Teleport: true } },
    })
    try {
      await wrapper.find('.group.relative').trigger('mouseenter')
      await nextTick()
      const text = wrapper.get('.fixed').text()
      expect(text).toContain('30m')
      expect(text).toContain('12h')
      expect(text).toContain('2,390')
      expect(text).not.toContain('5m')
      expect(text).not.toMatch(/\b1h\b/)
    } finally {
      wrapper.unmount()
    }
  })

  it.each([
    ['5m', 10, 0, 'R-5m', 'Billed as 5m'],
    ['1h', 0, 10, 'R-1H', 'Billed as 1h'],
  ] as const)('labels the %s cache TTL override target', async (_ttl, cache5m, cache1h, badge, billingLabel) => {
    const row = {
      ...baseImageRow,
      image_count: 0,
      billing_mode: 'token',
      cache_creation_tokens: 10,
      cache_creation_5m_tokens: cache5m,
      cache_creation_1h_tokens: cache1h,
      cache_ttl_overridden: true,
    }
    const wrapper = mount(UsageTable, {
      props: { data: [row], loading: false, columns: [] },
      global: { stubs: { DataTable: DataTableStub, EmptyState: true, Icon: true, Teleport: true } },
    })
    try {
      await wrapper.find('.group.relative').trigger('mouseenter')
      await nextTick()
      const text = wrapper.get('.fixed').text()
      expect(text).toContain(`TTL Override ${badge}`)
      expect(text).toContain(billingLabel)
    } finally {
      wrapper.unmount()
    }
  })
  it('shows output TPS in the latency cell using total duration', () => {
    const row = { ...baseImageRow, image_count: 0, billing_mode: 'token', output_tokens: 1000, duration_ms: 20_000, first_token_ms: 10_000 }
    const wrapper = mount(UsageTable, {
      props: {
        data: [row, { ...row, request_id: 'no-duration', duration_ms: null }, { ...row, request_id: 'image', image_count: 1 }],
        loading: false,
        columns: [{ key: 'latency', label: 'Latency' }],
      },
      global: { stubs: { DataTable: DataTableStub, EmptyState: true, Icon: true, Teleport: true } },
    })
    expect(wrapper.findAll('[data-testid="output-tps"]').map(cell => cell.text())).toEqual(['50.0 tok/s', '—', '—'])
    expect(wrapper.text()).toContain('Output TPS')
  })

  beforeEach(() => {
    locale = 'en'
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({
      x: 0,
      y: 0,
      top: 20,
      left: 20,
      right: 120,
      bottom: 40,
      width: 100,
      height: 20,
      toJSON: () => ({}),
    } as DOMRect)
  })

  it.each([
    ['en', 'Long context', 'Long-context pricing was applied. Input and output rates depend on the pricing tier, not a uniform multiplier.'],
    ['zh', '长上下文', '已应用长上下文计费。输入和输出费率取决于定价档位，并非统一倍率。'],
  ] as const)('marks only applied long-context billing with localized text in %s', (language, label, tooltip) => {
    locale = language
    const wrapper = mount(UsageTable, {
      props: {
        data: [
          {
            ...baseImageRow,
            request_id: 'req-long-context-enabled',
            long_context_billing_applied: true,
          },
          {
            ...baseImageRow,
            request_id: 'req-long-context-disabled',
            long_context_billing_applied: false,
          },
          {
            ...baseImageRow,
            request_id: 'req-long-context-absent',
          },
        ],
        loading: false,
        columns: [],
      },
      global: {
        stubs: {
          DataTable: DataTableStub,
          EmptyState: true,
          Icon: true,
          Teleport: true,
        },
      },
    })

    expect(wrapper.findAll('[data-testid="long-context-billing-marker"]')).toHaveLength(1)
    const marker = wrapper.get('[data-request-id="req-long-context-enabled"] [data-testid="long-context-billing-marker"]')
    expect(marker.text()).toBe(label)
    expect(marker.attributes('title')).toBe(tooltip)
    expect(wrapper.find('[data-request-id="req-long-context-disabled"] [data-testid="long-context-billing-marker"]').exists()).toBe(false)
    expect(wrapper.find('[data-request-id="req-long-context-absent"] [data-testid="long-context-billing-marker"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('x2')
  })

  it('keeps the request type badge and adds a separate badge only for native compaction rows', () => {
    const DataTableStreamStub = {
      props: ['data'],
      template: `
        <div>
          <div v-for="row in data" :key="row.request_id">
            <slot name="cell-stream" :row="row" />
          </div>
        </div>
      `,
    }
    const wrapper = mount(UsageTable, {
      props: {
        data: [
          {
            ...baseImageRow,
            request_id: 'req-compaction-stream',
            request_type: 'stream',
            stream: true,
            native_compaction_v2: true,
          },
          {
            ...baseImageRow,
            request_id: 'req-historical-sync',
            request_type: 'sync',
            stream: false,
            native_compaction_v2: false,
          },
        ],
        loading: false,
        columns: [],
      },
      global: {
        stubs: {
          DataTable: DataTableStreamStub,
          EmptyState: true,
          Icon: true,
          Teleport: true,
        },
      },
    })

    const requestBadges = wrapper.findAll('[data-testid="request-type-badge"]')
    expect(requestBadges).toHaveLength(2)
    expect(requestBadges[0].text()).toBe('Stream')
    expect(requestBadges[1].text()).toBe('Sync')
    expect(wrapper.findAll('[data-testid="native-compaction-badge"]')).toHaveLength(1)
    expect(wrapper.get('[data-testid="native-compaction-badge"]').text()).toBe('Compaction')
  })

  it.each([
    [0, '0.0x'],
    [0.5, '0.50x'],
    [undefined, '1.00x'],
  ])('shows the stored user rate %s in cost details', async (rate, expected) => {
    const wrapper = mount(UsageTable, {
      props: { data: [{ ...baseImageRow, rate_multiplier: rate }], loading: false, columns: [] },
      global: { stubs: { DataTable: DataTableStub, EmptyState: true, Icon: true, Teleport: true } },
    })
    const triggers = wrapper.findAll('.group.relative')
    await triggers[triggers.length - 1].trigger('mouseenter')
    const rateLabel = wrapper.get('.fixed').findAll('span').find(span => span.text() === 'Rate')!
    expect(rateLabel.element.parentElement?.textContent).toContain(expected)
    wrapper.unmount()
  })

  it('keeps the cost tooltip inside a narrow mobile viewport', async () => {
    const originalWidth = window.innerWidth
    const rectSpy = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      // 浮层宽 260，触发图标贴在 375px 视口右侧
      if (this.classList.contains('fixed')) return { left: 0, top: 0, right: 260, bottom: 200, width: 260, height: 200 } as DOMRect
      return { left: 340, top: 100, right: 356, bottom: 116, width: 16, height: 16 } as DOMRect
    })
    Object.defineProperty(window, 'innerWidth', { configurable: true, value: 375 })
    const wrapper = mount(UsageTable, {
      props: { data: [{ ...baseImageRow, billing_mode: 'token', image_count: 0, input_cost: 0.01, input_tokens: 100 }], loading: false, columns: [] },
      global: { stubs: { DataTable: DataTableStub, EmptyState: true, Icon: true, Teleport: true } },
    })
    try {
      const triggers = wrapper.findAll('.group.relative')
      await triggers[triggers.length - 1].trigger('mouseenter')
      await nextTick()
      await nextTick()
      const style = wrapper.get('.fixed').attributes('style') ?? ''
      const left = Number(style.match(/left:\s*([\d.]+)px/)?.[1])
      const top = Number(style.match(/top:\s*([\d.]+)px/)?.[1])
      expect(left).toBe(340 - 8 - 260)
      expect(left + 260).toBeLessThanOrEqual(375)
      // 与图标垂直居中（108 - 100），再夹到视口上边距 8
      expect(top).toBe(8)
    } finally {
      wrapper.unmount()
      rectSpy.mockRestore()
      Object.defineProperty(window, 'innerWidth', { configurable: true, value: originalWidth })
    }
  })

  it('shows service tier and billing breakdown in cost tooltip', async () => {
    const row = {
      request_id: 'req-admin-1',
      actual_cost: 0.092883,
      total_cost: 0.092883,
      account_rate_multiplier: 1,
      rate_multiplier: 1,
      service_tier: 'priority',
      input_cost: 0.020285,
      output_cost: 0.00303,
      cache_creation_cost: 0,
      cache_read_cost: 0.069568,
      input_tokens: 4057,
      output_tokens: 101,
    }

    const wrapper = mount(UsageTable, {
      props: {
        data: [row],
        loading: false,
        columns: [],
      },
      global: {
        stubs: {
          DataTable: DataTableStub,
          EmptyState: true,
          Icon: true,
          Teleport: true,
        },
      },
    })

    const tooltipTriggers = wrapper.findAll('.group.relative')
    await tooltipTriggers[tooltipTriggers.length - 1].trigger('mouseenter')
    await nextTick()

    const text = wrapper.text()
    expect(text).toContain('Service tier')
    expect(text).toContain('Fast')
    expect(text).toContain('Rate')
    expect(text).toContain('1.00x')
    expect(text).toContain('Account rate')
    expect(text).toContain('User billed')
    expect(text).toContain('Account billed')
    expect(text).toContain('$0.092883')
    expect(text).toContain('$5.0000 / 1M tokens')
    expect(text).toContain('$30.0000 / 1M tokens')
    expect(text).toContain('$0.069568')
  })

  it.each(['token', 'image', 'per_request'])('keeps eight decimal places in %s cost details', async (billingMode) => {
    const row = {
      ...baseImageRow,
      billing_mode: billingMode,
      image_count: billingMode === 'image' ? 2 : 0,
      input_cost: 0.00000001,
      image_input_cost: 0.00000002,
      output_cost: 0.00000003,
      image_output_cost: 0.00000004,
      cache_creation_cost: 0.00000005,
      cache_read_cost: 0.00000006,
      total_cost: 0.00000022,
      actual_cost: 0.00000042,
      account_stats_cost: 0.00000012,
      account_rate_multiplier: 1.5,
    }
    const wrapper = mount(UsageTable, {
      props: { data: [row], loading: false, columns: [] },
      global: { stubs: { DataTable: DataTableStub, EmptyState: true, Icon: true, Teleport: true } },
    })
    const triggers = wrapper.findAll('.group.relative')
    await triggers[triggers.length - 1].trigger('mouseenter')
    const amounts = wrapper.get('.fixed').findAll('span').map(span => span.text())
    expect(amounts).toEqual(expect.arrayContaining([
      '$0.00000001', '$0.00000002', '$0.00000003', '$0.00000004',
      '$0.00000005', '$0.00000006', '$0.00000022', '$0.00000042', '$0.00000018',
    ]))
    if (billingMode === 'image') expect(amounts).toContain('$0.00000011')
    wrapper.unmount()
  })

  it('uses eight decimal places for missing cost values', async () => {
    const wrapper = mount(UsageTable, {
      props: {
        data: [{ ...baseImageRow, billing_mode: 'per_request', image_count: 0, total_cost: undefined, actual_cost: undefined }],
        loading: false,
        columns: [],
      },
      global: { stubs: { DataTable: DataTableStub, EmptyState: true, Icon: true, Teleport: true } },
    })
    const triggers = wrapper.findAll('.group.relative')
    await triggers[triggers.length - 1].trigger('mouseenter')
    const amounts = wrapper.get('.fixed').findAll('span').map(span => span.text()).filter(text => text.startsWith('$'))
    expect(amounts).toEqual(['$0.00000000', '$0.00000000', '$0.00000000', '$0.00000000'])
    wrapper.unmount()
  })

  it('shows requested and upstream models separately for admin rows', () => {
    const row = {
      request_id: 'req-admin-model-1',
      model: 'claude-sonnet-4',
      upstream_model: 'claude-sonnet-4-20250514',
      actual_cost: 0,
      total_cost: 0,
      account_rate_multiplier: 1,
      rate_multiplier: 1,
      input_cost: 0,
      output_cost: 0,
      cache_creation_cost: 0,
      cache_read_cost: 0,
      input_tokens: 0,
      output_tokens: 0,
    }

    const wrapper = mount(UsageTable, {
      props: {
        data: [row],
        loading: false,
        columns: [],
      },
      global: {
        stubs: {
          DataTable: DataTableStub,
          EmptyState: true,
          Icon: true,
          Teleport: true,
        },
      },
    })

    const text = wrapper.text()
    expect(text).toContain('claude-sonnet-4')
    expect(text).toContain('claude-sonnet-4-20250514')
  })

  it.each([
    ['shows', 'gpt-5.5-2026-01-01', true],
    ['hides', null, false],
  ])('%s the actual response model for user rows', (_label, responseModel, visible) => {
    const row = {
      request_id: 'req-user-model-1',
      model: 'gpt-5.5',
      response_model: responseModel,
      actual_cost: 0,
      total_cost: 0,
      rate_multiplier: 1,
      input_cost: 0,
      output_cost: 0,
      cache_creation_cost: 0,
      cache_read_cost: 0,
      input_tokens: 0,
      output_tokens: 0,
    }

    const wrapper = mount(UsageTable, {
      props: {
        data: [row],
        loading: false,
        columns: [],
        showAccountBilling: false,
      },
      global: {
        stubs: {
          DataTable: DataTableStub,
          EmptyState: true,
          Icon: true,
          Teleport: true,
        },
      },
    })

    const text = wrapper.text()
    expect(text).toContain('gpt-5.5')
    expect(text.includes('↳gpt-5.5-2026-01-01') || text.includes('↳ gpt-5.5-2026-01-01')).toBe(visible)
  })

  it('shows requested and forwarded reasoning effort separately when they differ', () => {
    const wrapper = mount(UsageTable, {
      props: {
        data: [{
          request_id: 'req-admin-effort-1',
          model: 'gpt-5.4',
          reasoning_effort: 'max',
          upstream_reasoning_effort: 'xhigh',
        }],
        loading: false,
        columns: [],
      },
      global: {
        stubs: {
          DataTable: DataTableStub,
          EmptyState: true,
          Icon: true,
          Teleport: true,
        },
      },
    })

    const text = wrapper.text()
    expect(text).toContain('Max')
    expect(text).toContain('XHigh')
    expect(text).toContain('↳')
  })

  it('shows a single reasoning effort when requested matches forwarded', () => {
    const wrapper = mount(UsageTable, {
      props: {
        data: [{
          request_id: 'req-admin-effort-2',
          model: 'gpt-5.6-sol',
          reasoning_effort: 'max',
        }],
        loading: false,
        columns: [],
      },
      global: {
        stubs: {
          DataTable: DataTableStub,
          EmptyState: true,
          Icon: true,
          Teleport: true,
        },
      },
    })

    const text = wrapper.text()
    expect(text).toContain('Max')
    expect(text).not.toContain('↳')
  })

  it('hides mapped reasoning effort for user rows that only have the requested value', () => {
    const wrapper = mount(UsageTable, {
      props: {
        data: [{
          request_id: 'req-user-effort-1',
          model: 'gpt-5.4',
          reasoning_effort: 'max',
        }],
        loading: false,
        columns: [],
      },
      global: {
        stubs: {
          DataTable: DataTableStub,
          EmptyState: true,
          Icon: true,
          Teleport: true,
        },
      },
    })

    expect(wrapper.text()).toContain('Max')
    expect(wrapper.text()).not.toContain('XHigh')
    expect(wrapper.text()).not.toContain('↳')
  })

	it.each([
		{
			name: 'possible version variant',
			responseModel: 'gpt-5.5-2026-08-01',
			expectedBadge: 'Possible version variant',
		},
		{
			name: 'different upstream model',
			responseModel: 'gpt-5.4',
			expectedBadge: 'Different model',
		},
	])('shows a compact upstream response audit marker for $name', ({ responseModel, expectedBadge }) => {
		const wrapper = mount(UsageTable, {
			props: {
				data: [{
					request_id: `req-${responseModel}`,
					model: 'gpt-5.6-sol',
					upstream_model: 'gpt-5.5',
					model_mapping_chain: 'gpt-5.6-sol→gpt-5.5',
					upstream_response_model: responseModel,
					upstream_model_mismatch: true,
				}],
				loading: false,
				columns: [],
			},
			global: {
				stubs: {
					DataTable: DataTableStub,
					EmptyState: true,
					Icon: true,
					Teleport: true,
				},
			},
		})

		const text = wrapper.text()
		expect(text).toContain('gpt-5.6-sol')
		expect(text).toContain('gpt-5.5')
		expect(text).toContain(responseModel)
		expect(text).toContain(expectedBadge)
	})

	it.each([
		{ sent: 'gemini-4-carbon-high', responseModel: 'gemini-4-carbon', expectedBadge: 'Possible version variant' },
		{ sent: 'gemini-4-neon-xhigh', responseModel: 'gemini-4-neon', expectedBadge: 'Possible version variant' },
		{ sent: 'gemini-4-neon-high', responseModel: 'gemini-4-neon-low', expectedBadge: 'Different model' },
		{ sent: 'gemini-4-carbon-high', responseModel: 'gemini-4-neon', expectedBadge: 'Different model' },
		{ sent: 'gemini-helium-high', responseModel: 'gemini-4-helium', expectedBadge: 'Possible version variant' },
		{ sent: 'gemini-helium-xhigh', responseModel: 'gemini-4-helium', expectedBadge: 'Possible version variant' },
		{ sent: 'gemini-helium-high', responseModel: 'gemini-4-helium-low', expectedBadge: 'Different model' },
		{ sent: 'gemini-helium-high', responseModel: 'gemini-4-neon', expectedBadge: 'Different model' },
	])('classifies legacy Gemini tier audit rows $sent -> $responseModel', ({ sent, responseModel, expectedBadge }) => {
		const wrapper = mount(UsageTable, {
			props: {
				data: [{
					request_id: `req-${sent}-${responseModel}`,
					model: sent,
					upstream_model: sent,
					upstream_response_model: responseModel,
					upstream_model_mismatch: true,
				}],
				loading: false,
				columns: [],
			},
			global: {
				stubs: {
					DataTable: DataTableStub,
					EmptyState: true,
					Icon: true,
					Teleport: true,
				},
			},
		})

		const text = wrapper.text()
		expect(text).toContain(responseModel)
		expect(text).toContain(expectedBadge)
	})

  it.each([
    {
      name: 'defaulted row',
      row: {
        ...baseImageRow,
        request_id: 'req-admin-default-image',
        image_size: '2K',
        image_input_size: 'auto',
        image_output_size: null,
        image_size_source: 'default',
      },
      expected: ['2K', 'Default billing tier', 'auto', 'unknown'],
    },
    {
      name: 'output-sourced row',
      row: {
        ...baseImageRow,
        request_id: 'req-admin-output-image',
        image_size: '4K',
        image_input_size: '1024x1024',
        image_output_size: '3840x2160',
        image_size_source: 'output',
        image_size_breakdown: { '4K': 1 },
      },
      expected: ['4K', 'Upstream output', '1024x1024', '3840x2160', '4K x 1'],
    },
    {
      name: 'input-sourced row',
      row: {
        ...baseImageRow,
        request_id: 'req-admin-input-image',
        image_size: '1K',
        image_input_size: '1024x1024',
        image_output_size: null,
        image_size_source: 'input',
      },
      expected: ['1K', 'Request input', '1024x1024', 'unknown'],
    },
    {
      name: 'legacy unstandardized row',
      row: {
        ...baseImageRow,
        request_id: 'req-admin-legacy-unstandardized-image',
        image_size: '512x512',
        image_input_size: null,
        image_output_size: null,
        image_size_source: null,
      },
      expected: ['legacy unstandardized: 512x512', 'Legacy record', 'unknown'],
    },
  ])('shows image usage metadata for $name', async ({ row, expected }) => {
    const wrapper = mount(UsageTable, {
      props: {
        data: [row],
        loading: false,
        columns: [],
      },
      global: {
        stubs: {
          DataTable: DataTableStub,
          EmptyState: true,
          Icon: true,
          Teleport: true,
        },
      },
    })

    await wrapper.find('.group.relative').trigger('mouseenter')
    await nextTick()

    const text = wrapper.text()
    expect(text).toContain('Image count')
    expect(text).toContain('Billing size')
    expect(text).toContain('Size source')
    expect(text).toContain('Input size')
    expect(text).toContain('Output size')
    expect(text).toContain('Per-image price')
    expect(text).toContain('Image total price')
    for (const value of expected) {
      expect(text).toContain(value)
    }
  })

  it('displays historical image rows with missing billing_mode as image usage without a 2K fallback', async () => {
    const wrapper = mount(UsageTable, {
      props: {
        data: [
          {
            ...baseImageRow,
            request_id: 'req-admin-legacy-missing-image',
            billing_mode: null,
            image_size: null,
            image_input_size: null,
            image_output_size: null,
            image_size_source: null,
            image_size_breakdown: null,
          },
        ],
        loading: false,
        columns: [],
      },
      global: {
        stubs: {
          DataTable: DataTableStub,
          EmptyState: true,
          Icon: true,
          Teleport: true,
        },
      },
    })

    await wrapper.find('.group.relative').trigger('mouseenter')
    await nextTick()

    const text = wrapper.text()
    expect(text).toContain('Image')
    expect(text).toContain('Image count')
    expect(text).toContain('Per-image price')
    expect(text).toContain('not recorded')
    expect(text).not.toContain('(2K)')
  })
})

describe('admin UsageTable request ID column', () => {
  beforeEach(() => {
    appStoreMocks.showSuccess.mockReset()
    appStoreMocks.showError.mockReset()
  })

  it('renders and copies the request ID', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { clipboard: { writeText } })

    const wrapper = mount(UsageTable, {
      props: {
        data: [{ ...baseImageRow, request_id: 'req-admin-visible-id' }],
        loading: false,
        columns: [{ key: 'request_id', label: 'Request ID' }],
      },
      global: {
        stubs: {
          DataTable: DataTableStub,
          EmptyState: true,
          Icon: true,
          Teleport: true,
        },
      },
    })

    expect(wrapper.text()).toContain('req-admin-visible-id')
    await wrapper.get('button[title="Copy to clipboard"]').trigger('click')

    expect(writeText).toHaveBeenCalledWith('req-admin-visible-id')
    expect(appStoreMocks.showSuccess).toHaveBeenCalledWith('Request ID copied')
  })

  it('renders and copies the upstream ID', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { clipboard: { writeText } })

    const wrapper = mount(UsageTable, {
      props: {
        data: [{ ...baseImageRow, request_id: '', upstream_request_id: '20260903082826779695' }],
        loading: false,
        columns: [{ key: 'upstream_request_id', label: 'Upstream ID' }],
      },
      global: {
        stubs: {
          DataTable: DataTableStub,
          EmptyState: true,
          Icon: true,
          Teleport: true,
        },
      },
    })

    expect(wrapper.text()).toContain('20260903082826779695')
    const copyButtons = wrapper.findAll('button[title="Copy to clipboard"]')
    expect(copyButtons).toHaveLength(1)
    await copyButtons[0].trigger('click')

    expect(writeText).toHaveBeenCalledWith('20260903082826779695')
    expect(appStoreMocks.showSuccess).toHaveBeenCalledWith('Upstream ID copied')
  })
})

describe('admin UsageTable IP geolocation batch toolbar', () => {
  const DataTableStubWithIp = {
    props: ['data'],
    template: `
      <div>
        <div v-for="row in data" :key="row.request_id">
          <slot name="cell-ip_address" :row="row" />
        </div>
      </div>
    `,
  }

  beforeEach(() => {
    ipGeoMocks.getEntry.mockReset()
    ipGeoMocks.fetchOne.mockReset()
    ipGeoMocks.fetchBatch.mockReset()
    ipGeoMocks.getEntry.mockReturnValue({ status: 'idle' })
  })

  it('does not render the batch toolbar when the ip_address column is not visible', () => {
    const wrapper = mount(UsageTable, {
      props: {
        data: [{ request_id: 'r1', ip_address: '8.8.8.8' }],
        loading: false,
        columns: [],
      },
      global: { stubs: { DataTable: DataTableStubWithIp, EmptyState: true, Teleport: true } },
    })
    expect(wrapper.text()).not.toContain('usage.ipGeo.batchFetch')
  })

  it('renders the batch toolbar with a pending count when the ip_address column is visible', () => {
    const wrapper = mount(UsageTable, {
      props: {
        data: [
          { request_id: 'r1', ip_address: '8.8.8.8' },
          { request_id: 'r2', ip_address: '8.8.8.8' },
          { request_id: 'r3', ip_address: '1.1.1.1' },
        ],
        loading: false,
        columns: [{ key: 'ip_address', label: 'IP' }],
      },
      global: { stubs: { DataTable: DataTableStubWithIp, EmptyState: true, Teleport: true } },
    })
    expect(wrapper.text()).toContain('usage.ipGeo.pending')
    const button = wrapper.find('button')
    expect(button.exists()).toBe(true)
    expect((button.element as HTMLButtonElement).disabled).toBe(false)
  })

  it('fetches deduplicated IPs from the current page when the batch button is clicked', async () => {
    ipGeoMocks.fetchBatch.mockResolvedValue(true)
    const wrapper = mount(UsageTable, {
      props: {
        data: [
          { request_id: 'r1', ip_address: '8.8.8.8' },
          { request_id: 'r2', ip_address: '8.8.8.8' },
          { request_id: 'r3', ip_address: '1.1.1.1' },
        ],
        loading: false,
        columns: [{ key: 'ip_address', label: 'IP' }],
      },
      global: { stubs: { DataTable: DataTableStubWithIp, EmptyState: true, Teleport: true } },
    })
    await wrapper.find('button').trigger('click')
    expect(ipGeoMocks.fetchBatch).toHaveBeenCalledWith(['8.8.8.8', '1.1.1.1'])
    expect(wrapper.emitted('ipGeoBatchFailed')).toBeUndefined()
  })

  it('emits ipGeoBatchFailed when the batch request reports a network-level failure', async () => {
    ipGeoMocks.fetchBatch.mockResolvedValue(false)
    const wrapper = mount(UsageTable, {
      props: {
        data: [{ request_id: 'r1', ip_address: '8.8.8.8' }],
        loading: false,
        columns: [{ key: 'ip_address', label: 'IP' }],
      },
      global: { stubs: { DataTable: DataTableStubWithIp, EmptyState: true, Teleport: true } },
    })
    await wrapper.find('button').trigger('click')
    expect(wrapper.emitted('ipGeoBatchFailed')).toHaveLength(1)
  })

  it('renders IpGeoCell content for ip_address cells', () => {
    ipGeoMocks.getEntry.mockReturnValue({ status: 'success', label: 'CN · Guangdong · Shenzhen', detail: {} })
    const wrapper = mount(UsageTable, {
      props: {
        data: [{ request_id: 'r1', ip_address: '121.35.47.43' }],
        loading: false,
        columns: [{ key: 'ip_address', label: 'IP' }],
      },
      global: { stubs: { DataTable: DataTableStubWithIp, EmptyState: true, Teleport: true } },
    })
    expect(wrapper.text()).toContain('121.35.47.43')
    expect(wrapper.text()).toContain('CN · Guangdong · Shenzhen')
  })
})

// A DataTable stub that also renders cell-user, so the deleted badge can be asserted.
const DataTableStubWithUser = {
  props: ['data'],
  template: `
    <div>
      <div v-for="row in data" :key="row.request_id">
        <slot name="cell-user" :row="row" />
        <slot name="cell-model" :row="row" :value="row.model" />
        <slot name="cell-reasoning_effort" :row="row" :value="row.reasoning_effort" />
        <slot name="cell-billing_mode" :row="row" />
        <slot name="cell-tokens" :row="row" />
        <slot name="cell-cost" :row="row" />
      </div>
    </div>
  `,
}

describe('admin UsageTable deleted-user badge', () => {
  it('renders deleted badge for a soft-deleted user row', () => {
    const row = {
      request_id: 'req-deleted-user-1',
      model: 'claude-3',
      user_id: 2,
      user: { id: 2, email: 'd@test.com', deleted_at: '2026-05-28T00:00:00Z' },
      actual_cost: 0,
      total_cost: 0,
      input_cost: 0,
      output_cost: 0,
      rate_multiplier: 1,
      input_tokens: 1,
      output_tokens: 1,
    }

    const wrapper = mount(UsageTable, {
      props: {
        data: [row],
        loading: false,
        columns: [{ key: 'user', label: 'User' }],
      },
      global: {
        stubs: {
          DataTable: DataTableStubWithUser,
          EmptyState: true,
          Icon: true,
          Teleport: true,
        },
      },
    })

    expect(wrapper.text()).toContain('Deleted')
    expect(wrapper.text()).toContain('d@test.com')
  })

  it('does NOT render deleted badge for an active user row', () => {
    const row = {
      request_id: 'req-active-user-1',
      model: 'claude-3',
      user_id: 3,
      user: { id: 3, email: 'active@test.com', deleted_at: null },
      actual_cost: 0,
      total_cost: 0,
      input_cost: 0,
      output_cost: 0,
      rate_multiplier: 1,
      input_tokens: 1,
      output_tokens: 1,
    }

    const wrapper = mount(UsageTable, {
      props: {
        data: [row],
        loading: false,
        columns: [{ key: 'user', label: 'User' }],
      },
      global: {
        stubs: {
          DataTable: DataTableStubWithUser,
          EmptyState: true,
          Icon: true,
          Teleport: true,
        },
      },
    })

    expect(wrapper.text()).not.toContain('Deleted')
    expect(wrapper.text()).toContain('active@test.com')
  })
})

describe('admin UsageTable account hover', () => {
  const DataTableAccountStub = {
    props: ['data'],
    template: `
      <div>
        <div v-for="row in data" :key="row.request_id">
          <slot name="cell-account" :row="row" />
        </div>
      </div>
    `,
  }

  const TeleportStub = { template: '<div><slot /></div>' }

  beforeEach(() => {
    accountApiMocks.getById.mockReset()
    userApiMocks.getById.mockReset()
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({
      x: 0,
      y: 0,
      top: 20,
      left: 20,
      right: 120,
      bottom: 40,
      width: 100,
      height: 20,
      toJSON: () => ({}),
    } as DOMRect)
  })

  it('does not display or fetch upstream details when account billing is hidden', async () => {
    const wrapper = mount(UsageTable, {
      props: {
        data: [{ request_id: 'developer', model: 'gpt-5.4', account: { id: 9, name: 'relay-a' } }],
        loading: false,
        columns: [{ key: 'account', label: 'Account' }],
        showAccountBilling: false,
      },
      global: { stubs: { DataTable: DataTableAccountStub, EmptyState: true, Icon: true, Teleport: TeleportStub } },
    })
    await wrapper.get('button').trigger('mouseenter')
    expect(wrapper.find('[data-testid="usage-account-tooltip"]').exists()).toBe(false)
    expect(accountApiMocks.getById).not.toHaveBeenCalled()
  })

  it('shows probed upstream declared rate and API URL from the account summary without fetching', async () => {
    const wrapper = mount(UsageTable, {
      props: {
        data: [{
          request_id: 'req-account-hover',
          model: 'gpt-5.4',
          account: {
            id: 9,
            name: 'relay-a',
            upstream_rate_multiplier: 0.065,
            rate_multiplier: 0.35,
            base_url: 'https://api.example.com/v1',
          },
        }],
        loading: false,
        columns: [{ key: 'account', label: 'Account' }],
      },
      global: {
        stubs: {
          DataTable: DataTableAccountStub,
          EmptyState: true,
          Icon: true,
          Teleport: TeleportStub,
        },
      },
    })

    await wrapper.get('button').trigger('mouseenter')
    await nextTick()

    const tooltip = wrapper.get('[data-testid="usage-account-tooltip"]')
    expect(tooltip.text()).toContain('Upstream rate')
    expect(tooltip.text()).toContain('0.065x')
    expect(tooltip.text()).not.toContain('0.35x')
    expect(tooltip.text()).toContain('API URL')
    expect(tooltip.text()).toContain('https://api.example.com/v1')
    expect(accountApiMocks.getById).not.toHaveBeenCalled()
  })

  it('loads missing hover fields from account extra.upstream_billing_probe, not account billing rate', async () => {
    accountApiMocks.getById.mockResolvedValue({
      id: 11,
      name: 'relay-b',
      rate_multiplier: 1.5,
      credentials: { base_url: 'https://relay.llmfree.work' },
      extra: {
        upstream_billing_probe: {
          status: 'ok',
          data: {
            object: 'sub2api.key_billing',
            schema_version: 1,
            billing_scope: 'token',
            group_rate_multiplier: 1,
            resolved_rate_multiplier: 0.065,
            peak_rate_enabled: false,
            effective_rate_multiplier: 0.065,
            observed_at: '2026-07-13T00:00:00Z',
          },
          last_attempt_at: '2026-07-13T00:00:00Z',
          next_probe_at: '2026-07-13T00:30:00Z',
        },
      },
    })

    const wrapper = mount(UsageTable, {
      props: {
        data: [{
          request_id: 'req-account-lookup',
          model: 'gpt-5.4',
          account_rate_multiplier: 1.5,
          account: { id: 11, name: 'relay-b' },
        }],
        loading: false,
        columns: [{ key: 'account', label: 'Account' }],
      },
      global: {
        stubs: {
          DataTable: DataTableAccountStub,
          EmptyState: true,
          Icon: true,
          Teleport: TeleportStub,
        },
      },
    })

    await wrapper.get('button').trigger('mouseenter')
    await flushPromises()

    expect(accountApiMocks.getById).toHaveBeenCalledWith(11)
    const tooltip = wrapper.get('[data-testid="usage-account-tooltip"]')
    expect(tooltip.text()).toContain('0.065x')
    expect(tooltip.text()).not.toContain('1.50x')
    expect(tooltip.text()).toContain('https://relay.llmfree.work')
  })

  it('shows dash when the account has no upstream billing probe', async () => {
    accountApiMocks.getById.mockResolvedValue({
      id: 12,
      name: 'oauth-a',
      rate_multiplier: 1.5,
      credentials: { base_url: 'https://api.openai.com' },
    })

    const wrapper = mount(UsageTable, {
      props: {
        data: [{
          request_id: 'req-account-no-probe',
          model: 'gpt-5.4',
          account: { id: 12, name: 'oauth-a' },
        }],
        loading: false,
        columns: [{ key: 'account', label: 'Account' }],
      },
      global: {
        stubs: {
          DataTable: DataTableAccountStub,
          EmptyState: true,
          Icon: true,
          Teleport: TeleportStub,
        },
      },
    })

    await wrapper.get('button').trigger('mouseenter')
    await flushPromises()

    const tooltip = wrapper.get('[data-testid="usage-account-tooltip"]')
    expect(tooltip.text()).toContain('-')
    expect(tooltip.text()).not.toContain('1.50x')
    expect(tooltip.text()).toContain('https://api.openai.com')
  })
})

describe('admin UsageTable user notes', () => {
  const TeleportStub = { template: '<div><slot /></div>' }

  beforeEach(() => {
    userApiMocks.getById.mockReset()
    accountApiMocks.getById.mockReset()
  })

  it('shows notes instead of email when the user has notes', () => {
    const wrapper = mount(UsageTable, {
      props: {
        data: [{
          request_id: 'req-user-notes',
          model: 'claude-3',
          user_id: 8,
          user: { id: 8, email: 'alice@example.com', notes: '张三' },
        }],
        loading: false,
        columns: [{ key: 'user', label: 'User' }],
      },
      global: {
        stubs: {
          DataTable: DataTableStubWithUser,
          EmptyState: true,
          Icon: true,
          Teleport: TeleportStub,
        },
      },
    })

    expect(wrapper.text()).toContain('张三')
    expect(wrapper.text()).not.toContain('alice@example.com')
    expect(userApiMocks.getById).not.toHaveBeenCalled()
  })

  it('keeps email when notes are empty', () => {
    const wrapper = mount(UsageTable, {
      props: {
        data: [{
          request_id: 'req-user-no-notes',
          model: 'claude-3',
          user_id: 9,
          user: { id: 9, email: 'bob@example.com', notes: '' },
        }],
        loading: false,
        columns: [{ key: 'user', label: 'User' }],
      },
      global: {
        stubs: {
          DataTable: DataTableStubWithUser,
          EmptyState: true,
          Icon: true,
          Teleport: TeleportStub,
        },
      },
    })

    expect(wrapper.text()).toContain('bob@example.com')
    expect(userApiMocks.getById).not.toHaveBeenCalled()
  })

  it('loads notes from the admin user API when the usage payload omits them', async () => {
    userApiMocks.getById.mockResolvedValue({
      id: 10,
      email: 'carol@example.com',
      notes: 'Carol 备注',
    })

    const wrapper = mount(UsageTable, {
      props: {
        data: [{
          request_id: 'req-user-lookup',
          model: 'claude-3',
          user_id: 10,
          user: { id: 10, email: 'carol@example.com' },
        }],
        loading: false,
        columns: [{ key: 'user', label: 'User' }],
      },
      global: {
        stubs: {
          DataTable: DataTableStubWithUser,
          EmptyState: true,
          Icon: true,
          Teleport: TeleportStub,
        },
      },
    })

    await flushPromises()

    expect(userApiMocks.getById).toHaveBeenCalledWith(10, true)
    expect(wrapper.text()).toContain('Carol 备注')
    expect(wrapper.text()).not.toContain('carol@example.com')
  })
})


describe('Google Search cost details', () => {
  it('shows observed query count, base search fee, and the final debit', async () => {
    const row = { ...baseImageRow, billing_mode: 'token', image_count: 0, search_count: 2, search_cost: 0.0392, rate_multiplier: 1.75, total_cost: 0.0392, actual_cost: 0.0686 }
    const wrapper = mount(UsageTable, {
      props: { data: [row], loading: false, columns: [] },
      global: { stubs: { DataTable: DataTableStub, EmptyState: true, Icon: true, Teleport: true } },
    })
    const triggers = wrapper.findAll('.group.relative')
    await triggers[triggers.length - 1].trigger('mouseenter')
    expect(wrapper.text()).toContain('Search cost (before rate) (2)')
    expect(wrapper.text()).toContain('$0.03920000')
    expect(wrapper.text()).toContain('$0.06860000')
    wrapper.unmount()
  })
})

describe('admin UsageTable username column', () => {
  const DataTableStubWithUsername = {
    props: ['data'],
    template: `
      <div>
        <div v-for="row in data" :key="row.request_id" :data-request-id="row.request_id">
          <slot name="cell-username" :row="row" />
        </div>
      </div>
    `,
  }

  it('renders trimmed username when present and falls back to "-" when empty or missing', () => {
    const wrapper = mount(UsageTable, {
      props: {
        data: [
          { ...baseImageRow, request_id: 'req-with-username', user_id: 1, user: { id: 1, email: 'alice@test.com', username: '  Alice  ' } },
          { ...baseImageRow, request_id: 'req-empty-username', user_id: 2, user: { id: 2, email: 'bob@test.com', username: '   ' } },
          { ...baseImageRow, request_id: 'req-no-user', user_id: 3 },
        ],
        loading: false,
        columns: [{ key: 'username', label: 'Username' }],
      },
      global: {
        stubs: {
          DataTable: DataTableStubWithUsername,
          EmptyState: true,
          Icon: true,
          Teleport: true,
        },
      },
    })

    expect(wrapper.get('[data-request-id="req-with-username"]').text()).toBe('Alice')
    expect(wrapper.get('[data-request-id="req-empty-username"]').text()).toBe('-')
    expect(wrapper.get('[data-request-id="req-no-user"]').text()).toBe('-')
  })
})


describe('persisted effect details', () => {
  it('batches item metadata and shows saved before/after costs without recalculation', async () => {
    effectApiMocks.fetchUsageItemMetadata.mockResolvedValue([{ id: 7, name: 'Discount', cover_asset: 'cover', active_asset: 'active' }])
    const effect = { effect_id: 'cost', event_id: 'event', kind: 'cost' as const, item_id: 7, value: '-$0.02', cost_before: '0.10000000', cost_after: '0.08000000', remaining_credit: '0.98000000' }
    const row = { ...baseImageRow, request_id: 'discounted', actual_cost: 0.08, effects: [effect] }
    const wrapper = mount(UsageTable, {
      props: { data: [row, { ...row, request_id: 'discounted-2' }], columns: [] },
      global: { stubs: { DataTable: DataTableStub, EmptyState: true, Icon: true, Teleport: true } },
    })
    await flushPromises()
    expect(effectApiMocks.fetchUsageItemMetadata).toHaveBeenCalledTimes(1)
    expect(effectApiMocks.fetchUsageItemMetadata).toHaveBeenCalledWith([7])
    const triggers = wrapper.findAll('.group.relative')
    await triggers[triggers.length - 1].trigger('mouseenter')
    await nextTick()
    const detail = wrapper.get('[data-testid="usage-effect-details"]')
    expect(detail.text()).toContain('$0.10000000')
    expect(detail.text()).toContain('$0.08000000')
    expect(detail.text()).toContain('-$0.02')
    expect(detail.text()).toContain('$0.98000000')
    expect(wrapper.text()).toContain('$0.080000')
    expect(row.actual_cost).toBe(0.08)
    wrapper.unmount()
  })
})
