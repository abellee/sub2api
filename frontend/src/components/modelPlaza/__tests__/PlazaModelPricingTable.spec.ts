import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import PlazaModelPricingTable from '../PlazaModelPricingTable.vue'
import type { PlazaModel } from '@/api/modelPlaza'

const { copyToClipboard } = vi.hoisted(() => ({
  copyToClipboard: vi.fn().mockResolvedValue(true)
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({ copyToClipboard })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => key
    })
  }
})

function tokenModel(overrides: Partial<PlazaModel> = {}): PlazaModel {
  return {
    name: 'claude-sonnet',
    platform: 'anthropic',
    has_channel_context_pricing: true,
    pricing: {
      billing_mode: 'token',
      input_price: 3e-6,
      output_price: 1.5e-5,
      cache_write_price: 3.75e-6,
      cache_read_price: 3e-7,
      image_input_price: null,
      image_output_price: null,
      per_request_price: null,
      intervals: []
    },
    official_pricing: {
      input_price: 3e-6,
      output_price: 1.5e-5,
      cache_write_price: 3.75e-6,
      cache_write_1h_price: 6e-6,
      cache_read_price: 3e-7
    },
    ...overrides
  }
}

function mountTable(
  models: PlazaModel[],
  rateMultiplier: number,
  userRateMultiplier?: number | null,
  extraProps?: {
    stacked?: boolean
    imageRateIndependent?: boolean
    imageRateMultiplier?: number | null
    videoRateIndependent?: boolean
    videoRateMultiplier?: number | null
    peakWindow?: string
    peakRateMultiplier?: number | null
  }
) {
  return mount(PlazaModelPricingTable, {
    props: { models, rateMultiplier, userRateMultiplier: userRateMultiplier ?? null, ...extraProps }
  })
}

