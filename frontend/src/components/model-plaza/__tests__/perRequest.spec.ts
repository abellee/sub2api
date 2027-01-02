import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import type { ModelPlazaGroup, PlazaModel } from '@/api/modelPlaza'
import { createDevModelPlazaResponse } from '@/api/modelPlazaMock'
import { buildModelPlazaEntries } from '../modelPlaza'
import ModelPlazaContent from '../ModelPlazaContent.vue'

const { getModelPlaza, getCategories, createKey, showSuccess, showError } = vi.hoisted(() => ({ getModelPlaza: vi.fn(), getCategories: vi.fn(), createKey: vi.fn(), showSuccess: vi.fn(), showError: vi.fn() }))
vi.mock('@/api/modelPlaza', () => ({ modelPlazaAPI: { getModelPlaza } }))
const getAvailable = vi.hoisted(() => vi.fn().mockResolvedValue([]))
vi.mock('@/api/groups', () => ({ getCategories, getAvailable }))
vi.mock('@/api/keys', () => ({ keysAPI: { create: createKey } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess, showError }) }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: vi.fn() }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ locale: { value: 'zh' }, t: (key: string) => key }) }))

function requestModel(name = 'gemini-flash', platform = 'gemini', price: number | null = 0.025): PlazaModel {
  return {
    name, platform,
    pricing: {
      billing_mode: 'per_request', input_price: null, output_price: null,
      cache_write_price: null, cache_read_price: null, per_request_price: price, intervals: [],
    },
    official_pricing: {
      input_price: 2e-6, output_price: 10e-6, cache_write_price: null, cache_read_price: 0.5e-6,
    },
  }
}

function group(models: PlazaModel[]): ModelPlazaGroup {
  return {
    ...createDevModelPlazaResponse().groups[0],
    platform: models[0].platform, models,
    rate_multiplier: 0.2, user_rate_multiplier: 0.4,
    image_rate_independent: true, image_rate_multiplier: 0.01,
    video_rate_independent: true, video_rate_multiplier: 0.01,
  }
}

function tier(price: number | null, min = 0, max: number | null = null, label = '') {
  return {
    min_tokens: min, max_tokens: max, tier_label: label,
    input_price: null, output_price: null, cache_write_price: null, cache_read_price: null,
    per_request_price: price,
  }
}

describe('per-request model prices', () => {
  it.each([
    ['gemini', 'gemini-flash'], ['google', 'gemini-pro'], ['openai', 'gpt-5'],
    ['anthropic', 'claude-sonnet'], ['grok', 'grok-4'], ['deepseek', 'deepseek-chat'],
    ['kimi', 'kimi-k2'], ['zhipu', 'glm-5'], ['minimax', 'minimax-m2'],
    ['doubao', 'doubao-pro'], ['custom', 'unknown-model'],
    ['openai', 'gpt-image-1'], ['grok', 'grok-imagine-image'], ['grok', 'grok-imagine-video'],
  ])('uses the configured billing mode for %s / %s', (platform, name) => {
    const [entry] = buildModelPlazaEntries([group([requestModel(name, platform)])])
    expect(entry).toMatchObject({
      kind: 'per_request', rateMultiplier: 0.4, input: null, output: null, cache: null,
      tiers: [{ label: '', original: '0.025' }], tokenTiers: [], officialTokenTiers: [],
    })
  })

  it('preserves default and context tier prices, including free tiers', () => {
    const model = requestModel()
    model.pricing!.intervals = [tier(0, 0, 128000), tier(0.05, 128000), tier(null)]
    const [entry] = buildModelPlazaEntries([group([model])])
    expect(entry.tiers).toEqual([
      { label: '', original: '0.025' },
      { label: '<=128K', original: '0' },
      { label: '>128K', original: '0.05' },
    ])
  })

  it('keeps labeled tiers without requiring a default price', () => {
    const model = requestModel('custom-audio', 'custom', null)
    model.pricing!.intervals = [tier(0.001, 0, null, 'realtime')]
    expect(buildModelPlazaEntries([group([model])])[0].tiers)
      .toEqual([{ label: 'realtime', original: '0.001' }])
  })

  it('distinguishes a free request from a missing price without using official token prices', () => {
    const entries = buildModelPlazaEntries([group([
      requestModel('free', 'gemini', 0), requestModel('missing', 'gemini', null),
    ])])
    expect(entries[0].tiers).toEqual([{ label: '', original: '0' }])
    expect(entries[1].tiers).toEqual([{ label: '', original: null }])
    expect(entries[1].input).toBeNull()
  })
})

