import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import EventsAdminView from '../EventsAdminView.vue'
import { blankEventRule, type EventRule } from '@/api/events'
import { itemEffectKinds } from '@/utils/itemEffects'

const api = vi.hoisted(() => ({
  fetchEventCatalog: vi.fn(), fetchEventRules: vi.fn(), fetchEventSettings: vi.fn(), fetchEventLogs: vi.fn(),
  saveEventRule: vi.fn(), disableEventRule: vi.fn(), deleteEventRule: vi.fn(), saveEventSettings: vi.fn(), saveEventScope: vi.fn(), fetchManagedItems: vi.fn(),
  searchUsers: vi.fn(), getUserById: vi.fn(),
  showError: vi.fn(), showSuccess: vi.fn()
}))
vi.mock('@/api/events', async () => ({ ...await vi.importActual('@/api/events'), ...api }))
vi.mock('@/api/pointsShop', () => ({ fetchManagedItems: api.fetchManagedItems }))
vi.mock('@/api/admin', () => ({ adminAPI: { usage: { searchUsers: api.searchUsers }, users: { getById: api.getUserById } } }))
vi.mock('@/stores', () => ({ useAppStore: () => api }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key, te: () => false }) }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

enableAutoUnmount(afterEach)

it('saves item validity in minutes, hours and days, restores it, and rejects invalid durations', async () => {
  const wrapper = render(); await flushPromises()
  for (const unit of ['minute', 'hour', 'day']) {
    await wrapper.findAll('button').find(button => button.text() === 'common.events.addTrigger')!.trigger('click'); await flushPromises()
    await wrapper.get('form input[maxlength="100"]').setValue(`Timed gift ${unit}`)
    await wrapper.get('[data-testid="trigger-action"] select').setValue('grant_item')
    await wrapper.get('select:has(option[value="5"])').setValue('5')
    await wrapper.get('[data-testid="item-validity-unit"]').setValue(unit)
    await wrapper.get('[data-testid="item-validity-duration"]').setValue('-1')
    const calls = api.saveEventRule.mock.calls.length
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(api.saveEventRule).toHaveBeenCalledTimes(calls)
    await wrapper.get('[data-testid="item-validity-duration"]').setValue('2.5')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(api.saveEventRule).toHaveBeenCalledTimes(calls)
    await wrapper.get('[data-testid="item-validity-duration"]').setValue('3')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(api.saveEventRule).toHaveBeenLastCalledWith(expect.objectContaining({
      action: expect.objectContaining({ kind: 'grant_item', validity_duration: 3, validity_unit: unit }),
      actions: [expect.objectContaining({ validity_duration: 3, validity_unit: unit })]
    }))
    await wrapper.findAll('article').find(article => article.text().includes(`Timed gift ${unit}`))!.get('button').trigger('click'); await flushPromises()
    expect((wrapper.get('[data-testid="item-validity-unit"]').element as HTMLSelectElement).value).toBe(unit)
    expect((wrapper.get('[data-testid="item-validity-duration"]').element as HTMLInputElement).value).toBe('3')
    await wrapper.findAll('form button').find(button => button.text() === 'common.cancel')!.trigger('click')
  }
})
const first = (): EventRule => ({ ...blankEventRule('billing.completed'), id: 1, name: 'First trigger', enabled: true, probability: 250000, total_triggered: 3 })
const second = (): EventRule => ({ ...blankEventRule('billing.completed'), id: 2, name: 'Second trigger', probability: 500000 })
const render = () => mount(EventsAdminView, { global: { stubs: {
  BaseDialog: { props: ['show'], template: '<div v-if="show" role="dialog"><slot /></div>' }
} } })
it.each([['user.chat_group_joined', '加入 QQ 群'], ['user.chat_group_left', '退出 QQ 群']])('offers %s and saves its trigger', async (code, name) => {
  api.fetchEventCatalog.mockResolvedValue([{ code, name, group: '用户与身份', status: 'active', fields: ['user_id', 'chat_group_user_id'], description: '' }])
  api.fetchEventRules.mockResolvedValue([])
  const wrapper = render(); await flushPromises()
  expect(wrapper.text()).toContain(name)
  await wrapper.findAll('button').find(button => button.text() === 'common.events.addTrigger')!.trigger('click')
  await wrapper.get('form input[maxlength="100"]').setValue('入群奖励')
  expect(wrapper.get('input[name="trigger-events"]').attributes('value')).toBe(code)
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveEventRule).toHaveBeenLastCalledWith(expect.objectContaining({ name: '入群奖励', event_type: code, event_types: [code] }))
})
beforeEach(() => {
  vi.clearAllMocks()
  api.fetchEventCatalog.mockResolvedValue([
    { code: 'billing.completed', name: 'Billing complete', group: 'Billing', status: 'active', fields: ['user_id', 'actual_cost'], description: '' },
    { code: 'shield.triggered', name: 'Shield trigger', group: 'Future', status: 'reserved', fields: [], description: '' }
  ])
  api.fetchEventRules.mockResolvedValue([first(), second()])
  api.fetchManagedItems.mockResolvedValue([{ id: 5, name: 'Gift', effect: { kind: 'grant_points', points: 10 } }])
  api.fetchEventSettings.mockResolvedValue({ enabled: true, scope: { mode: 'all', user_ids: [] }, settlement_disabled: false, pending: 0, processed: 2, failed: 0 })
  api.saveEventScope.mockImplementation(async scope => ({ enabled: true, scope, settlement_disabled: false, pending: 0, processed: 2, failed: 0 }))
  api.getUserById.mockResolvedValue({ id: 2, email: 'user2@example.com' })
  api.searchUsers.mockResolvedValue([{ id: 2, email: 'user2@example.com' }])
  api.deleteEventRule.mockResolvedValue({ deleted: true })
  api.fetchEventLogs.mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 })
  api.saveEventRule.mockImplementation(async (rule: EventRule) => ({ ...rule, id: rule.id || 3, total_triggered: rule.total_triggered || 0 }))
})

