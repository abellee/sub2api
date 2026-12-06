import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import UserItemsModal from '../UserItemsModal.vue'

const api = vi.hoisted(() => ({ fetchInventory: vi.fn(), changeInventory: vi.fn(), discardInventory: vi.fn(), activateInventory: vi.fn(), fetchManagedItems: vi.fn() }))
vi.mock('@/api/inventory', () => api)
vi.mock('@/api/pointsShop', () => ({ fetchManagedItems: api.fetchManagedItems }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string, values?: Record<string, unknown>) => key + (values ? JSON.stringify(values) : '') }) }))
const item = { id: 7, name: 'Credit', description: 'Discount', cover_asset: 'cover', active_asset: 'active', expired_asset: 'expired', animation_asset: 'effect-animation', general_animation_asset: 'general-animation', status: 'active', quantity: 3, initial_credit: '1.00000000', remaining_credit: '0.80000000' }
const page = { items: [item], total: 1, total_quantity: 3, page: 1, page_size: 20 }
const global = { stubs: {
  BaseDialog: { props: ['show', 'title'], template: '<div v-if="show" role="dialog" :aria-label="title"><slot /><slot name="footer" /></div>' },
  PointsAssetPreview: { props: ['asset', 'animation'], template: '<div data-testid="item-icon" :data-animation="animation">{{ asset }}</div>' }
} }
enableAutoUnmount(afterEach)

it('shows separate expiry batches and refreshes to expired state when the deadline passes', async () => {
  vi.useFakeTimers()
  try {
    const expiresAt = new Date(Date.now() + 2000).toISOString()
    api.fetchInventory.mockResolvedValueOnce({ ...page, items: [{ ...item, batch_id: 10, expires_at: expiresAt }, { ...item, batch_id: 11, expires_at: new Date(Date.now() + 60000).toISOString() }], total: 2, total_quantity: 6 })
    const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2 }, global }); await flushPromises()
    expect(wrapper.findAll('[data-testid="item-expires-at"]')).toHaveLength(2)
    expect(wrapper.findAll('[data-item-id="7"]')).toHaveLength(2)
    api.fetchInventory.mockResolvedValueOnce({ ...page, items: [{ ...item, expired: true }, { ...item, batch_id: 11, expires_at: new Date(Date.now() + 60000).toISOString() }], total: 2 })
    await vi.advanceTimersByTimeAsync(2200); await flushPromises()
    expect(api.fetchInventory).toHaveBeenCalledTimes(2)
    expect(wrapper.get('[data-expired="true"]').text()).toContain('common.inventory.expired')
    expect(wrapper.get('[data-expired="true"] [data-testid="item-icon"]').text()).toBe('expired')
    expect(wrapper.get('[data-expired="true"] [data-testid="discard-item"]').exists()).toBe(true)
    await wrapper.setProps({ show: false })
    await vi.advanceTimersByTimeAsync(65000)
    expect(api.fetchInventory).toHaveBeenCalledTimes(2)
  } finally { vi.useRealTimers() }
})
beforeEach(() => {
  vi.clearAllMocks()
  api.fetchInventory.mockResolvedValue(page)
  api.fetchManagedItems.mockResolvedValue([{ ...item }, { id: 8, name: 'Disabled', status: 'disabled' }])
  api.changeInventory.mockResolvedValue({ applied: true })
  api.discardInventory.mockResolvedValue({ applied: true })
})

it('shows the current user inventory, artwork, quantity and remaining credit without admin controls', async () => {
  const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2 }, global }); await flushPromises()
  expect(api.fetchInventory).toHaveBeenCalledWith(2, false, 1)
  expect(api.fetchManagedItems).not.toHaveBeenCalled()
  expect(wrapper.text()).toContain('Credit'); expect(wrapper.text()).toContain('×3'); expect(wrapper.text()).toContain('0.80')
  expect(wrapper.get('[data-testid="item-icon"]').text()).toBe('cover')
  expect(wrapper.find('[data-testid="inventory-grant"]').exists()).toBe(false)
  expect(wrapper.find('[data-testid="delete-quantity"]').exists()).toBe(false)
})

