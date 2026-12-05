import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import AdminAffiliateRecordsTable from '../AdminAffiliateRecordsTable.vue'

const { listInviteRecords, listRebateRecords, listTransferRecords, getUserOverview, getUserById, bindInviter, unbindInviter } = vi.hoisted(() => ({
  listInviteRecords: vi.fn(),
  listRebateRecords: vi.fn(),
  listTransferRecords: vi.fn(),
  getUserOverview: vi.fn(),
  getUserById: vi.fn(),
  bindInviter: vi.fn(),
  unbindInviter: vi.fn(),
}))

vi.mock('@/api/admin/affiliates', () => {
  const affiliatesAPI = { listInviteRecords, listRebateRecords, listTransferRecords, getUserOverview, bindInviter, unbindInviter }
  return { affiliatesAPI, default: affiliatesAPI }
})

vi.mock('@/api/admin/users', () => ({ default: { getById: getUserById } }))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showError: vi.fn(), showSuccess: vi.fn() }),
}))

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => key,
    }),
  }
})

const TablePageLayoutStub = {
  template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>',
}

const DataTableStub = {
  props: ['columns', 'data'],
  template: `
    <table>
      <tr v-for="(row, index) in data" :key="index" :data-test="'row-' + index">
        <td v-for="column in columns" :key="column.key" :data-test="'cell-' + column.key">
          <slot :name="'cell-' + column.key" :row="row" />
        </td>
      </tr>
    </table>
  `,
}

const WithdrawDialogStub = {
  name: 'AffiliateOfflineWithdrawDialog',
  props: ['show'],
  emits: ['close', 'success'],
  template: '<div data-test="withdraw-dialog" :data-show="String(show)" />',
}

function mountTable(type: 'invites' | 'rebates' | 'transfers') {
  return mount(AdminAffiliateRecordsTable, {
    props: { type },
    global: {
      stubs: {
        AppLayout: { template: '<main><slot /></main>' },
        TablePageLayout: TablePageLayoutStub,
        DataTable: DataTableStub,
        Pagination: true,
        Icon: true,
        OrderStatusBadge: true,
        BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /></div>' },
        AffiliateOfflineWithdrawDialog: WithdrawDialogStub,
      },
    },
  })
}

function page<T>(items: T[]) {
  return { items, total: items.length, page: 1, page_size: 20, pages: 1 }
}