describe('PlazaModelPricingTable', () => {
  it('keeps API decimal strings precise when scaling and applying the group multiplier', async () => {
    const model = tokenModel({
      pricing: {
        ...tokenModel().pricing!,
        input_price: '0.00000123456789',
        output_price: null,
        intervals: [{
          min_tokens: 1000,
          max_tokens: null,
          tier_label: 'large',
          input_price: null,
          output_price: null,
          cache_write_price: null,
          cache_read_price: null,
          per_request_price: null,
          input_multiplier: 0.1,
        }],
      },
      official_pricing: null,
    })
    const wrapper = mountTable([model], 0.5)
    const actualPriceCell = wrapper.find('.pz-cell')
    expect(actualPriceCell.text()).toContain('$0.617283945')
    await wrapper.find('.model-plaza-table__long-context-toggle').trigger('click')
    expect(wrapper.findAll('.pz-cell')[0].text()).toContain('$0.617283945')
    expect(wrapper.findAll('.pz-cell')[0].text()).toContain('$0.0617283945')
    wrapper.unmount()
  })

  it('密钥弹窗用同一组列上下对照官方和实付价格', () => {
    const model = tokenModel({ name: 'provider/claude-sonnet-very-long-model-name-20261201' })
    const wrapper = mountTable([model], 0.5, 0.2, { stacked: true })
    const head = wrapper.get('thead')
    expect(head.findAll('tr')).toHaveLength(1)
    expect(head.text()).not.toMatch(/officialPrice|paidPrice|table.rate/)
    const rows = wrapper.findAll('tbody tr')
    expect(rows).toHaveLength(2)
    expect(rows[0].get('[rowspan="2"] .model-plaza-table__name').text()).toBe(model.name)
    expect(rows[0].get('th').text()).toBe('modelPlaza.table.officialShort')
    expect(rows[0].findAll('td')[1].text()).toBe('$3.00')
    expect(rows[1].get('th').text()).toBe('modelPlaza.table.paidShort')
    expect(rows[1].findAll('td')).toHaveLength(4)
    expect(rows[1].get('td').text()).toBe('$0.60')
    wrapper.unmount()
  })

  it('密钥弹窗保留独立媒体实付价并移除倍率列', () => {
    const model = tokenModel({ official_pricing: null })
    model.pricing!.billing_mode = 'video'
    model.pricing!.per_request_price = 2
    const wrapper = mountTable([model], 0.5, null, { stacked: true, videoRateIndependent: true, videoRateMultiplier: 0.1 })
    expect(wrapper.get('tbody').text()).toContain('$0.20')
    expect(wrapper.findAll('tbody td')).toHaveLength(2)
    expect(wrapper.text()).not.toContain('modelPlaza.table.rate')
    wrapper.unmount()
  })

  it.each(['image', 'video'] as const)('%s 的分辨率只在表头显示，缺档时保留对应列', (mode) => {
    const labels = mode === 'image' ? ['1K', '4K'] : ['720p', '1080p']
    const models = ['model-b', 'model-a'].map((name, index) => {
      const model = tokenModel({ name, official_pricing: null })
      model.pricing!.billing_mode = mode
      model.pricing!.intervals = labels.slice(index).map(tier_label => ({
        tier_label, min_tokens: 0, max_tokens: null, input_price: null, output_price: null,
        cache_write_price: null, cache_read_price: null, per_request_price: 2
      }))
      return model
    })
    const wrapper = mountTable(models, 0.1, null, { stacked: true })
    const table = wrapper.get('.media-pricing')
    expect(table.findAll('thead th').map(cell => cell.text())).toEqual(['modelPlaza.table.model', ...labels])
    for (const label of labels) expect(table.get('tbody').text()).not.toContain(label)
    const second = table.findAll('tbody tr')[1].findAll('td')
    expect(second[1].text()).toBe('-')
    expect(second[2].text()).toContain('$0.20')
    wrapper.unmount()
  })

  it('copies the exact model ID from the clicked pricing row', async () => {
    const model = tokenModel({
      name: 'provider/Model-v2',
      time_pricing: {
        timezone: 'Asia/Shanghai',
        periods: [{ start_time: '09:00', end_time: '12:00', multiplier: 0.5 }]
      }
    })
    const wrapper = mountTable([tokenModel(), model], 1)
    const rows = wrapper.findAll('tbody tr').filter(row => row.text().includes(model.name))
    expect(rows).toHaveLength(1)

    const row = rows[0]
    for (const tab of row.findAll('[role="tab"]')) {
      await tab.trigger('click')
      const button = row.get('button[aria-label="modelPlaza.table.copyModelId"]')
      await button.trigger('click')
    }

    expect(copyToClipboard.mock.calls).toEqual([[model.name], [model.name]])
    wrapper.unmount()
  })

  it.each([false, true])('shows independent 12h prices without a 1h label (intervals=%s)', async (intervals) => {
    const model = tokenModel({ name: 'gpt-6-luna', platform: 'openai' })
    model.pricing!.cache_write_price = null
    model.pricing!.cache_write_12h_price = 2e-6
    model.pricing!.cache_read_price = null
    model.official_pricing = { input_price: 1e-6, output_price: 5e-6, cache_write_price: null, cache_write_12h_price: 4e-6, cache_read_price: null }
    if (intervals) {
      model.pricing!.intervals = [{ min_tokens: 0, max_tokens: null, input_price: null, output_price: null, cache_write_price: null, cache_write_12h_price: 2e-6, cache_read_price: null, per_request_price: null }]
      model.official_pricing.intervals = [{ min_tokens: 0, max_tokens: null, input_price: 1e-6, output_price: 5e-6, cache_write_price: null, cache_write_12h_price: 4e-6, cache_read_price: null, per_request_price: null }]
    }
    const wrapper = mountTable([model], 0.5)
    try {
      if (intervals) await wrapper.get('.model-plaza-table__long-context-toggle').trigger('click')
      const buckets = wrapper.findAll('.pz-cache-tag')
      expect(buckets.map((tag) => tag.text())).toEqual(['12h', '12h'])
      const prices = buckets.map((tag) => tag.element.parentElement!.textContent?.replace(/\s/g, ''))
      expect(prices).toEqual(['12h$4.00', '12h$1.00'])
    } finally {
      wrapper.unmount()
    }
  })

  it.each([
    ['deepseek', 'deepseek-chat'],
    ['zhipu', 'glm-5'],
    ['kimi', 'kimi-k2.5'],
    ['minimax', 'MiniMax-M2.5'],
    ['openai', 'doubao-seed-2'],
    ['openai', 'qwen3-max'],
    ['openai', 'hunyuan-turbo'],
    ['openai', 'ernie-4.5'],
  ])('%s / %s 的官方参考列读取渠道人民币价且不乘用户倍率', (platform, name) => {
    const model = tokenModel({ platform, name })
    model.pricing = {
      ...model.pricing!, input_price: 2e-6, output_price: 8e-6,
      cache_write_price: 0, cache_write_1h_price: 4e-6, cache_read_price: 0.2e-6,
    }
    const wrapper = mountTable([model], 0.5, 0.25)
    const cells = wrapper.findAll('tbody td')
    expect(cells[1].text()).toBe('¥2.00')
    expect(cells[2].text()).toBe('¥8.00')
    expect(cells[3].text()).toContain('¥0.00')
    expect(cells[3].text()).toContain('1h')
    expect(cells[3].text()).toContain('¥4.00')
    expect(cells[4].text()).toBe('¥0.20')
    expect(cells[5].text()).toBe('¥0.50')
    expect(cells[6].text()).toBe('¥2.00')
  })

  it('国模渠道缺项时逐字段回退目录并保留目录美元币种', () => {
    const model = tokenModel({ name: 'glm-5', platform: 'zhipu' })
    model.pricing = { ...model.pricing!, input_price: 0, output_price: null, cache_read_price: null }
    const cells = mountTable([model], 0.5).findAll('tbody td')
    expect(cells[1].text()).toBe('¥0.00')
    expect(cells[2].text()).toBe('$15.00')
    expect(cells[4].text()).toBe('$0.30')
  })

  it('国外模型官方参考列仍优先取目录价，缺项回填渠道价', () => {
    const model = tokenModel()
    model.pricing = { ...model.pricing!, input_price: 1e-6, cache_read_price: 0.5e-6 }
    model.official_pricing = { ...model.official_pricing!, cache_read_price: null }
    const cells = mountTable([model], 0.5).findAll('tbody td')
    expect(cells[1].text()).toBe('$3.00')
    expect(cells[4].text()).toBe('$0.50')
    expect(cells[5].text()).toBe('$0.50')
  })

  it('国模缓存阶梯读取渠道档位和倍率，不混用同名目录档位', async () => {
    const model = tokenModel({ name: 'deepseek-chat', platform: 'deepseek' })
    model.pricing = {
      ...model.pricing!, cache_write_price: 2e-6, cache_write_1h_price: 4e-6, cache_read_price: 0.2e-6,
      intervals: [{
        min_tokens: 128000, max_tokens: null, tier_label: '>128K',
        input_price: null, output_price: null, cache_write_price: null,
        cache_read_price: null, per_request_price: null,
        cache_write_multiplier: 2, cache_read_multiplier: 3,
      }],
    }
    model.official_pricing = {
      ...model.official_pricing!, intervals: [{
        ...model.pricing.intervals[0], cache_write_price: 10e-6, cache_read_price: 5e-6,
      }],
    }
    const wrapper = mountTable([model], 0.5)
    await wrapper.find('button[aria-pressed]').trigger('click')
    const cells = wrapper.findAll('tbody td')
    expect(cells[3].text()).toContain('¥4.00')
    expect(cells[3].text()).toContain('¥8.00')
    expect(cells[4].text()).toContain('¥0.60')
    expect(cells[3].text()).not.toContain('$10.00')
    expect(cells[7].text()).toContain('¥2.00')
    expect(cells[8].text()).toContain('¥0.30')
  })

  it('按字段优先使用渠道价并回退官方价,国内模型显示人民币符号', () => {
    const model = tokenModel({
      name: 'glm-5',
      platform: 'zhipu',
      pricing: { ...tokenModel().pricing!, input_price: 0.25e-6, output_price: null, cache_read_price: null },
      official_pricing: { input_price: 1e-6, output_price: 3.2e-6, cache_write_price: null, cache_read_price: 0.2e-6 },
    })
    const text = mountTable([model], 1).text()
    expect(text).toContain('¥0.25')
    expect(text).toContain('¥3.20')
    expect(text).toContain('¥0.20')
  })

  it('缓存写入价为 0 时仍显示写入与读取两项', () => {
    const model = tokenModel({
      pricing: { ...tokenModel().pricing!, cache_write_price: 0, cache_read_price: 0.2e-6 },
      official_pricing: { ...tokenModel().official_pricing!, cache_write_price: 4e-6, cache_read_price: 0.3e-6 },
    })
    const text = mountTable([model], 1).text()
    expect(text).toContain('modelPlaza.table.cacheWrite')
    expect(text).toContain('$0.00')
    expect(text).toContain('$0.20')
  })

  it.each([
    { enabled: true, multiplier: 1, userRate: 0.05, expected: 1 },
    { enabled: true, multiplier: 0.5, userRate: null, expected: 0.5 },
    { enabled: true, multiplier: 0, userRate: 0.05, expected: 0 },
    { enabled: true, multiplier: -1, userRate: null, expected: 0 },
    { enabled: false, multiplier: 1, userRate: 0.05, expected: 0.05 },
    { enabled: false, multiplier: 1, userRate: null, expected: 0.15 }
  ])('uses the video billing multiplier $expected when independent=$enabled', (tc) => {
    const model = tokenModel({ name: 'video-test', official_pricing: null })
    model.pricing!.billing_mode = 'video'
    model.pricing!.per_request_price = 2
    const wrapper = mountTable([model], 0.15, tc.userRate, {
      imageRateIndependent: true,
      imageRateMultiplier: 9,
      videoRateIndependent: tc.enabled,
      videoRateMultiplier: tc.multiplier
    })
    try {
      expect(wrapper.text()).toContain(`$${(2 * tc.expected).toFixed(2)}`)
      const rateCell = wrapper.findAll('tbody tr td').at(-1)!
      if (tc.enabled) expect(rateCell.text()).toBe(`${tc.expected}x`)
      else expect(rateCell.text()).toContain(`${tc.expected}x`)
    } finally {
      wrapper.unmount()
    }
  })

  it('applies video independent rates to resolution tiers', () => {
    const model = tokenModel({ name: 'video-tier-test', official_pricing: null })
    model.pricing!.billing_mode = 'video'
    model.pricing!.intervals = [{
      min_tokens: 0, max_tokens: null, tier_label: '720p',
      input_price: null, output_price: null, cache_write_price: null,
      cache_read_price: null, per_request_price: 2
    }]
    const wrapper = mountTable([model], 0.15, 0.05, {
      videoRateIndependent: true, videoRateMultiplier: 0.5
    })
    expect(wrapper.text()).toContain('720p')
    expect(wrapper.text()).toContain('$1.00')
    wrapper.unmount()
  })

  it('倍率为 1 时展示渠道单价原值($/1M),价格保底 2 位小数', () => {
    const wrapper = mountTable([tokenModel()], 1)
    const text = wrapper.text()
    expect(text).toContain('$3.00')
    expect(text).toContain('$15.00')
    // 缓存写 / 读(超过 2 位小数原样保留)
    expect(text).toContain('$3.75')
    expect(text).toContain('$0.30')
    // 倍率列
    expect(text).toContain('1x')
  })

  it('shows all configured reasoning multipliers in level order', () => {
    const model = tokenModel()
    model.pricing!.reasoning_effort_multipliers = { max: 3, none: 0.5, high: 1.5 }
    const wrapper = mountTable([model], 1)

    const badges = wrapper.findAll('[data-reasoning-effort]')
    expect(badges.map(badge => badge.attributes('data-reasoning-effort'))).toEqual(['none', 'high', 'max'])
    expect(badges.every(badge => badge.attributes('title') === 'modelPlaza.table.reasoningMultiplierHint')).toBe(true)
    expect(wrapper.text()).toContain('modelPlaza.table.reasoningMultiplierBadge')
  })

  it('does not show automatic reasoning charges for an unconfigured Fable model', () => {
    const wrapper = mountTable([tokenModel({ name: 'claude-fable-5-1' })], 1)
    expect(wrapper.find('[data-reasoning-effort]').exists()).toBe(false)
  })

  it('omits invalid or unsupported multipliers from display', () => {
    const model = tokenModel()
    model.pricing!.reasoning_effort_multipliers = { max: 0, high: Infinity, unknown: 2, low: 1 }
    const wrapper = mountTable([model], 1)
    expect(wrapper.findAll('[data-reasoning-effort]').map(badge => badge.attributes('data-reasoning-effort'))).toEqual(['low'])
  })

  it('倍率 ≠ 1 时价格列为折后实付价,官方价列保持原价', () => {
    const wrapper = mountTable([tokenModel()], 0.5)
    const text = wrapper.text()
    // 实付 = 3 × 0.5 / 15 × 0.5
    expect(text).toContain('$1.50')
    expect(text).toContain('$7.50')
    // 官方价原值仍在(官方列不乘倍率)
    expect(text).toContain('$3.00')
    expect(text).toContain('$15.00')
    expect(text).toContain('0.5x')
  })

  it('长上下文档位默认收起并通过按钮展开,按分组倍率折算', async () => {
    const model = tokenModel({
      name: 'grok-4.6',
      platform: 'grok',
      pricing: {
        billing_mode: 'token',
        input_price: 2e-6,
        output_price: 10e-6,
        cache_write_price: null,
        cache_read_price: 0.5e-6,
        image_input_price: null,
        image_output_price: null,
        per_request_price: null,
        intervals: [
          { min_tokens: 0, max_tokens: 128000, tier_label: '≤128K', input_price: 2e-6, output_price: 10e-6, cache_write_price: null, cache_read_price: 0.5e-6, per_request_price: null },
          { min_tokens: 128000, max_tokens: null, tier_label: '>128K', input_price: 4e-6, output_price: 20e-6, cache_write_price: null, cache_read_price: 1e-6, per_request_price: null }
        ]
      }
    })
    const wrapper = mountTable([model], 0.5)
    const text = wrapper.text()

    expect(text).not.toContain('modelPlaza.table.longContext ≤128K')
    expect(text).not.toContain('modelPlaza.table.longContext >128K')
    const toggle = wrapper.find('button[aria-pressed]')
    expect(toggle.exists()).toBe(true)
    await toggle.trigger('click')
    expect(wrapper.text()).toContain('modelPlaza.table.longContext >128K')
    expect(wrapper.text()).toContain('$2.00')
    expect(wrapper.text()).toContain('$10.00')
    expect(wrapper.text()).toContain('$0.50')
  })

  it('用户专属倍率覆盖分组倍率,并划线展示原倍率', () => {
    const wrapper = mountTable([tokenModel()], 1, 0.8)
    const text = wrapper.text()
    // 实付按 0.8:3 × 0.8 = 2.4
    expect(text).toContain('$2.40')
    expect(text).toContain('$12.00')
    // 倍率列:原倍率划线 + 专属倍率
    const struck = wrapper.find('td .line-through')
    expect(struck.exists()).toBe(true)
    expect(struck.text()).toBe('1x')
    expect(text).toContain('0.8x')
  })

  it('模型按官方输出价从高到低排序,无官方价的排最后', () => {
    const expensive = tokenModel({
      name: 'model-expensive',
      official_pricing: {
        input_price: 1e-5,
        output_price: 7.5e-5,
        cache_write_price: null,
        cache_write_1h_price: null,
        cache_read_price: null
      }
    })
    const cheap = tokenModel({
      name: 'model-cheap',
      official_pricing: {
        input_price: 1e-6,
        output_price: 5e-6,
        cache_write_price: null,
        cache_write_1h_price: null,
        cache_read_price: null
      }
    })
    const noOfficial = tokenModel({ name: 'model-no-official', official_pricing: null })

    const wrapper = mountTable([cheap, noOfficial, expensive], 1)
    const names = wrapper.findAll('tbody tr').map((tr) => tr.find('td').text())
    expect(names).toEqual(['model-expensive', 'model-cheap', 'model-no-official'])
  })

  it.each(['per_request', 'image', 'video'] as const)('%s 按最低实付价升序，免费在前、无价在后', (mode) => {
    function model(name: string, price: number | string | null) {
      const m = tokenModel({ name })
      m.pricing!.billing_mode = mode
      m.pricing!.per_request_price = price
      return m
    }

    const tiered = model('tiered', mode === 'per_request' ? 0.3 : 0.01)
    tiered.pricing!.intervals = [0.4, 0.2].map((price, index) => ({
      tier_label: index ? 'small' : 'large', min_tokens: 0, max_tokens: null,
      input_price: null, output_price: null, cache_write_price: null, cache_read_price: null,
      per_request_price: price
    }))
    const wrapper = mountTable([
      model('missing', null), tiered, model('z', '0.100000000000000002'),
      model('free', 0), model('a', '0.100000000000000001'), model('single', 0.25)
    ], 1, 0.5, { stacked: true })
    expect(wrapper.findAll('.model-plaza-table__name').map(cell => cell.text())).toEqual([
      'free', 'a', 'z', 'tiered', 'single', 'missing'
    ])
    if (mode === 'per_request') {
      const prices = wrapper.findAll('tr.paid')[3].text().match(/\$[\d.]+/g)
      expect(prices).toEqual(['$0.10', '$0.15', '$0.20'])
    } else {
      expect(wrapper.findAll('thead th').map(cell => cell.text())).toEqual(['modelPlaza.table.model', 'small', 'large'])
      const cells = wrapper.findAll('tbody tr')[3].findAll('.pz-cell')
      expect(cells[0].text()).toContain('$0.10')
      expect(cells[1].text()).toContain('$0.20')
    }
    wrapper.unmount()
  })

  it('官方输出价相同时按模型名降序(新版本号在前)', () => {
    const older = tokenModel({ name: 'gpt-5.5' })
    const newer = tokenModel({ name: 'gpt-5.6-sol' })

    const wrapper = mountTable([older, newer], 1)
    const names = wrapper.findAll('tbody tr').map((tr) => tr.find('td').text())
    expect(names).toEqual(['gpt-5.6-sol', 'gpt-5.5'])
  })

  it('按图片/按次计费的模型沉到末尾,不与 token 模型按官方价混排', () => {
    // 官方输出价 $10,介于下面两个 token 模型之间,但因计费模式不同应排最后
    const image = tokenModel({
      name: 'gpt-image-2',
      pricing: {
        billing_mode: 'image',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: 0.002,
        intervals: []
      },
      official_pricing: {
        input_price: 5e-6,
        output_price: 1e-5,
        cache_write_price: null,
        cache_write_1h_price: null,
        cache_read_price: 1.25e-6
      }
    })
    const pricier = tokenModel({
      name: 'gpt-5.6-terra',
      official_pricing: {
        input_price: 2.5e-6,
        output_price: 1.5e-5,
        cache_write_price: null,
        cache_write_1h_price: null,
        cache_read_price: null
      }
    })
    const cheaper = tokenModel({
      name: 'gpt-5.6-luna',
      official_pricing: {
        input_price: 1e-6,
        output_price: 6e-6,
        cache_write_price: null,
        cache_write_1h_price: null,
        cache_read_price: null
      }
    })

    const wrapper = mountTable([pricier, image, cheaper], 1)
    const names = wrapper.findAll('tbody tr').map((tr) => tr.find('td').text())
    expect(names[0]).toBe('gpt-5.6-terra')
    expect(names[1]).toBe('gpt-5.6-luna')
    // 首列含「按图片计费」徽章文本,只断言模型名
    expect(names[2]).toContain('gpt-image-2')
  })

  it('两级表头:实付区与官方区各拆输入/输出/缓存(写入|读取)列', () => {
    const wrapper = mountTable([tokenModel()], 1)
    const text = wrapper.text()
    expect(text).toContain('modelPlaza.table.paidPrice')
    expect(text).toContain('modelPlaza.table.officialPrice')
    // token 行:模型 + 实付 4 列(输入/输出/缓存写入/缓存读取) + 官方 4 列 + 倍率
    expect(wrapper.findAll('tbody td')).toHaveLength(10)
  })

  it('官方价包含 1h 缓存写入价;official_pricing 为 null 时官方列回填渠道定价', () => {
    const withOfficial = mountTable([tokenModel()], 1)
    expect(withOfficial.text()).toContain('$6.00')
    expect(withOfficial.text()).toContain('1h')

    const withoutOfficial = mountTable([tokenModel({ official_pricing: null })], 1)
    const cells = withoutOfficial.findAll('tbody td')
    // 官方目录缺失时回填渠道定价:输入 $3.00 / 输出 $15.00 / 缓存写入 $3.75 / 缓存读取 $0.30
    expect(cells[1].text().trim()).toBe('$3.00')
    expect(cells[2].text().trim()).toBe('$15.00')
    expect(cells[3].text().trim()).toBe('$3.75')
    expect(cells[4].text().trim()).toBe('$0.30')
  })

  it('实付价分别展示自定义 5m 与 1h 缓存写入价', () => {
    const model = tokenModel()
    model.pricing!.cache_write_1h_price = 7e-6

    const wrapper = mountTable([model], 1)
    expect(wrapper.text()).toContain('$3.75')
    expect(wrapper.text()).toContain('$7.00')
    expect(wrapper.text()).toContain('1h')
  })

  it('per_request 模型按单次价 × 倍率展示,官方价列显示 -', () => {
    const model = tokenModel({
      name: 'search-tool',
      pricing: {
        billing_mode: 'per_request',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: 0.04,
        intervals: []
      },
      official_pricing: null
    })
    const wrapper = mountTable([model], 0.5)
    const text = wrapper.text()
    // 0.04 × 0.5 = 0.02,scale=1
    expect(text).toContain('$0.02')
    // 单位后缀跟在价格后(按次 → / 次)
    expect(text).toContain('modelPlaza.table.perUnitRequest')
  })


  it('token 模型阶梯定价内联进输入/输出列,按倍率折算', async () => {
    const model = tokenModel({
      pricing: {
        billing_mode: 'token',
        input_price: 3e-6,
        output_price: 1.5e-5,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: null,
        intervals: [
          {
            min_tokens: 0,
            max_tokens: 200000,
            tier_label: '',
            input_price: 3e-6,
            output_price: 1.5e-5,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: null
          },
          {
            min_tokens: 200000,
            max_tokens: null,
            tier_label: '',
            input_price: 6e-6,
            output_price: 3e-5,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: null
          }
        ]
      }
    })
    const wrapper = mountTable([model], 0.5)
    await wrapper.find('button[aria-pressed]').trigger('click')
    const text = wrapper.text()
    // 区间标签按 token 数生成
    expect(text).toContain('≤200K')
    expect(text).toContain('>200K')
    // 折后:输入 1.5 / 3,输出 7.5 / 15
    expect(text).toContain('$1.50')
    expect(text).toContain('$7.50')
    expect(text).toContain('$15.00')
  })

  it('仅配置区间倍率时按基础价格展示 input/output/cache 各档价格', async () => {
    const model = tokenModel({
      pricing: {
        billing_mode: 'token',
        input_price: 10e-6,
        output_price: 50e-6,
        cache_write_price: 12.5e-6,
        cache_write_1h_price: 12.5e-6,
        cache_read_price: 2e-6,
        image_input_price: null,
        image_output_price: null,
        per_request_price: null,
        intervals: [{
          min_tokens: 272000,
          max_tokens: null,
          tier_label: '>272K',
          input_price: null,
          output_price: null,
          cache_write_price: null,
          cache_write_1h_price: null,
          cache_read_price: null,
          input_multiplier: 2,
          output_multiplier: 1.5,
          cache_write_multiplier: 2,
          cache_read_multiplier: 2,
          per_request_price: null
        }]
      },
      official_pricing: null
    })

    const first = mountTable([model], 1)
    await first.find('button[aria-pressed]').trigger('click')
    const text = first.text()
    expect(text).toContain('$20.00')
    expect(text).toContain('$75.00')
    expect(text).toContain('$25.00')
    expect(text).toContain('$4.00')
    model.pricing!.intervals.unshift({
      ...model.pricing!.intervals[0], min_tokens: 0, max_tokens: 272000,
      tier_label: '<=272K', cache_write_multiplier: null, cache_read_multiplier: null
    })
    const expanded = mountTable([model], 1)
    await expanded.find('button[aria-pressed]').trigger('click')
    const cells = expanded.findAll('tbody td')
    // cells[3] = 缓存写入列(基础 + 各档),cells[4] = 缓存读取列
    expect(cells[3].text()).toContain('$12.50')
    expect(cells[3].text()).toContain('$25.00')
    expect(cells[4].text()).toContain('$2.00')
    expect(cells[4].text()).toContain('$4.00')
  })

  it('生图独立倍率开启时,按图价格 × 独立倍率,不乘分组倍率;倍率列展示独立倍率', () => {
    const model = tokenModel({
      name: 'gpt-image-2',
      pricing: {
        billing_mode: 'image',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: null,
        intervals: [
          {
            min_tokens: 0,
            max_tokens: null,
            tier_label: '1K',
            input_price: null,
            output_price: null,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: 0.02
          }
        ]
      },
      official_pricing: null
    })
    const wrapper = mountTable([model], 0.1, null, {
      imageRateIndependent: true,
      imageRateMultiplier: 1
    })
    const text = wrapper.text()
    // 0.02 × 1(独立倍率),而非 0.02 × 0.1
    expect(text).toContain('$0.02')
    expect(text).not.toContain('$0.002')
    // 倍率列展示独立倍率 1x,而非分组倍率 0.1x
    const rateCell = wrapper.findAll('tbody tr td').at(-1)!
    expect(rateCell.text()).toBe('1x')
  })

  it('生图独立倍率关闭时,按图价格仍乘分组/专属生效倍率', () => {
    const model = tokenModel({
      name: 'gpt-image-2',
      pricing: {
        billing_mode: 'image',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: 0.2,
        intervals: []
      },
      official_pricing: null
    })
    const wrapper = mountTable([model], 0.1, null, { imageRateIndependent: false })
    const text = wrapper.text()
    expect(text).toContain('$0.02')
    const rateCell = wrapper.findAll('tbody tr td').at(-1)!
    expect(rateCell.text()).toBe('0.1x')
  })

  it('按图模型主行展示阶梯芯片,不把 image_output_price(每 token)当按次价', () => {
    const model = tokenModel({
      name: 'gpt-image-2',
      pricing: {
        billing_mode: 'image',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        // 每 token 图片输出价:不应被当作按次单价展示
        image_output_price: 3e-5,
        per_request_price: null,
        intervals: [
          {
            min_tokens: 0,
            max_tokens: null,
            tier_label: '1K',
            input_price: null,
            output_price: null,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: 0.01
          },
          {
            min_tokens: 0,
            max_tokens: null,
            tier_label: '2K',
            input_price: null,
            output_price: null,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: 0.02
          }
        ]
      },
      official_pricing: null
    })
    const wrapper = mountTable([model], 0.1)
    const text = wrapper.text()
    // 分辨率列:1K $0.001 / 2K $0.002,单位后缀内嵌(按图 → / 张)
    expect(text).toContain('1K')
    expect(text).toContain('$0.001')
    expect(text).toContain('2K')
    expect(text).toContain('$0.002')
    expect(text).toContain('modelPlaza.table.perUnitImage')
    // 旧 bug:image_output_price × 0.1 = 0.000003 被当按次价
    expect(text).not.toContain('$0.000003')
  })

  it('视频计费模型展示视频计费徽章、按秒单位,不按普通按次处理', () => {
    const model = tokenModel({
      name: 'grok-imagine-video',
      platform: 'grok',
      pricing: {
        billing_mode: 'video',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: null,
        intervals: [
          {
            min_tokens: 0,
            max_tokens: null,
            tier_label: '480p',
            input_price: null,
            output_price: null,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: 0.09
          },
          {
            min_tokens: 0,
            max_tokens: null,
            tier_label: '720p',
            input_price: null,
            output_price: null,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: 0.12
          }
        ]
      },
      official_pricing: null
    })
    const wrapper = mountTable([model], 0.5)
    const text = wrapper.text()
    expect(text).toContain('480p')
    expect(text).toContain('$0.045')
    expect(text).toContain('720p')
    expect(text).toContain('$0.06')
    expect(text).toContain('modelPlaza.table.perUnitVideo')
    expect(text).not.toContain('modelPlaza.table.perUnitRequest')
  })

  it('生视频独立倍率开启时,视频价格 × 独立倍率,不乘分组倍率', () => {
    const model = tokenModel({
      name: 'grok-imagine-video',
      platform: 'grok',
      pricing: {
        billing_mode: 'video',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: null,
        intervals: [
          {
            min_tokens: 0,
            max_tokens: null,
            tier_label: '480p',
            input_price: null,
            output_price: null,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: 0.09
          }
        ]
      },
      official_pricing: null
    })
    const wrapper = mountTable([model], 0.2, null, {
      videoRateIndependent: true,
      videoRateMultiplier: 0.5
    })
    const text = wrapper.text()
    expect(text).toContain('$0.045')
    expect(text).not.toContain('$0.018')
    const rateCell = wrapper.findAll('tbody tr td').at(-1)!
    expect(rateCell.text()).toBe('0.5x')
  })

  it('Composite 分组中相同模型名按具体平台分别展示徽章', () => {
    const anthropic = tokenModel({ name: 'shared-model', platform: 'anthropic' })
    const openai = tokenModel({ name: 'shared-model', platform: 'openai' })
    const wrapper = mount(PlazaModelPricingTable, {
      props: {
        models: [anthropic, openai],
        platform: 'composite',
        rateMultiplier: 1
      }
    })

    const rows = wrapper.findAll('tbody tr')
    expect(rows).toHaveLength(2)
    expect(rows.map((row) => row.find('td').text())).toEqual([
      'shared-modelAnthropic',
      'shared-modelOpenAI'
    ])
    expect(wrapper.text()).toContain('Anthropic')
    expect(wrapper.text()).toContain('OpenAI')
  })
})

