import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { ref } from 'vue'
import PointsItemsPanel from '../PointsItemsPanel.vue'
import PointsProductsPanel from '../PointsProductsPanel.vue'
import ItemUseAnimationPreview from '../ItemUseAnimationPreview.vue'

const api = vi.hoisted(() => ({ fetchItemAnimationSettings: vi.fn(), saveItemAnimationSettings: vi.fn(), fetchItemUsageOptions: vi.fn(), fetchManagedItems: vi.fn(), fetchShopProducts: vi.fn(), saveManagedItem: vi.fn(), duplicateManagedItem: vi.fn(), saveShopProduct: vi.fn(), setShopProductStatus: vi.fn(), showError: vi.fn(), showSuccess: vi.fn() }))
vi.mock('@/api/pointsShop', () => api)
vi.mock('@/composables/useTheme', () => ({ useTheme: () => ({ isDark: ref(false) }) }))
vi.mock('@/stores', () => ({ useAppStore: () => api }))
vi.mock('vue-i18n', async original => ({ ...await original<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key, locale: ref('en') }) }))
vi.mock('@/components/user/PointsAssetPreview.vue', () => ({ default: { template: '<div />' } }))
vi.mock('../PointsAssetUpload.vue', () => ({ default: { props: ['assetSlot', 'modelValue'], emits: ['update:modelValue', 'busy'], template: '<button type="button" :data-slot="assetSlot" @click="$emit(\'update:modelValue\', assetSlot + \'-asset\')">upload</button>' } }))
const global = { stubs: {
  AConfigProvider: { template: '<div><slot /></div>' },
  ASelect: { props: ['value', 'options'], emits: ['change'], template: '<div><button type="button" v-for="o in options" :key="o.value" :data-value="o.value" @click="$emit(\'change\',o.value)">{{ o.label }}</button></div>' },
  ADatePicker: { props: ['value'], emits: ['change'], template: '<div />' },
  ARangePicker: { props: ['value'], emits: ['change'], template: '<div />' },
  ATimePicker: { props: ['value'], emits: ['change'], template: '<div />' },
  BaseDialog: { props: ['show'], template: '<div v-if="show" role="dialog"><slot /></div>' },
  Select: { props: ['modelValue', 'options', 'id'], emits: ['update:modelValue'], template: '<div :id="id"><button type="button" v-for="o in options" :key="o.value" :data-value="o.value" @click="$emit(\'update:modelValue\',o.value)">{{ o.label }}</button></div>' }
} }
const item = { id: 2, code: 'gift', name: 'Gift', description: 'A gift', cover_asset: 'a', active_asset: 'b', expired_asset: 'c', animation_asset: 'd' }
const product = { id: 5, kind: 'custom' as const, item_id: null, icon_asset: 'icon', name: 'Custom gift', description: 'A gift', price: '100', status: 'draft' as const, sort_order: 0 }

it('loads and saves one global per-user animation interval independently of item forms', async () => {
  api.fetchItemAnimationSettings.mockResolvedValue({ interval_seconds: 15 })
  const wrapper = mount(PointsItemsPanel, { global }); await flushPromises()
  expect((wrapper.get('#item-animation-interval').element as HTMLInputElement).value).toBe('15')
  await wrapper.get('#item-animation-interval').setValue(30)
  await wrapper.get('[data-testid="item-animation-settings"] button').trigger('click'); await flushPromises()
  expect(api.saveItemAnimationSettings).toHaveBeenLastCalledWith({ interval_seconds: 30 })
  expect(api.saveManagedItem).not.toHaveBeenCalled()
  await wrapper.get('#item-animation-interval').setValue(-1)
  expect(wrapper.get('[data-testid="item-animation-settings"] button').attributes('disabled')).toBeDefined()
  await wrapper.get('#item-animation-interval').setValue(0)
  await wrapper.get('[data-testid="item-animation-settings"] button').trigger('click'); await flushPromises()
  expect(api.saveItemAnimationSettings).toHaveBeenLastCalledWith({ interval_seconds: 0 })
})

