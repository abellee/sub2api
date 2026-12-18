import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh/admin/r2'
import common from '@/i18n/locales/zh/common'
import R2BucketsView from '../R2BucketsView.vue'

const api = vi.hoisted(() => ({ accounts: vi.fn(), buckets: vi.fn(), save: vi.fn(), remove: vi.fn() }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<slot />' } }))
vi.mock('@/api/admin/r2Buckets', () => ({ r2BucketsAPI: api }))
const account = { name: 'Main', account_id: 'a'.repeat(32) }
const bucket = {
  name: 'photos', jurisdiction: 'default', location: 'apac', storage_class: 'Standard', creation_date: '2026-12-16T09:00:00Z',
  usage: { payload_bytes: 1000, metadata_bytes: 24, objects: 123, uploads: 0, measured_at: '2026-12-17T09:00:00Z' }
}
async function render() {
  const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh: { ...common, admin: zh } } })
  const view = mount(R2BucketsView, { global: { plugins: [i18n], stubs: {
    BaseDialog: { props: ['show'], template: '<div v-if="show" role="dialog"><slot name="title"/><slot/><slot name="footer"/></div>' },
    Icon: true
  } } })
  await flushPromises()
  return view
}

beforeEach(() => {
  vi.resetAllMocks()
  api.accounts.mockResolvedValue([account])
  api.buckets.mockResolvedValue([bucket])
})

describe('R2 buckets', () => {
  it('verifies the account, shows the returned buckets immediately and opens details', async () => {
    api.accounts.mockResolvedValue([])
    api.save.mockResolvedValue([bucket, { ...bucket, name: 'video', usage: { ...bucket.usage, payload_bytes: 3048 } }])
    const view = await render()
    await view.get('header button').trigger('click')
    const inputs = view.findAll('input')
    await inputs[0].setValue(account.name)
    await inputs[1].setValue(account.account_id)
    await inputs[2].setValue('test-token')
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(api.save).toHaveBeenCalledWith(account, 'test-token')
    expect(api.buckets).not.toHaveBeenCalled()
    expect(view.text()).toContain('不限')
    expect(view.text()).toContain('4 KB')
    expect(view.text()).toContain('25%')
    expect(view.text()).toContain('75%')
    await view.get('section .grid button').trigger('click')
    const details = view.get('[role="dialog"]').text()
    expect(details).toContain('photos')
    expect(details).toContain('123')
    expect(details).toContain('24 Bytes')
    expect(details).toContain('apac')
    expect(details).toContain('2026')
    view.unmount()
  })

  it('isolates failed accounts and does not misreport missing statistics as zero', async () => {
    api.accounts.mockResolvedValue([account, { account_id: 'b'.repeat(32), name: 'Other' }])
    api.buckets.mockRejectedValueOnce({ reason: 'R2_ANALYTICS' }).mockResolvedValueOnce([bucket, { ...bucket, name: 'new', usage: null }])
    const view = await render()
    expect(view.get('[role="alert"]').text()).toContain('分析读取权限')
    expect(view.text()).toContain('暂无数据')
    expect(view.text()).toContain('1 KB')
    expect(view.text()).not.toContain('100%')
    expect(view.text()).not.toContain('0 Bytes')
    view.unmount()
  })

  it('clears the token after save and removes only the selected connection after confirmation', async () => {
    const view = await render()
    api.save.mockResolvedValue([bucket])
    await view.findAll('section button')[1].trigger('click')
    await view.get('input[type="password"]').setValue('updated')
    await view.get('form').trigger('submit')
    await flushPromises()
    await view.findAll('section button')[1].trigger('click')
    expect(view.get<HTMLInputElement>('input[type="password"]').element.value).toBe('')
    await view.get('[role="dialog"] button').trigger('click')
    await view.get('button[aria-label="移除账号"]').trigger('click')
    expect(api.remove).not.toHaveBeenCalled()
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(api.remove).toHaveBeenCalledWith(account.account_id)
    expect(view.find('section').exists()).toBe(false)
    view.unmount()
  })
})