it('creates another independent trigger disabled by default and converts percentage precisely', async () => {
  const wrapper = render(); await flushPromises()
  expect(wrapper.findAll('article')).toHaveLength(2)
  await wrapper.findAll('button').find(button => button.text() === 'common.events.addTrigger')!.trigger('click'); await flushPromises()
  expect((wrapper.get('[data-testid="trigger-enabled"]').element as HTMLInputElement).checked).toBe(false)
  expect(wrapper.findAll('input[name="trigger-events"]').map(input => input.attributes('value'))).toEqual(['billing.completed'])
  await wrapper.get('form input[maxlength="100"]').setValue('Third trigger')
  await wrapper.get('form input[step="0.0001"]').setValue('12.3456')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveEventRule).toHaveBeenCalledWith(expect.objectContaining({ id: 0, event_type: 'billing.completed', name: 'Third trigger', enabled: false, probability: 123456 }))
  expect(wrapper.findAll('article')).toHaveLength(3)
  expect(wrapper.text()).toContain('First trigger'); expect(wrapper.text()).toContain('Second trigger')
})

it('edits only the selected trigger and keeps the other triggers', async () => {
  const wrapper = render(); await flushPromises()
  await wrapper.findAll('article')[1].get('button').trigger('click'); await flushPromises()
  expect((wrapper.get('form input[maxlength="100"]').element as HTMLInputElement).value).toBe('Second trigger')
  await wrapper.get('form input[maxlength="100"]').setValue('Second edited')
  await wrapper.get('form input[step="0.0001"]').setValue('100')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveEventRule).toHaveBeenCalledTimes(1)
  expect(api.saveEventRule).toHaveBeenCalledWith(expect.objectContaining({ id: 2, name: 'Second edited', probability: 1000000 }))
  expect(wrapper.findAll('article')).toHaveLength(2)
  expect(wrapper.text()).toContain('First trigger'); expect(wrapper.text()).toContain('Second edited')
})

it('blocks invalid probabilities and requires values for added conditions', async () => {
  const wrapper = render(); await flushPromises()
  await wrapper.findAll('button').find(button => button.text() === 'common.events.addTrigger')!.trigger('click'); await flushPromises()
  await wrapper.get('form input[maxlength="100"]').setValue('Conditional')
  for (const invalid of ['-1', '100.1']) {
    await wrapper.get('form input[step="0.0001"]').setValue(invalid)
    await wrapper.get('form').trigger('submit')
  }
  expect(api.saveEventRule).not.toHaveBeenCalled()
  await wrapper.get('form input[step="0.0001"]').setValue('0')
  const addCondition = wrapper.findAll('form button').find(button => button.text() === 'common.events.addCondition')!
  await addCondition.trigger('click')
  await wrapper.get('form').trigger('submit')
  expect(api.saveEventRule).not.toHaveBeenCalled()
  await wrapper.get('form input[maxlength="1024"]').setValue('2')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveEventRule).toHaveBeenCalledWith(expect.objectContaining({ probability: 0, conditions: [{ field: 'user_id', operator: 'eq', value: '2' }] }))
})

