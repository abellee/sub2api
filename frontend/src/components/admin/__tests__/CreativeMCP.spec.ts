import { flushPromises, mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import CreativeMCP from '../CreativeMCP.vue'

const api = vi.hoisted(() => ({get:vi.fn(), put:vi.fn(), post:vi.fn()}))
vi.mock('@/api/client', () => ({apiClient:api}))
vi.mock('vue-i18n', () => ({useI18n: () => ({t:(key:string) => key})}))
vi.mock('@/api/admin/groups', () => ({getAll:async () => [
  {id:4, name:'Primary', platform:'openai', subscription_type:'standard'},
  {id:98, name:'GPT', platform:'openai', subscription_type:'standard', model_allowlist:{enabled:true,models:['gpt-image-2.5-flare']}},
  {id:183, name:'Muse', platform:'openai', subscription_type:'standard', model_allowlist:{enabled:true,models:['muse-image-2.0']}},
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
  await wrapper.get('details select').setValue('adobe')
  expect(wrapper.findAll('option').map(o => o.text())).toEqual(expect.arrayContaining(['768p', '4k']))
  await wrapper.get('[data-testid="add-image"]').trigger('click')
  expect(wrapper.text()).not.toContain('Subscription')
  await wrapper.findAll('article select')[1].setValue('4')
  await wrapper.get('[data-testid="preview"]').trigger('click')
  await flushPromises()
  expect(wrapper.get('[role="status"]').text()).toContain('Primary')
  expect(api.put).not.toHaveBeenCalled()
  await wrapper.get('[data-testid="save"]').trigger('click')
  await flushPromises()
  expect(api.put.mock.calls[0][1].image_profiles).toEqual({4: 'adobe'})
  expect(api.put.mock.calls[0][1].rules[0].groups).toEqual([4])
  await wrapper.get('[data-testid="save"]').trigger('click')
  expect(api.put.mock.calls[1][1].version).toBe(4)
  wrapper.unmount()
})

it('offers 8K for Banana 3 defaults, rules and previews only', async () => {
  const defaults = Object.fromEntries(['image', 'edit', 'video', 'animate'].map(kind => [kind, {
    enabled: true, model: kind === 'image' ? 'gemini-nano-banana-3' : 'other', spec: '1K'
  }]))
  api.get.mockResolvedValueOnce({data: {config: {defaults, rules: []}, ready: true, bindings: []}})
  const wrapper = mount(CreativeMCP)
  await flushPromises()
  const choices = () => wrapper.findAll('option').filter(o => o.text() === '8K')
  expect(choices()).toHaveLength(2)
  await wrapper.get('[data-testid="add-image"]').trigger('click')
  expect(choices()).toHaveLength(3)
  await wrapper.get('article input[list="creative-models"]').setValue('gemini-nano-banana-2.1')
  expect(choices()).toHaveLength(2)
  await wrapper.get('input[placeholder="mcp.model"]').setValue('gpt-image-2')
  expect(choices()).toHaveLength(1)
  wrapper.unmount()
})

it('saves the upload switch and limits, rejecting invalid values', async () => {
  api.put.mockClear()
  const defaults = Object.fromEntries(['image', 'edit', 'video', 'animate'].map(kind => [kind, { enabled: false }]))
  const config = { version: 2, enabled: false, defaults, rules: [], upload: { enabled: false, max_mib: 10, minutes: 30 } }
  api.get.mockResolvedValueOnce({ data: { config, ready: true, bindings: [] } })
  api.put.mockImplementationOnce((_url, data) => ({ data }))
  const wrapper = mount(CreativeMCP)
  await flushPromises()
  expect(wrapper.find('[data-testid="upload-size"]').exists()).toBe(false)
  await wrapper.get('[data-testid="auto-upload"]').setValue(true)
  const size = wrapper.get('[data-testid="upload-size"]')
  const minutes = wrapper.get('[data-testid="upload-minutes"]')
  expect(size.attributes('max')).toBeUndefined()
  expect(minutes.attributes('max')).toBeUndefined()
  await size.setValue(0)
  await wrapper.get('[data-testid="save"]').trigger('click')
  expect(api.put).not.toHaveBeenCalled()
  expect(wrapper.get('[role="alert"]').text()).toContain('mcp.uploadLimits')
  await size.setValue(1024)
  await minutes.setValue(0.5)
  await wrapper.get('[data-testid="save"]').trigger('click')
  expect(api.put).not.toHaveBeenCalled()
  await minutes.setValue(43200)
  await wrapper.get('[data-testid="save"]').trigger('click')
  await flushPromises()
  expect(api.put.mock.calls[0][1].upload).toEqual({ enabled: true, max_mib: 1024, minutes: 43200 })
  wrapper.unmount()
})

it('saves and previews a backup model and keeps it with its group when reordering', async () => {
  const model = 'gpt-image-2.5-flare'
  const backup = 'muse-image-2.0'
  const defaults = Object.fromEntries(['image','edit','video','animate'].map(kind => [kind, {enabled:kind==='image',model,spec:'1K',count:1}]))
  const rule = {enabled:true, kind:'image', model, spec:'1K', name:'Test', groups:[98,183], failover:true, selectable:true}
  const config = {version:1, enabled:true, defaults, rules:[rule]}
  api.get.mockResolvedValue({data:{config, ready:true, bindings:[98,183,4].map(group_id => ({group_id,enabled:true,schema_id:'a'}))}})
  api.post.mockResolvedValue({data:{rule:'Test',input:{model,size:'1K'},order:[98,183],models:{98:model,183:backup},unbound:[]}})
  api.put.mockImplementation((_url,cfg) => ({data:JSON.parse(JSON.stringify(cfg))}))
  const wrapper = mount(CreativeMCP)
  await flushPromises()
  const select = '[data-testid="backup-model"]'
  expect(wrapper.get<HTMLSelectElement>(select).element.value).toBe('')
  await wrapper.get(select).setValue(backup)
  await wrapper.get('[data-testid="preview"]').trigger('click')
  await flushPromises()
  expect(wrapper.get('[role="status"]').text()).toContain('Muse · ' + backup)
  await wrapper.get('[data-testid="save"]').trigger('click')
  await flushPromises()
  expect(api.put.mock.lastCall?.[1].rules[0].backup_models).toEqual({183:backup})
  const promote = () => wrapper.findAll('article button').filter(b => b.text()==='mcp.up')[1].trigger('click')
  await promote()
  expect(wrapper.get<HTMLSelectElement>(select).element.value).toBe(model)
  await wrapper.get('[data-testid="save"]').trigger('click')
  await flushPromises()
  expect(api.put.mock.lastCall?.[1].rules[0]).toMatchObject({groups:[183,98],model:backup,backup_models:{98:model}})
  await promote()
  await wrapper.findAll('article select')[2].setValue('4')
  expect(wrapper.get<HTMLInputElement>(select).element.value).toBe('')
  await wrapper.get(select).setValue('another-model')
  await wrapper.get('[data-testid="save"]').trigger('click')
  await flushPromises()
  expect(api.put.mock.lastCall?.[1].rules[0].backup_models).toEqual({4:'another-model'})
  wrapper.unmount()
})
