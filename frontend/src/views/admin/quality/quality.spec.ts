import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import Attribution from './Attribution.vue'
import HistoryItem from './HistoryItem.vue'
import { metrics, normalized, type Result, type Scheme } from '@/api/admin/quality'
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
  it('主动检测记录区分缺失的缓存和实测零分', () => {
    const item = {
      Known: true,
      At: 100,
      Score: 40,
      Cost: 0,
      Data: { first: 300, speed: 0 },
      Parts: { first: 100, cache: 0, speed: 0 },
    } as Result
    const w = mount(HistoryItem, { props: { item, group: '测试分组' } })
    expect(w.text()).toContain('续轮缓存率 · 无数据，按 0.0 分')
    expect(w.text()).toContain('输出速度 · TPS · 0.00 · 0.0 分')
  })
  it('本轮输入增长时并列显示缓存率与历史复用率', () => {
    const item = {
      Data: { cache: 99.9916 },
      MinReuse: 99.9916,
      ReuseSamples: 1,
      Cost: 0,
      Turns: [
        { Input: 23938, Read: 23165 },
        { Input: 29017, Read: 23936, Reuse: 99.9916 },
        { Input: 31000, Read: -1 },
      ],
    } as Result
    const w = mount(HistoryItem, { props: { item, group: '测试分组' } })
    expect(w.get('summary').text()).not.toContain('最低')
    expect(w.get('details').text()).toContain('最低 99.99% · 有效 1/2 轮')
    const rows = w.findAll('tbody tr')
    expect(rows[0].text()).toContain('首轮')
    expect(rows[1].text()).toContain('82.49%')
    expect(rows[1].text()).toContain('99.99%')
    expect(rows[2].text()).toContain('未返回缓存量')
  })
  it('按比例调整时不为零权重项分配舍入差额', () => {
    const weights = Object.fromEntries(Object.keys(metrics).map((k) => [k, 0]))
    Object.assign(weights, { cache: 1, speed: 1, firstSpread: 1 })
    normalized({ Name: '自定义', Disabled: [], Weights: weights, Gates: {}, Bounds: {} })
    expect(weights.firstSpread).toBe(33.34)
    expect(weights.reuse).toBe(0)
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
    expect(s.Weights.cache).toBe(6.25)
    expect(s.Weights.reuseSpread).toBe(6.25)
    expect(Object.keys(metrics).reduce((sum, k) => sum + (k === 'speed' ? 0 : s.Weights[k]), 0)).toBeCloseTo(100)
  })
})
