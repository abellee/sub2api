import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { ref } from 'vue'
import AirdropAdminPanel from '../AirdropAdminPanel.vue'
import AirdropHost from '../AirdropHost.vue'
import AirdropPreview from '../airdrop/AirdropPreview.vue'
import LotteryPrizesEditor from '../LotteryPrizesEditor.vue'
import LotteryConditionsEditor from '../LotteryConditionsEditor.vue'
import ItemGrantRecords from '@/components/admin/points/ItemGrantRecords.vue'
import AirdropParticipants from '../airdrop/AirdropParticipants.vue'
import AirdropPrizePoolDialog from '../airdrop/AirdropPrizePoolDialog.vue'
import type { LotteryClient } from '@/api/lotteryClient'
import type { AirdropConfig } from '@/api/airdrop'

const api = vi.hoisted(() => ({ listAdminAirdrops: vi.fn(), saveAirdrop: vi.fn(), deleteAirdrop: vi.fn(), fetchManagedItems: vi.fn(), uploadPointsAsset: vi.fn(), adminSearchUsers: vi.fn() }))
vi.mock('@/api/airdrop', async original => ({ ...await original<typeof import('@/api/airdrop')>(), ...api }))
vi.mock('@/api/pointsShop', () => ({ fetchManagedItems: api.fetchManagedItems, uploadPointsAsset: api.uploadPointsAsset, pointsAssetURL: (id: string) => `/assets/${id}` }))
vi.mock('@/api/lottery', async original => ({ ...await original<typeof import('@/api/lottery')>(), adminSearchUsers: api.adminSearchUsers }))
vi.mock('@/composables/useTheme', () => ({ useTheme: () => ({ isDark: ref(false) }) }))
enableAutoUnmount(afterEach)
beforeEach(() => vi.resetAllMocks())
const global = { stubs: { AirdropParticipants: true, ItemGrantRecords: true, AirdropEffect: true, AirdropPreview: true, BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' }, AConfigProvider: { template: '<div><slot /></div>' }, ATimePicker: true, ADatePicker: true } }

it.each([
  ['pending', '等待开始'], ['active', '进行中'], ['ended', '已结束'], ['disabled', '已停用'], ['exhausted', '进行中']
])('shows %s in the card top-right status badge', async (status, label) => {
  api.listAdminAirdrops.mockResolvedValue({ airdrops: [{ id: 1, name: 'Supply', enabled: status !== 'disabled', status, mode: 'daily', start_time: '09:00', end_time: '18:00', prizes: [] }] })
  api.fetchManagedItems.mockResolvedValue([])
  const wrapper = mount(AirdropAdminPanel, { props: { client: {} as LotteryClient }, global }); await flushPromises()
  const badge = wrapper.get('[data-testid="airdrop-status"]')
  expect(badge.text()).toBe(label)
  expect(badge.element.parentElement?.classList.contains('justify-between')).toBe(true)
})

it('shows the current pool item totals and refreshes remaining quantities without loading items again', async () => {
  const prize = { item_id: 7, name: 'Shield', prize_type: 'item', value: 2, stock: 8, weight: 1, remaining_stock: 5 }
  const drop = { id: 1, name: 'Stock drop', enabled: true, mode: 'daily', start_time: '09:00', end_time: '18:00', stay_seconds: 60, prizes: [], stock_summary: { searches: 937, total: 16, remaining: 10, awarded: 6, prizes: [prize] } }
  api.listAdminAirdrops.mockResolvedValueOnce({ airdrops: [drop] }).mockResolvedValueOnce({ airdrops: [{ ...drop, stock_summary: { total: 16, remaining: 0, awarded: 16, prizes: [{ ...prize, remaining_stock: 0 }] } }] })
  api.fetchManagedItems.mockResolvedValue([])
  const wrapper = mount(AirdropAdminPanel, { props: { client: {} as LotteryClient }, global }); await flushPromises()
  expect(wrapper.get('[data-testid="airdrop-prize-stock"]').text()).toContain('Shield ×2 · 库存 5/8')
  expect(wrapper.get('[data-testid="airdrop-search-count"]').text()).toContain('本期已搜寻 937 次（含空箱）')
  await wrapper.findAll('button').find(button => button.text() === '刷新数量')!.trigger('click'); await flushPromises()
  expect(wrapper.get('[data-testid="airdrop-prize-stock"]').text()).toContain('库存 0/8')
  expect(api.fetchManagedItems).toHaveBeenCalledTimes(1)
  await wrapper.findAll('button').find(button => button.text() === '获得记录')!.trigger('click')
  expect(wrapper.getComponent(ItemGrantRecords).props('airdropId')).toBe(1)
  await wrapper.findAll('button').find(button => button.text() === '参与用户')!.trigger('click')
  expect(wrapper.getComponent(AirdropParticipants).props('airdropId')).toBe(1)
})

it('shows unlimited quantities for probability-only legacy pools', async () => {
  api.listAdminAirdrops.mockResolvedValue({ airdrops: [{ id: 1, name: 'Legacy drop', mode: 'daily', start_time: '09:00', end_time: '18:00', prizes: [{ name: 'Shield', quantity: 1, probability: 1000000 }], stock_summary: { total: null, remaining: null, awarded: 3 } }] })
  api.fetchManagedItems.mockResolvedValue([])
  const wrapper = mount(AirdropAdminPanel, { props: { client: {} as LotteryClient }, global }); await flushPromises()
  expect(wrapper.get('[data-testid="airdrop-prize-stock"]').text()).toContain('库存 不限')
})

it('loads the item library even when the airdrop list fails', async () => {
  api.listAdminAirdrops.mockRejectedValue(new Error('Request failed with status code 404'))
  api.fetchManagedItems.mockResolvedValue([{ id: 7, name: 'Shield' }])
  const wrapper = mount(AirdropAdminPanel, { props: { client: {} as LotteryClient }, global })
  await flushPromises()
  expect(wrapper.text()).toContain('空投列表加载失败')
  expect(wrapper.text()).not.toContain('暂无空投。')
  await wrapper.findAll('button').find(b => b.text() === '新增空投')!.trigger('click')
  await wrapper.get('[aria-label="空投开启方式"]').setValue('random')
  await wrapper.get('[aria-label="选择奖品道具"]').setValue('7')
  expect(wrapper.get('[aria-label="选择奖品道具"]').element).toHaveProperty('value', '7')
  expect(wrapper.get('[aria-label="选择奖品道具"]').text()).toContain('Shield')
})

it('saves selected recipients and an uploaded lid image, and previews without creating a run', async () => {
  api.listAdminAirdrops.mockResolvedValue({ airdrops: [] }); api.fetchManagedItems.mockResolvedValue([{ id: 7, name: 'Supply' }])
  api.adminSearchUsers.mockResolvedValue([{ id: 2, email: 'user2@example.test', username: 'User 2' }])
  api.uploadPointsAsset.mockResolvedValue({ id: 'a'.repeat(64), kind: 'image' }); api.saveAirdrop.mockResolvedValue({ id: 1 })
  const client = {} as LotteryClient, wrapper = mount(AirdropAdminPanel, { props: { client }, global }); await flushPromises()
  await wrapper.findAll('button').find(button => button.text() === '新增空投')!.trigger('click')
  await wrapper.get('[aria-label="空投开启方式"]').setValue('random')
  await wrapper.get('[aria-label="空投名称"]').setValue('TokenFree supply')
  await wrapper.get('[aria-label="空投特效"]').setValue('military')
  await wrapper.get('[aria-label="选择奖品道具"]').setValue('7')
  await wrapper.get('[aria-label="开始群通知"]').setValue(true)
  await wrapper.get('[aria-label="预告浏览器通知"]').setValue(true)
  await wrapper.get('[aria-label="预告群通知"]').setValue(true)
  await wrapper.get('[aria-label="空投投放范围"]').setValue('users')
  expect(wrapper.get('[aria-label="预告群通知"]').element).toMatchObject({ checked: false, disabled: true })
  await wrapper.get('form').trigger('submit'); expect(api.saveAirdrop).not.toHaveBeenCalled()
  await wrapper.get('[aria-label="搜索空投接收用户"]').setValue('user2')
  await wrapper.findAll('button').find(button => button.text() === '搜索用户')!.trigger('click'); await flushPromises()
  await wrapper.findAll('button').find(button => button.text().includes('user2@example.test'))!.trigger('click')
  const input = wrapper.get('[aria-label="上传空投箱盖图片"]'), image = new File(['image'], 'supply.png', { type: 'image/png' })
  Object.defineProperty(input.element, 'files', { value: [image] }); await input.trigger('change'); await flushPromises()
  expect(api.uploadPointsAsset).toHaveBeenCalledWith(image, 'icon')
  expect(wrapper.get('[alt="箱盖内侧图片预览"]').attributes('src')).toContain('a'.repeat(64))
  await wrapper.findAll('button').find(button => button.text() === '放大预览')!.trigger('click')
  expect(wrapper.getComponent(AirdropPreview).props()).toMatchObject({ show: true, effect: 'military', lidImageUrl: `/assets/${'a'.repeat(64)}`, rewardItem: { id: 7, name: 'Supply' }, rewardQuantity: 1 })
  expect(api.saveAirdrop).not.toHaveBeenCalled()
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveAirdrop).toHaveBeenCalledWith(client, expect.objectContaining({ audience: 'users', user_ids: [2], lid_image_asset: 'a'.repeat(64), notify_preview: ['browser'], notify_start: [], effect: 'military' }))
})

it('keeps the airdrop list when the item library fails and retries the library separately', async () => {
  api.listAdminAirdrops.mockResolvedValue({ airdrops: [{ id: 1, name: 'Daily drop', enabled: true, mode: 'daily', start_time: '09:00', end_time: '18:00', stay_seconds: 60, prizes: [] }] })
  api.fetchManagedItems.mockRejectedValueOnce(new Error('Network error')).mockResolvedValueOnce([{ id: 7, name: 'Shield' }])
  const wrapper = mount(AirdropAdminPanel, { props: { client: {} as LotteryClient }, global })
  await flushPromises()
  expect(wrapper.text()).toContain('Daily drop')
  await wrapper.findAll('button').find(b => b.text() === '新增空投')!.trigger('click')
  await wrapper.get('[aria-label="空投开启方式"]').setValue('random')
  expect(wrapper.get('[role="alert"]').text()).toContain('道具库加载失败')
  await wrapper.findAll('button').find(b => b.text() === '重试加载道具')!.trigger('click')
  await flushPromises()
  expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  expect(wrapper.get('[aria-label="选择奖品道具"]').text()).toContain('Shield')
  expect(api.listAdminAirdrops).toHaveBeenCalledTimes(1)
  expect(api.fetchManagedItems).toHaveBeenCalledTimes(2)
})
it('configures multiple items, chance, lifetime and independent notification channels', async () => {
  api.listAdminAirdrops.mockResolvedValue({ airdrops: [{ id: 1, name: 'Old drop', effect: 'classic', enabled: false, mode: 'daily', start_time: '09:00', end_time: '18:00', stay_seconds: 60, audience: 'all', user_ids: [], notify_start: [], notify_end: [], prizes: [{ item_id: 7, name: 'Shield', quantity: 1, probability: 1000000 }] }] })
  api.fetchManagedItems.mockResolvedValue([{ id: 7, name: 'Shield' }, { id: 8, name: 'Bonus' }])
  api.saveAirdrop.mockResolvedValue({ id: 1 })
  const client = {} as LotteryClient
  const wrapper = mount(AirdropAdminPanel, { props: { client }, global }); await flushPromises()
  await wrapper.findAll('button').find(b => b.text() === '编辑')!.trigger('click')
  await wrapper.get('[aria-label="空投开启方式"]').setValue('random')
  await wrapper.get('[aria-label="空投名称"]').setValue('Daily drop')
  await wrapper.get('[aria-label="空投特效"]').setValue('military')
  await wrapper.get('[aria-label="空投道具"]').setValue('7')
  await wrapper.get('[aria-label="空投道具数量"]').setValue('2')
  await wrapper.get('[aria-label="空投资源概率"]').setValue('60')
  await wrapper.get('[aria-label="空投停留时长"]').setValue('30')
  expect(wrapper.get('[aria-label="预告群通知"]').element).toHaveProperty('checked', false)
  await wrapper.get('[aria-label="预告群通知"]').setValue(true)
  await wrapper.get('[aria-label="空投可见范围"]').setValue('eligible')
  expect(wrapper.get('[aria-label="预告群通知"]').element).toMatchObject({ checked: false, disabled: true })
  await wrapper.get('[aria-label="空投可见范围"]').setValue('all')
  await wrapper.get('[aria-label="预告群通知"]').setValue(true)
  await wrapper.get('[aria-label="开始浏览器通知"]').setValue(true)
  await wrapper.get('[aria-label="消失群通知"]').setValue(true)
  await wrapper.findAll('button').find(b => b.text() === '添加道具')!.trigger('click')
  const second = wrapper.findAll('[data-testid="airdrop-prize-row"]')[1]!
  await second.get('select').setValue('8')
  await second.get('[aria-label="空投资源概率"]').setValue('101')
  await wrapper.get('form').trigger('submit'); expect(api.saveAirdrop).not.toHaveBeenCalled()
  await second.get('[aria-label="空投资源概率"]').setValue('90')
  expect(wrapper.text()).toContain('每次用同一个随机值从上往下匹配')
  expect(wrapper.text()).not.toContain('概率合计')
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveAirdrop).toHaveBeenCalledWith(client, expect.objectContaining({ name: 'Daily drop', effect: 'military', mode: 'daily', stay_seconds: 30, notify_preview: ['group'], notify_start: ['browser'], notify_end: ['group'], prizes: [{ item_id: 7, name: 'Shield', quantity: 2, probability: 600000 }, { item_id: 8, name: 'Bonus', quantity: 1, probability: 900000 }] }))
})