it('loads execution pages independently and resets pagination when filtering', async () => {
  api.fetchEventLogs.mockResolvedValue({ items: [{ id: 1, event_type: 'billing.completed', user_id: 2, status: 'applied', created_at: '2026-11-28T00:00:00Z' }], total: 41, page: 1, page_size: 20 })
  const wrapper = render(); await flushPromises()
  await wrapper.findAll('[role="tab"]')[1].trigger('click'); await flushPromises()
  expect(api.fetchEventLogs).toHaveBeenLastCalledWith(true, '', '', 1)
  const next = wrapper.findAll('button').find(button => button.text() === 'common.next')!
  await next.trigger('click'); await flushPromises()
  expect(api.fetchEventLogs).toHaveBeenLastCalledWith(true, '', '', 2)
  await wrapper.get('select').setValue('billing.completed'); await flushPromises()
  expect(api.fetchEventLogs).toHaveBeenLastCalledWith(true, 'billing.completed', '', 1)
})

it('does not permit configuration when loading fails and preserves the retry path', async () => {
  api.fetchEventRules.mockRejectedValueOnce(new Error('offline'))
  const wrapper = render(); await flushPromises()
  expect(wrapper.find('form').exists()).toBe(false)
  expect(wrapper.findAll('article')).toHaveLength(0)
  expect(api.saveEventRule).not.toHaveBeenCalled()
  await wrapper.get('[role="alert"] button').trigger('click'); await flushPromises()
  expect(wrapper.findAll('article')).toHaveLength(2)
})

it('searches and adds a user, persists scope and restores it when reopened', async () => {
  vi.useFakeTimers()
  try {
    const wrapper = render(); await flushPromises()
    const open = () => wrapper.findAll('button').find(button => button.text() === 'common.events.enableScope')!.trigger('click')
    await open()
    expect((wrapper.get('input[value="all"]').element as HTMLInputElement).checked).toBe(true)
    await wrapper.get('input[value="users"]').setValue()
    await wrapper.get('input[autocomplete="off"]').setValue('user2')
    await vi.advanceTimersByTimeAsync(300); await flushPromises()
    expect(api.searchUsers).toHaveBeenCalledWith('user2')
    await wrapper.findAll('button').find(button => button.text().includes('user2@example.com'))!.trigger('click')
    expect(wrapper.text()).toContain('#2')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(api.saveEventScope).toHaveBeenCalledWith({ mode: 'users', user_ids: [2] })
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    await open(); await flushPromises()
    expect((wrapper.get('input[value="users"]').element as HTMLInputElement).checked).toBe(true)
    expect(wrapper.text()).toContain('user2@example.com')
    await wrapper.get('input[value="all"]').setValue()
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(api.saveEventScope).toHaveBeenLastCalledWith({ mode: 'all', user_ids: [] })
    expect(api.saveEventSettings).not.toHaveBeenCalled()
  } finally { vi.useRealTimers() }
})

it('keeps scope edits after save failure and discards unsaved changes on cancel', async () => {
  const wrapper = render(); await flushPromises()
  const open = () => wrapper.findAll('button').find(button => button.text() === 'common.events.enableScope')!.trigger('click')
  await open()
  await wrapper.get('input[value="users"]').setValue()
  api.saveEventScope.mockRejectedValueOnce(new Error('save failed'))
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveEventScope).toHaveBeenCalledWith({ mode: 'users', user_ids: [] })
  expect(api.showError).toHaveBeenCalledWith('save failed')
  expect(wrapper.find('[role="dialog"]').exists()).toBe(true)
  expect((wrapper.get('input[value="users"]').element as HTMLInputElement).checked).toBe(true)
  await wrapper.findAll('form button').find(button => button.text() === 'common.cancel')!.trigger('click')
  await open()
  expect((wrapper.get('input[value="all"]').element as HTMLInputElement).checked).toBe(true)
})


