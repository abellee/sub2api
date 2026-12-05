import { expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import AirdropPreview from '../airdrop/AirdropPreview.vue'
import AirdropEffect from '../airdrop/AirdropEffect.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'

it('previews arrival and resources, keeps the uploaded artwork, and resets when reopened', async () => {
  const wrapper = mount(AirdropPreview, { props: { show: true, effect: 'military', lidImageUrl: '/uploaded.png' }, global: { stubs: { AirdropEffect: true, BaseDialog: { props: ['show', 'fullscreen'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' } } } })
  const open = () => wrapper.findAll('button').find(button => button.text() === '打开资源箱')!
  expect(open().attributes('disabled')).toBeDefined()
  expect(wrapper.getComponent(AirdropEffect).props()).toMatchObject({ fullscreen: true, lidImageUrl: '/uploaded.png' })
  wrapper.getComponent(AirdropEffect).vm.$emit('ready'); await wrapper.vm.$nextTick()
  await open().trigger('click'); expect(wrapper.getComponent(AirdropEffect).props('result')).toBe('won')
  const scene = wrapper.getComponent(AirdropEffect).vm
  await wrapper.findAll('button').find(button => button.text() === '全屏预览')!.trigger('click')
  expect(wrapper.getComponent(BaseDialog).props('fullscreen')).toBe(true)
  expect(wrapper.getComponent(AirdropEffect).vm).toBe(scene)
  expect(wrapper.getComponent(AirdropEffect).props('result')).toBe('won')
  expect(open().exists()).toBe(true)
  expect(wrapper.findAll('button').some(button => button.text() === '查看空箱')).toBe(true)
  await wrapper.findAll('button').find(button => button.text() === '退出全屏')!.trigger('click')
  expect(wrapper.getComponent(BaseDialog).props('fullscreen')).toBe(false)
  expect(wrapper.text()).not.toContain('中奖')
  await wrapper.setProps({ show: false }); await wrapper.setProps({ show: true })
  expect(wrapper.getComponent(BaseDialog).props('fullscreen')).toBe(false)
  expect(wrapper.getComponent(AirdropEffect).props('result')).toBeUndefined()
  expect(open().attributes('disabled')).toBeDefined()
  wrapper.unmount()
})