it('saves lottery configuration and fixed hours with immediate-draw prizes', async () => {
  api.listAdminAirdrops.mockResolvedValue({ airdrops: [] }); api.fetchManagedItems.mockResolvedValue([])
  api.saveAirdrop.mockResolvedValue({ id: 1 })
  const client = {} as LotteryClient
  const wrapper = mount(AirdropAdminPanel, { props: { client }, global }); await flushPromises()
  await wrapper.findAll('button').find(button => button.text() === '新增空投')!.trigger('click')
  expect(wrapper.get('[aria-label="每人每期最多中奖次数"]').element).toHaveProperty('value','1')
  await wrapper.get('[aria-label="每人每期最多中奖次数"]').setValue(2)
  expect(wrapper.get('[aria-label="奖品中奖后概率降低比例"]').element).toHaveProperty('value', '0')
  await wrapper.get('[aria-label="可搜寻次数"]').setValue(3)
  await wrapper.get('[aria-label="允许额外搜寻"]').setValue(true)
  expect(wrapper.get('[aria-label="额外搜寻消耗类型"]').element).toHaveProperty('value', 'none')
  await wrapper.get('[aria-label="额外搜寻消耗类型"]').setValue('points')
  await wrapper.get('[aria-label="额外搜寻消耗数量"]').setValue(10)
  expect(wrapper.find('[aria-label="空投奖池方式"]').exists()).toBe(false)
  expect(wrapper.get('[aria-label="空投特效"]').element).toHaveProperty('value', 'military')
  expect(wrapper.get('[aria-label="空投特效"]').findAll('option')).toHaveLength(1)
  expect(wrapper.text()).not.toContain('经典礼盒')
  expect(wrapper.getComponent(LotteryPrizesEditor).props('itemOnly')).toBe(true)
  expect(wrapper.get('[aria-label="空投开启方式"]').element).toHaveProperty('value', 'fixed')
  await wrapper.get('[aria-label="空投名称"]').setValue('Instant draw')
  await wrapper.get('[aria-label="空投说明"]').setValue('**Welcome**')
  await wrapper.get('[aria-label="空投人数上限"]').setValue(20)
  await wrapper.get('[aria-label="显示空投参与人数"]').setValue(true)
  await wrapper.get('[aria-label="空投重复参与策略"]').setValue('win_once')
  await wrapper.get('[aria-label="空投共用参与组"]').setValue('shared')
  await wrapper.get('[aria-label="空投可见范围"]').setValue('partial')
  await wrapper.get('[aria-label="空投可见用户邮箱"]').setValue('user2@example.test')
  await wrapper.get('[aria-label="空投黑名单"]').setValue('blocked@example.test')
  expect(wrapper.getComponent(LotteryConditionsEditor).props('allowPointsSpend')).toBe(false)
  await wrapper.get('[aria-label="搜寻消耗类型"]').setValue('points')
  await wrapper.get('[aria-label="搜寻消耗数量"]').setValue(10)
  wrapper.getComponent(LotteryPrizesEditor).vm.$emit('update:modelValue', [{ name: 'Supply', prize_type: 'item', item_id: 7, value: 1, weight: 2, probability: 1, repeat_win_decay_percent: 50, stock: 4, codesText: '' }])
  await wrapper.vm.$nextTick()
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(api.saveAirdrop).toHaveBeenCalledWith(client, expect.objectContaining({
    max_wins_per_user: 2, timing: 'fixed', description: '**Welcome**', max_participants: 20, show_participant_count: true, repeat_policy: 'win_once', repeat_group: 'shared',
    max_searches_per_user: 3, allow_extra_search: true, extra_search_cost: { kind: 'points', quantity: 10 },
    visibility: { mode: 'partial', allowed_emails: ['user2@example.test'] }, blacklist: ['blocked@example.test'],
    conditions: [], entry_cost: { kind: 'points', quantity: 10 },
    draw_mode: 'probability', prizes: [expect.objectContaining({ prize_type: 'item', item_id: 7, value: 1, probability: 1, repeat_win_decay_percent: 50, stock: 4 })]
  }))
  expect(api.saveAirdrop.mock.calls[0]![1]).not.toHaveProperty('repeat_win_decay_percent')
})

