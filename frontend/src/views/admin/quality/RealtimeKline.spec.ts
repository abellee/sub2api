import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import type { Sample } from '@/api/admin/quality'
import RealtimeKline from './RealtimeKline.vue'
import { timeOfDay } from './detection'
vi.mock('@/api/client', () => ({ apiClient: {} }))

const start = 1_800_000_000
const point = (offset: number, score: number) =>
  ({
    At: start + offset,
    Score: score,
    Known: true,
    Active: score,
    ActiveKnown: true,
  }) as Sample
const props = { title: '账号 101', pass: 70 }
const bars = '[role="img"] [title]'

describe('账号质量实时 K 线', () => {
  it('同一分钟内每个评分独立显示，时间间隔和零分保留，按合格线标色', async () => {
    const samples = [point(120, 0), point(0, 100), point(30, 70), { ...point(60, 0), Known: false }]
    const w = mount(RealtimeKline, { props: { ...props, samples } })
    const candles = w.findAll(bars)
    expect(candles).toHaveLength(3)
    expect(candles.map((c) => c.attributes('title'))).toEqual([
      timeOfDay(start) + ' · 100.0 分',
      timeOfDay(start + 30) + ' · 70.0 分',
      timeOfDay(start + 120) + ' · 0.0 分',
    ])
    expect(candles[1].attributes('style')).toContain('left: 25%')
    expect(candles[1].get('span').attributes('style')).toContain('height: 30%')
    expect(candles[1].classes()).toContain('text-emerald-600')
    expect(candles[2].classes()).toContain('text-red-600')
    expect(w.get('strong').text()).toBe('0.0 分')
    await candles[1].trigger('pointerenter')
    expect(w.get('strong').text()).toBe('70.0 分')
    await w.setProps({ synced: start + 10800 + 120 })
    expect(w.find('[role="img"]').exists()).toBe(false)
  })
  it('单次结果可见，混合计划可切换，只有真实流量的计划直接显示真实分', async () => {
    const sample = { ...point(0, 88), RealKnown: true, Real: 67, Known: false }
    const w = mount(RealtimeKline, { props: { ...props, samples: [sample], passiveOnly: true } })
    expect(w.find('select').exists()).toBe(false)
    expect(w.findAll(bars)).toHaveLength(1)
    expect(w.get('strong').text()).toBe('67.0 分')
    await w.setProps({ passiveOnly: false })
    expect(w.text()).toContain('暂无综合分')
    await w.get('select').setValue('Active')
    await w.setProps({ samples: [point(30, 95)] })
    expect(w.get('select').element.value).toBe('Active')
    expect(w.get('strong').text()).toBe('95.0 分')
  })
})
