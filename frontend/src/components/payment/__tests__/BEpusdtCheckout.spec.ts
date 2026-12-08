import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import type { BEpusdtCheckout } from '@/types/payment'

const api = vi.hoisted(() => ({ getBEpusdtCheckout: vi.fn(), selectBEpusdtNetwork: vi.fn() }))
const toCanvas = vi.hoisted(() => vi.fn().mockResolvedValue(undefined))
vi.mock('@/api/payment', () => ({ paymentAPI: api }))
vi.mock('qrcode', () => ({ default: { toCanvas } }))
vi.mock('@/stores', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
import BEpusdtCheckoutView from '../BEpusdtCheckout.vue'

const initial: BEpusdtCheckout = {
  status: 1, trade_type: '', actual_amount: '', address: '', expires_at: 0,
  network: { name: '', crypto: '', network: '' },
  methods: [{ currency: 'USDT', network: 'tron', token_net_name: 'TRC20', actual_amount: '10', exchange_rate: '7' }],
}

describe('BEpusdt checkout', () => {
  beforeEach(() => vi.clearAllMocks())
  it('opens the exact payment QR and rate directly when only one network is configured', async () => {
    api.getBEpusdtCheckout.mockResolvedValue({ data: initial })
    api.selectBEpusdtNetwork.mockResolvedValue({ data: { ...initial, address: 'TReceivingAddress', actual_amount: '10.01', exchange_rate: '7', trade_type: 'usdt.trc20', network: { name: 'TRC20', crypto: 'USDT', network: 'tron' } } })
    const wrapper = mount(BEpusdtCheckoutView, { props: { orderId: 2 } })
    await flushPromises()
    expect(wrapper.text()).toContain('TRC20')
    expect(api.selectBEpusdtNetwork).toHaveBeenCalledWith(2, 'tron')
    expect(wrapper.text()).toContain('10.01 USDT')
    expect(wrapper.get('[data-testid="usdt-amount-adjustment-hint"]').text()).toBe('payment.crypto.amountAdjustmentHint')
    expect(wrapper.get('[data-testid="usdt-exchange-rate"]').text()).toContain('1 USDT ≈ 7 CNY')
    expect(wrapper.get('input').element.value).toBe('TReceivingAddress')
    expect(toCanvas).toHaveBeenCalledWith(expect.anything(), 'TReceivingAddress', expect.anything())
  })
  it('keeps a choice when multiple networks are configured', async () => {
    api.getBEpusdtCheckout.mockResolvedValue({ data: { ...initial, methods: [...initial.methods, { ...initial.methods[0], network: 'bsc', token_net_name: 'BEP20' }] } })
    const wrapper = mount(BEpusdtCheckoutView, { props: { orderId: 2 } })
    await flushPromises()
    expect(wrapper.text()).toContain('BEP20')
    expect(api.selectBEpusdtNetwork).not.toHaveBeenCalled()
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(api.selectBEpusdtNetwork).toHaveBeenCalledWith(2, 'tron')
  })
  it('restores an existing allocated payment without selecting another network', async () => {
    api.getBEpusdtCheckout.mockResolvedValue({ data: { ...initial, address: 'TExistingAddress', actual_amount: '10.02', trade_type: 'usdt.trc20' } })
    const wrapper = mount(BEpusdtCheckoutView, { props: { orderId: 2 } })
    await flushPromises()
    expect(wrapper.text()).toContain('10.02 USDT')
    expect(api.selectBEpusdtNetwork).not.toHaveBeenCalled()
  })
  it('shows no-network guidance without inventing a wallet', async () => {
    api.getBEpusdtCheckout.mockResolvedValue({ data: { ...initial, methods: [] } })
    const wrapper = mount(BEpusdtCheckoutView, { props: { orderId: 2 } })
    await flushPromises()
    expect(wrapper.text()).toContain('payment.crypto.noNetworks')
    expect(wrapper.find('canvas').exists()).toBe(false)
  })
})