it('expands legacy decay into individual prizes, preserves explicit zero, and reopens saved rates', async () => {
  let drop: AirdropConfig = { id: 1, name: 'Independent rates', enabled: true, draw_mode: 'probability', repeat_win_decay_percent: 40, mode: 'daily', start_time: '09:00', end_time: '18:00', stay_seconds: 60, notify_start: [], notify_end: [], prizes: [
    { item_id: 7, name: 'A', quantity: 1, prize_type: 'item', value: 1, stock: 10, weight: 0, probability: 300000 },
    { item_id: 8, name: 'B', quantity: 1, prize_type: 'item', value: 1, stock: 10, weight: 0, probability: 300000, repeat_win_decay_percent: 0 },
    { item_id: 9, name: 'C', quantity: 1, prize_type: 'item', value: 1, stock: 10, weight: 0, probability: 900000, repeat_win_decay_percent: 75 }
  ] }
  api.listAdminAirdrops.mockImplementation(async () => ({ airdrops: [drop] }))
  api.fetchManagedItems.mockResolvedValue([])
  api.saveAirdrop.mockImplementation(async (_client, config) => { drop = config; return drop })
  const wrapper = mount(AirdropAdminPanel, { props: { client: {} as LotteryClient }, global }); await flushPromises()
  expect(wrapper.findAll('[data-testid="airdrop-prize-stock"]').map(row => row.text())).toEqual([
    expect.stringContaining('中奖后概率降低 40%'), expect.stringContaining('中奖后概率降低 0%'), expect.stringContaining('中奖后概率降低 75%')
  ])
  const edit = () => wrapper.findAll('button').find(button => button.text() === '编辑')!.trigger('click')
  await edit()
  const inputs = wrapper.findAll('[aria-label="奖品中奖后概率降低比例"]')
  expect(inputs.map(input => (input.element as HTMLInputElement).value)).toEqual(['40', '0', '75'])
  await inputs[0]!.setValue(50); await inputs[2]!.setValue(100)
  await wrapper.get('form').trigger('submit'); await flushPromises()
  expect(drop).not.toHaveProperty('repeat_win_decay_percent')
  expect(drop.prizes.map(p => p.repeat_win_decay_percent)).toEqual([50, 0, 100])
  await edit()
  expect(wrapper.findAll('[aria-label="奖品中奖后概率降低比例"]').map(input => (input.element as HTMLInputElement).value)).toEqual(['50', '0', '100'])
})