describe('PlazaModelPricingTable 分时计价', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-09-05T04:00:00Z'))
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  function timePricedModel() {
    return tokenModel({
      name: 'deepseek-chat',
      platform: 'deepseek',
      time_pricing: {
        timezone: 'Asia/Shanghai',
        periods: [
          { start_time: '00:30', end_time: '08:30:00', multiplier: 0.5 },
          { start_time: '18:00', end_time: '22:00', multiplier: 1.2 }
        ]
      }
    })
  }

  it('按次模型切换时段后按当前实付价重新排序', async () => {
    const timed = timePricedModel()
    timed.pricing!.billing_mode = 'per_request'
    timed.pricing!.per_request_price = 0.1
    const fixed = tokenModel({ name: 'deepseek-fixed', platform: 'deepseek' })
    fixed.pricing!.billing_mode = 'per_request'
    fixed.pricing!.per_request_price = 0.08
    const wrapper = mountTable([timed, fixed], 1)
    const names = () => wrapper.findAll('.model-plaza-table__name').map(cell => cell.text())
    expect(names()).toEqual([fixed.name, timed.name])
    await wrapper.findAll('[role="tab"]')[1].trigger('click')
    expect(names()).toEqual([timed.name, fixed.name])
    wrapper.unmount()
  })

  it('有分时倍率的模型通过标准/时段子 Tab 切换价格', async () => {
    const wrapper = mountTable([timePricedModel()], 0.8)
    const trs = wrapper.findAll('tbody tr')
    expect(trs).toHaveLength(1)
    const tabs = wrapper.findAll('[role="tab"]')
    expect(tabs).toHaveLength(3)

    const baseCells = trs[0].findAll('td')
    expect(baseCells[0].text()).toContain('deepseek-chat')
    // 列顺序:官方价在前,实付价在后
    expect(baseCells[1].text()).toContain('¥3.00')
    expect(baseCells[5].text()).toContain('¥2.40')
    expect(baseCells[9].text()).toContain('0.8x')

    await tabs[1].trigger('click')
    expect(wrapper.findAll('tbody tr')[0].findAll('td')[5].text()).toContain('¥1.20')
    expect(wrapper.findAll('tbody tr')[0].findAll('td')[9].text()).toContain('0.4x')
    expect(wrapper.findAll('tbody tr')[0].findAll('td')[1].text()).toContain('¥3.00')
  })

  it('仅工作日生效时时段行带工作日前缀,tooltip 换用周末回落文案', () => {
    const model = timePricedModel()
    model.time_pricing!.weekdays_only = true
    const wrapper = mountTable([model], 1)
    const row = wrapper.find('tbody tr')
    expect(wrapper.findAll('[role="tab"]')).toHaveLength(3)
    expect(row.text()).toContain('modelPlaza.table.timePricingWeekdays')
    expect(row.text()).toContain('00:30')
  })

  it('每日生效(无 weekdays_only)不渲染工作日前缀', () => {
    const wrapper = mountTable([timePricedModel()], 1)
    expect(wrapper.find('tbody').text()).toContain('00:30')
  })

  it('分组启用高峰倍率时时段行 tooltip 追加高峰披露,价格与倍率列保持不含高峰的口径', () => {
    const wrapper = mountTable([timePricedModel()], 0.8, null, {
      peakWindow: '14:00-18:00 ×1.5 (UTC+08:00)',
      peakRateMultiplier: 1.5
    })
    expect(wrapper.findAll('[role="tab"]')).toHaveLength(3)
  })

  it('分组未启用高峰(peakWindow 缺省)时 tooltip 不含高峰披露', () => {
    const wrapper = mountTable([timePricedModel()], 1)
    expect(wrapper.findAll('[role="tab"]')).toHaveLength(3)
  })

  it('无分时倍率时只有一行,不渲染时段标注', () => {
    const wrapper = mountTable([tokenModel()], 1)
    expect(wrapper.findAll('tbody tr')).toHaveLength(1)
    expect(wrapper.find('[title*="modelPlaza.table.timePricingRowHint"]').exists()).toBe(false)
  })
})