it('keeps global animation settings disabled when loading fails and allows retry', async () => {
  api.fetchItemAnimationSettings.mockRejectedValueOnce(new Error('settings unavailable'))
  const wrapper = mount(PointsItemsPanel, { global }); await flushPromises()
  expect(wrapper.get('#item-animation-interval').attributes('disabled')).toBeDefined()
  expect(wrapper.findAll('article')).toHaveLength(1)
  await wrapper.get('[data-testid="item-animation-settings"] button:last-child').trigger('click'); await flushPromises()
  expect(wrapper.get('#item-animation-interval').attributes('disabled')).toBeUndefined()
})
enableAutoUnmount(afterEach)
beforeEach(() => { vi.clearAllMocks(); api.fetchItemAnimationSettings.mockResolvedValue({ interval_seconds: 0 }); api.saveItemAnimationSettings.mockImplementation(async value => value); api.duplicateManagedItem.mockResolvedValue({ id: 3 }); api.fetchItemUsageOptions.mockResolvedValue({ models: ['neon', 'flash'], groups: [{ id: 174, name: 'Gemini Ultra' }, { id: 175, name: 'Gemini Flash' }] }); api.fetchManagedItems.mockResolvedValue([item]); api.fetchShopProducts.mockResolvedValue([product]); api.saveManagedItem.mockResolvedValue(item); api.saveShopProduct.mockResolvedValue(product); api.setShopProductStatus.mockResolvedValue({ saved: true }) })

it('duplicates the selected item through the server and refreshes the catalog', async () => {
  const wrapper = mount(PointsItemsPanel, { global }); await flushPromises()
  await wrapper.get('[data-testid="copy-item"]').trigger('click'); await flushPromises()
  expect(api.duplicateManagedItem).toHaveBeenCalledWith(item.id)
  expect(api.saveManagedItem).not.toHaveBeenCalled()
  expect(api.showSuccess).toHaveBeenCalledWith('common.pointsCatalog.itemCopied')
  expect(api.fetchManagedItems).toHaveBeenCalledTimes(2)
})

it('prevents repeated copy clicks while saving and allows retry after a failure', async () => {
  let reject!: (error: Error) => void
  api.duplicateManagedItem.mockImplementationOnce(() => new Promise((_resolve, fail) => { reject = fail }))
  const wrapper = mount(PointsItemsPanel, { global }); await flushPromises()
  const button = wrapper.get('[data-testid="copy-item"]')
  await button.trigger('click'); await button.trigger('click')
  expect(api.duplicateManagedItem).toHaveBeenCalledTimes(1)
  expect(button.attributes('disabled')).toBeDefined()
  reject(new Error('copy failed')); await flushPromises()
  expect(api.showError).toHaveBeenCalledWith('copy failed')
  expect(api.showSuccess).not.toHaveBeenCalled()
  expect(api.fetchManagedItems).toHaveBeenCalledTimes(1)
  expect(button.attributes('disabled')).toBeUndefined()
  await button.trigger('click'); await flushPromises()
  expect(api.duplicateManagedItem).toHaveBeenCalledTimes(2)
})

it('saves and restores multi-select scope in every dimension using the usage filter options', async () => {
  const wrapper = mount(PointsItemsPanel, { global }); await flushPromises()
  await wrapper.get('article button').trigger('click'); await flushPromises()
  expect(wrapper.findAll('[data-scope="request_types"]')).toHaveLength(5)
  expect(wrapper.findAll('[data-scope="billing_modes"]')).toHaveLength(5)
  for (const [field, values] of Object.entries({ models: ['neon', 'flash'], request_types: ['stream', 'sync'], billing_modes: ['token', 'image'], group_ids: ['174', '175'] })) {
    for (const value of values) await wrapper.get(`input[data-scope="${field}"][value="${value}"]`).setValue(true)
  }
  await wrapper.get('form').trigger('submit'); await flushPromises()
  const scope = { models: ['neon', 'flash'], request_types: ['stream', 'sync'], billing_modes: ['token', 'image'], group_ids: [174, 175] }
  expect(api.saveManagedItem).toHaveBeenLastCalledWith(expect.objectContaining({ usage_scope: scope }))
  api.fetchManagedItems.mockResolvedValue([{ ...item, usage_scope: scope }])
  const restored = mount(PointsItemsPanel, { global }); await flushPromises()
  await restored.get('article button').trigger('click'); await flushPromises()
  expect(restored.findAll('[data-testid="item-usage-scope"] input[type="checkbox"]').filter(input => (input.element as HTMLInputElement).checked)).toHaveLength(8)
})