it('requires one owned credit item for the current user and locks those fields', async () => {
  api.fetchManagedItems.mockResolvedValue([{ id: 7, name: 'Credit', effect: { kind: 'usage_credit', credit: '1', min_percent: 50, exhaust_percent: 10 } }])
  const rule = first(); rule.action = { kind: 'item_effect', item_id: 7, quantity: 1, points: 0, consume_item: true }
  api.fetchEventRules.mockResolvedValue([rule])
  const wrapper = render(); await flushPromises()
  await wrapper.get('article button').trigger('click'); await flushPromises()
  expect(wrapper.get('form input[max="1000000"]').attributes('disabled')).toBeDefined()
  expect(wrapper.findAll('form input[type="checkbox"]').at(-1)!.attributes('disabled')).toBeDefined()
  expect(wrapper.text()).toContain('common.events.creditRuleHint')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveEventRule).toHaveBeenCalledWith(expect.objectContaining({ recipient: 'user', action: expect.objectContaining({ item_id: 7, quantity: 1, consume_item: true }) }))
})

it('selects by effect with the same effect choices as item configuration and restores the saved selection', async () => {
  const wrapper = render(); await flushPromises()
  await wrapper.get('article button').trigger('click'); await flushPromises()
  const action = wrapper.get('[data-testid="trigger-action"]')
  await action.get('select').setValue('item_effect')
  await action.get('[data-testid="effect-selection-mode"]').setValue('effect')
  expect(action.get('[data-testid="effect-selection-kind"]').findAll('option').map(o => o.attributes('value'))).toEqual([...itemEffectKinds])
  expect(action.get('input[max="1000000"]').attributes('disabled')).toBeDefined()
  expect(action.get('input[type="checkbox"]').attributes('disabled')).toBeDefined()
  expect(action.find('select:has(option[value="5"])').exists()).toBe(false)
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveEventRule).toHaveBeenLastCalledWith(expect.objectContaining({ recipient: 'user', actions: [expect.objectContaining({ kind: 'item_effect', item_id: 0, effect_kind: 'usage_credit', quantity: 1, consume_item: true })] }))
  await wrapper.get('article button').trigger('click'); await flushPromises()
  expect(wrapper.get('[data-testid="effect-selection-mode"]').element).toHaveProperty('value', 'effect')
  expect(wrapper.get('[data-testid="effect-selection-kind"]').element).toHaveProperty('value', 'usage_credit')
  for (const kind of itemEffectKinds) {
    await wrapper.get('[data-testid="effect-selection-kind"]').setValue(kind)
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(api.saveEventRule).toHaveBeenLastCalledWith(expect.objectContaining({ action: expect.objectContaining({ effect_kind: kind, item_id: 0, consume_item: true }) }))
    await wrapper.get('article button').trigger('click'); await flushPromises()
  }
  await wrapper.get('[data-testid="effect-selection-mode"]').setValue('item')
  await wrapper.get('select:has(option[value="5"])').setValue('5')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveEventRule.mock.lastCall![0].action).toMatchObject({ kind: 'item_effect', item_id: 5 })
  expect(api.saveEventRule.mock.lastCall![0].action.effect_kind).toBeUndefined()
})

it('supports effect selection without requiring a currently defined item and clears it on action changes', async () => {
  api.fetchManagedItems.mockResolvedValue([])
  const rule = first(); rule.action = { kind: 'item_effect', item_id: 0, effect_kind: 'usage_credit', quantity: 1, points: 0, consume_item: true }
  api.fetchEventRules.mockResolvedValue([rule])
  const wrapper = render(); await flushPromises()
  await wrapper.get('article button').trigger('click'); await flushPromises()
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveEventRule).toHaveBeenCalledOnce()
  await wrapper.get('article button').trigger('click'); await flushPromises()
  await wrapper.get('[data-testid="trigger-action"] select').setValue('grant_points')
  await wrapper.get('input[max="1000000000000"]').setValue('10')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveEventRule.mock.lastCall![0].action.effect_kind).toBeUndefined()
})

