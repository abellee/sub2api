import { mount } from '@vue/test-utils'
import { reactive } from 'vue'
import { describe, expect, it, vi } from 'vitest'
import { type Config, type Plan, type State } from '@/api/admin/quality'
import Strategies from './Strategies.vue'

vi.mock('@/api/client', () => ({ apiClient: {} }))
vi.mock('@/api/admin/accounts', () => ({ default: {} }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({}) }))

function setup() {
  const plan = { Group: 2, Model: 'm', Protocol: 'responses', Boost: 4, Route: true, Enabled: true } as Plan
  const config = reactive({
    Plans: [plan, { ...plan, Group: 3 }],
    Schemes: [],
    PauseRouting: false,
  } as unknown as Config)
  const state = reactive({
    Config: JSON.parse(JSON.stringify(config)),
    Synced: Math.floor(Date.now() / 1000),
  } as State)
  const w = mount(Strategies, { props: { config, state, groups: [], section: 'schedule', index: 0 } })
  const toggle = w
    .findAll('label')
    .find((v) => v.text().includes('按渠道状态决定是否介入'))!
    .get('input')
  return { w, config, state, toggle }
}
describe('按渠道状态控制质量加权', () => {
  it('旧计划默认关闭，分组独立设置顺序、窗口和达标次数', async () => {
    const { w, config, toggle } = setup()
    expect(config.Plans[0].Routing).toBeUndefined()
    await toggle.setValue(true)
    const p = config.Plans[0].Routing!
    expect(p.Rules.map((r) => r.Metric)).toEqual(['cache', 'first'])
    expect(config.Plans[1].Routing).toBeUndefined()
    await w.get('[aria-label="调度判断窗口"]').setValue('10')
    await w.get('[aria-label="停止介入次数"]').setValue('6')
    await w.get('[aria-label="允许介入次数"]').setValue('4')
    await w.get('[aria-label="综合缓存率阈值"]').setValue('85')
    const click = async (name: string) =>
      w
        .findAll('button')
        .find((b) => b.text() === name && !b.element.disabled)!
        .trigger('click')
    await click('添加指标')
    expect(p.Rules[2].Metric).toBe('error')
    await click('上移')
    expect(p.Rules[1]).toEqual({ Metric: 'cache', Threshold: 85 })
    await w.get('[aria-label="优先级 1 指标"]').setValue('duration')
    expect(p.Rules[0]).toEqual({ Metric: 'duration', Threshold: 30 })
    expect(p).toMatchObject({ Minutes: 10, Passes: 6, Failures: 4 })
    await click('移除')
    expect(p.Rules).toHaveLength(2)
    await w.get('[aria-label="允许介入次数"]').setValue('11')
    expect(w.get('[role=alert]').text()).toContain('不能超过')
    await toggle.setValue(false)
    expect(p.Enabled).toBe(false)
    expect(p.Rules[0].Threshold).toBe(85)
    w.unmount()
  })
  it('默认只显示结论，详情列出次数，编辑后不复用上次判断', async () => {
    const { w, config, state, toggle } = setup()
    await toggle.setValue(true)
    state.Config = JSON.parse(JSON.stringify(config))
    const end = state.Synced
    state.Routing = {
      '2/responses/m': {
        Start: end - 300,
        End: end,
        Priority: 1,
        Intervene: false,
        Reason: 'pass',
        Counts: [
          { At: end - 60, Last: 75, Passes: 3, Failures: 1 },
          { At: end - 60, Last: 8, Passes: 0, Failures: 4 },
        ],
      },
    }
    await w.vm.$nextTick()
    expect(w.get('[role=status]').text()).toContain('不介入 · 综合缓存率达标')
    expect(w.get('details').element.open).toBe(false)
    expect(w.get('details').text()).toContain('本次依据')
    expect(w.get('details').text()).toContain('75 %')
    state.Routing['2/responses/m'].Reason = 'fail'
    state.Routing['2/responses/m'].Intervene = true
    state.Routing['2/responses/m'].Priority = 2
    await w.vm.$nextTick()
    expect(w.get('[role=status]').text()).toContain('允许介入 · 首字 P50未达标')
    await w.get('[aria-label="综合缓存率阈值"]').setValue('85')
    expect(w.get('[role=status]').text()).toContain('保存后')
    expect(w.find('details').exists()).toBe(false)
    w.unmount()
  })
  it('同组计划可以共用条件，其他组独立，取消共用恢复原设置', async () => {
    const { w, config, toggle } = setup()
    config.Plans.push({ ...config.Plans[0], Model: 'b' })
    await toggle.setValue(true)
    const sharing = () => w.get('[aria-label="本组共用策略"]')
    const cache = () => w.get('[aria-label="综合缓存率阈值"]')
    const shortcut = (s: string) =>
      w
        .findAll('button')
        .find((b) => b.text() === s)!
        .trigger('click')
    expect(w.get('[aria-label="调度分组"]').findAll('option')).toHaveLength(2)
    expect(w.get('[aria-label="调度分组计划"]').findAll('option')).toHaveLength(2)
    await cache().setValue('76')
    await sharing().setValue(true)
    await shortcut('全部达标才不介入')
    await cache().setValue('83')
    expect(config.GroupRouting?.[2]).toMatchObject({ Match: 'all', InterveneOnPass: false, Passes: 3 })
    expect(config.Plans[0].Routing?.Rules[0].Threshold).toBe(76)
    expect(w.text()).not.toContain('上移')
    await w.setProps({ index: 2 })
    expect((cache().element as HTMLInputElement).value).toBe('83')
    await w.get('[aria-label="调度分组"]').setValue('3')
    expect(w.emitted('update:index')?.at(-1)).toEqual([1])
    await w.setProps({ index: 1 })
    expect(w.find('[aria-label="指标判断"]').exists()).toBe(false)
    await sharing().setValue(true)
    await toggle.setValue(true)
    await shortcut('任一达标即介入')
    expect(config.GroupRouting?.[3]).toMatchObject({ Match: 'any', InterveneOnPass: true, Passes: 1 })
    await w.get('[aria-label="允许介入次数"]').setValue('4')
    expect(config.GroupRouting?.[3].Passes).toBe(4)
    expect(config.GroupRouting?.[2].Passes).toBe(3)
    await w.setProps({ index: 0 })
    await sharing().setValue(false)
    expect((cache().element as HTMLInputElement).value).toBe('76')
    expect(config.GroupRouting?.[2]).toBeUndefined()
    expect(config.GroupRouting?.[3].Match).toBe('any')
    expect(config.Plans[2].Routing).toBeUndefined()
    w.unmount()
  })
  it('按组显示组合结论，详情区分组合次数和单项次数', async () => {
    const { w, config, state, toggle } = setup()
    await toggle.setValue(true)
    await w.get('[aria-label="本组共用策略"]').setValue(true)
    await w.get('[aria-label="指标判断"]').setValue('all')
    state.Config = JSON.parse(JSON.stringify(config))
    const end = state.Synced
    state.Routing = {
      'group/2': {
        Start: end - 300,
        End: end,
        Priority: 0,
        Intervene: true,
        Reason: 'fail',
        Combined: { At: end - 60, Last: 0, Passes: 1, Failures: 2 },
        Counts: [
          { At: end - 60, Last: 75, Passes: 3, Failures: 1 },
          { At: end - 60, Last: 8, Passes: 3, Failures: 1 },
        ],
      },
    }
    await w.vm.$nextTick()
    expect(w.get('[role=status]').text()).toContain('允许介入 · 有指标未达标')
    expect(w.get('details').element.open).toBe(false)
    expect(w.get('details').text()).toContain('达标 1 / 3 次，未达标 2 / 2 次')
    await w.get('[aria-label="达标后"]').setValue('true')
    expect(config.GroupRouting?.[2].InterveneOnPass).toBe(true)
    expect(w.get('[role=status]').text()).toContain('保存后')
    expect(w.find('details').exists()).toBe(false)
    w.unmount()
  })
})
