import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { quality, type Measurements, type Result, type Row } from '@/api/admin/quality'
import QualityDetails from './QualityDetails.vue'
import ConsistencyChecks from './ConsistencyChecks.vue'

vi.mock('@/api/client', () => ({ apiClient: {} }))
afterEach(() => {
  vi.restoreAllMocks()
})
const row = {
  Group: 2,
  Account: 2,
  Model: 'm',
  Protocol: 'responses',
  PassiveOnly: true,
  RealKnown: true,
  RealScore: 80,
  Real: { First: 700, Tail: 800, N: 2, Failures: 0 },
  Evidence: {
    Comparable: 1,
    Metrics: { first: 600, cache: 0, success: 100 },
    Parts: { first: 90, cache: 0 },
  },
} as Row
const props = { row, group: '测试', synced: 300 }
const turn = { Actual: 'm', Pattern: 'responses / SSE=true', Fingerprint: '' }
const latest = { ID: 'a', At: 10, Turns: [turn, turn], Data: {}, Cost: 0 } as Result

describe('质量概览详情', () => {
  it('首字实测与计分值并列，实测零与缺少读数分别显示', () => {
    const w = mount(QualityDetails, { props: { ...props, recent: latest } })
    const metric = (name: string) =>
      w
        .findAll('dl > div')
        .find((d) => d.get('dt').text() === name)!
        .text()
    expect(metric('首字中位')).toContain('700.00 ms可比 600.00 ms · 90.0 分')
    expect(metric('首字长尾')).toContain('800.00 ms无可比请求，未计分')
    expect(metric('续轮缓存率')).toContain('0.00%0.0 分')
    expect(metric('报错率')).toContain('0.00%未计分')
    expect(metric('历史缓存沿用率')).toContain('缺少可比较的续轮')
    expect(w.get('dl').text()).not.toContain('糖果测试')
    expect(w.text()).toContain('当前仅统计真实请求')
    const checks = w.get('[aria-label="指纹检测"]')
    expect(checks.get('[aria-label="多轮一致性"]').text()).toContain('系统指纹上游未提供')
    expect(checks.find('details [aria-label="多轮一致性"]').exists()).toBe(false)
    expect(checks.get('summary').text()).toContain('查看逐轮结果')
    expect(w.text().indexOf('指纹检测')).toBeLessThan(w.text().indexOf('真实请求 ·'))
  })
  it('没有主动记录时仍显示三项，不把未检测当作上游未提供', () => {
    const w = mount(QualityDetails, { props })
    const checks = w.get('[aria-label="指纹检测"]')
    expect(checks.text()).toContain('返回模型暂无记录响应特征暂无记录系统指纹暂无记录')
    expect(checks.text()).toContain('需主动检测至少两轮')
    expect(checks.find('details').exists()).toBe(false)
  })
  it('单项未参与综合评分仍显示实测值', () => {
    const w = mount(QualityDetails, {
      props: {
        ...props,
        row: {
          ...row,
          PassiveOnly: false,
          ActiveKnown: true,
          Active: 100,
          ActiveSamples: 1,
          ActiveMetrics: { speed: 6 },
          Parts: { speed: 0 },
          Shares: [100, 0, 0],
        },
      },
    })
    expect(w.findAll('dl')[1].text()).toContain('6.00 TPS未计分')
  })
  it('空窗口可切换范围，切换时不混入旧数据，失败可重试', async () => {
    const report = {
      From: 60,
      Until: 3660,
      Real: { N: 8, Failures: 0, First: 510 },
      Metrics: { first: 510 },
      Last: null,
      ActiveSamples: 0,
    } as Measurements
    let resolve!: (m: Measurements) => void
    const api = vi
      .spyOn(quality, 'measurements')
      .mockImplementationOnce(
        () =>
          new Promise((r) => {
            resolve = r
          }),
      )
      .mockResolvedValueOnce(report)
      .mockRejectedValueOnce(new Error())
      .mockResolvedValue(report)
    const w = mount(QualityDetails, {
      props: { ...props, recent: latest, row: { ...row, Real: { ...row.Real, N: 0 }, RealKnown: false } },
    })
    expect(w.text()).toContain('没有有效请求')
    const buttons = w.findAll('[aria-label="统计范围"] button')
    await buttons[1].trigger('click')
    await buttons[2].trigger('click')
    await flushPromises()
    expect(api.mock.calls[0][2].aborted).toBe(true)
    resolve({ ...report, Real: { ...report.Real, First: 820 } })
    await flushPromises()
    expect(w.get('[aria-label="指纹检测"]').text()).toContain('所选范围内暂无主动检测记录')
    expect(w.find('.q-record').exists()).toBe(false)
    expect(w.get('dl').text()).toContain('510.00 ms')
    expect(w.get('dl').text()).not.toContain('分')
    await buttons[3].trigger('click')
    await flushPromises()
    expect(api.mock.calls.map((c) => c[1])).toEqual([30, 60, 1440])
    expect(w.find('dl').exists()).toBe(false)
    await w.get('[role="alert"] button').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('510.00 ms')
    await buttons[0].trigger('click')
    expect(w.text()).toContain('没有有效请求')
    w.unmount()
  })
  it('模型、响应特征和指纹独立判断，缺失和失败不算一致', async () => {
    const w = mount(ConsistencyChecks, { props: { item: latest } })
    expect(w.text()).toContain('返回模型一致响应特征一致系统指纹上游未提供')
    for (const [changes, text] of [
      [{ Actual: 'other' }, '返回模型不一致'],
      [{ Pattern: 'changed' }, '响应特征不一致'],
      [{ Fingerprint: 'abc' }, '系统指纹仅部分轮次提供'],
      [{ Error: '连接失败' }, '需至少两轮成功'],
    ] as const) {
      await w.setProps({ item: { ...latest, Turns: [latest.Turns[0], { ...latest.Turns[1], ...changes }] } })
      expect(w.text()).toContain(text)
    }
    for (const fp of ['first', 'second']) {
      await w.setProps({
        item: { ...latest, Turns: latest.Turns.map((t, i) => ({ ...t, Fingerprint: i ? fp : 'first' })) },
      })
      expect(w.text()).toContain(fp === 'first' ? '系统指纹一致' : '系统指纹不一致')
    }
  })
})
