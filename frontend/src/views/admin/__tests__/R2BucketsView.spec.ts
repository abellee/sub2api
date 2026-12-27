import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh/admin/r2'
import common from '@/i18n/locales/zh/common'
import R2BucketsView from '../R2BucketsView.vue'

const api = vi.hoisted(() => ({ accounts: vi.fn(), buckets: vi.fn(), save: vi.fn(), remove: vi.fn(), settings: vi.fn(), upload: vi.fn() }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<slot />' } }))
vi.mock('@/api/admin/r2Buckets', () => ({ r2BucketsAPI: api, uploadR2: api.upload }))
const account = { name: 'Main', account_id: 'a'.repeat(32), configured: true, s3_api: 'https://' + 'a'.repeat(32) + '.r2.cloudflarestorage.com', endpoint: '', capacity: 10_000_000_000 }
const apiUpload = { enabled: false, max_mib: 100, concurrency: 3, per_minute: 10, quota_mib: 1024, upload_minutes: 5, retention_minutes: 60, min_balance: 0 }
const config = { api_upload: apiUpload, accounts: [account], minutes: 5, cleanup_minutes: 1, retention_minutes: 0, capacity: 10_000_000_000 }
const snapshot = (buckets: unknown[]) => ({ buckets, checked_at: '2026-12-17T09:00:00Z' })
const bucket = {
  name: 'photos', reserved_bytes: 0, jurisdiction: 'default', location: 'apac', storage_class: 'Standard', creation_date: '2026-12-16T09:00:00Z',
  usage: { payload_bytes: 2_499_999_976, metadata_bytes: 24, objects: 123, uploads: 0, measured_at: '2026-12-17T09:00:00Z' }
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
  api.accounts.mockResolvedValue(config)
  api.buckets.mockResolvedValue(snapshot([bucket]))
})

describe('R2 buckets', () => {
  it('verifies the account, shows the returned buckets immediately and opens details', async () => {
    api.accounts.mockResolvedValue({ ...config, accounts: [] })
    api.save.mockResolvedValue(snapshot([bucket, { ...bucket, name: 'video', usage: { ...bucket.usage, payload_bytes: 7_499_999_976 } }]))
    const view = await render()
    await view.get('header .btn-primary').trigger('click')
    const capacity = view.get<HTMLInputElement>('input[name="capacity"]')
    expect(capacity.element.value).toBe('10')
    await capacity.setValue(0)
    expect(capacity.element.checkValidity()).toBe(false)
    await capacity.setValue(12.5)
    expect(capacity.element.checkValidity()).toBe(true)
    const inputs = view.findAll('input:not([type="number"])')
    await inputs[0].setValue(account.name)
    await inputs[1].setValue(account.account_id)
    await inputs[2].setValue('test-token')
    await inputs[3].setValue('app')
    await inputs[4].setValue('secret')
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(api.save).toHaveBeenCalledWith({ ...account, configured: false, capacity: 12_500_000_000 }, { api_token: 'test-token', app_key: 'app', secret_app_key: 'secret' })
    expect(api.buckets).not.toHaveBeenCalled()
    expect(view.text()).toContain('10 GB')
    expect(view.text()).toContain('12.5 GB')
    expect(view.text()).toContain('20%')
    expect(view.text()).toContain('60%')
    await view.get('section .grid button').trigger('click')
    const details = view.get('[role="dialog"]').text()
    expect(details).toContain('photos')
    expect(details).toContain('12.5 GB')
    expect(details).toContain('123')
    expect(details).toContain('24 B')
    expect(details).toContain('apac')
    expect(details).toContain('2026')
    view.unmount()
  })

  it('edits one account and blocks new uploads when usage exceeds its new quota', async () => {
    const other = { ...account, account_id: 'b'.repeat(32), name: 'Other', capacity: 20_000_000_000 }
    api.accounts.mockResolvedValue({ ...config, accounts: [account, other] })
    api.save.mockResolvedValue(snapshot([bucket]))
    const view = await render()
    const panels = view.findAll('section')
    expect(panels[0].text()).toContain('25%')
    expect(panels[1].text()).toContain('12.5%')
    expect(panels[1].text()).toContain('17.5 GB')
    await panels[1].findAll('button')[1].trigger('click')
    const field = view.get<HTMLInputElement>('input[name="capacity"]')
    expect(field.element.value).toBe('20')
    await field.setValue(2)
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(api.save).toHaveBeenCalledWith({ ...other, capacity: 2_000_000_000 }, { api_token: '', app_key: '', secret_app_key: '' })
    expect(panels[0].text()).toContain('7.5 GB')
    expect(panels[1].text()).toContain('0 B')
    await panels[1].get('.grid button').trigger('click')
    await view.findAll('[role="dialog"] button').find(b => b.text() === '上传')!.trigger('click')
    const input = view.get('input[type="file"]')
    Object.defineProperty(input.element, 'files', { value: [new File(['data'], 'test.txt')] })
    await input.trigger('change')
    expect(view.get('[role="alert"]').text()).toContain('剩余空间')
    expect(view.get('[role="dialog"] .btn-primary').attributes('disabled')).toBeDefined()
    view.unmount()
  })

  it('shows an empty account and loads buckets after refresh', async () => {
    api.buckets.mockResolvedValueOnce(snapshot([]))
    const view = await render()
    expect(view.text()).toContain('该账号下暂无桶')
    expect(view.find('[role="alert"]').exists()).toBe(false)
    await view.get('section button').trigger('click')
    await flushPromises()
    expect(view.text()).toContain('photos')
    view.unmount()
  })

  it('counts account-only metrics once and leaves individual usage unknown', async () => {
    api.accounts.mockResolvedValue({ ...config, accounts: [{ ...account, capacity: 5_000_000_000 }] })
    api.buckets.mockResolvedValueOnce({
      ...snapshot([{ ...bucket, usage: null }, { ...bucket, name: 'video', usage: null }]),
      account_usage: bucket.usage
    })
    const view = await render()
    expect(view.text()).toContain('只读到账号总用量')
    expect(view.text()).toContain('2.5 GB')
    expect(view.text()).toContain('5 GB')
    expect(view.text()).toContain('50%')
    expect(view.get('section .grid button').text()).toContain('暂无数据')
    view.unmount()
  })

  it('isolates failed accounts and does not misreport missing statistics as zero', async () => {
    api.accounts.mockResolvedValue({ ...config, accounts: [account, { ...account, account_id: 'b'.repeat(32), name: 'Other' }] })
    api.buckets.mockRejectedValueOnce({ reason: 'R2_ACCESS' }).mockResolvedValueOnce(snapshot([bucket, { ...bucket, name: 'new', usage: null }]))
    const view = await render()
    expect(view.get('[role="alert"]').text()).toContain('R2 读取权限')
    expect(view.text()).toContain('暂无数据')
    expect(view.text()).toContain('2.5 GB')
    expect(view.text()).not.toContain('100%')
    expect(view.text()).not.toContain('0 Bytes')
    view.unmount()
  })

  it('configures direct uploads separately from the admin retention window', async () => {
    const view = await render()
    await view.get('[data-test="settings"]').trigger('click')
    await view.get('input[name="api-upload"]').setValue(true)
    await view.get('input[name="concurrency"]').setValue(2)
    await view.get('input[name="min_balance"]').setValue(0.5)
    const quota = view.get<HTMLInputElement>('input[name="quota_mib"]')
    const file = view.get<HTMLInputElement>('input[name="max_mib"]')
    expect(file.element.value).toBe('100')
    expect(file.element.checkValidity()).toBe(true)
    expect(quota.element.value).toBe('1024')
    expect(view.get<HTMLInputElement>('input[name="retention_minutes"]').element.value).toBe('60')
    await quota.setValue(99)
    expect(quota.element.checkValidity()).toBe(false)
    await quota.setValue(150)
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(api.settings).toHaveBeenCalledWith({
      minutes: 5, cleanup_minutes: 1, retention_minutes: 0,
      api_upload: { ...apiUpload, enabled: true, concurrency: 2, min_balance: 0.5, quota_mib: 150 }
    })
    expect(apiUpload.enabled).toBe(false)
    view.unmount()
  })

  it('saves the interval and uploads directly from the selected bucket', async () => {
    const view = await render()
    await view.get('header .btn-secondary').trigger('click')
    const fields = view.findAll<HTMLInputElement>('input[type="number"]')
    expect(fields.map(field => field.element.value)).toEqual(['5', '1', '0'])
    await fields[0].setValue(12)
    await fields[1].setValue(3)
    await fields[2].setValue(120)
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(api.settings).toHaveBeenCalledWith({ minutes: 12, cleanup_minutes: 3, retention_minutes: 120, api_upload: apiUpload })
    await view.get('section .grid button').trigger('click')
    await view.findAll('[role="dialog"] button').find(b => b.text() === '上传')!.trigger('click')
    expect(view.text()).toContain('上传完成 120 分钟后')
    const input = view.get('input[type="file"]')
    const file = new File(['data'], 'test.txt')
    Object.defineProperty(input.element, 'files', { value: [file] })
    await input.trigger('change')
    api.upload.mockImplementation(async (_a, _b, _f, progress) => { progress(100); return 'https://example.test/file' })
    await view.get('[role="dialog"] .btn-primary').trigger('click')
    await flushPromises()
    expect(api.upload.mock.calls[0][1].name).toBe('photos')
    expect(view.text()).toContain('100%')
    expect(view.get('a').attributes('href')).toBe('https://example.test/file')
    view.unmount()
  })

  it('clears the token after save and removes only the selected connection after confirmation', async () => {
    const view = await render()
    api.save.mockResolvedValue(snapshot([bucket]))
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
