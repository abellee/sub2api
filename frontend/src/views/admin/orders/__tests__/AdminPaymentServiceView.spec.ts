import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import paymentService from '@/i18n/locales/zh/paymentService'
import View from '../AdminPaymentServiceView.vue'

const { getService, saveService, showSuccess } = vi.hoisted(() => ({
  getService: vi.fn(), saveService: vi.fn(), showSuccess: vi.fn(),
}))
vi.mock('@/api/admin/payment', () => ({ adminPaymentAPI: { getService, saveService } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess }) }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

const setup = () => mount(View, {
  global: { plugins: [createI18n({ legacy: false, locale: 'zh', messages: {
    zh: { paymentService, nav: { paymentService: '支付服务' }, common: { save: '保存', saving: '保存中', refresh: '刷新' } },
  } })] },
})

describe('payment service settings', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getService.mockResolvedValue({ data: {
      ready: false, configured: {},
      config: { public_url: '', notify_url: '', pid: '', ttl_minutes: 30, alipay_enabled: false, alipay_aes: true, alipay_mode: 'page', wxpay_enabled: false },
    } })
  })

  it('shows callbacks and sends only changed keys after setup', async () => {
    const wrapper = setup()
    await flushPromises()
    expect(wrapper.text()).toContain('电脑网站支付')
    await wrapper.get('[name="public_url"]').setValue('https://pay.example.com/')
    expect(wrapper.text()).toContain('https://pay.example.com/return/alipay/')
    await wrapper.get('[name="alipay_aes_key"]').setValue('sample')
    await wrapper.get('[name="alipay_private_key"]').setValue('private')
    saveService.mockImplementation(async config => ({ data: { ready: true, config, configured: { alipay_aes_key: true, alipay_private_key: true } } }))
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(saveService).toHaveBeenCalledWith(expect.objectContaining({ pid: '1001', alipay_enabled: true }), { alipay_aes_key: 'sample', alipay_private_key: 'private' })
    expect((wrapper.get('[name="alipay_aes_key"]').element as HTMLInputElement).value).toBe('')
    expect(wrapper.get('[name="alipay_private_key"]').attributes('placeholder')).toBe(paymentService.keep)
    await wrapper.get('[aria-label="微信支付 · Native 扫码"]').trigger('click')
    expect(wrapper.text()).toContain('/notify/wxpay')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(saveService).toHaveBeenLastCalledWith(expect.objectContaining({ wxpay_enabled: true }), {})
  })

  it('uploads three certificate files without the inactive public key and keeps saved files', async () => {
    const wrapper = setup()
    await flushPromises()
    await wrapper.get('[name="alipay_public_key"]').setValue('unused')
    await wrapper.get('[name="alipay_auth_mode"]').setValue('certificate')
    expect(wrapper.find('[name="alipay_public_key"]').exists()).toBe(false)
    expect(wrapper.findAll('input[type="file"]')).toHaveLength(3)
    const names = ['alipay_app_cert', 'alipay_platform_cert', 'alipay_root_cert']
    const files: Record<string, string> = {}
    for (const name of names) {
      const input = wrapper.get('[name="' + name + '"]').element as HTMLInputElement
      expect(input.required).toBe(true)
      files[name] = '-----BEGIN CERTIFICATE-----' + name + '-----END CERTIFICATE-----'
      Object.defineProperty(input, 'files', { configurable: true, get: () => files[name] ? [{ size: 200, text: async () => files[name] }] : [] })
    }
    const stored = { ...files }
    files.alipay_root_cert = '-----BEGIN CERTIFICATE REQUEST-----'
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('alipayRootCert.crt')
    expect(saveService).not.toHaveBeenCalled()
    files.alipay_root_cert = stored.alipay_root_cert
    saveService.mockImplementation(async config => ({ data: { ready: true, config, configured: Object.fromEntries(names.map(name => [name, true])) } }))
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(saveService).toHaveBeenCalledWith(expect.objectContaining({ alipay_auth_mode: 'certificate', alipay_aes: true }), stored)
    for (const name of names) files[name] = ''
    expect(wrapper.findAll('input[type="file"][required]')).toHaveLength(0)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(saveService).toHaveBeenLastCalledWith(expect.anything(), {})
    await wrapper.get('[name="alipay_auth_mode"]').setValue('public_key')
    expect(wrapper.findAll('input[type="file"]')).toHaveLength(0)
    expect(wrapper.find('[name="alipay_public_key"]').exists()).toBe(true)
  })

  it('shows a connection error and supports retry without overwriting settings', async () => {
    getService.mockRejectedValueOnce({ message: 'connection' })
    const wrapper = setup()
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('PAYD_INTERNAL_URL')
    expect(wrapper.find('form').exists()).toBe(false)
    await wrapper.get('button').trigger('click')
    await flushPromises()
    saveService.mockRejectedValueOnce({ message: 'pending' })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe(paymentService.errors.pending)
    expect(showSuccess).not.toHaveBeenCalled()
  })
})
