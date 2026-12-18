import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import Attribution from './Attribution.vue'
import { metrics, normalized, type Scheme } from '@/api/admin/quality'
vi.mock('@/api/client', () => ({ apiClient: {} }))
describe('账号质量', () => {
  it('只用成功和上游失败作分母', () => {
    const wrapper = mount(Attribution, {
      props: {
        live: {
          N: 9,
          Failures: 1,
          Client: 14,
          Platform: 3,
          Unknown: 7,
          First: 0,
          Tail: 0,
          Input: 0,
          Read: 0,
          Retries: 0,
          Slow: 0,
        },
      },
    })
    expect(wrapper.text()).toContain('90.0%')
    expect(wrapper.text()).toContain('9 / 10')
    expect(wrapper.text()).toContain('客户端 14')
  })
  it('按启用项等比调整权重', () => {
    const s: Scheme = {
      Name: 'unit',
      Disabled: ['speed'],
      Weights: Object.fromEntries(Object.keys(metrics).map((k) => [k, 20])),
      Gates: {},
      Bounds: {},
    }
    normalized(s)
    expect(s.Weights.speed).toBe(20)
    expect(s.Weights.cache).toBe(12.5)
  })
})