it('deletes only after confirmation, keeps the trigger on failure and removes it on success', async () => {
  const wrapper = render(); await flushPromises()
  await wrapper.findAll('article')[0].findAll('button').find(button => button.text() === 'common.delete')!.trigger('click')
  expect(api.deleteEventRule).not.toHaveBeenCalled()
  api.deleteEventRule.mockRejectedValueOnce(new Error('delete failed'))
  await wrapper.get('[data-testid="confirm-delete-trigger"]').trigger('click'); await flushPromises()
  expect(wrapper.findAll('article')).toHaveLength(2)
  expect(api.showError).toHaveBeenCalledWith('delete failed')
  await wrapper.get('[data-testid="confirm-delete-trigger"]').trigger('click'); await flushPromises()
  expect(api.deleteEventRule).toHaveBeenLastCalledWith(1)
  expect(wrapper.findAll('article')).toHaveLength(1)
  expect(wrapper.text()).toContain('Second trigger')
})

it('lists existing items with unavailable reasons instead of hiding them, and reloads when opened', async () => {
  api.fetchManagedItems.mockResolvedValue([
    { id: 7, name: 'Credit item', status: 'active', effect: { kind: 'usage_credit' } },
    { id: 8, name: 'Unconfigured item', status: 'active' },
    { id: 9, name: 'Disabled item', status: 'disabled', effect: { kind: 'grant_points' } }
  ])
  api.fetchEventCatalog.mockResolvedValue([
    { code: 'user.logged_in', name: 'Login', group: 'User', status: 'active', fields: [] },
    { code: 'billing.completed', name: 'Billing', group: 'Billing', status: 'active', fields: [] },
    { code: 'billing.calculated', name: 'Cost calculated', group: 'Billing', status: 'active', fields: [] }
  ])
  const wrapper = render(); await flushPromises()
  await wrapper.findAll('button').find(button => button.text() === 'common.events.addTrigger')!.trigger('click'); await flushPromises()
  expect(api.fetchManagedItems).toHaveBeenCalledTimes(2)
  await wrapper.get('input[name="trigger-events"][value="user.logged_in"]').setValue(true)
  await wrapper.get('form select:has(option[value="item_effect"])').setValue('item_effect')
  const itemSelect = wrapper.get('form select:has(option[value="7"])')
  expect(itemSelect.text()).toContain('Credit item')
  expect(itemSelect.get('option[value="7"]').attributes('disabled')).toBeUndefined()
  expect(itemSelect.get('option[value="8"]').text()).toContain('common.events.noEffect')
  expect(itemSelect.get('option[value="9"]').attributes('disabled')).toBeDefined()
  for (const eventType of ['user.logged_in', 'billing.calculated', 'billing.completed']) {
    for (const input of wrapper.findAll('input[name="trigger-events"]')) await input.setValue(input.attributes('value') === eventType)
    expect(wrapper.get('form select:has(option[value="7"])').get('option[value="7"]').attributes('disabled')).toBeUndefined()
    await wrapper.get('form select:has(option[value="7"])').setValue('7')
    await wrapper.get('form input[maxlength="100"]').setValue('Token shield')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(api.saveEventRule).toHaveBeenLastCalledWith(expect.objectContaining({ event_type: eventType, action: expect.objectContaining({ item_id: 7, quantity: 1, consume_item: true }) }))
    if (eventType !== 'billing.completed') {
      await wrapper.findAll('button').find(button => button.text() === 'common.events.addTrigger')!.trigger('click'); await flushPromises()
      await wrapper.get('form select:has(option[value="item_effect"])').setValue('item_effect')
    }
  }
})

