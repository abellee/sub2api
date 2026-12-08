import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import PaymentChannelLogos from '../PaymentChannelLogos.vue'

const getLimits = vi.hoisted(() => vi.fn())
vi.mock('@/api/payment', () => ({ paymentAPI: { getLimits } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string, fallback: string) => fallback }) }))
enableAutoUnmount(afterEach)
beforeEach(() => { getLimits.mockReset() })

it('shows only available payment logos in checkout order and merges aliases', async () => {
  getLimits.mockResolvedValue({ data: { methods: {
    bepusdt: { available: true },
    alipay_direct: { available: true },
    alipay: { available: true, display_name: '支付宝' },
    stripe: { available: false },
    wxpay: { available: true, display_name: '微信支付' },
  } } })
  const wrapper = mount(PaymentChannelLogos); await flushPromises()
  const images = wrapper.findAll('img')
  expect(images.map(image => image.attributes('alt'))).toEqual(['支付宝', '微信支付', 'Tether USDT'])
  expect(images.map(image => image.attributes('src'))).toEqual([
    expect.stringContaining('alipay.svg'), expect.stringContaining('wxpay.svg'), expect.stringContaining('usdt.svg'),
  ])
  expect(getLimits).toHaveBeenCalledOnce()
})

it('hides the logo row when no payment channel is available', async () => {
  getLimits.mockResolvedValue({ data: { methods: { stripe: { available: false } } } })
  const wrapper = mount(PaymentChannelLogos); await flushPromises()
  expect(wrapper.find('[data-testid="payment-channel-logos"]').exists()).toBe(false)
})

it('shows enabled channels when the limits API omits the availability field, as checkout does', async () => {
  getLimits.mockResolvedValue({ data: { methods: {
    alipay: { display_name: '支付宝', single_min: 5 },
    bepusdt: { single_min: 5 },
  } } })
  const wrapper = mount(PaymentChannelLogos); await flushPromises()
  expect(wrapper.findAll('img').map(image => image.attributes('alt'))).toEqual(['支付宝', 'Tether USDT'])
})

it('leaves the recharge link usable when loading payment channels fails', async () => {
  getLimits.mockRejectedValue(new Error('offline'))
  const wrapper = mount(PaymentChannelLogos); await flushPromises()
  expect(wrapper.find('img').exists()).toBe(false)
})
