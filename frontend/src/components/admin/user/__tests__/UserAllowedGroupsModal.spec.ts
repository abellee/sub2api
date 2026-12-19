import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import type { AdminUser } from '@/types'
import UserAllowedGroupsModal from '../UserAllowedGroupsModal.vue'

const mocks = vi.hoisted(() => ({ getAll: vi.fn(), getById: vi.fn(), update: vi.fn() }))
vi.mock('@/api/admin', () => ({ adminAPI: { groups: { getAll: mocks.getAll }, users: { getById: mocks.getById, update: mocks.update } } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
afterEach(() => vi.restoreAllMocks())
const exclusive = { id: 7, name: 'Exclusive', platform: 'openai', is_exclusive: true, subscription_type: 'standard', status: 'active', rate_multiplier: 1 }
const child = { ...exclusive, id: 8, name: 'Exclusive [同步]', sync_isolation_source_group_id: 7 }
const user = { id: 2, email: 'user@example.com', allowed_groups: [7], group_rates: { 7: 0.5 } } as AdminUser
beforeEach(() => {
  vi.clearAllMocks()
  vi.spyOn(console, 'error').mockImplementation(() => {})
  mocks.getAll.mockResolvedValue([exclusive])
  mocks.getById.mockResolvedValue(user)
  mocks.update.mockResolvedValue(undefined)
})
async function openDialog() {
  const wrapper = mount(UserAllowedGroupsModal, {
    props: { show: false, user },
    global: { stubs: { BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' }, PlatformIcon: true } }
  })
  await wrapper.setProps({ show: true })
  return wrapper
}

describe('UserAllowedGroupsModal load readiness', () => {
  it('cannot save an empty configuration while groups are loading', async () => {
    let resolve!: (value: typeof exclusive[]) => void
    mocks.getAll.mockReturnValueOnce(new Promise(res => { resolve = res }))
    const wrapper = await openDialog()
    const save = wrapper.get('button.btn-primary')
    expect(save.attributes('disabled')).toBeDefined()
    await save.trigger('click')
    expect(mocks.update).not.toHaveBeenCalled()
    resolve([exclusive])
    await flushPromises()
    expect(save.attributes('disabled')).toBeUndefined()
  })

  it('cannot save after loading fails', async () => {
    mocks.getAll.mockRejectedValueOnce(new Error('Offline'))
    const wrapper = await openDialog()
    await flushPromises()
    const save = wrapper.get('button.btn-primary')
    expect(save.attributes('disabled')).toBeDefined()
    await save.trigger('click')
    expect(mocks.update).not.toHaveBeenCalled()
  })

  it('does not reuse a previous successful load after reopening fails', async () => {
    const wrapper = await openDialog()
    await flushPromises()
    await wrapper.setProps({ show: false })
    mocks.getById.mockRejectedValueOnce(new Error('Offline'))
    await wrapper.setProps({ show: true })
    await flushPromises()
    expect(wrapper.get('button.btn-primary').attributes('disabled')).toBeDefined()
    expect(mocks.update).not.toHaveBeenCalled()
  })

  it('reads current isolation grants and preserves hidden grants without rewriting rates', async () => {
    mocks.getAll.mockResolvedValueOnce([exclusive, child])
    mocks.getById.mockResolvedValueOnce({ ...user, allowed_groups: [7, 8, 9], group_rates: { 7: 0.3 } })
    const wrapper = await openDialog()
    await flushPromises()
    expect(mocks.getById).toHaveBeenCalledWith(2)
    expect(wrapper.findAll<HTMLInputElement>('input[type=checkbox]').map(i => i.element.checked)).toEqual([true, true])
    expect(wrapper.get<HTMLInputElement>('input[type=number]').element.value).toBe('0.3')
    await wrapper.get('button.btn-primary').trigger('click')
    await flushPromises()
    expect(mocks.update).toHaveBeenCalledWith(2, { original_allowed_groups: [7, 8, 9], allowed_groups: [7, 8, 9] })
    expect(wrapper.emitted('success')).toHaveLength(1)
  })

  it('sends an empty original list when isolation can start during editing', async () => {
    mocks.getById.mockResolvedValueOnce({ ...user, allowed_groups: null })
    const wrapper = await openDialog()
    await flushPromises()
    await wrapper.get('input[type=checkbox]').setValue(true)
    await wrapper.get('button.btn-primary').trigger('click')
    expect(mocks.update).toHaveBeenCalledWith(2, { original_allowed_groups: [], allowed_groups: [7] })
  })

  it('keeps the checked child when lifting public restrictions', async () => {
    mocks.getAll.mockResolvedValueOnce([{ ...exclusive, is_exclusive: false }, child])
    mocks.getById.mockResolvedValueOnce({ ...user, allowed_groups: [7, 8], restrict_public_groups: true })
    const wrapper = await openDialog()
    await flushPromises()
    await wrapper.get('input[type=checkbox].h-4').setValue(false)
    await wrapper.get('button.btn-primary').trigger('click')
    expect(mocks.update).toHaveBeenCalledWith(2, { original_allowed_groups: [7, 8], allowed_groups: [8], restrict_public_groups: false })
  })

  it('sends intentional child removal and changed rates', async () => {
    mocks.getAll.mockResolvedValueOnce([exclusive, child])
    mocks.getById.mockResolvedValueOnce({ ...user, allowed_groups: [7, 8] })
    const wrapper = await openDialog()
    await flushPromises()
    await wrapper.findAll('input[type=checkbox]')[1].setValue(false)
    await wrapper.get('input[type=number]').setValue('')
    await wrapper.get('button.btn-primary').trigger('click')
    expect(mocks.update).toHaveBeenCalledWith(2, { original_allowed_groups: [7, 8], allowed_groups: [7], group_rates: { 7: null } })
  })
})
