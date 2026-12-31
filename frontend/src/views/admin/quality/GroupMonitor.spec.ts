import { describe, expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { reactive } from 'vue'
import { quality, editable, monitorPlanError, type Config, type State } from '@/api/admin/quality'
import GroupMonitor from './GroupMonitor.vue'
vi.mock('@/api/client', () => ({ apiClient: {} }))

const groups = [
  { id: 8, name: '甲组' },
  { id: 9, name: '乙组' },
]
const name = (id: number) => groups.find((g) => g.id === id)!.name
const plan = { Group: 8, Model: 'gpt-5', Protocol: 'chat', Enabled: true, Minutes: 10, CacheMin: 70 }
describe('分组监测', () => {
  it('同来源仅临时恢复选中账号，时长校验、刷新及到期状态正确', async () => {
    vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] })
    const end = Math.floor(Date.now() / 1000) + 120
    const restore = vi.spyOn(quality, 'restoreMonitor').mockResolvedValue({ Until: end })
    const config = editable({ Monitors: [plan], Schemes: [], Digest: {} } as unknown as Config)
    const row = { Group: 8, Plan: config.Monitors![0], Paused: true, Reason: '糖果题答错',
      Members: [{ ID: 1, Name: '主号' }, { ID: 2, Name: '副号' }] }
    const state = { Config: config, Monitors: [row, { ...row, Paused: false, Members: [{ ID: 3, Name: '正常' }] }] } as unknown as State
    const w = mount(GroupMonitor, { global: { stubs: { teleport: true } }, props: { config, state, groups, name } })
    try {
      const buttons = () => w.findAll('button').filter(b => b.text() === '临时恢复')
      expect(buttons()).toHaveLength(2)
      await buttons()[1].trigger('click')
      expect(w.get('[role=dialog]').text()).toContain('甲组 · #2 副号')
      expect(w.get('[role=dialog]').text()).toContain('继续监测')
      const input = w.get('[aria-label="恢复时长（分钟）"]')
      for (const invalid of ['0', '1.5', '10081', '']) {
        await input.setValue(invalid)
        expect(w.get('button[type=submit]').attributes('disabled')).toBeDefined()
        await w.get('form').trigger('submit')
      }
      expect(restore).not.toHaveBeenCalled()
      await input.setValue('2')
      await w.get('form').trigger('submit')
      await flushPromises()
      expect(restore).toHaveBeenCalledTimes(1)
      expect(restore).toHaveBeenCalledWith(8, 2, 2)
      expect(w.text()).toContain('剩余 2 分钟')
      expect(w.text()).toMatch(/质量停调账号\s*1/)
      expect(buttons()).toHaveLength(1)
      await w.setProps({ state: { ...state, Monitors: [{ ...row, TemporaryUntil: { 2: end } }] } as unknown as State })
      await vi.advanceTimersByTimeAsync(60000)
      expect(w.text()).toContain('剩余 1 分钟')
      await vi.advanceTimersByTimeAsync(60000)
      expect(buttons()).toHaveLength(2)
      expect(w.text()).toMatch(/质量停调账号\s*2/)
      expect(w.text()).not.toContain('临时恢复至')
    } finally {
      w.unmount()
      restore.mockRestore()
      vi.useRealTimers()
    }
  })
  it('报错冷却和单账号降级各自显示入口，失败保留输入，取消不解除报错', async () => {
    const config = editable({ Monitors: [plan], Schemes: [], Digest: {} } as unknown as Config)
    const p = config.Monitors![0]
    p.Errors.Enabled = true
    const state = { Config: config, Monitors: [{ Group: 8, Plan: p,
      Members: [{ ID: 1, Name: '慢号' }, { ID: 2, Name: '报错号' }, { ID: 3, Name: '正常' }],
      AccountFirst: { 1: { RestoreAt: 720, Average: 24, Window: {} } } }] } as unknown as State
    const stats = vi.spyOn(quality, 'errorStats').mockResolvedValue({ 2: { Stage: -1, Until: 1000, Total: 2, Failed: 2, Samples: 0, Wins: 0, History: [] } })
    const restore = vi.spyOn(quality, 'restoreMonitor').mockRejectedValue(new Error('请求失败'))
    const w = mount(GroupMonitor, { global: { stubs: { teleport: true } }, props: { config, state, groups, name } })
    try {
      await flushPromises()
      expect(w.findAll('button').filter(b => b.text() === '临时恢复')).toHaveLength(2)
      await w.get('article .grid button').trigger('click')
      await w.findAll('[role=dialog] button').find(b => b.text() === '临时恢复')!.trigger('click')
      expect(w.get('form').text()).toContain('#2 报错号')
      await w.get('form input').setValue('90')
      await w.get('form').trigger('submit')
      await flushPromises()
      expect(restore).toHaveBeenCalledWith(8, 2, 90)
      expect(w.get('form [role=alert]').text()).toBeTruthy()
      expect((w.get('form input').element as HTMLInputElement).value).toBe('90')
      await w.findAll('form button').find(b => b.text() === '取消')!.trigger('click')
      expect(stats).toHaveBeenCalledTimes(1)
      expect(w.text()).not.toContain('临时恢复至')
    } finally {
      w.unmount()
      stats.mockRestore()
      restore.mockRestore()
    }
  })
  it.each(['关闭监测', '移除监测'])('%s时说明恢复范围，取消后不提交', async (action) => {
    const config = reactive(editable({ Monitors: [plan], Schemes: [], Digest: {} } as unknown as Config))
    const state = { Config: editable(config) } as State
    const w = mount(GroupMonitor, { global: { stubs: { teleport: true } }, props: { config, state, groups, name } })
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false)
    const save = vi.spyOn(quality, 'saveMonitor')
    await w.get('[aria-label=甲组设置]').trigger('click')
    if (action === '关闭监测') await w.get('input[type=checkbox]').setValue(false)
    else await w.findAll('button').find(b => b.text() === action)!.trigger('click')
    await w.findAll('button').find(b => b.text() === '保存本组')!.trigger('click')
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining(action + '后，将解除本组监测对本组和派生组的全部限制'))
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining('手动关闭的账号和其他分组的限制保持不变'))
    expect(save).not.toHaveBeenCalled()
    w.unmount()
    save.mockRestore()
    confirm.mockRestore()
  })
  it('报错与糖果题同一行，整组只读一次，按来源汇总并只解除选中账号', async () => {
    const config = editable({ Monitors: [plan], Schemes: [], Digest: {} } as unknown as Config)
    config.Monitors![0].Errors.Enabled = true
    const state = { Config: config, Monitors: [{ Group: 8, Plan: config.Monitors![0], Members: [{ID:1, Name:'主号'}, {ID:2, Name:'副号'}] }, { Group: 8, Plan: config.Monitors![0], Members: [{ID:3, Name:'其他来源'}] }] } as unknown as State
    const normal = { Stage:0, Until:0, Total:8, Failed:0, Samples:0, Wins:0, History:[] }
    const stats = vi.spyOn(quality, 'errorStats').mockResolvedValueOnce({1:normal,2:{ ...normal,Stage:-1, Failed:4, Until:Math.floor(Date.now()/1000)+60, History:['100 上游 HTTP 503'] }}).mockResolvedValue({1:normal,2:normal})
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
    const w = mount(GroupMonitor, { global: { stubs: { teleport: true } }, props:{config,state,groups,name} })
    await flushPromises()
    expect(stats).toHaveBeenCalledTimes(1)
    expect(w.text()).not.toContain('本组账号报错')
    const grid = w.get('article .grid')
    expect(grid.text()).toContain('糖果题')
    expect(grid.text()).toContain('账号报错')
    expect(grid.text()).toContain('4 次报错 (25.0%)')
    expect(grid.text()).toContain('16 次请求')
    expect(w.findAll('article')[1].text()).toContain('等待同步')
    await grid.get('button').trigger('click')
    expect(w.get('[role=dialog]').text()).toContain('4 次报错 (50.0%)')
    expect(w.text()).toContain('上游 HTTP 503')
    await w.findAll('button').find(b=>b.text()==='解除报错限制')!.trigger('click')
    await flushPromises()
    expect(stats).toHaveBeenLastCalledWith(8,2)
    expect(w.text()).not.toContain('冷却中')
    w.unmount()
    stats.mockRestore()
    confirm.mockRestore()
  })
  it('仅列本组当前倒挂的账号，弹窗按实际收支展示，切组不沿用旧结果', async () => {
    const config = editable({ Monitors: [plan, { ...plan, Group: 9 }], Schemes: [], Digest: {} } as unknown as Config)
    const state = { Config: config, Monitors: [
      { Group: 8, Plan: config.Monitors![0], Members: [{ ID: 1, Name: '主号' }, { ID: 2, Name: '副号' }, { ID: 3, Name: '微小差额' }] },
      { Group: 9, Plan: config.Monitors![1], Members: [{ ID: 1, Name: '主号' }] },
    ], Losses: { 8: { Through: 7200, Failed: false, Accounts: [
      { Account: 2, Requests: 5, Revenue: 2.5, Cost: 4, Difference: 1.5 },
      { Account: 3, Requests: 1, Revenue: 0, Cost: 1e-10, Difference: 1e-10 },
      { Account: 4, Requests: 3, Revenue: 0, Cost: 9, Difference: 9 },
    ] } } } as unknown as State
    const w = mount(GroupMonitor, { global: { stubs: { teleport: true } }, props: { config, state, groups, name } })
    const losses = w.get('button[aria-haspopup=dialog]')
    expect(losses.text()).toBe('倒挂账号 2')
    await losses.trigger('click')
    const detail = w.get('[role=dialog]').text()
    for (const part of ['甲组 · 倒挂账号', '副号 #2', '用户实收$2.50', '账号成本$4.00', '倒挂金额$1.50', '倒挂金额$0.0000000001', '合计倒挂 $1.5000000001']) {
      expect(detail).toContain(part)
    }
    expect(detail).not.toContain('主号')
    expect(detail).not.toContain('#4')
    await w.get('select').setValue('9')
    expect(w.find('[role=dialog]').exists()).toBe(false)
    expect(w.text()).toContain('倒挂待检测')
    const report = { Through: 7800, Failed: true, Accounts: null }
    await w.setProps({ state: { ...state, Losses: { 9: report } } })
    expect(w.text()).toContain('倒挂检测失败')
    expect(w.text()).not.toContain('暂无倒挂账号')
    await w.setProps({ state: { ...state, Losses: { 9: { ...report, Failed: false } } } })
    expect(w.text()).toContain('暂无倒挂账号')
    expect(w.find('button[aria-haspopup=dialog]').exists()).toBe(false)
    w.unmount()
  })
  it('按组设置可接受范围，展示组内实测值并校验上下限', async () => {
    const config = reactive(editable({ Monitors: [plan, { ...plan, Group: 9 }], Schemes: [], Digest: {} } as unknown as Config))
    const state = { Config: editable(config) } as State
    const w = mount(GroupMonitor, { global: { stubs: { teleport: true } }, props: { config, state, groups, name } })
    const p = config.Monitors![0]
    await w.get('[aria-label="甲组设置"]').trigger('click')
    for (const [label, value] of Object.entries({ 分组最低缓存率: 84, 分组最高平均首字: 2.5, 分组最高报错率: 3.5 })) {
      await w.get(`[aria-label="${label}"]`).setValue(String(value))
    }
    expect(p).toMatchObject({ GroupCacheMin: 84, GroupFirstMaxSeconds: 2.5, Errors: { GroupMaxPercent: 3.5 } })
    expect(config.Monitors![1]).toMatchObject({ GroupCacheMin: 0, GroupFirstMaxSeconds: 0, Errors: { GroupMaxPercent: 0 } })
    expect(monitorPlanError(p)).toBe('')
    expect(monitorPlanError({ ...p, GroupCacheMin: 101 })).toContain('分组缓存率')
    expect(monitorPlanError({ ...p, GroupFirstMaxSeconds: -1 })).toContain('首字')
    expect(monitorPlanError({ ...p, Errors: { ...p.Errors, GroupMaxPercent: -1 } })).toContain('报错率')
    expect(w.text()).toContain('约 15%')
    const row = { Group: 8, Plan: p, Members: [{ ID: 1 }], GroupTraffic: { Through: 600, Samples: 40, Rate: 88, FirstMS: 1800 } }
    await w.setProps({ state: { Config: editable(config), Monitors: [row] } as unknown as State })
    expect(w.text()).toContain('88.00%')
    expect(w.text()).toContain('1.80 秒')
    w.unmount()
  })
  it('每组独立配置，保存前不启动监测', async () => {
    const config = reactive({ Plans: [plan], Monitors: [] }) as unknown as Config
    const state = { Config: {} } as State
    const w = mount(GroupMonitor, { global: { stubs: { teleport: true } }, props: { config, state, groups, name } })
    await w.get('button').trigger('click')
    expect(config.Monitors?.[0]).toMatchObject({ Group: 8, Model: 'gpt-5', Protocol: 'chat', Minutes: 30 })
    expect(config.Monitors?.[0].RetryDubias).toBe(false)
    expect(w.text()).toContain('停调、降级和恢复会同步到派生的隔离组和无缓组')
    expect(w.text()).toContain('常规检测和全套复检每次最多发起 5 次上游请求')
    await w.get('[aria-label="指纹失败补试"]').setValue(true)
    expect(config.Monitors?.[0].RetryDubias).toBe(true)
    expect(w.text()).toContain('常规检测和全套复检每次最多发起 6 次上游请求')
    await w.findAll('input[type=number]')[0].setValue('7')
    expect(config.Monitors?.[0].Minutes).toBe(7)
    for (const [label, value] of Object.entries({ '缓存降级异常占比（%）': 70, '首字降级异常占比（%）': 75, '缓存停调异常占比（%）': 90, '首字停调异常占比（%）': 95, 降级缓存率: 75, 停调缓存率: 45, 降级首字耗时: 2.5, 停调首字耗时: 5, 试恢复间隔: 20, 停调复检间隔: 15 })) {
      await w.get(`[aria-label="${label}"]`).setValue(String(value))
    }
    expect(config.Monitors?.[0]).toMatchObject({
      CacheLowPercent: 70, FirstLowPercent: 75, CacheStopPercent: 90, FirstStopPercent: 95,
      CacheMin: 75, CacheStop: 45, FirstMaxSeconds: 2.5, FirstStopSeconds: 5, RestoreMinutes: 20, RetestMinutes: 15,
    })
    await w.findAll('button').find(b=>b.text()==='报错停调')!.trigger('click')
    await w.get('[aria-label=连续报错次数]').setValue('4')
    await w.findAll('button').find(b=>b.text()==='分阶段恢复')!.trigger('click')
    await w.get('[aria-label=阶段2晋级请求数]').setValue('15')
    expect(config.Monitors?.[0].Errors.Steps[0].Samples).toBe(15)
    expect(config.Monitors?.[0].Errors.Consecutive).toBe(4)
    expect(w.text()).not.toContain('监测结果')
    await w.get('[aria-label="Close modal"]').trigger('click')
    await w.get('select').setValue('9')
    expect(w.text()).toContain('添加监测')
    await w.get('button').trigger('click')
    expect(config.Monitors).toHaveLength(2)
    expect(config.Monitors?.[1].Errors.Steps[0].Samples).toBe(10)
    expect(config.Monitors?.[1]).toMatchObject({ CacheLowPercent: 80, FirstLowPercent: 80, CacheStopPercent: 80, FirstStopPercent: 80, CacheMin: 70, CacheStop: 0, FirstMaxSeconds: 0, FirstStopSeconds: 0, RestoreMinutes: 30, RetestMinutes: 5 })
    await w.findAll('button').find(b=>b.text()==='移除监测')!.trigger('click')
    expect(config.Monitors).toHaveLength(1)
  })
  it('只提交选中的组，切换和保存后保留其他组草稿', async () => {
    const config = editable({ Monitors: [plan, { ...plan, Group: 9 }], Schemes: [], Digest: {} } as unknown as Config)
    const state = { Config: editable(config) } as State
    const w = mount(GroupMonitor, { global: { stubs: { teleport: true } }, props: { config: reactive(config), state, groups, name } })
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
    const saved = editable(config)
    saved.Monitors![1].Minutes=7
    saved.Monitors![1].OAuthFirst = true
    const save = vi.spyOn(quality, 'saveMonitor').mockResolvedValue(saved)
    const minutes = () => w.findAll('input[type=number]')[0]
    expect(w.find('[role=dialog]').exists()).toBe(false)
    expect(w.text()).not.toContain('降到最低优先级')
    await w.get('[aria-label=甲组设置]').trigger('click')
    await minutes().setValue('3')
    await w.get('[aria-label="Close modal"]').trigger('click')
    await w.get('[aria-label=乙组设置]').trigger('click')
    await minutes().setValue('7')
    const oauth = w.get<HTMLInputElement>('[aria-label="OAuth 账号优先"]')
    expect(oauth.element.checked).toBe(false)
    await oauth.setValue(true)
    expect(w.text()).not.toContain('OAuth 优先')
    await w.get('[aria-label=倒挂检测间隔]').setValue('12')
    await w.get('[aria-label=倒挂统计窗口]').setValue('45')
    saved.Monitors![1].Loss = { Interval: 12, Minutes: 45 }
    await w.findAll('button').find((b) => b.text() === '保存本组')!.trigger('click')
    await flushPromises()
    expect(w.text()).not.toContain('乙组 · 待保存')
    expect(save).toHaveBeenCalledWith(9, state.Config.Monitors![1], { ...state.Config.Monitors![1], OAuthFirst: true, Minutes: 7, Loss: { Interval: 12, Minutes: 45 } })
    await w.setProps({ state: { Config: saved } as State })
    expect(w.text()).toContain('OAuth 优先')
    await w.get('[aria-label=甲组设置]').trigger('click')
    expect(w.get<HTMLInputElement>('[aria-label="OAuth 账号优先"]').element.checked).toBe(false)
    expect((minutes().element as HTMLInputElement).value).toBe('3')
    await w.findAll('button').find((b) => b.text() === '撤销本组修改')!.trigger('click')
    expect((minutes().element as HTMLInputElement).value).toBe('10')
    confirm.mockRestore()
    save.mockRestore()
  })
  it('未开缓存阈值也参与评分，切换分组显示各自的最少续轮数', async () => {
    const config = editable({ Monitors: [plan, { ...plan, Group: 9, CacheMin: 0 }], Schemes: [], Digest: {} } as unknown as Config)
    config.Monitors![1].TimedCache.MinSamples = 12
    const state = { Config: editable(config) } as State
    const w = mount(GroupMonitor, { global: { stubs: { teleport: true } }, props: { config: reactive(config), state, groups, name } })
    await w.get('[aria-label=甲组设置]').trigger('click')
    expect(w.text()).toContain('满 20 次续轮后缓存率参与评分')
    await w.get('[aria-label="Close modal"]').trigger('click')
    await w.get('[aria-label=乙组设置]').trigger('click')
    expect(w.text()).toContain('满 12 次续轮后缓存率参与评分')
    await w.findAll('button').find(b => b.text() === '缓存时间窗')!.trigger('click')
    expect(w.text()).toContain('未设置缓存率阈值，缓存率仍参与新会话评分')
  })
  it('按组保存时间窗及两档阈值，展示有效请求数和真实零命中', async () => {
    const config = reactive(editable({ Monitors: [plan], Schemes: [], Digest: {} } as unknown as Config))
    const saved = editable(config)
    const state = { Config: editable(config) } as State
    const w = mount(GroupMonitor, { global: { stubs: { teleport: true } }, props: { config, state, groups, name } })
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
    const save = vi.spyOn(quality, 'saveMonitor').mockResolvedValue(saved)
    await w.get('[aria-label=甲组设置]').trigger('click')
    await w.findAll('button').find(b => b.text() === '缓存时间窗')!.trigger('click')
    for (const [label, value] of Object.entries({ 缓存时间窗口: 5, 最少续轮请求数: 8, 时间窗降级缓存率: 65.5, 时间窗停调缓存率: 70 })) {
      await w.get('[aria-label=' + label + ']').setValue(String(value))
    }
    const submit = w.findAll('button').find(b => b.text() === '保存本组')!
    await submit.trigger('click')
    expect(w.text()).toContain('时间窗的停调阈值须低于降级阈值')
    expect(save).not.toHaveBeenCalled()
    await w.get('[aria-label=时间窗停调缓存率]').setValue('40')
    const policy = { Minutes: 5, MinSamples: 8, Low: 65.5, Stop: 40 }
    saved.Monitors![0].TimedCache = policy
    await submit.trigger('click')
    await flushPromises()
    expect(save).toHaveBeenCalledWith(8, state.Config.Monitors![0], saved.Monitors![0])
    const row = { Group: 8, Plan: saved.Monitors![0], Members: [{ ID: 1 }], TimedCache: { Samples: 7, Rate: 0, Through: 600 } }
    await w.setProps({ state: { Config: saved, Monitors: [row] } as unknown as State })
    const text = w.get('article').text()
    for (const part of ['近 5 分钟续轮缓存率', '0.00%', '7 次续轮请求', '样本不足', '低于 65.5% 降级', '低于 40% 停调']) {
      expect(text).toContain(part)
    }
    const reading = { Samples: 12, Rate: 31, Through: 720, Other: { Samples: 9, Rate: 97.21 } }
    await w.setProps({ state: { Config: saved, Monitors: [{ ...row, TimedCache: reading }] } as unknown as State })
    expect(w.get('article').text()).toContain('31.00%')
    expect(w.get('article').text()).toContain('其余 9 次缓存率 97.21%，达标，本窗口不降级')
    const few = { ...reading, Other: { Samples: 0, Rate: 0 } }
    await w.setProps({ state: { Config: saved, Monitors: [{ ...row, TimedCache: few }] } as unknown as State })
    expect(w.get('article').text()).toContain('其余 0 次样本不足，继续观察')
    w.unmount()
    save.mockRestore()
    confirm.mockRestore()
  })
  it('单账号降级只计慢账号，试运行分别显示首字和缓存进度', async () => {
    const config = editable({ Monitors: [plan], Schemes: [], Digest: {} } as unknown as Config)
    const p = config.Monitors![0]
    p.FirstMaxSeconds = 15
    const row = { Group: 8, Plan: p, Members: [{ ID: 1, Name: '甲' }, { ID: 2, Name: '乙' }],
      AccountFirst: { 2: { RestoreAt: 720, Average: 24, Reason: '超过 15 秒的占比 90%', Window: { Low: 90, Values: Array(20).fill(24) } } } }
    const state = { Config: config, Monitors: [row] } as unknown as State
    const w = mount(GroupMonitor, { props: { config, state, groups, name } })
    expect(w.text()).toMatch(/性能降级账号\s*1/)
    expect(w.text()).toContain('#2 乙 · 首字降级')
    expect(w.text()).toContain('超时占比 90%')
    await w.setProps({ state: { ...state, Monitors: [{ ...row, Demoted: true }] } as unknown as State })
    expect(w.text()).toMatch(/性能降级账号\s*2/)
    await w.setProps({ state: { ...state, Monitors: [{ ...row, VerifyFirst: true,
      Trial: { FirstSamples: 10, FirstMS: 16300, Samples: 20, Rate: 95 } }] } as unknown as State })
    expect(w.text()).toContain('首字试运行中')
    expect(w.text()).toContain('16.30 秒')
    expect(w.text()).toContain('首字达标后才能恢复')
    expect(w.text()).toContain('95.00%')
    w.unmount()
  })
  it('无法直连时显示真实选路评分及试运行安排', () => {
    const config = { Plans: [], Monitors: [plan] } as unknown as Config
    const state = { Config: config, Monitors: [{
      Group: 8, Plan: plan, Issue: '需要直连 HTTPS 地址', TrialFocused: true,
      Members: [{ ID: 17, Ratings: { 'model-a': { Score: 81.52, Outputs: 124, Failures: 2, Through: 1200 } } }]
    }] } as unknown as State
    const w = mount(GroupMonitor, { props: { config, state, groups, name } })
    for (const part of ['仅统计真实请求', '优先分配试运行会话', '#17 · model-a', '81.52 分', '有输出 124 次', '报错 2 次', '40%']) {
      expect(w.get('article').text()).toContain(part)
    }
    w.unmount()
  })
  it('复检时隐藏直连缓存率和旧统计，试运行只显示真实续轮', async () => {
    const config = editable({ Monitors: [plan], Schemes: [], Digest: {} } as unknown as Config)
    const p = config.Monitors![0]
    p.TimedCache = { Minutes: 5, MinSamples: 15, Low: 75, Stop: 40 }
    const row = { Group: 8, Plan: p, Members: [{ ID: 1 }], ObserveSince: 610,
      History: { Through: 600, Samples: 1200, Rate: 96.85 },
      Last: { Candy: 'pass', Data: { cache: 95 } }, Trial: { Samples: 7, Rate: 0, Through: 720, Unrestricted: false, Switched: 10, Unidentified: 3 } }
    const state = { Config: config, Monitors: [row] } as unknown as State
    const w = mount(GroupMonitor, { props: { config, state, groups, name } })
    for (const warning of [false, true]) {
      const retest = { ...row, Trial: null, Running: true, Paused: !warning, Warning: warning,
        Cache: { Samples: 7, Rate: 32, Peak: 40 }, TimedCache: { Samples: 20, Rate: 25 } }
      await w.setProps({ state: { ...state, Monitors: [retest] } as unknown as State })
      const card = w.get('article').text()
      expect(card).toContain('正在全套复检')
      expect(card).toContain('检测首字')
      expect(card).not.toContain('续轮缓存率')
      expect(card).not.toContain('96.85%')
    }
    await w.setProps({ state })
    const text = w.get('article').text()
    expect(text).not.toContain('95.0%')
    for (const label of ['缓存试运行中', '试运行真实续轮缓存率', '0.00%', '7/15 次续轮请求', '约 5%', '达到 75%', '近 24 小时同来源续轮 96.85%', '已跳过跨来源首轮 10 次', '无法识别会话 3 次']) {
      expect(text).toContain(label)
    }
    expect(text).not.toContain('近 5 分钟续轮缓存率')
    const boosted = { ...row, TrialFocused: true, Trial: { ...row.Trial, EarlySamples: 10, ExtraPercent: 5, Rate: 98 } }
    await w.setProps({ state: { ...state, Monitors: [boosted] } as unknown as State })
    expect(w.text()).toContain('本来源额外分配约 5%')
    expect(w.text()).toContain('满 10 次且达到 95% 可提前恢复')
    await w.setProps({ state: { ...state, Monitors: [{ ...row, Trial: { ...row.Trial, Unrestricted: true, Samples: 0 } }] } as unknown as State })
    expect(w.text()).toContain('没有其他正常来源，保留调度')
    expect(w.get('article .grid').text()).toMatch(/试运行真实续轮缓存率\s*无数据/)
    w.unmount()
  })
  it('最后一个来源只提醒，未完成主动检测也显示真实用量', () => {
    const config = { Plans: [], Monitors: [plan] } as unknown as Config
    const state = { Config: config, Monitors: [{ Group: 8, Plan: plan, Warning: true, Members: [{ ID: 1 }], Cache: { Samples: 1, Rate: 20, Peak: 20 }, TrafficThrough: 600 }] } as unknown as State
    const w = mount(GroupMonitor, { global: { stubs: { teleport: true } }, props: { config, state, groups, name } })
    expect(w.text()).toContain('仅提醒，继续调度')
    expect(w.text()).toContain('用量统计至')
    expect(w.text()).toContain('20.0%')
    expect(w.text()).not.toContain('本组已停调')
  })
  it('旧配置维持缓存降级设置，新阈值默认关闭，启用两档时校验顺序', () => {
    const c = editable({ Monitors: [plan], Schemes: [], Digest: {} } as unknown as Config)
    const p = c.Monitors![0]
    expect(p).toMatchObject({ CacheLowPercent: 80, FirstLowPercent: 80, CacheStopPercent: 80, FirstStopPercent: 80, CacheMin: 70, CacheStop: 0, FirstMaxSeconds: 0, FirstStopSeconds: 0, RestoreMinutes: 30, RetestMinutes: 5 })
    expect(p.RetryDubias).toBe(false)
    expect(monitorPlanError(p)).toBe('')
    expect(p.Errors.Enabled).toBe(false)
    expect(p.Loss).toEqual({ Interval: 5, Minutes: 60 })
    expect(monitorPlanError({ ...p, Loss: { Interval: 0, Minutes: 60 } })).toBe('')
    expect(monitorPlanError({ ...p, Loss: { Interval: 0.5, Minutes: 60 } })).toContain('倒挂检测间隔')
    expect(monitorPlanError({ ...p, Loss: { Interval: 5, Minutes: 0 } })).toContain('倒挂统计窗口')
    expect(p.TimedCache).toEqual({ Minutes: 10, MinSamples: 20, Low: 0, Stop: 0 })
    const validate = (values: Partial<typeof p.TimedCache>) => monitorPlanError({ ...p, TimedCache: { ...p.TimedCache, ...values } })
    expect(validate({ Minutes: 0 })).toContain('整数分钟')
    expect(validate({ MinSamples: 1.5 })).toContain('请求数')
    expect(validate({ Low: 101 })).toContain('0～100')
    expect(validate({ Stop: 45 })).toBe('')
    expect(validate({ Low: 70, Stop: 70 })).toContain('低于')
    expect(monitorPlanError({...p,Errors:{...p.Errors,CooldownSeconds:0}})).toContain('冷却')
    expect(monitorPlanError({...p,Errors:{...p.Errors,BackoffSamples:20}})).toContain('晋级')
    expect(monitorPlanError({ ...p, CacheLowPercent: 101 })).toContain('1～100')
    expect(monitorPlanError({ ...p, FirstStopPercent: 75.5 })).toContain('整数')
    expect(monitorPlanError({ ...p, CacheStop: 70 })).toContain('低于')
    expect(monitorPlanError({ ...p, FirstMaxSeconds: 4, FirstStopSeconds: 3 })).toContain('高于')
    expect(monitorPlanError({ ...p, CacheMin: 0, CacheStop: 50, FirstStopSeconds: 3 })).toBe('')
    expect(monitorPlanError({ ...p, RestoreMinutes: 0 })).toContain('整数分钟')
    expect(monitorPlanError({ ...p, RetestMinutes: 1.5 })).toContain('整数分钟')
  })
  it('保留限制原因，并分别显示试恢复、全套复检和恢复观察时间', () => {
    const config = { Plans: [], Monitors: [plan] } as unknown as Config
    const row = { Group: 8, Plan: plan, Next: 800, Members: [{ ID: 1, Name: '甲' }] }
    const state = { Config: config, Monitors: [
      { ...row, Paused: true, Reason: '续轮缓存率 20.00% 低于 40%', Note: '复检未通过，检测请求未成功' },
      { ...row, Members: [{ ID: 2, Name: '乙' }], Demoted: true, RestoreAt: 700, Reason: '平均首字 3.200 秒高于 2 秒' },
      { ...row, Members: [{ ID: 3, Name: '丙' }], Plan: { ...plan, CacheLowPercent: 70, FirstStopPercent: 80, FirstStopSeconds: 5 }, CacheWindow: { Values: [50, 60] }, FirstWindow: { Values: Array(20).fill(6), Stop: 85 }, ObserveSince: 600, Reason: '糖果题答错' },
    ] } as unknown as State
    const w = mount(GroupMonitor, { global: { stubs: { teleport: true } }, props: { config, state, groups, name } })
    const [paused, low, observing] = w.findAll('article').map((article) => article.text())
    expect(paused).toContain('停调原因 · 续轮缓存率 20.00% 低于 40%')
    expect(paused).toContain('复检未通过，检测请求未成功')
    expect(paused).toContain('下次全套复检')
    expect(low).toContain('降级原因 · 平均首字 3.200 秒高于 2 秒')
    expect(low).toContain('预计恢复优先级')
    expect(observing).toContain('已收集 2/20 轮有效数据')
    expect(observing).toContain('停调 85%（阈值 80%）')
    expect(observing).toContain('恢复观察中')
    expect(observing).toContain('恢复观察始于')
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
        Dubias: { Expected: 'm', Status: '疑似不匹配', Used: 3, Calls: 4, Retry: '第 2 份因上游超时补试 1 次' },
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
        { ...row, Account: 4, Members: [{ ID: 4, Name: '新来源' }], Paused: false },
      ],
    } as unknown as State
    const w = mount(GroupMonitor, { global: { stubs: { teleport: true } }, props: { config, state, groups, name } })
    const text = w.text()
    for (const label of [
      '关联号',
      '第 2 份因上游超时补试 1 次',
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