it('opens complete item details with exact credit, effect properties, scope and expiry', async () => {
  const expiresAt = '2026-12-06T10:00:00+08:00'
  api.fetchInventory.mockResolvedValue({ ...page, items: [{ ...item, expires_at: expiresAt, remaining_credit: '0.00000001', effect: { kind: 'usage_credit', credit: '1', min_percent: 10, exhaust_percent: 5 }, usage_scope: { models: ['neon'], request_types: ['stream'], billing_modes: ['token'], group_ids: [174], deduction_limit: { duration: 2, unit: 'day', amount: '0.15' }, time_window: { mode: 'daily', start_time: '09:00', end_time: '18:00' } } }] })
  const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2 }, global }); await flushPromises()
  expect(wrapper.find('[data-testid="item-details-dialog"]').exists()).toBe(false)
  await wrapper.get('[data-testid="item-details"]').trigger('click')
  const dialog = wrapper.get('[data-testid="item-details-dialog"]')
  for (const text of ['Credit', 'Discount', '×3', '$0.00000001', '10%', '5%', new Date(expiresAt).toLocaleString()]) expect(dialog.text()).toContain(text)
  expect(dialog.find('[data-testid="item-scope-summary"]').exists()).toBe(false)
  await dialog.findAll('[role="tab"]')[1]!.trigger('click')
  expect(dialog.find('[data-testid="item-properties"]').exists()).toBe(false)
  expect(dialog.get('[data-testid="item-limit-summary"]').text()).toContain('"duration":2')
  expect(dialog.get('[data-testid="item-limit-summary"]').text()).toContain('"amount":"0.15"')
  for (const text of ['neon', 'usage.stream', '#174', '09:00', '18:00']) expect(dialog.text()).toContain(text)
  expect(api.fetchManagedItems).not.toHaveBeenCalled()
  await wrapper.get('[data-testid="close-item-details"]').trigger('click')
  expect(wrapper.find('[data-testid="item-details-dialog"]').exists()).toBe(false)
  expect(wrapper.find('[data-testid="inventory-modal"]').exists()).toBe(true)
})

it('allows viewing expired details without incorrectly calling them permanent, and clears on identity changes', async () => {
  api.fetchInventory.mockResolvedValue({ ...page, items: [{ ...item, expired: true }] })
  const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2 }, global }); await flushPromises()
  await wrapper.get('[data-testid="item-details"]').trigger('click')
  expect(wrapper.get('[data-testid="item-details-dialog"]').text()).toContain('common.inventory.expired')
  expect(wrapper.get('[data-testid="item-details-dialog"]').text()).not.toContain('common.inventory.permanent')
  await wrapper.setProps({ show: false })
  expect(wrapper.find('[data-testid="item-details-dialog"]').exists()).toBe(false)
})

