import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import type { Sample } from '@/api/admin/quality'
import RealtimeKline from './RealtimeKline.vue'

describe('账号质量实时 K 线', () => {
  it('按五分钟合并窗口内的评分并展示高低变化', async () => {
    const start = 1_800_000_000
    const point = { Group: 2, Account: 101, Model: 'm', Protocol: 'responses' as const }
    const samples: Sample[] = [
      { ...point, At: start, Score: 42, Active: 42, Real: 0, Known: true, ActiveKnown: true, RealKnown: false, Excluded: false, ActiveSamples: 1 },
      { ...point, At: start + 30, Score: 78, Active: 78, Real: 0, Known: true, ActiveKnown: true, RealKnown: false, Excluded: false, ActiveSamples: 2 },
    ]
    const wrapper = mount(RealtimeKline, { props: { samples, title: '账号 101' } })
    expect(wrapper.text()).toContain('实时检测 K 线')
    expect(wrapper.find('svg title').text()).toContain('开 42.0')
    expect(wrapper.find('svg title').text()).toContain('高 78.0')
    expect(wrapper.find('svg title').text()).toContain('收 78.0')
    expect(wrapper.find('svg title').text()).toContain('2 次评分')
    await wrapper.get('select').setValue('Real')
    expect(wrapper.find('svg').exists()).toBe(false)
    await wrapper.get('select').setValue('Active')
    expect(wrapper.find('svg title').text()).toContain('高 78.0')
    await wrapper.setProps({ synced: start + 10800 })
    expect(wrapper.find('svg').exists()).toBe(false)
  })
})
