import { expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import AirdropPreview from '../airdrop/AirdropPreview.vue'
import AirdropEffect from '../airdrop/AirdropEffect.vue'

it('previews arrival and resources, keeps the uploaded artwork, and resets when reopened', async () => {
  const wrapper = mount(AirdropPreview, { props: { show: true, effect: 'military', lidImageUrl: '/uploaded.png' }, global: { stubs: { AirdropEffect: true, BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' } } } })
  const open = () => wrapper.findAll('button').find(button => button.text() === '打开资源箱')!
  expect(open().attributes('disabled')).toBeDefined()
  expect(wrapper.getComponent(AirdropEffect).props()).toMatchObject({ fullscreen: true, lidImageUrl: '/uploaded.png' })
  wrapper.getComponent(AirdropEffect).vm.$emit('ready'); await wrapper.vm.$nextTick()
  await open().trigger('click'); expect(wrapper.getComponent(AirdropEffect).props('result')).toBe('won')
  expect(wrapper.text()).not.toContain('中奖')
  await wrapper.setProps({ show: false }); await wrapper.setProps({ show: true })
  expect(wrapper.getComponent(AirdropEffect).props('result')).toBeUndefined()
  expect(open().attributes('disabled')).toBeDefined()
  wrapper.unmount()
})
