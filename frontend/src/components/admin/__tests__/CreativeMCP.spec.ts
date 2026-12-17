import { flushPromises, mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import CreativeMCP from '../CreativeMCP.vue'

const api = vi.hoisted(() => ({get:vi.fn(), put:vi.fn(), post:vi.fn()}))
vi.mock('@/api/client', () => ({apiClient:api}))
vi.mock('vue-i18n', () => ({useI18n: () => ({t:(key:string) => key})}))
vi.mock('@/api/admin/groups', () => ({getAll:async () => [
  {id:4, name:'Primary', platform:'openai', subscription_type:'standard'},
  {id:8, name:'Subscription', platform:'openai', subscription_type:'subscription'}
]}))
it('previews a draft without saving, filters subscription groups and uses the latest version on save',async () => {
  const defaults = Object.fromEntries(['image','edit','video','animate'].map(kind => [kind,{enabled:kind==='image',model:'painter',spec:'1K',count:1,duration:5,ratio:''}]))
  const config = {version:3, enabled:true, defaults, rules:[]}
  api.get.mockResolvedValue({data:{config, ready:true, bindings:[4,8].map(group_id => ({group_id,enabled:true,schema_id:'a'}))}})
  api.post.mockResolvedValue({data:{rule:'Test route', input:{model:'painter',size:'1K'}, order:[4],unbound:[]}})
  api.put.mockImplementation((_url,cfg) => ({data:{...cfg,version:cfg.version+1}}))
  const wrapper = mount(CreativeMCP)
  await flushPromises()
  await wrapper.get('[data-testid="add-image"]').trigger('click')
  expect(wrapper.text()).not.toContain('Subscription')
  await wrapper.findAll('article select')[1].setValue('4')
  await wrapper.get('[data-testid="preview"]').trigger('click')
  await flushPromises()
  expect(wrapper.get('[role="status"]').text()).toContain('Primary')
  expect(api.put).not.toHaveBeenCalled()
  await wrapper.get('[data-testid="save"]').trigger('click')
  await flushPromises()
  expect(api.put.mock.calls[0][1].rules[0].groups).toEqual([4])
  await wrapper.get('[data-testid="save"]').trigger('click')
  expect(api.put.mock.calls[1][1].version).toBe(4)
  wrapper.unmount()
})