it('has an All option for each dimension, clears specific selections and saves unrestricted fields', async () => {
  const wrapper = mount(PointsItemsPanel, { global }); await flushPromises()
  await wrapper.get('article button').trigger('click'); await flushPromises()
  for (const [field, value] of Object.entries({ models: 'neon', request_types: 'stream', billing_modes: 'token', group_ids: '174' })) {
    expect((wrapper.get(`[data-scope-all="${field}"]`).element as HTMLInputElement).checked).toBe(true)
    await wrapper.get(`[data-scope="${field}"][value="${value}"]`).setValue(true)
    expect((wrapper.get(`[data-scope-all="${field}"]`).element as HTMLInputElement).checked).toBe(false)
    await wrapper.get(`[data-scope-all="${field}"]`).setValue(true)
    expect((wrapper.get(`[data-scope="${field}"][value="${value}"]`).element as HTMLInputElement).checked).toBe(false)
  }
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveManagedItem).toHaveBeenLastCalledWith(expect.objectContaining({ usage_scope: { models: [], request_types: [], billing_modes: [], group_ids: [] } }))
})

it('uses readable model and group labels without changing saved scope values', async () => {
  api.fetchItemUsageOptions.mockResolvedValue({ models: ['gpt-6.2-astra'], groups: [{ id: 174, name: 'Gemini Ultra' }] })
  api.fetchManagedItems.mockResolvedValue([{ ...item, usage_scope: { models: ['gpt-6.2-astra'], group_ids: [174, 999] } }])
  const wrapper = mount(PointsItemsPanel, { global }); await flushPromises()
  await wrapper.get('article button').trigger('click'); await flushPromises()
  const scope = wrapper.get('[data-testid="item-usage-scope"]')
  expect(scope.text()).toContain('GPT-6.2 Astra')
  expect(scope.text()).toContain('Gemini Ultra')
  expect(scope.text()).not.toContain('groupNameUnavailable')
  expect(scope.text()).not.toContain('#999')
  expect(scope.find('[data-scope="group_ids"][value="999"]').exists()).toBe(false)
  expect((scope.get('[data-scope="models"]').element as HTMLInputElement).value).toBe('gpt-6.2-astra')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveManagedItem).toHaveBeenCalledWith(expect.objectContaining({ usage_scope: { models: ['gpt-6.2-astra'], group_ids: [174, 999] } }))
})

it.each(['daily', 'date', 'date_range'])('saves and restores a %s time window for the whole item', async mode => {
  const wrapper = mount(PointsItemsPanel, { global }); await flushPromises()
  await wrapper.get('article button').trigger('click'); await flushPromises()
  await wrapper.get(`[data-testid="item-time-mode"] [data-value="${mode}"]`).trigger('click')
  if (mode !== 'daily') {
    await wrapper.get('form').trigger('submit'); expect(api.saveManagedItem).not.toHaveBeenCalled()
    if (mode === 'date') wrapper.getComponent('[data-testid="item-time-date"]').vm.$emit('change', '2026-12-05')
    else wrapper.getComponent('[data-testid="item-time-dates"]').vm.$emit('change', ['2026-12-05', '2026-12-07'], ['2026-12-05', '2026-12-07'])
    await flushPromises()
  }
  wrapper.getComponent('[data-testid="item-time-start"]').vm.$emit('change', '10:00')
  await flushPromises()
  wrapper.getComponent('[data-testid="item-time-end"]').vm.$emit('change', '18:00')
  await flushPromises()
  await wrapper.get('form').trigger('submit'); await flushPromises()
  const window = { mode, start_time: '10:00', end_time: '18:00', ...(mode !== 'daily' ? { start_date: '2026-12-05' } : {}), ...(mode === 'date_range' ? { end_date: '2026-12-07' } : {}) }
  expect(api.saveManagedItem).toHaveBeenLastCalledWith(expect.objectContaining({ usage_scope: { time_window: window } }))
  api.fetchManagedItems.mockResolvedValue([{ ...item, usage_scope: { time_window: window } }])
  const reopened = mount(PointsItemsPanel, { global }); await flushPromises()
  await reopened.get('article button').trigger('click'); await flushPromises()
  expect(reopened.getComponent('[data-testid="item-time-mode"]').props('value')).toBe(mode)
  expect(reopened.getComponent('[data-testid="item-time-start"]').props('value')).toBe('10:00')
  await reopened.get('[data-testid="item-time-mode"] [data-value=""]').trigger('click')
  await reopened.get('form').trigger('submit'); await flushPromises()
  expect(api.saveManagedItem).toHaveBeenLastCalledWith(expect.objectContaining({ usage_scope: { time_window: null } }))
})

