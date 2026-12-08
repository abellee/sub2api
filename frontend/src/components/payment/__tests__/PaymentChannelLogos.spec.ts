import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import PaymentChannelLogos from '../PaymentChannelLogos.vue'

const getLimits = vi.hoisted(() => vi.fn())
vi.mock('@/api/payment', () => ({ paymentAPI: { getLimits } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string, fallback: string) => fallback }) }))
enableAutoUnmount(afterEach)
beforeEach(() => { getLimits.mockReset(); setActivePinia(createPinia()) })
afterEach(() => { vi.useRealTimers() })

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

it('renders cached logos immediately after navigation and keeps them visible during a refresh or failure', async () => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date('2026-12-09T08:00:00Z'))
  getLimits.mockResolvedValue({ data: { methods: { alipay: { display_name: '支付宝' } } } })
  const first = mount(PaymentChannelLogos); await flushPromises()
  first.unmount()
  const next = mount(PaymentChannelLogos)
  expect(next.get('img').attributes('alt')).toBe('支付宝')
  await flushPromises()
  expect(getLimits).toHaveBeenCalledOnce()
  next.unmount()

  vi.setSystemTime(Date.now() + 60_001)
  let reject!: (reason: Error) => void
  getLimits.mockReturnValue(new Promise((_, no) => { reject = no }))
  const refreshing = mount(PaymentChannelLogos)
  const concurrent = mount(PaymentChannelLogos)
  expect(refreshing.get('img').attributes('alt')).toBe('支付宝')
  expect(concurrent.get('img').attributes('alt')).toBe('支付宝')
  expect(getLimits).toHaveBeenCalledTimes(2)
  reject(new Error('offline')); await flushPromises()
  expect(refreshing.get('img').attributes('alt')).toBe('支付宝')

  getLimits.mockResolvedValue({ data: { methods: { wxpay: { display_name: '微信支付' } } } })
  const retried = mount(PaymentChannelLogos)
  expect(retried.get('img').attributes('alt')).toBe('支付宝')
  await flushPromises()
  expect(retried.get('img').attributes('alt')).toBe('微信支付')
  expect(refreshing.get('img').attributes('alt')).toBe('微信支付')
})
