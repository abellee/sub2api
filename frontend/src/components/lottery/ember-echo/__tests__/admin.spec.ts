import { flushPromises, mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import type { LotteryClient } from '@/api/lotteryClient'
import EmberAdminPanel from '../EmberAdminPanel.vue'

vi.mock('@/composables/useTheme', () => ({ useTheme: () => ({ isDark: { value: false } }) }))
vi.mock('@/api/pointsShop', () => ({ fetchManagedItems: async () => [] }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 2 } }) }))

function server() {
  const rows: {id:number; enabled:boolean}[] = []
  const ok = (data: unknown) => Promise.resolve({ data: { code: 0, data: JSON.parse(JSON.stringify(data)) } })
  const http = {
    get: vi.fn(() => ok({ embers: rows.map(row => ({ ...row, participant_count: row.enabled ? 7 : 0, status: row.enabled ? 'active' : 'disabled', stock_summary: { awarded: 0 } })) })),
    post: vi.fn((url, value) => { rows.unshift({ ...value, id: rows.length + 1 }); return ok(rows[0]) }),
    put: vi.fn((url, value) => { rows[rows.findIndex(r => r.id === value.id)] = value; return ok(value) }),
    delete: vi.fn((url: string) => { rows.splice(rows.findIndex(r => url.endsWith(`/${r.id}`)), 1); return ok({}) })
  }
  return { client: { http } as unknown as LotteryClient, http, rows }
}

it('保存余烬回响预告，启停和编辑时排除列表统计字段，支持取消和删除', async () => {
  sessionStorage.clear()
  const { client, http, rows } = server()
  const view = mount(EmberAdminPanel, {
    props: { client },
    global: { stubs: {
      BaseDialog: { props: ['show'], template: '<div v-if="show" role="dialog"><slot/><slot name="footer"/></div>' },
      AConfigProvider: { template: '<div><slot/></div>' }, ATimePicker: true, ADatePicker: true,
      LotteryConditionsEditor: true, AirdropEntryCostEditor: true
    } }
  })
  await flushPromises()
  const click = (text: string) => view.findAll('button').find(b => b.text() === text)!.trigger('click')
  expect(view.find('form').exists()).toBe(false)
  for (const name of ['第一场', '第二场']) {
    await click('新增余烬回响')
    await view.get('[role="dialog"] input').setValue(name)
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(view.find('[role="dialog"]').exists()).toBe(false)
  }
  expect(view.findAll('article')).toHaveLength(2)
  expect(http.post).toHaveBeenCalledWith('/v1/admin/embers', expect.objectContaining({ enabled: false }))
  await click('启用')
  await flushPromises()
  expect(rows[0].enabled).toBe(true)
  expect(view.text()).toContain('参与人数 7')
  await click('编辑')
  expect(view.text()).toContain('余烬回响预告')
  const browser = view.get<HTMLInputElement>('[aria-label="预告浏览器通知"]')
  const group = view.get<HTMLInputElement>('[aria-label="预告群通知"]')
  expect(browser.element.checked).toBe(false)
  expect(group.element.checked).toBe(false)
  await browser.setValue(true)
  await group.setValue(true)
  const visibility = view.get('[aria-label="余烬回响可见范围"]')
  await visibility.setValue('eligible')
  expect(group.element).toMatchObject({ checked: false, disabled: true })
  await visibility.setValue('all')
  await group.setValue(true)
  await view.get('form').trigger('submit')
  await flushPromises()
  await click('停用')
  await flushPromises()
  expect(http.put).toHaveBeenCalledTimes(3)
  for (const [url, payload] of http.put.mock.calls) {
    expect(url).toBe('/v1/admin/embers/2')
    for (const key of ['participant_count', 'status', 'stock_summary']) expect(payload).not.toHaveProperty(key)
  }
  expect(http.put.mock.calls[2][1]).toMatchObject({ enabled: false, effect: 'ember-echo', rewards: { budget: 100 }, notify_preview: ['browser', 'group'] })
  expect(rows[0].enabled).toBe(false)
  await click('编辑')
  await view.get('input').setValue('取消修改')
  await click('取消')
  expect(view.get('article').text()).toContain('第二场')
  await click('删除')
  await view.get('[role="dialog"] .btn-danger').trigger('click')
  await flushPromises()
  expect(view.findAll('article')).toHaveLength(1)
  expect(view.get('article').text()).toContain('第一场')
  view.unmount()
})

it('编辑旧草稿时补充奖励配置，保存后仍可修改，各档概率独立判定', async () => {
  const key = 'ember_echo_draft_2'
  sessionStorage.setItem(key, JSON.stringify([{
    id: 5, name: '历史草稿', mode: 'daily', start_time: '10:00', end_time: '11:00', stay_seconds: 60
  }]))
  const { client, http, rows } = server()
  const view = mount(EmberAdminPanel, {
    props: { client },
    global: { stubs: {
      BaseDialog: { props: ['show'], template: '<div v-if="show" role="dialog"><slot/><slot name="footer"/></div>' },
      CampaignFields: { inheritAttrs: false, template: '<slot />' }
    } }
  })
  await flushPromises()
  const click = (text: string) => view.findAll('button').find(b => b.text() === text)!.trigger('click')
  await click('编辑')
  const save = view.get('[type=submit]')
  await view.get('[aria-label="第1档概率"]').setValue(80)
  expect(save.attributes('disabled')).toBeUndefined()
  expect(view.text()).toContain('各档概率独立判定')
  expect(view.findAll('form button').find(b => b.text() === '预览特效')!.attributes('disabled')).toBeUndefined()
  await view.get('[aria-label="第1档概率"]').setValue(60)
  await click('添加区间')
  expect(view.get<HTMLInputElement>('[aria-label="第4档概率"]').element.value).toBe('0.0001')
  await view.get('fieldset input').setValue(15)
  expect(save.attributes('disabled')).toBeUndefined()
  await view.get('form').trigger('submit')
  await flushPromises()
  expect(JSON.parse(sessionStorage.getItem(key)!)).toEqual([])
  expect(rows[0].enabled).toBe(false)
  const { rewards } = http.post.mock.calls[0][1]
  expect(rewards.budget).toBe(15)
  expect(rewards.ranges).toHaveLength(4)
  await click('编辑')
  await view.get('[aria-label="删除第4档"]').trigger('click')
  await click('取消')
  expect(view.get('article').text()).toContain('4 档奖励')
  view.unmount()
})