it('requires all four artwork assets before a new item can be saved', async () => {
  const wrapper = mount(PointsItemsPanel, { global })
  await flushPromises()
  await wrapper.get('section > div button').trigger('click')
  await wrapper.get('#item-code').setValue('new-gift'); await wrapper.get('#item-name').setValue('New gift')
  expect(wrapper.get('button[type="submit"]').attributes('disabled')).toBeDefined()
  for (const slot of ['cover', 'active', 'expired']) await wrapper.get(`[data-slot="${slot}"]`).trigger('click')
  await wrapper.get('form').trigger('submit'); expect(api.saveManagedItem).not.toHaveBeenCalled()
  await wrapper.get('[data-field="animation_asset"]').trigger('click')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveManagedItem).toHaveBeenCalledWith(expect.objectContaining({ code: 'new-gift', cover_asset: 'cover-asset', active_asset: 'active-asset', expired_asset: 'expired-asset', animation_asset: 'animation-asset' }))
})

it('saves a separate optional general animation and does not carry it into another item', async () => {
  api.fetchManagedItems.mockResolvedValue([{ ...item, general_animation_asset: 'existing-general' }, { ...item, id: 3 }])
  const wrapper = mount(PointsItemsPanel, { global }); await flushPromises()
  await wrapper.findAll('article button')[0]!.trigger('click')
  await wrapper.get('[data-field="general_animation_asset"]').trigger('click')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveManagedItem).toHaveBeenLastCalledWith(expect.objectContaining({ id: 2, animation_asset: 'd', general_animation_asset: 'animation-asset' }))
  await wrapper.findAll('article')[1]!.get('button').trigger('click')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveManagedItem).toHaveBeenLastCalledWith(expect.objectContaining({ id: 3, general_animation_asset: '' }))
})

it('previews the received animation and properties without issuing a grant or save', async () => {
  api.fetchManagedItems.mockResolvedValue([{ ...item, general_animation_asset: 'general', effect: { kind: 'usage_credit', credit: '1', min_percent: 10, exhaust_percent: 5 } }])
  const wrapper = mount(PointsItemsPanel, { global }); await flushPromises()
  await wrapper.get('[data-testid="preview-item-received"]').trigger('click')
  expect(wrapper.get('[data-testid="item-grant-result"]').text()).toContain('Gift')
  expect(wrapper.get('[data-testid="item-grant-properties"]').text()).toContain('$1.00')
  expect(wrapper.findAll('[data-testid="item-grant-close"]')).toHaveLength(1)
  expect(wrapper.find('[data-testid="item-grant-view"]').exists()).toBe(false)
  expect(api.saveManagedItem).not.toHaveBeenCalled()
})

it('changes publication status using a dedicated call', async () => {
  const wrapper = mount(PointsProductsPanel, { global })
  await flushPromises()
  await wrapper.get('article button:last-child').trigger('click'); await flushPromises()
  expect(api.setShopProductStatus).toHaveBeenCalledWith(5, 'published')
  expect(api.saveShopProduct).not.toHaveBeenCalled()
})

