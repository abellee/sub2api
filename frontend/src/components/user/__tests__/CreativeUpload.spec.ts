import { flushPromises, mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import CreativeUpload from '../CreativeUpload.vue'

const api = vi.hoisted(() => ({get:vi.fn(), post:vi.fn()}))
vi.mock('@/api/client', () => ({apiClient:api}))
vi.mock('vue-i18n', () => ({useI18n: () => ({t:(key:string) => key})}))
it('only sends the selected image to the authenticated upload endpoint after confirmation', async () => {
  const id = 'up-aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa'
  api.get.mockResolvedValue({data:{app:'test'}})
  const wrapper = mount(CreativeUpload, {props:{id}})
  await flushPromises()
  const file = new File(['image'], 'photo.png', {type:'image/png'})
  const input = wrapper.get('input')
  Object.defineProperty(input.element, 'files', {value:[file]})
  await input.trigger('change')
  expect(api.post).not.toHaveBeenCalled()
  await wrapper.get('button').trigger('click')
  await flushPromises()
  expect(api.post).toHaveBeenCalledWith(`/user/mcp/upload/${id}`,file,{headers:{'Content-Type':'image/png'}})
  expect(wrapper.get('[role="status"]').text()).toBe('mcp.uploadDone')
  wrapper.unmount()
})