it('requires gift confirmation, filters disabled items, validates quantity and safely retries the same request', async () => {
  const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2, admin: true }, global }); await flushPromises()
  expect(api.fetchManagedItems).toHaveBeenCalledWith(true)
  expect(wrapper.get('[data-testid="grant-item"]').text()).not.toContain('Disabled')
  await wrapper.get('[data-testid="grant-item"]').setValue('7')
  await wrapper.get('[data-testid="grant-quantity"]').setValue('1.5')
  await wrapper.get('[data-testid="inventory-grant"] form').trigger('submit')
  expect(wrapper.find('[data-testid="inventory-confirm"]').exists()).toBe(false)
  await wrapper.get('[data-testid="grant-quantity"]').setValue('5')
  await wrapper.get('[data-testid="inventory-grant"] form').trigger('submit')
  expect(api.changeInventory).not.toHaveBeenCalled()
  expect(wrapper.get('[data-testid="inventory-confirm"]').text()).toContain('confirmGrant')
  api.changeInventory.mockRejectedValueOnce(new Error('network timeout'))
  await wrapper.get('[data-testid="confirm-inventory"]').trigger('click'); await flushPromises()
  const first = api.changeInventory.mock.calls[0]
  expect(first).toEqual([2, { operation: 'grant', item_id: 7, quantity: 5, request_id: expect.any(String) }])
  expect(wrapper.text()).toContain('network timeout')
  await wrapper.get('[data-testid="confirm-inventory"]').trigger('click'); await flushPromises()
  expect(api.changeInventory.mock.calls[1]).toEqual(first)
  expect(wrapper.find('[data-testid="inventory-confirm"]').exists()).toBe(false)
  expect(wrapper.text()).toContain('common.inventory.granted')
})

it('deletes only the selected quantity after confirmation', async () => {
  const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2, admin: true }, global }); await flushPromises()
  await wrapper.get('[data-item-id="7"] [data-testid="admin-delete-item"]').trigger('click')
  await wrapper.get('[data-testid="delete-quantity"]').setValue('4')
  await wrapper.get('[data-item-id="7"] form').trigger('submit')
  expect(wrapper.find('[data-testid="inventory-confirm"]').exists()).toBe(false)
  await wrapper.get('[data-testid="delete-quantity"]').setValue('2')
  await wrapper.get('[data-item-id="7"] form').trigger('submit')
  expect(api.changeInventory).not.toHaveBeenCalled()
  await wrapper.get('[data-testid="confirm-inventory"]').trigger('click'); await flushPromises()
  expect(api.changeInventory).toHaveBeenCalledWith(2, expect.objectContaining({ operation: 'delete', item_id: 7, quantity: 2 }))
})

it('deletes the chosen batch when two batches contain the same item', async () => {
  api.fetchInventory.mockResolvedValue({ ...page, items: [{ ...item, batch_id: 10 }, { ...item, batch_id: 11 }], total: 2, total_quantity: 6 })
  const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2, admin: true }, global }); await flushPromises()
  await wrapper.findAll('[data-item-id="7"]')[1]!.get('[data-testid="admin-delete-item"]').trigger('click')
  expect(wrapper.findAll('[data-testid="delete-quantity"]')).toHaveLength(1)
  await wrapper.get('[data-testid="delete-quantity"]').setValue('2')
  await wrapper.findAll('[data-item-id="7"]')[1]!.get('form').trigger('submit')
  await wrapper.get('[data-testid="confirm-inventory"]').trigger('click'); await flushPromises()
  expect(api.changeInventory).toHaveBeenCalledWith(2, expect.objectContaining({ operation: 'delete', item_id: 7, batch_id: 11, quantity: 2 }))
})

it('handles empty inventory and load failures without showing stale data', async () => {
  api.fetchInventory.mockResolvedValueOnce({ ...page, items: [], total: 0, total_quantity: 0 })
  const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2 }, global }); await flushPromises()
  expect(wrapper.text()).toContain('common.inventory.empty')
  api.fetchInventory.mockRejectedValueOnce(new Error('offline'))
  await wrapper.setProps({ show: false }); await wrapper.setProps({ show: true }); await flushPromises()
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  expect(wrapper.find('[data-item-id="7"]').exists()).toBe(false)
})

it('discards results for a user whose dialog was closed', async () => {
  let resolve!: (data: typeof page) => void
  api.fetchInventory.mockReturnValueOnce(new Promise(r => { resolve = r }))
  const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2 }, global })
  await wrapper.setProps({ show: false })
  resolve(page); await flushPromises()
  expect(wrapper.find('[data-item-id="7"]').exists()).toBe(false)
})