it('requires custom icon, name, description and a positive integer price and keeps them when editing', async () => {
  const wrapper = mount(PointsProductsPanel, { global })
  await flushPromises()
  await wrapper.get('article button').trigger('click'); await flushPromises()
  expect((wrapper.get('#product-name').element as HTMLInputElement).value).toBe('Custom gift')
  expect((wrapper.get('#product-price').element as HTMLInputElement).value).toBe('100')
  await wrapper.get('#product-price').setValue('1.5')
  await wrapper.get('form').trigger('submit'); expect(api.saveShopProduct).not.toHaveBeenCalled()
  await wrapper.get('#product-price').setValue('200')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveShopProduct).toHaveBeenCalledWith({ ...product, price: '200' })
})

it('uses the selected item without trusting client-supplied item display fields', async () => {
  const wrapper = mount(PointsProductsPanel, { global })
  await flushPromises()
  await wrapper.get('section > div button').trigger('click'); await flushPromises()
  await wrapper.get('#product-item [data-value="2"]').trigger('click')
  await wrapper.get('#product-price').setValue('50')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveShopProduct).toHaveBeenCalledWith(expect.objectContaining({ kind: 'item', item_id: 2, price: '50', name: '', description: '', icon_asset: '' }))
})


it('configures usage credit with safe defaults and rejects invalid percentages', async () => {
  const wrapper = mount(PointsItemsPanel, { global })
  await flushPromises()
  await wrapper.get('article button').trigger('click')
  await wrapper.get('#item-effect').setValue('usage_credit')
  expect((wrapper.get('#item-credit-min').element as HTMLInputElement).value).toBe('50')
  expect((wrapper.get('#item-credit-tail').element as HTMLInputElement).value).toBe('10')
  await wrapper.get('#item-credit').setValue('2.50')
  await wrapper.get('#item-credit-min').setValue('0')
  await wrapper.get('form').trigger('submit'); expect(api.saveManagedItem).not.toHaveBeenCalled()
  await wrapper.get('#item-credit-min').setValue('50')
  await wrapper.get('#item-credit').setValue('0.000000001')
  await wrapper.get('form').trigger('submit'); expect(api.saveManagedItem).not.toHaveBeenCalled()
  await wrapper.get('#item-credit').setValue('2.50')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveManagedItem).toHaveBeenCalledWith(expect.objectContaining({ effect: { kind: 'usage_credit', credit: '2.50', min_percent: 50, exhaust_percent: 10 } }))
})

it('preserves configured usage credit when only the name changes', async () => {
  const effect = { kind: 'usage_credit', credit: '3.00000000', min_percent: 70, exhaust_percent: 20 }
  api.fetchManagedItems.mockResolvedValue([{ ...item, effect }])
  const wrapper = mount(PointsItemsPanel, { global }); await flushPromises()
  await wrapper.get('article button').trigger('click')
  expect((wrapper.get('#item-credit').element as HTMLInputElement).value).toBe('3.00000000')
  expect((wrapper.get('#item-credit-min').element as HTMLInputElement).value).toBe('70')
  await wrapper.get('#item-name').setValue('Updated credit')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveManagedItem).toHaveBeenCalledWith(expect.objectContaining({ name: 'Updated credit', effect }))
})

it('validates, saves and restores cache and first-token restrictions with active mode', async () => {
  const wrapper = mount(PointsItemsPanel, { global }); await flushPromises()
  await wrapper.get('article button').trigger('click'); await flushPromises()
  await wrapper.get('#item-use-mode').setValue('active')
  await wrapper.get('[data-testid="enable-cache-rate"]').setValue(true)
  await wrapper.get('[data-testid="enable-first-token"]').setValue(true)
  await wrapper.get('[data-testid="cache-rate-below"]').setValue('101')
  await wrapper.get('form').trigger('submit'); expect(api.saveManagedItem).not.toHaveBeenCalled()
  await wrapper.get('[data-testid="cache-rate-below"]').setValue('35.5')
  await wrapper.get('[data-testid="first-token-above"]').setValue('2.125')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  const usage_scope = { cache_rate_below: 35.5, first_token_above_ms: 2125 }
  expect(api.saveManagedItem).toHaveBeenLastCalledWith(expect.objectContaining({ use_mode: 'active', usage_scope }))
  api.fetchManagedItems.mockResolvedValue([{ ...item, use_mode: 'active', usage_scope }])
  const restored = mount(PointsItemsPanel, { global }); await flushPromises()
  await restored.get('article button').trigger('click'); await flushPromises()
  expect((restored.get('#item-use-mode').element as HTMLSelectElement).value).toBe('active')
  expect((restored.get('[data-testid="first-token-above"]').element as HTMLInputElement).value).toBe('2.125')
  await restored.get('[data-testid="enable-cache-rate"]').setValue(false)
  await restored.get('[data-testid="enable-first-token"]').setValue(false)
  await restored.get('form').trigger('submit'); await flushPromises()
  expect(api.saveManagedItem).toHaveBeenLastCalledWith(expect.objectContaining({ usage_scope: {} }))
})

