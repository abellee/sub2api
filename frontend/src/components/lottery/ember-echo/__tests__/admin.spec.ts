import { flushPromises, mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import type { LotteryClient } from '@/api/lotteryClient'
import EmberAdminPanel from '../EmberAdminPanel.vue'

vi.mock('@/api/pointsShop', () => ({ fetchManagedItems: async () => [] }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 2 } }) }))

function server() {
  const rows: {id:number; enabled:boolean}[] = []
  const ok = (data: unknown) => Promise.resolve({ data: { code: 0, data: JSON.parse(JSON.stringify(data)) } })
  const http = {
    get: vi.fn(() => ok({ embers: [...rows] })),
    post: vi.fn((url, value) => { rows.unshift({ ...value, id: rows.length + 1 }); return ok(rows[0]) }),
    put: vi.fn((url, value) => { rows[rows.findIndex(r => r.id === value.id)] = value; return ok(value) }),
    delete: vi.fn((url: string) => { rows.splice(rows.findIndex(r => url.endsWith(`/${r.id}`)), 1); return ok({}) })
  }
  return { client: { http } as unknown as LotteryClient, http, rows }
}

it('弹窗保存到服务端，支持单独启停、取消编辑和删除', async () => {
  sessionStorage.clear()
  const { client, http, rows } = server()
  const view = mount(EmberAdminPanel, {
    props: { client },
    global: { stubs: {
      BaseDialog: { props: ['show'], template: '<div v-if="show" role="dialog"><slot/><slot name="footer"/></div>' },
      CampaignFields: { props: ['modelValue'], template: '<input v-model="modelValue.name" />' }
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
  await click('停用')
  await flushPromises()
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

it('编辑旧草稿时补充奖励配置，保存后仍可修改，概率超限时禁止预览和保存', async () => {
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
  expect(save.attributes('disabled')).toBeDefined()
  expect(view.get('[role=alert]').text()).toContain('超过 100%')
  expect(view.findAll('form button').find(b => b.text() === '预览特效')!.attributes('disabled')).toBeDefined()
  await view.get('[aria-label="第1档概率"]').setValue(60)
  expect(view.text()).toContain('空箱 10%')
  await click('添加区间')
  expect(view.get<HTMLInputElement>('[aria-label="第4档概率"]').element.value).toBe('10')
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