it('returns directly to the last available page after inventory shrinks', async () => {
  api.fetchInventory.mockResolvedValueOnce({ ...page, total: 21 })
  const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2 }, global }); await flushPromises()
  api.fetchInventory.mockResolvedValueOnce({ ...page, items: [], page: 2 })
  const next = wrapper.findAll('button').find(button => button.text() === 'common.next')!
  await next.trigger('click'); await flushPromises()
  expect(api.fetchInventory.mock.calls.map(call => call[2])).toEqual([1, 2, 1])
  expect(wrapper.find('[data-item-id="7"]').exists()).toBe(true)
})

it('shows each cover, name and credit vertically inside its own card without a separate details panel', async () => {
  api.fetchInventory.mockResolvedValue({ ...page, items: [item, { ...item, id: 8, name: 'Second item', quantity: 2, remaining_credit: '0.25000000' }], total: 2, total_quantity: 5 })
  const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2 }, global }); await flushPromises()
  expect(wrapper.findAll('.inventory-slot')).toHaveLength(2)
  const first = wrapper.get('[data-item-id="7"]')
  expect(first.get('.inventory-quantity').text()).toBe('×3')
  expect(first.get('.inventory-name').text()).toBe('Credit')
  expect(first.get('.inventory-credit').text()).toBe('$0.80 / $1.00')
  expect(first.get('.inventory-art').element.compareDocumentPosition(first.get('.inventory-name').element) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  expect(first.get('.inventory-name').element.compareDocumentPosition(first.get('.inventory-credit').element) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  expect(wrapper.get('[data-item-id="8"] .inventory-credit').text()).toBe('$0.25 / $1.00')
  expect(wrapper.find('.inventory-details').exists()).toBe(false)
})

it('displays original covers and rounds credit amounts to two decimal places', async () => {
  api.fetchInventory.mockResolvedValue({ ...page, items: [{ ...item, initial_credit: '12.34500000', remaining_credit: '0.12600000' }] })
  const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2 }, global }); await flushPromises()
  expect(wrapper.get('[data-testid="item-icon"]').text()).toBe('cover')
  const details = wrapper.get('[data-item-id="7"] .inventory-credit').text()
  expect(details).toContain('12.35')
  expect(details).toContain('0.13')
  expect(details).not.toContain('0.12600000')
})

it('omits the amount row for items without a monetary allowance', async () => {
  api.fetchInventory.mockResolvedValue({ ...page, items: [{ ...item, remaining_credit: undefined, initial_credit: undefined }] })
  const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2 }, global }); await flushPromises()
  expect(wrapper.get('.inventory-name').text()).toBe('Credit')
  expect(wrapper.find('.inventory-credit').exists()).toBe(false)
})

it('separates usable and expired stacks and never deletes usable items from an expired card', async () => {
  api.fetchInventory.mockResolvedValue({ ...page, items: [item, { ...item, expired: true, quantity: 5, remaining_credit: '0.00000000' }], total: 2 })
  const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2, admin: true }, global }); await flushPromises()
  const active = wrapper.get('[data-item-id="7"][data-expired="false"]')
  const expired = wrapper.get('[data-item-id="7"][data-expired="true"]')
  expect(active.get('[data-testid="item-icon"]').text()).toBe('cover')
  expect(active.get('.inventory-quantity').text()).toBe('×3')
  expect(expired.get('[data-testid="item-icon"]').text()).toBe('expired')
  expect(expired.get('.inventory-quantity').text()).toBe('×5')
  expect(expired.get('.inventory-credit').text()).toBe('$0.00 / $1.00')
  expect(expired.text()).toContain('common.inventory.expired')
  expect(expired.find('[data-testid="admin-delete-item"]').exists()).toBe(false)
  await active.get('[data-testid="admin-delete-item"]').trigger('click')
  expect(active.find('form').exists()).toBe(true)
  expect(expired.find('form').exists()).toBe(false)
})