it.each(['hour', 'day'])('saves and restores a rolling deduction limit in %s units and can remove it', async unit => {
  const wrapper = mount(PointsItemsPanel, { global }); await flushPromises()
  await wrapper.get('article button').trigger('click'); await flushPromises()
  await wrapper.get('#item-effect').setValue('usage_credit')
  await wrapper.get('[data-testid="enable-deduction-limit"]').setValue(true)
  for (const [field, invalid] of [['duration', '0'], ['duration', '1.5'], ['amount', '0'], ['amount', '0.000000001']]) {
    await wrapper.get('[data-testid="deduction-limit-' + field + '"]').setValue(invalid)
    await wrapper.get('form').trigger('submit'); expect(api.saveManagedItem).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="deduction-limit-duration"]').setValue('2')
    await wrapper.get('[data-testid="deduction-limit-amount"]').setValue('0.10000001')
  }
  await wrapper.get('[data-testid="deduction-limit-unit"]').setValue(unit)
  await wrapper.get('form').trigger('submit'); await flushPromises()
  const usage_scope = { deduction_limits: [{ duration: 2, unit, amount: '0.10000001' }] }
  expect(api.saveManagedItem).toHaveBeenLastCalledWith(expect.objectContaining({ usage_scope }))
  api.fetchManagedItems.mockResolvedValue([{ ...item, usage_scope, effect: { kind: 'usage_credit', credit: '1', min_percent: 100, exhaust_percent: 10 } }])
  const restored = mount(PointsItemsPanel, { global }); await flushPromises()
  await restored.get('article button').trigger('click'); await flushPromises()
  expect((restored.get('[data-testid="deduction-limit-duration"]').element as HTMLInputElement).value).toBe('2')
  expect((restored.get('[data-testid="deduction-limit-unit"]').element as HTMLSelectElement).value).toBe(unit)
  expect((restored.get('[data-testid="deduction-limit-amount"]').element as HTMLInputElement).value).toBe('0.10000001')
  await restored.get('[data-testid="enable-deduction-limit"]').setValue(false)
  await restored.get('form').trigger('submit'); await flushPromises()
  expect(api.saveManagedItem).toHaveBeenLastCalledWith(expect.objectContaining({ usage_scope: {} }))
})

it('loads an old single window and adds, edits, restores and removes stacked windows', async () => {
  api.fetchManagedItems.mockResolvedValue([{ ...item, usage_scope: { deduction_limit: { duration: 5, unit: 'hour', amount: '1' } }, effect: { kind: 'usage_credit', credit: '50', min_percent: 100, exhaust_percent: 10 } }])
  const wrapper = mount(PointsItemsPanel, { global }); await flushPromises()
  await wrapper.get('article button').trigger('click'); await flushPromises()
  expect(wrapper.findAll('[data-testid="deduction-limit-row"]')).toHaveLength(1)
  await wrapper.get('[data-testid="add-deduction-limit"]').trigger('click')
  const second = wrapper.findAll('[data-testid="deduction-limit-row"]')[1]!
  await second.get('[data-testid="deduction-limit-duration"]').setValue('12')
  await second.get('[data-testid="deduction-limit-amount"]').setValue('0')
  await wrapper.get('form').trigger('submit'); expect(api.saveManagedItem).not.toHaveBeenCalled()
  await second.get('[data-testid="deduction-limit-amount"]').setValue('2')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  const saved = api.saveManagedItem.mock.calls[0]![0]
  expect(saved.usage_scope).toEqual({ deduction_limits: [{ duration: 5, unit: 'hour', amount: '1' }, { duration: 12, unit: 'hour', amount: '2' }] })
  api.fetchManagedItems.mockResolvedValue([saved])
  const restored = mount(PointsItemsPanel, { global }); await flushPromises()
  await restored.get('article button').trigger('click'); await flushPromises()
  expect(restored.findAll('[data-testid="deduction-limit-row"]')).toHaveLength(2)
  await restored.findAll('[data-testid="remove-deduction-limit"]')[0]!.trigger('click')
  expect((restored.get('[data-testid="deduction-limit-duration"]').element as HTMLInputElement).value).toBe('12')
  await restored.get('form').trigger('submit'); await flushPromises()
  expect(api.saveManagedItem).toHaveBeenLastCalledWith(expect.objectContaining({ usage_scope: { deduction_limits: [{ duration: 12, unit: 'hour', amount: '2' }] } }))
})


