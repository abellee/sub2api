import { mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import type { LotteryClient } from '@/api/lotteryClient'
import EmberAdminPanel from '../EmberAdminPanel.vue'

vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 2 } }) }))

it('配置仅在弹窗内显示，支持连续新增、取消编辑和删除单条草稿', async () => {
  sessionStorage.clear()
  const view = mount(EmberAdminPanel, {
    props: { client: {} as LotteryClient },
    global: { stubs: {
      BaseDialog: { props: ['show'], template: '<div v-if="show" role="dialog"><slot/><slot name="footer"/></div>' },
      CampaignFields: { props: ['modelValue'], template: '<input v-model="modelValue.name" />' }
    } }
  })
  const click = (text: string) => view.findAll('button').find(b => b.text() === text)!.trigger('click')
  expect(view.find('form').exists()).toBe(false)
  for (const name of ['第一场', '第二场']) {
    await click('新增余烬回响')
    await view.get('[role="dialog"] input').setValue(name)
    await view.get('form').trigger('submit')
    expect(view.find('[role="dialog"]').exists()).toBe(false)
  }
  expect(view.findAll('article')).toHaveLength(2)
  await click('编辑')
  await view.get('input').setValue('取消修改')
  await click('取消')
  expect(view.get('article').text()).toContain('第二场')
  await click('删除')
  await view.get('[role="dialog"] .btn-danger').trigger('click')
  expect(view.findAll('article')).toHaveLength(1)
  expect(view.get('article').text()).toContain('第一场')
  view.unmount()
})

it('编辑旧草稿时补充奖励配置，保存后仍可修改，概率超限时禁止预览和保存', async () => {
  const key = 'ember_echo_draft_2'
  sessionStorage.setItem(key, JSON.stringify([{
    id: 5, name: '历史草稿', mode: 'daily', start_time: '10:00', end_time: '11:00', stay_seconds: 60
  }]))
  const view = mount(EmberAdminPanel, {
    props: { client: {} as LotteryClient },
    global: { stubs: {
      BaseDialog: { props: ['show'], template: '<div v-if="show" role="dialog"><slot/><slot name="footer"/></div>' },
      CampaignFields: { inheritAttrs: false, template: '<slot />' }
    } }
  })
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
  const { rewards } = JSON.parse(sessionStorage.getItem(key)!)[0]
  expect(rewards.budget).toBe(15)
  expect(rewards.ranges).toHaveLength(4)
  await click('编辑')
  await view.get('[aria-label="删除第4档"]').trigger('click')
  await click('取消')
  expect(view.get('article').text()).toContain('4 档奖励')
  view.unmount()
})