it('configures search costs and extra search points without a duplicate reentry setting',async()=>{
 api.listAdminAirdrops.mockResolvedValue({airdrops:[]});api.fetchManagedItems.mockResolvedValue([{id:7,name:'通行证'}]);api.saveAirdrop.mockResolvedValue({id:1})
 const wrapper=mount(AirdropAdminPanel,{props:{client:{} as LotteryClient},global});await flushPromises()
 await wrapper.findAll('button').find(b=>b.text()==='新增空投')!.trigger('click')
 await wrapper.get('[aria-label="空投名称"]').setValue('入场消耗测试')
 await wrapper.get('[aria-label="搜寻消耗类型"]').setValue('item')
 expect(wrapper.get('[aria-label="搜寻消耗道具"]').element).toHaveProperty('value','7')
 await wrapper.get('[aria-label="搜寻消耗数量"]').setValue(2)
 expect(wrapper.find('[aria-label="后续搜索单独设置消耗"]').exists()).toBe(false)
 await wrapper.get('[aria-label="允许额外搜寻"]').setValue(true)
 await wrapper.get('[aria-label="额外搜寻消耗类型"]').setValue('points')
 await wrapper.get('[aria-label="额外搜寻消耗数量"]').setValue(5)
 wrapper.getComponent(LotteryPrizesEditor).vm.$emit('update:modelValue',[{name:'Supply',prize_type:'item',item_id:7,value:1,weight:1,stock:5,codesText:''}]);await wrapper.vm.$nextTick()
 await wrapper.get('form').trigger('submit');await flushPromises()
 expect(api.saveAirdrop).toHaveBeenCalledWith(expect.anything(),expect.objectContaining({entry_cost:{kind:'item',item_id:7,quantity:2},extra_search_cost:{kind:'points',quantity:5},allow_extra_search:true}))
})