it('saves, restores and clears long-context scope with a balance effect and rejects invalid money', async () => {
  const wrapper = mount(PointsItemsPanel, { global }); await flushPromises()
  await wrapper.get('article button').trigger('click'); await flushPromises()
  await wrapper.get('[data-testid="item-long-context-only"]').setValue(true)
  await wrapper.get('#item-effect').setValue('grant_balance')
  for (const amount of ['0', '-1', '1000001', '0.000000001', '1e2']) {
    await wrapper.get('#item-balance').setValue(amount)
    await wrapper.get('form').trigger('submit')
    expect(api.saveManagedItem).not.toHaveBeenCalled()
  }
  await wrapper.get('#item-balance').setValue('0.12345678')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  const saved = { ...item, usage_scope: { long_context_only: true }, effect: { kind: 'grant_balance', amount: '0.12345678' } }
  expect(api.saveManagedItem).toHaveBeenLastCalledWith(expect.objectContaining(saved))
  api.fetchManagedItems.mockResolvedValue([saved])
  const restored = mount(PointsItemsPanel, { global }); await flushPromises()
  await restored.get('article button').trigger('click'); await flushPromises()
  expect((restored.get('[data-testid="item-long-context-only"]').element as HTMLInputElement).checked).toBe(true)
  expect((restored.get('#item-balance').element as HTMLInputElement).value).toBe('0.12345678')
  await restored.get('[data-testid="item-long-context-only"]').setValue(false)
  await restored.get('form').trigger('submit'); await flushPromises()
  expect(api.saveManagedItem).toHaveBeenLastCalledWith(expect.objectContaining({ usage_scope: { long_context_only: false } }))
})


it('configures distinct resource destinations and previews without changing inventory or saving', async () => {
  const wrapper = mount(PointsItemsPanel, { global }); await flushPromises()
  await wrapper.get('article button').trigger('click'); await flushPromises()
  const options = wrapper.get('#item-animation-target').findAll('option').map(option => option.attributes('value'))
  expect(options).toEqual(['auto', 'balance', 'points_overview', 'points_sidebar', 'items_overview', 'items_sidebar', 'center', 'none', 'bottom_right'])
  await wrapper.get('[data-field="animation_asset"]').trigger('click')
  await wrapper.get('#item-animation-target').setValue('items_sidebar')
  await wrapper.get('[data-testid="preview-item-use"]').trigger('click'); await flushPromises()
  expect(wrapper.get('[data-item-animation-preview]').text()).toContain('common.pointsCatalog.animationTargets.items_sidebar')
  expect(api.saveManagedItem).not.toHaveBeenCalled()
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveManagedItem).toHaveBeenLastCalledWith(expect.objectContaining({ animation_asset: 'animation-asset', animation_target: 'items_sidebar' }))
  api.fetchManagedItems.mockResolvedValue([{ ...item, animation_asset: 'saved-effect', animation_target: 'points_overview' }])
  const reopened = mount(PointsItemsPanel, { global }); await flushPromises()
  await reopened.get('article button').trigger('click'); await flushPromises()
  expect((reopened.get('#item-animation-target').element as HTMLSelectElement).value).toBe('points_overview')
})