it('plays the general or effect animation on hover and keyboard focus, then restores the correct artwork', async () => {
  api.fetchInventory.mockResolvedValue({ ...page, items: [item, { ...item, expired: true, quantity: 2 }], total: 2 })
  const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2 }, global }); await flushPromises()
  for (const [state, animation, cover] of [[false, 'general-animation', 'cover'], [true, 'effect-animation', 'expired']] as const) {
    const card = wrapper.get(`[data-expired="${state}"]`)
    const art = card.get('.inventory-art')
    await art.trigger('mouseenter')
    expect(card.get('[data-testid="item-icon"]').text()).toBe(animation)
    expect(card.get('[data-testid="item-icon"]').attributes('data-animation')).toBe('true')
    await art.trigger('mouseleave')
    expect(card.get('[data-testid="item-icon"]').text()).toBe(cover)
    await art.trigger('focus')
    expect(card.get('[data-testid="item-icon"]').text()).toBe(animation)
    await art.trigger('blur')
    expect(card.get('[data-testid="item-icon"]').text()).toBe(cover)
  }
})

it('keeps the original cover when an existing item has no general animation configured', async () => {
  api.fetchInventory.mockResolvedValue({ ...page, items: [{ ...item, general_animation_asset: '' }] })
  const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2 }, global }); await flushPromises()
  await wrapper.get('.inventory-art').trigger('mouseenter')
  expect(wrapper.get('[data-testid="item-icon"]').text()).toBe('cover')
  expect(wrapper.get('[data-testid="item-icon"]').attributes('data-animation')).toBe('false')
})

it('discards only an expired stack after a second confirmation and refreshes inventory', async () => {
  api.fetchInventory.mockResolvedValueOnce({ ...page, items: [item, { ...item, expired: true, quantity: 5 }], total: 2 })
  const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2 }, global }); await flushPromises()
  expect(wrapper.get('[data-expired="false"]').find('[data-testid="discard-item"]').exists()).toBe(false)
  const trash = wrapper.get('[data-expired="true"] [data-testid="discard-item"]')
  expect(trash.attributes('aria-label')).toContain('common.inventory.discardItem')
  await trash.trigger('click')
  expect(api.discardInventory).not.toHaveBeenCalled()
  expect(wrapper.get('[role="dialog"][aria-label="common.inventory.discardTitle"] [data-testid="inventory-confirm"]').exists()).toBe(true)
  expect(wrapper.get('[data-testid="inventory-modal"]').find('[data-testid="inventory-confirm"]').exists()).toBe(false)
  expect(wrapper.get('[data-testid="inventory-confirm"]').text()).toContain('common.inventory.confirmDiscard{"name":"Credit","quantity":5}')
  await wrapper.get('[data-testid="inventory-confirm"] button').trigger('click')
  expect(wrapper.find('[data-testid="inventory-confirm"]').exists()).toBe(false)
  expect(api.discardInventory).not.toHaveBeenCalled()
  await trash.trigger('click')
  await wrapper.get('[data-testid="confirm-inventory"]').trigger('click'); await flushPromises()
  expect(api.discardInventory).toHaveBeenCalledWith({ request_id: expect.any(String), item_id: 7, quantity: 5 })
  expect(api.changeInventory).not.toHaveBeenCalled()
  expect(wrapper.find('[data-expired="true"]').exists()).toBe(false)
  expect(wrapper.get('[data-expired="false"] .inventory-quantity').text()).toBe('×3')
  expect(wrapper.text()).toContain('common.inventory.discarded')
})