it('previews a second entry requiring points without creating or charging an activity',async()=>{
 api.listAdminAirdrops.mockResolvedValue({airdrops:[]});api.fetchManagedItems.mockResolvedValue([])
 const wrapper=mount(AirdropAdminPanel,{props:{client:{} as LotteryClient},global:{...global,stubs:{...global.stubs,AirdropHost:true}}});await flushPromises()
 await wrapper.findAll('button').find(button=>button.text()==='预览再次搜索（积分）')!.trigger('click')
 expect(wrapper.getComponent(AirdropHost).props('preview')).toBe(true)
 expect(wrapper.getComponent(AirdropHost).props('runs')).toEqual([expect.objectContaining({entry_count:1,next_entry_cost:{kind:'points',quantity:10}})])
 expect(api.saveAirdrop).not.toHaveBeenCalled()
})

it('previews existing item covers and details locally in the pool and invitation', async () => {
  api.listAdminAirdrops.mockResolvedValue({ airdrops: [] })
  api.fetchManagedItems.mockResolvedValue([
    { id: 7, name: 'Shield', cover_asset: 'shield', description: 'Shield details', effect: { kind: 'grant_points', points: 50 } },
    { id: 8, name: 'Bonus', cover_asset: 'bonus', description: 'Bonus details' },
    { id: 9, name: 'Credit', cover_asset: 'credit', description: 'Credit details' }
  ])
  const wrapper = mount(AirdropAdminPanel, { props: { client: {} as LotteryClient }, global: { ...global, stubs: { ...global.stubs, AirdropHost: true, AirdropPrizePoolDialog: true } } }); await flushPromises()
  await wrapper.findAll('button').find(button => button.text() === '预览物资清单')!.trigger('click')
  const dialog = wrapper.getComponent(AirdropPrizePoolDialog)
  expect(dialog.props('preview')).toBe(true)
  expect(dialog.props('run').prize_pool).toEqual([
    expect.objectContaining({ item_id: 7, cover_asset: 'shield', description: 'Shield details', remaining_quantity: 20 }),
    expect.objectContaining({ item_id: 8, cover_asset: 'bonus', remaining_quantity: 17 }),
    expect.objectContaining({ item_id: 9, cover_asset: 'credit', remaining_quantity: 0 })
  ])
  dialog.vm.$emit('close'); await wrapper.vm.$nextTick()
  await wrapper.findAll('button').find(button => button.text() === '预览入场邀请')!.trigger('click')
  expect(wrapper.getComponent(AirdropHost).props('runs')[0]?.prize_pool).toHaveLength(3)
  expect(api.saveAirdrop).not.toHaveBeenCalled()
})
