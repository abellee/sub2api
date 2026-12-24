import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { reactive } from 'vue'
import { type Config, type State } from '@/api/admin/quality'
import GroupMonitor from './GroupMonitor.vue'
vi.mock('@/api/client', () => ({ apiClient: {} }))

const groups = [
  { id: 8, name: '甲组' },
  { id: 9, name: '乙组' },
]
const name = (id: number) => groups.find((g) => g.id === id)!.name
const plan = { Group: 8, Model: 'gpt-5', Protocol: 'chat', Enabled: true, Minutes: 10, CacheMin: 70 }
describe('分组监测', () => {
  it('每组独立配置，保存前不启动监测', async () => {
    const config = reactive({ Plans: [plan], Monitors: [] }) as unknown as Config
    const state = { Config: {} } as State
    const w = mount(GroupMonitor, { props: { config, state, groups, name } })
    await w.get('button').trigger('click')
    expect(config.Monitors?.[0]).toMatchObject({ Group: 8, Model: 'gpt-5', Protocol: 'chat', Minutes: 30 })
    await w.findAll('input[type=number]')[0].setValue('7')
    expect(config.Monitors?.[0].Minutes).toBe(7)
    expect(w.text()).not.toContain('监测结果')
    await w.get('select').setValue('9')
    expect(w.text()).toContain('添加监测')
    await w.get('button').trigger('click')
    expect(config.Monitors).toHaveLength(2)
    await w.get('button').trigger('click')
    expect(config.Monitors).toHaveLength(1)
  })
  it('显示组内关联账号、停调原因，区分真实零命中和无数据', () => {
    const config = { Plans: [], Monitors: [plan] } as unknown as Config
    const row = {
      Group: 8,
      Account: 1,
      Name: '测试',
      Plan: plan,
      Members: [
        { ID: 1, Name: '测试' },
        { ID: 2, Name: '关联号' },
      ],
      Paused: true,
      Last: {
        Data: { dubias: 0, first: 200 },
        Candy: 'pass',
        Dubias: { Expected: 'm', Status: '疑似不匹配', Used: 3, Calls: 3 },
      },
      Note: '指纹不匹配',
    }
    const state = {
      Config: config,
      Monitors: [
        row,
        {
          ...row,
          Account: 3,
          Members: [{ ID: 3, Name: '零命中' }],
          Paused: false,
          Demoted: true,
          Cache: { Rate: 0, Samples: 8, Peak: 0, Minutes: 3 },
        },
        { ...row, Group: 9, Name: '别组' },
      ],
    } as unknown as State
    const w = mount(GroupMonitor, { props: { config, state, groups, name } })
    const text = w.text()
    for (const label of [
      '关联号',
      '本组已停调',
      '指纹不匹配',
      '通过',
      '疑似不匹配',
      '0.20 秒',
      '无数据',
      '0.0%',
      '最低优先级',
    ])
      expect(text).toContain(label)
    expect(text).not.toContain('别组')
  })
})