it('blocks duplicate confirmation while discarding and retries the original request after a failure', async () => {
  api.fetchInventory.mockResolvedValue({ ...page, items: [{ ...item, expired: true }], total_quantity: 0 })
  let reject!: (error: Error) => void
  api.discardInventory.mockReturnValueOnce(new Promise((_, r) => { reject = r }))
  const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2 }, global }); await flushPromises()
  await wrapper.get('[data-testid="discard-item"]').trigger('click')
  await wrapper.get('[data-testid="confirm-inventory"]').trigger('click')
  await wrapper.get('[data-testid="confirm-inventory"]').trigger('click')
  expect(api.discardInventory).toHaveBeenCalledTimes(1)
  expect(wrapper.get('[data-testid="discard-item"]').attributes('disabled')).toBeDefined()
  reject(new Error('offline')); await flushPromises()
  expect(wrapper.text()).toContain('offline')
  const first = api.discardInventory.mock.calls[0]
  await wrapper.get('[data-testid="confirm-inventory"]').trigger('click'); await flushPromises()
  expect(api.discardInventory.mock.calls[1]).toEqual(first)
})

it('enables active items, keeps the request on failure, and disables In use', async () => {
  const active = { ...item, batch_id: 12, use_mode: 'active', effect: { kind: 'usage_credit', credit: '1' } }
  api.fetchInventory.mockResolvedValue({ ...page, items: [active] })
  api.activateInventory.mockRejectedValueOnce(new Error('network timeout')).mockResolvedValueOnce({ applied: true })
  const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2 }, global }); await flushPromises()
  await wrapper.get('[data-testid="activate-item"]').trigger('click'); await flushPromises()
  expect(wrapper.text()).toContain('network timeout')
  api.fetchInventory.mockResolvedValue({ ...page, items: [{ ...active, using: true }] })
  await wrapper.get('[data-testid="activate-item"]').trigger('click'); await flushPromises()
  expect(api.activateInventory.mock.calls[0]).toEqual(api.activateInventory.mock.calls[1])
  expect(api.activateInventory).toHaveBeenLastCalledWith({ request_id: expect.any(String), item_id: 7, batch_id: 12 })
  expect(wrapper.get('[data-testid="activate-item"]').text()).toContain('common.inventory.using')
  expect(wrapper.get('[data-testid="activate-item"]').attributes('disabled')).toBeDefined()
  expect(api.changeInventory).not.toHaveBeenCalled()
})

it('shows every deduction window in item details', async () => {
  api.fetchInventory.mockResolvedValue({ ...page, items: [{ ...item, usage_scope: { deduction_limits: [{ duration: 5, unit: 'hour', amount: '1' }, { duration: 12, unit: 'hour', amount: '2' }] } }] })
  const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2 }, global }); await flushPromises()
  await wrapper.get('[data-testid="item-details"]').trigger('click')
  await wrapper.findAll('[role="tab"]')[1]!.trigger('click')
  const rows = wrapper.findAll('[data-testid="item-limit-summary"]')
  expect(rows).toHaveLength(2)
  expect(rows[0]!.text()).toContain('"duration":5')
  expect(rows[1]!.text()).toContain('"duration":12')
})

it('submits immediate balance use without telling the user to wait for an event', async () => {
  const balance = { ...item, initial_credit: undefined, remaining_credit: undefined, use_mode: 'active', requires_event: false, effect: { kind: 'grant_balance', amount: '1' } }
  api.fetchInventory.mockResolvedValue({ ...page, items: [balance] })
  api.activateInventory.mockResolvedValue({ applied: true })
  const wrapper = mount(UserItemsModal, { props: { show: true, userId: 2 }, global }); await flushPromises()
  await wrapper.get('[data-testid="item-details"]').trigger('click')
  expect(wrapper.get('[data-testid="item-properties"]').text()).toContain('common.inventory.immediateUse')
  await wrapper.get('[data-testid="activate-item"]').trigger('click'); await flushPromises()
  expect(api.activateInventory).toHaveBeenCalledTimes(1)
  expect(wrapper.text()).toContain('common.inventory.useSubmitted')
  expect(wrapper.text()).not.toContain('common.inventory.activated')
  expect(wrapper.get('[data-testid="activate-item"]').attributes('disabled')).toBeUndefined()
})