describe('AdminAffiliateRecordsTable', () => {
  it('shows rejection and removal reasons and only lets active relationships be removed', async () => {
    listInviteRecords.mockResolvedValue(page([
      { record_id: -3, inviter_id: 2, invitee_id: 3, status: 'bound', reason: 'validated', total_rebate: 0 },
      { record_id: 8, inviter_id: 2, invitee_id: 4, status: 'blocked', reason: 'fingerprint_ip', total_rebate: 0 },
      { record_id: 9, inviter_id: 2, invitee_id: 5, status: 'unbound', reason: 'admin', total_rebate: 0 },
      { record_id: 10, inviter_id: 2, invitee_id: 6, status: 'unbound', reason: 'same_user', total_rebate: 0 },
    ]))
    const wrapper = mountTable('invites')
    await flushPromises()
    expect(wrapper.findAll('[data-test="affiliate-unbind-open"]')).toHaveLength(1)
    expect(wrapper.get('[data-test="row-1"]').text()).toContain('admin.affiliates.relationship.statuses.blocked')
    expect(wrapper.get('[data-test="row-1"]').text()).toContain('admin.affiliates.relationship.reasons.fingerprint_ip')
    expect(wrapper.get('[data-test="row-2"]').text()).toContain('admin.affiliates.relationship.reasons.admin')
    expect(wrapper.get('[data-test="row-3"]').text()).toContain('admin.affiliates.relationship.reasons.same_user')
    await wrapper.get('[data-test="affiliate-status-filter"]').setValue('blocked')
    await flushPromises()
    expect(listInviteRecords).toHaveBeenLastCalledWith(expect.objectContaining({ status: 'blocked', page: 1 }))
  })

  it('refreshes the records after a rejected binding so its reason is visible immediately', async () => {
    listInviteRecords.mockResolvedValueOnce(page([])).mockResolvedValue(page([
      { record_id: 8, inviter_id: 2, invitee_id: 3, status: 'blocked', reason: 'same_device', total_rebate: 0 },
    ]))
    bindInviter.mockRejectedValueOnce(new Error('same user'))
    const wrapper = mountTable('invites')
    await flushPromises()
    await wrapper.get('[data-test="affiliate-bind-open"]').trigger('click')
    await wrapper.get('[data-test="affiliate-bind-inviter"]').setValue('2')
    await wrapper.get('[data-test="affiliate-bind-invitee"]').setValue('3')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(listInviteRecords).toHaveBeenCalledTimes(2)
    expect(wrapper.get('[data-test="row-0"]').text()).toContain('admin.affiliates.relationship.reasons.same_device')
    expect(wrapper.find('[data-test="affiliate-unbind-open"]').exists()).toBe(false)
  })
  it('establishes an invitation with the correct inviter and invitee and refreshes the list', async () => {
    listInviteRecords.mockResolvedValue(page([]))
    bindInviter.mockResolvedValue(undefined)
    const wrapper = mountTable('invites')
    await flushPromises()
    await wrapper.get('[data-test="affiliate-bind-open"]').trigger('click')
    await wrapper.get('[data-test="affiliate-bind-inviter"]').setValue('2')
    await wrapper.get('[data-test="affiliate-bind-invitee"]').setValue('3')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(bindInviter).toHaveBeenCalledWith(3, 2)
    expect(listInviteRecords).toHaveBeenCalledTimes(2)
    expect(wrapper.find('[data-test="affiliate-bind-inviter"]').exists()).toBe(false)
  })

  it('confirms removal of the displayed relationship and supplies the expected inviter', async () => {
    listInviteRecords.mockResolvedValue(page([{
      inviter_id: 2, inviter_email: 'a@example.com', inviter_username: '',
      invitee_id: 3, invitee_email: 'b@example.com', invitee_username: '',
      record_id: -3, status: 'bound', reason: 'validated', aff_code: 'CODE', total_rebate: 2, created_at: '2026-12-05T00:00:00Z',
    }]))
    unbindInviter.mockResolvedValue(undefined)
    const wrapper = mountTable('invites')
    await flushPromises()
    await wrapper.get('[data-test="affiliate-unbind-open"]').trigger('click')
    expect(unbindInviter).not.toHaveBeenCalled()
    await wrapper.get('[data-test="affiliate-unbind-submit"]').trigger('click')
    await flushPromises()
    expect(unbindInviter).toHaveBeenCalledWith(3, 2)
    expect(listInviteRecords).toHaveBeenCalledTimes(2)
  })
  beforeEach(() => {
    vi.clearAllMocks()
    getUserById.mockResolvedValue({ notes: '' })
    localStorage.clear()
  })

  it.each([
    { invited: 3, rebated: 1, expected: '33.33%', notes: '重点客户\n保留换行 <b>原文</b>' },
    { invited: 6, rebated: 1, expected: '16.67%', notes: '' },
    { invited: 4, rebated: 1, expected: '25.00%', notes: null },
    { invited: 2, rebated: 2, expected: '100.00%', notes: undefined },
    { invited: 0, rebated: 0, expected: '0.00%', notes: '备注' },
  ])('shows conversion as $rebated / $invited and the selected user notes', async ({ invited, rebated, expected, notes }) => {
    listInviteRecords.mockResolvedValue(page([{
      inviter_id: 2,
      inviter_email: 'inviter@example.com',
      inviter_username: 'inviter',
      invitee_id: 3,
      invitee_email: 'invitee@example.com',
      invitee_username: 'invitee',
      record_id: -3, status: 'bound', reason: 'validated', aff_code: 'AFFTEST',
      total_rebate: 0,
      created_at: '2026-12-03T00:00:00Z',
    }]))
    getUserOverview.mockResolvedValue({
      user_id: 2, email: 'inviter@example.com', username: 'inviter', aff_code: 'AFFTEST',
      rebate_rate_percent: 20, invited_count: invited, rebated_invitee_count: rebated,
      available_quota: 0, history_quota: 0,
    })
    getUserById.mockResolvedValue({ notes })
    const wrapper = mountTable('invites')
    await flushPromises()
    await wrapper.get('[data-test="cell-inviter"] button').trigger('click')
    await flushPromises()
    expect(getUserOverview).toHaveBeenCalledWith(2)
    expect(getUserById).toHaveBeenCalledWith(2, true)
    expect(wrapper.get('[data-test="affiliate-conversion-rate"]').text()).toContain(expected)
    const displayedNotes = wrapper.get('[data-test="affiliate-user-notes"]')
    expect(displayedNotes.element.textContent).toBe(notes || '-')
    expect(displayedNotes.classes()).toContain('whitespace-pre-wrap')
    expect(displayedNotes.find('b').exists()).toBe(false)
  })

  it('keeps notes attached to the most recently selected user when requests finish out of order', async () => {
    listInviteRecords.mockResolvedValue(page([{
      inviter_id: 2, inviter_email: 'inviter@example.com', inviter_username: 'inviter',
      invitee_id: 3, invitee_email: 'invitee@example.com', invitee_username: 'invitee',
      record_id: -3, status: 'bound', reason: 'validated', aff_code: 'AFFTEST', total_rebate: 0, created_at: '2026-12-03T00:00:00Z',
    }]))
    const overview = (userId: number) => ({
      user_id: userId, email: `user${userId}@example.com`, username: '', aff_code: 'AFFTEST',
      rebate_rate_percent: 20, invited_count: 1, rebated_invitee_count: 0, available_quota: 0, history_quota: 0,
    })
    let resolveFirstOverview!: (value: ReturnType<typeof overview>) => void
    let resolveFirstUser!: (value: { notes: string }) => void
    getUserOverview.mockReturnValueOnce(new Promise(resolve => { resolveFirstOverview = resolve }))
      .mockResolvedValueOnce(overview(3))
    getUserById.mockReturnValueOnce(new Promise(resolve => { resolveFirstUser = resolve }))
      .mockResolvedValueOnce({ notes: '第二个用户备注' })
    const wrapper = mountTable('invites')
    await flushPromises()
    await wrapper.get('[data-test="cell-inviter"] button').trigger('click')
    await wrapper.get('[data-test="cell-invitee"] button').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-test="affiliate-user-notes"]').text()).toBe('第二个用户备注')
    resolveFirstOverview(overview(2))
    resolveFirstUser({ notes: '第一个用户备注' })
    await flushPromises()
    expect(wrapper.get('[data-test="affiliate-user-notes"]').text()).toBe('第二个用户备注')
  })

  it('renders non-order rebate accruals with empty order fields', async () => {
    listRebateRecords.mockResolvedValue(page([
      {
        order_id: null,
        out_trade_no: '',
        inviter_id: 1,
        inviter_email: 'inviter@example.com',
        inviter_username: 'inviter',
        invitee_id: 2,
        invitee_email: 'invitee@example.com',
        invitee_username: 'invitee',
        order_amount: null,
        pay_amount: null,
        rebate_amount: 2,
        payment_type: '',
        order_status: '',
        created_at: '2026-09-17T08:00:00Z',
      },
    ]))

    const wrapper = mountTable('rebates')
    await flushPromises()

    const row = wrapper.get('[data-test="row-0"]')
    expect(row.get('[data-test="cell-order"]').text()).toBe('-')
    expect(row.get('[data-test="cell-order_amount"]').text()).toBe('-')
    expect(row.get('[data-test="cell-pay_amount"]').text()).toBe('-')
    expect(row.get('[data-test="cell-payment_type"]').text()).toBe('-')
    expect(row.get('[data-test="cell-order_status"]').text()).toBe('-')
    expect(row.get('[data-test="cell-rebate_amount"]').text()).toBe('$2.00')
    expect(wrapper.find('[data-test="affiliate-withdraw-open"]').exists()).toBe(false)
  })

  it('lists offline withdrawals next to balance transfers with their type', async () => {
    listTransferRecords.mockResolvedValue(page([
      {
        ledger_id: 11,
        action: 'withdraw',
        user_id: 42,
        user_email: 'inviter@example.com',
        username: 'inviter',
        amount: 12.5,
        balance_after: 5.5,
        available_quota_after: 7.5,
        frozen_quota_after: 0,
        history_quota_after: 30,
        snapshot_available: true,
        created_at: '2026-09-17T08:00:00Z',
      },
      {
        ledger_id: 10,
        action: 'transfer',
        user_id: 42,
        user_email: 'inviter@example.com',
        username: 'inviter',
        amount: 3,
        balance_after: 5.5,
        available_quota_after: 20,
        frozen_quota_after: 0,
        history_quota_after: 30,
        snapshot_available: true,
        created_at: '2026-09-16T08:00:00Z',
      },
    ]))

    const wrapper = mountTable('transfers')
    await flushPromises()

    const withdrawRow = wrapper.get('[data-test="row-0"]')
    expect(withdrawRow.get('[data-test="cell-action"]').text()).toBe('admin.affiliates.outflowTypes.withdraw')
    expect(withdrawRow.get('[data-test="cell-amount"]').text()).toBe('$12.50')

    const transferRow = wrapper.get('[data-test="row-1"]')
    expect(transferRow.get('[data-test="cell-action"]').text()).toBe('admin.affiliates.outflowTypes.transfer')
  })

  it('opens the offline withdrawal dialog and reloads the first page after recording', async () => {
    listTransferRecords.mockResolvedValue(page([]))

    const wrapper = mountTable('transfers')
    await flushPromises()
    expect(listTransferRecords).toHaveBeenCalledTimes(1)

    const button = wrapper.get('[data-test="affiliate-withdraw-open"]')
    expect(button.text()).toBe('admin.affiliates.withdraw.button')
    await button.trigger('click')
    expect(wrapper.get('[data-test="withdraw-dialog"]').attributes('data-show')).toBe('true')

    wrapper.findComponent(WithdrawDialogStub).vm.$emit('success', { ledger_id: 12 })
    await flushPromises()

    expect(wrapper.get('[data-test="withdraw-dialog"]').attributes('data-show')).toBe('false')
    expect(listTransferRecords).toHaveBeenCalledTimes(2)
    expect(listTransferRecords.mock.calls[1][0]).toMatchObject({ page: 1 })
  })
})