it('selects multiple events, configures separate action probabilities and restores them when editing', async () => {
  api.fetchEventCatalog.mockResolvedValue([
    { code: 'billing.completed', name: 'Billing', group: 'Billing', status: 'active', fields: ['user_id', 'actual_cost'] },
    { code: 'user.logged_in', name: 'Login', group: 'User', status: 'active', fields: ['user_id'] }
  ])
  const wrapper = render(); await flushPromises()
  await wrapper.findAll('button').find(button => button.text() === 'common.events.addTrigger')!.trigger('click'); await flushPromises()
  await wrapper.get('form input[maxlength="100"]').setValue('Multiple actions')
  await wrapper.get('input[name="trigger-events"][value="user.logged_in"]').setValue(true)
  await wrapper.get('[data-testid="trigger-action"] input[step="0.0001"]').setValue('12.3456')
  await wrapper.get('[data-testid="add-action"]').trigger('click')
  const secondAction = wrapper.findAll('[data-testid="trigger-action"]')[1]!
  await secondAction.get('select').setValue('grant_item')
  await secondAction.get('select:has(option[value="5"])').setValue('5')
  await secondAction.get('input[max="1000000"]').setValue('2')
  await secondAction.get('input[step="0.0001"]').setValue('100')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveEventRule).toHaveBeenLastCalledWith(expect.objectContaining({
    event_types: ['billing.completed', 'user.logged_in'],
    actions: [expect.objectContaining({ kind: 'grant_points', probability: 123456 }), expect.objectContaining({ kind: 'grant_item', item_id: 5, quantity: 2, probability: 1000000 })]
  }))
  const newRule = wrapper.findAll('article').find(article => article.text().includes('Multiple actions'))!
  await newRule.get('button').trigger('click'); await flushPromises()
  expect(wrapper.findAll('input[name="trigger-events"]').every(input => (input.element as HTMLInputElement).checked)).toBe(true)
  expect(wrapper.findAll('[data-testid="trigger-action"]')).toHaveLength(2)
  expect((wrapper.findAll('[data-testid="trigger-action"]')[0]!.get('input[step="0.0001"]').element as HTMLInputElement).value).toBe('12.3456')
  await wrapper.findAll('[data-testid="remove-action"]')[1]!.trigger('click')
  expect(wrapper.findAll('[data-testid="trigger-action"]')).toHaveLength(1)
  expect(wrapper.get('[data-testid="remove-action"]').attributes('disabled')).toBeDefined()
})

it('blocks empty event selection and incompatible conditions without silently removing them', async () => {
  api.fetchEventCatalog.mockResolvedValue([
    { code: 'billing.completed', name: 'Billing', group: 'Billing', status: 'active', fields: ['user_id', 'actual_cost'] },
    { code: 'user.logged_in', name: 'Login', group: 'User', status: 'active', fields: ['user_id'] }
  ])
  const wrapper = render(); await flushPromises()
  await wrapper.findAll('button').find(button => button.text() === 'common.events.addTrigger')!.trigger('click'); await flushPromises()
  await wrapper.get('form input[maxlength="100"]').setValue('Conditions')
  await wrapper.findAll('form button').find(button => button.text() === 'common.events.addCondition')!.trigger('click')
  await wrapper.get('form select[aria-label="common.events.field"]').setValue('actual_cost')
  await wrapper.get('form input[maxlength="1024"]').setValue('1')
  await wrapper.get('input[name="trigger-events"][value="user.logged_in"]').setValue(true)
  expect(wrapper.get('form select[aria-label="common.events.field"]').text()).toContain('common.events.incompatibleField')
  await wrapper.get('form').trigger('submit'); expect(api.saveEventRule).not.toHaveBeenCalled()
  await wrapper.get('form select[aria-label="common.events.field"]').setValue('user_id')
  for (const checkbox of wrapper.findAll('input[name="trigger-events"]')) await checkbox.setValue(false)
  await wrapper.get('form').trigger('submit'); expect(api.saveEventRule).not.toHaveBeenCalled()
  expect(wrapper.get('form input[maxlength="1024"]').element).toHaveProperty('value', '1')
})

it('validates probabilities on every action and clears multi-action drafts when opening a legacy rule', async () => {
  const multi = { ...first(), event_types: ['billing.completed'], actions: [{ ...first().action, probability: 100000 }, { ...first().action, probability: 200000 }] }
  api.fetchEventRules.mockResolvedValue([multi, second()])
  const wrapper = render(); await flushPromises()
  await wrapper.findAll('article')[0]!.get('button').trigger('click'); await flushPromises()
  const input = wrapper.findAll('[data-testid="trigger-action"]')[1]!.get('input[step="0.0001"]')
  await input.setValue('100.1'); await wrapper.get('form').trigger('submit')
  expect(api.saveEventRule).not.toHaveBeenCalled()
  await wrapper.findAll('form button').find(button => button.text() === 'common.cancel')!.trigger('click')
  await wrapper.findAll('article')[1]!.get('button').trigger('click'); await flushPromises()
  expect(wrapper.findAll('[data-testid="trigger-action"]')).toHaveLength(1)
  expect((wrapper.get('input[step="0.0001"]').element as HTMLInputElement).value).toBe('50')
})