describe('shared model plaza', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getCategories.mockResolvedValue({ categories: [], assignments: {} })
  })
  afterEach(() => vi.useRealTimers())

  it.each(['console', 'home'] as const)('groups prices and searches by manual series on %s', async variant => {
    const models = [
      { ...requestModel('one'), series: '编程' },
      { ...requestModel('two'), series: '编程' },
      { ...requestModel('three'), series: 'Chat' },
      requestModel('other'),
    ]
    getModelPlaza.mockResolvedValue({ groups: [group(models)] })
    const wrapper = mount(ModelPlazaContent, { props: { variant } })
    try {
      await flushPromises()
      expect(wrapper.findAll('.series-title').map(h => h.text().replace(/\s/g, '')))
        .toEqual(['编程2', 'Chat1', 'common.unassignedModels1'])
      expect(wrapper.findAll('.model-plaza-table__name')).toHaveLength(4)
      await wrapper.get('[role="searchbox"]').setValue('编程')
      expect(wrapper.findAll('.series-title')).toHaveLength(1)
      expect(wrapper.findAll('.model-plaza-table__name').map(e => e.text()).sort()).toEqual(['one', 'two'])
      await wrapper.get('[role="searchbox"]').setValue('three')
      expect(wrapper.get('.series-title').text()).toContain('Chat')
      expect(wrapper.findAll('.model-plaza-table__name')).toHaveLength(1)
      await wrapper.get('[role="searchbox"]').setValue('')
      expect(wrapper.findAll('.stacked-pricing tbody tr.paid')).toHaveLength(4)
    } finally {
      wrapper.unmount()
    }
  })

  it('shows precise request prices, defaults, free tiers and missing prices in the public table', async () => {
    const paid = requestModel()
    paid.pricing!.intervals = [tier(0.05, 128000)]
    getModelPlaza.mockResolvedValue({ groups: [group([
      paid, requestModel('free', 'gemini', 0), requestModel('missing', 'gemini', null),
      requestModel('tiny', 'gemini', 0.000001), requestModel('deepseek-chat', 'deepseek'),
    ])] })
    const wrapper = mount(ModelPlazaContent, { props: { variant: 'home', language: 'zh' } })
    try {
      await flushPromises()
      expect(wrapper.findAll('.stacked-pricing tbody tr.official')).toHaveLength(5)
      const rows = wrapper.findAll('.stacked-pricing tbody tr.paid')
      expect(rows).toHaveLength(5)
      const text = rows.map(row => row.get('td').text())
      expect(text).toEqual(expect.arrayContaining([
        expect.stringContaining('$0.00'), '-', expect.stringContaining('$0.0000004'), expect.stringContaining('¥0.01'),
      ]))
      const tiered = text.find(row => row.includes('>128K'))
      expect(tiered).toContain('modelPlaza.table.defaultPrice')
      expect(tiered).toContain('$0.01')
      expect(tiered).toContain('$0.02')
      expect(wrapper.find('.model-plaza__card, .model-plaza__view-toggle, .model-plaza__source').exists()).toBe(false)
      expect(wrapper.find('.model-plaza-table__logo-wrap').exists()).toBe(false)
      expect(wrapper.emitted('timestamp')?.at(-1)?.[0]).toContain('数据更新时间')
      await wrapper.setProps({ language: 'en' })
      expect(wrapper.emitted('timestamp')?.at(-1)?.[0]).toContain('Data updated')
      expect(wrapper.find('.model-plaza__pricing-alert').exists()).toBe(false)
      const info = wrapper.get('.plaza-pricing-info')
      expect(info.text()).toContain('Data updated')
      expect(document.querySelector('.pricing-note')).toBeNull()
      await info.get('button[aria-label="Pricing note"]').trigger('click')
      expect(document.querySelector('[role="dialog"] .modal-title')?.textContent).toContain('Pricing note')
      expect(document.querySelector('.pricing-note')?.textContent).toContain('Model prices are synchronized')
      expect(document.querySelectorAll('.pricing-note a[target="_blank"]')).toHaveLength(8)
      document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
      await vi.waitFor(() => expect(document.querySelector('.pricing-note')).toBeNull())
    } finally {
      wrapper.unmount()
    }
  })

  it.each(['console', 'home'] as const)('filters by category, provider and series together on %s', async variant => {
    const makeGroup = (id: number, platform: string, category?: string) => ({
      ...group([{ ...requestModel('model-' + id, platform), series: '系列' + id }]),
      id, name: 'Group ' + id, category_id: category, category_name: category,
    })
    getModelPlaza.mockResolvedValue({ groups: [
      makeGroup(1, 'openai', '对话'), makeGroup(2, 'gemini', '对话'),
      makeGroup(3, 'openai', '绘图'), makeGroup(4, 'kimi'),
    ] })
    const wrapper = mount(ModelPlazaContent, { props: { variant } })
    try {
      await flushPromises()
      const category = wrapper.get('.model-plaza__category-filter')
      const choose = async (label: string) => {
        await category.get('.select-trigger').trigger('click')
        const options = Array.from(document.querySelectorAll<HTMLElement>('[role="listbox"] .select-option'))
        expect(options.map(item => item.textContent?.trim())).toEqual(['全部分类', '对话', '绘图', '未分类'])
        options.find(item => item.textContent?.trim() === label)!.click()
        await vi.waitFor(() => expect(document.querySelector('[role="listbox"]')).toBeNull())
      }
      const names = () => wrapper.findAll('.model-plaza__console-group-name').map(item => item.text())
      await wrapper.get('[aria-label="OpenAI"]').trigger('click')
      await choose('对话')
      expect(names()).toEqual(['Group 1'])
      expect(wrapper.findAll('[role="radio"]')).toHaveLength(2)
      await wrapper.get('[role="searchbox"]').setValue('系列2')
      expect(names()).toEqual([])
      await wrapper.get('[aria-label="Gemini"]').trigger('click')
      expect(names()).toEqual(['Group 2'])
      await wrapper.get('[role="searchbox"]').setValue('')
      await choose('绘图')
      expect(names()).toEqual(['Group 3'])
      expect(wrapper.get('.stacked-pricing').text()).toContain('model-3')
      await choose('未分类')
      expect(names()).toEqual(['Group 4'])
      await category.get('.select-clear').trigger('click')
      expect(names()).toHaveLength(4)
    } finally {
      wrapper.unmount()
    }
  })

  it('shows public categories without a create-key link for guests', async () => {
    const groups = ['kimi', 'zhipu'].map((platform, id) => ({
      ...group([requestModel(platform + '-test', platform)]), id: id + 1, name: platform,
      category_id: platform, category_name: platform + ' category', category_sort_order: id,
    }))
    getModelPlaza.mockResolvedValue({ groups })
    const wrapper = mount(ModelPlazaContent, { props: { variant: 'home' } })
    try {
      await flushPromises()
      expect(getCategories).not.toHaveBeenCalled()
      expect(getAvailable).not.toHaveBeenCalled()
      expect(wrapper.findAll('.model-plaza__console-category-heading').map(h => h.text()))
        .toEqual(['zhipu category', 'kimi category'])
      const grid = wrapper.get('.model-plaza__provider-grid')
      expect(grid.findAll('svg[data-provider]')).toHaveLength(2)
      expect(grid.find('[aria-checked="true"]').exists()).toBe(false)
      await grid.get('[aria-label="智谱 GLM"]').trigger('click')
      expect(wrapper.findAll('.model-plaza__console-group')).toHaveLength(1)
      expect(wrapper.get('.model-plaza__console-detail-title svg').attributes('data-provider')).toBe('zhipu')
      await grid.get('[aria-label="Kimi"]').trigger('click')
      expect(grid.findAll('[aria-checked="true"]')).toHaveLength(1)
      expect(wrapper.get('.stacked-pricing').text()).toContain('kimi-test')
      expect(wrapper.find('.model-plaza__create-key').exists()).toBe(false)
      expect(createKey).not.toHaveBeenCalled()
      await grid.get('[aria-label="Kimi"]').trigger('click')
      expect(wrapper.findAll('.model-plaza__console-group')).toHaveLength(2)
      await wrapper.get('[role="searchbox"]').setValue('zhipu-test')
      expect(wrapper.get('.model-plaza__console-detail-title').text()).toBe('zhipu')
      expect(wrapper.get('.stacked-pricing').text()).toContain('zhipu-test')
    } finally {
      wrapper.unmount()
    }
  })

  it('shows the requested website group without a create-key button for signed-in users', async () => {
    const groups = [1, 2].map(id => ({
      ...group([requestModel()]), id, name: 'Group ' + id, category_id: 'a', category_name: 'A',
      created_at: '2026-01-01T00:00:00Z',
    }))
    getModelPlaza.mockResolvedValue({ groups })
    const wrapper = mount(ModelPlazaContent, { props: { variant: 'home', authenticated: true, initialGroupId: 2 } })
    try {
      await flushPromises()
      expect(wrapper.get('.model-plaza__console-detail-title').text()).toBe('Group 2')
      expect(wrapper.find('.model-plaza__create-key').exists()).toBe(false)
      expect(createKey).not.toHaveBeenCalled()
    } finally {
      wrapper.unmount()
    }
  })

  it('shows the categorized console menu, selected group pricing, and no view switch', async () => {
    const pricedGroup = group([requestModel('gemini-flash')])
    pricedGroup.name = 'Gemini 标准组'
    pricedGroup.description = '分组备注内容'
    getCategories.mockResolvedValue({
      categories: [{ id: 'chat', name: '对话模型', sort_order: 1 }],
      assignments: { [String(pricedGroup.id)]: 'chat' },
    })
    getModelPlaza.mockResolvedValue({ groups: [pricedGroup] })
    const wrapper = mount(ModelPlazaContent, {
      props: { variant: 'console' },
      global: { stubs: { Select: true } },
    })
    try {
      await flushPromises()
      expect(wrapper.find('.model-plaza__console-layout').exists()).toBe(true)
      expect(wrapper.findAll('[role="radio"]')).toHaveLength(1)
      expect(wrapper.find('[role="radio"]').attributes('aria-checked')).toBe('false')
      expect(wrapper.find('.model-plaza__console-category').text()).toContain('对话模型')
      expect(wrapper.find('.model-plaza__console-group.sidebar-link-active').text()).toContain('Gemini 标准组')
      expect(wrapper.emitted('timestamp')?.at(-1)?.[0]).toContain('数据更新时间')
      expect(wrapper.find('.model-plaza__view-toggle').exists()).toBe(false)
      expect(wrapper.find('.model-plaza__source').exists()).toBe(false)
      expect(wrapper.get('.pricing-description').text()).toBe(pricedGroup.description)
      expect(wrapper.get('.stacked-pricing').text()).toContain('gemini-flash')
      expect(wrapper.find('.model-plaza__console-group-count').text()).toContain('1')
      expect(wrapper.find('.model-plaza__console-provider small').exists()).toBe(false)
      expect(wrapper.find('.model-plaza__console-provider-check').exists()).toBe(false)
      expect(wrapper.get('.model-plaza__console-table-heading').text()).toContain('Gemini 标准组')
      expect(wrapper.get('.model-plaza__console-table-heading').find('.model-plaza__create-key').exists()).toBe(true)
      expect(wrapper.find('.model-plaza__console-select-all').exists()).toBe(false)
      await wrapper.find('[role="radio"]').trigger('click')
      expect(wrapper.find('[role="radio"]').attributes('aria-checked')).toBe('true')
      await wrapper.find('[role="radio"]').trigger('click')
      expect(wrapper.find('[role="radio"]').attributes('aria-checked')).toBe('false')
      createKey.mockResolvedValueOnce({ key: 'sk-12345678901234567890abcdefghij' })
      await wrapper.find('.model-plaza__create-key').trigger('click')
      await flushPromises()
      expect(createKey).toHaveBeenCalledWith('Gemini 标准组 密钥', pricedGroup.id)
      expect(document.body.querySelector('.model-plaza__created-key-row code')?.textContent).toBe('sk-123...ghij')
      expect(document.body.querySelector('.model-plaza__created-key-panel p')?.textContent).toContain('API 密钥页面')
      expect(document.body.querySelector('.model-plaza__created-key-row .model-plaza__created-key-copy')).not.toBeNull()
      expect(document.body.querySelector('.model-plaza__created-key-row')?.textContent).toContain('复制密钥')
      expect(document.body.querySelector('.modal-footer')).toBeNull()
    } finally {
      wrapper.unmount()
    }
  })

  it('matches the admin category order and keeps uncategorized groups last', async () => {
    const groupA = { ...group([requestModel('model-a')]), id: 701, name: 'Group A', sort_order: 2 }
    const groupB = { ...group([requestModel('model-b')]), id: 702, name: 'Group B', sort_order: 1 }
    const groupC = { ...groupA, id: 703, name: 'Group C', sort_order: 1 }
    const other = { ...groupB, id: 704, name: 'Other', sort_order: 0 }
    getCategories.mockResolvedValue({
      categories: [
        { id: 'late', name: '后置分类', sort_order: 0 },
        { id: 'early', name: '前置分类', sort_order: 20 },
      ],
      assignments: { '701': 'early', '702': 'late', '703': 'early' },
    })
    getModelPlaza.mockResolvedValue({ groups: [groupA, other, groupB, groupC] })
    const wrapper = mount(ModelPlazaContent, {
      props: { variant: 'console' },
      global: { stubs: { Select: true } },
    })
    try {
      await flushPromises()
      expect(wrapper.findAll('.model-plaza__console-category-heading').map((heading) => heading.text()))
        .toEqual(['前置分类', '后置分类', '未分类'])
      expect(wrapper.findAll('.model-plaza__console-group-name').map((item) => item.text()))
        .toEqual(['Group C', 'Group A', 'Group B', 'Other'])
      expect(wrapper.get('.model-plaza__console-detail-title').text()).toBe('Group C')
    } finally {
      wrapper.unmount()
    }
  })

  it('fills missing creation dates only for matching console groups on an older backend', async () => {
    const base = group([requestModel()])
    getModelPlaza.mockResolvedValue({ groups: [{ ...base, id: 21, name: 'Visible' }] })
    getCategories.mockResolvedValue({ categories: [], assignments: {} })
    getAvailable.mockResolvedValueOnce([
      { id: 21, created_at: new Date().toISOString() },
      { id: 99, created_at: new Date().toISOString() },
    ])
    const wrapper = mount(ModelPlazaContent)
    try {
      await flushPromises()
      expect(wrapper.findAll('.model-plaza__console-group')).toHaveLength(1)
      expect(wrapper.get('.model-plaza__console-group').find('.new-group-badge').exists()).toBe(true)
    } finally {
      wrapper.unmount()
    }
  })

  it.each(['console', 'home'] as const)('expires new badges at 72 hours on %s without a reload', async (variant) => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-18T04:00:00Z'))
    const base = group([requestModel()])
    getCategories.mockResolvedValue({ categories: [], assignments: {} })
    getModelPlaza.mockResolvedValue({ groups: [
      { ...base, id: 1, name: 'Other', created_at: '2026-10-12T00:00:00Z' },
      { ...base, id: 2, name: 'Old', created_at: '2026-12-15T12:00:00+08:00', category_sort_order: 0 },
      { ...base, id: 3, name: 'Recent', created_at: '2026-12-15T12:00:01+08:00', category_sort_order: 20 },
    ] })
    getAvailable.mockClear()
    const wrapper = mount(ModelPlazaContent, { props: { variant } })
    try {
      await flushPromises()
      expect(getAvailable).not.toHaveBeenCalled()
      const rows = wrapper.findAll('.model-plaza__console-group')
      expect(rows).toHaveLength(3)
      expect(rows[0].text()).toContain('Recent')
      expect(rows[0].find('.new-group-badge').exists()).toBe(true)
      expect(wrapper.findAll('.new-group-badge')).toHaveLength(1)
      await vi.advanceTimersByTimeAsync(1000)
      expect(wrapper.find('.new-group-badge').exists()).toBe(false)
    } finally {
      wrapper.unmount()
    }
  })

  it.each(['console', 'home'] as const)('keeps compact brand selection and pricing in sync on %s', async (variant) => {
    const gemini = group([requestModel()])
    const openai = { ...group([requestModel('gpt-test', 'openai')]), id: gemini.id + 1, name: 'OpenAI' }
    getCategories.mockResolvedValue({ categories: [], assignments: {} })
    getModelPlaza.mockResolvedValue({ groups: [gemini, openai] })
    const wrapper = mount(ModelPlazaContent, { props: { variant } })
    try {
      await flushPromises()
      const sidebar = wrapper.get('.model-plaza__console-sidebar')
      const panel = sidebar.element as HTMLElement
      panel.style.height = '120px'
      panel.scrollTop = 250
      await sidebar.trigger('scroll')
      const compact = sidebar.get('.model-plaza__provider-strip')
      expect(compact.findAll('button')).toHaveLength(2)
      expect(compact.text()).toBe('')
      await compact.get('[aria-label="OpenAI"]').trigger('click')
      expect(wrapper.get('.model-plaza__console-detail-title').text()).toBe('OpenAI')
      expect(wrapper.get('.stacked-pricing').text()).toContain('gpt-test')
      expect(sidebar.findAll('.model-plaza__console-group')).toHaveLength(1)
      panel.scrollTop = 0
      await sidebar.trigger('scroll')
      expect(sidebar.classes()).not.toContain('is-compact')
      await vi.waitFor(() => expect(sidebar.find('.model-plaza__provider-strip').exists()).toBe(false))
      expect(sidebar.get('.model-plaza__provider-grid [aria-label="OpenAI"]').attributes('aria-checked')).toBe('true')
    } finally {
      wrapper.unmount()
    }
  })

  it('applies the selected time period multiplier to request prices', async () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date('2026-11-08T04:00:00Z'))
    const model = requestModel()
    model.time_pricing = {
      timezone: 'Asia/Shanghai', periods: [{ start_time: '10:00', end_time: '14:00', multiplier: 0.5 }],
    }
    getModelPlaza.mockResolvedValue({ groups: [group([model])] })
    const wrapper = mount(ModelPlazaContent, { props: { variant: 'home' }, global: { stubs: { ModelIcon: true, Select: true } } })
    try {
      await flushPromises()
      expect(wrapper.get('.stacked-pricing tr.paid').text()).toContain('$0.005')
      wrapper.getComponent({ name: 'Select' }).vm.$emit('update:modelValue', 'standard')
      await flushPromises()
      expect(wrapper.get('.stacked-pricing tr.paid').text()).toContain('$0.01')
    } finally {
      wrapper.unmount()
    }
  })
})
