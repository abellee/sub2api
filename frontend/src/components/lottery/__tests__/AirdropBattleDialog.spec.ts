import { afterEach, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import AirdropBattleDialog from '../airdrop/AirdropBattleDialog.vue'
enableAutoUnmount(afterEach)

it('renders field-based countdown digits and replaces only the changing digit', async () => {
  const wrapper = mount(AirdropBattleDialog, { props: { mode: 'invite', remaining: 60, name: 'Supply' } })
  expect(wrapper.findAll('.battle-digit').map(digit => digit.text()).join('')).toBe('000100')
  expect(wrapper.text()).toContain('距离空投区关闭')
  const first = wrapper.findAll('.battle-digit')[0]!.element
  const last = wrapper.findAll('.battle-digit')[5]!.element
  await wrapper.setProps({ remaining: 59 })
  expect(wrapper.findAll('.battle-digit').map(digit => digit.text()).join('')).toBe('000059')
  expect(wrapper.findAll('.battle-digit')[0]!.element).toBe(first)
  expect(wrapper.findAll('.battle-digit')[5]!.element).not.toBe(last)
  await wrapper.get('.battle-enter').trigger('click')
  expect(wrapper.emitted('enter')).toHaveLength(1)
  await wrapper.setProps({ remaining: 0 })
  expect(wrapper.get('.battle-enter').attributes('disabled')).toBeDefined()
})

it('offers a separate loss result with an animated SVG and a return action', async () => {
  const wrapper = mount(AirdropBattleDialog, { props: { mode: 'empty' } })
  expect(wrapper.text()).toContain('未找到任何物资')
  expect(wrapper.find('[role="timer"]').exists()).toBe(false)
  expect(wrapper.find('.battle-search-sweep').exists()).toBe(true)
  await wrapper.get('button').trigger('click')
  expect(wrapper.emitted('close')).toHaveLength(1)
})

it.each([
  ['10 积分', '消耗 10 积分'],
  ['通行证 ×2（自动扣除）', '消耗 通行证 ×2（自动扣除）'],
  ['免费', '免费入场']
])('shows %s on the entry button even while loading', async (entryCost, label) => {
  const wrapper = mount(AirdropBattleDialog, { props: { mode: 'invite', remaining: 60, entryCost, entryReady: false } })
  expect(wrapper.get('.battle-enter').text()).toContain(label)
  await wrapper.setProps({ entryReady: true })
  expect(wrapper.get('.battle-enter').text()).toContain(label)
})

it.each(['empty', 'found'] as const)('hides fee text when continuing a %s result when the next search is free', mode => {
  const wrapper = mount(AirdropBattleDialog, { props: { mode, canRetry: true, entryCost: '10 积分' } })
  expect(wrapper.findAll('button').find(button => button.text().startsWith('继续搜寻'))?.text()).toBe('继续搜寻')
})


it.each(['empty', 'found'] as const)('shows the next search points on a %s result button', mode => {
  const wrapper = mount(AirdropBattleDialog, { props: { mode, canRetry: true, retryCost: { kind: 'points', quantity: 10 } } })
  expect(wrapper.findAll('button').find(button => button.text().startsWith('继续搜寻'))?.text()).toContain('消耗 10 积分')
})