it.each(['none', 'bottom_right'] as const)('saves and restores the %s animation destination', async target => {
  const wrapper = mount(PointsItemsPanel, { global }); await flushPromises()
  await wrapper.get('article button').trigger('click'); await flushPromises()
  await wrapper.get('#item-animation-target').setValue(target)
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveManagedItem).toHaveBeenLastCalledWith(expect.objectContaining({ animation_target: target }))
  api.fetchManagedItems.mockResolvedValue([{ ...item, animation_target: target }])
  const restored = mount(PointsItemsPanel, { global }); await flushPromises()
  await restored.get('article button').trigger('click'); await flushPromises()
  expect((restored.get('#item-animation-target').element as HTMLSelectElement).value).toBe(target)
})

it('defaults to event triggering and saves, restores and preserves explicit immediate balance use', async () => {
  const wrapper = mount(PointsItemsPanel, { global }); await flushPromises()
  await wrapper.get('article button').trigger('click')
  await wrapper.get('#item-effect').setValue('grant_balance')
  await wrapper.get('#item-use-mode').setValue('active')
  expect((wrapper.get('[data-testid="item-requires-event"]').element as HTMLInputElement).checked).toBe(true)
  await wrapper.get('[data-testid="item-requires-event"]').setValue(false)
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveManagedItem).toHaveBeenLastCalledWith(expect.objectContaining({ requires_event: false, use_mode: 'active', effect: { kind: 'grant_balance', amount: '1' } }))
  api.fetchManagedItems.mockResolvedValue([{ ...item, requires_event: false, use_mode: 'active', effect: { kind: 'grant_balance', amount: '1' } }])
  const restored = mount(PointsItemsPanel, { global }); await flushPromises()
  await restored.get('article button').trigger('click'); await flushPromises()
  expect((restored.get('[data-testid="item-requires-event"]').element as HTMLInputElement).checked).toBe(false)
  await restored.get('#item-name').setValue('Renamed balance')
  await restored.get('form').trigger('submit'); await flushPromises()
  expect(api.saveManagedItem).toHaveBeenLastCalledWith(expect.objectContaining({ requires_event: false, name: 'Renamed balance' }))
})

it('keeps usage credit dependent on events and resets the option when switching to passive use', async () => {
  const wrapper = mount(PointsItemsPanel, { global }); await flushPromises()
  await wrapper.get('article button').trigger('click')
  await wrapper.get('#item-effect').setValue('grant_balance')
  await wrapper.get('#item-use-mode').setValue('active')
  await wrapper.get('[data-testid="item-requires-event"]').setValue(false)
  await wrapper.get('#item-effect').setValue('usage_credit'); await flushPromises()
  expect((wrapper.get('[data-testid="item-requires-event"]').element as HTMLInputElement).checked).toBe(true)
  expect(wrapper.get('[data-testid="item-requires-event"]').attributes('disabled')).toBeDefined()
  await wrapper.get('#item-effect').setValue('grant_balance')
  await wrapper.get('[data-testid="item-requires-event"]').setValue(false)
  await wrapper.get('#item-use-mode').setValue('passive')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveManagedItem).toHaveBeenLastCalledWith(expect.objectContaining({ requires_event: true, use_mode: 'passive' }))
})

it('previews effect artwork without a separate use animation setting', async () => {
  const wrapper = mount(PointsItemsPanel, { global }); await flushPromises()
  await wrapper.get('article button').trigger('click'); await flushPromises()
  expect(wrapper.get('[data-testid="preview-item-use"]').attributes('disabled')).toBeUndefined()
  await wrapper.get('[data-testid="preview-item-use"]').trigger('click'); await flushPromises()
  expect(wrapper.getComponent(ItemUseAnimationPreview).props('asset')).toBe(item.animation_asset)
  expect(wrapper.getComponent(ItemUseAnimationPreview).props('cover')).toBe(item.cover_asset)
  expect(api.saveManagedItem).not.toHaveBeenCalled()
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveManagedItem).toHaveBeenLastCalledWith(expect.objectContaining({ animation_asset: item.animation_asset }))
  expect(api.saveManagedItem.mock.calls.at(-1)![0]).not.toHaveProperty('use_animation_asset')
  expect(wrapper.find('[data-field="use_animation_asset"]').exists()).toBe(false)
})
