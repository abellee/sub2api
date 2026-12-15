import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import EmberArrival from '../EmberArrival.vue'

enableAutoUnmount(afterEach)
beforeEach(() => { vi.useFakeTimers({ toFake: ['performance', 'setInterval', 'clearInterval'] }) })
afterEach(() => { vi.useRealTimers() })
const stamp = (seconds: number) => new Date(Date.UTC(2031, 4, 4, 12, 0, seconds)).toISOString()
const run = (id: number, start: number) => ({ id, starts_at: stamp(start), draws_at: stamp(start + 30) })
const mountBanner = () => mount(EmberArrival, {
  props: { runs: [run(3, 75), run(2, 5)], serverTime: stamp(0) }, global: { stubs: { teleport: true } }
})

it('按服务器时间展示最近一场，到点打开一次，再显示下一场', async () => {
  const view = mountBanner()
  expect(view.get('time').text()).toBe('00:00:05')
  await vi.advanceTimersByTimeAsync(5000)
  expect(view.emitted('open')).toEqual([[2]])
  await vi.advanceTimersByTimeAsync(1000)
  expect(view.get('time').text()).toBe('00:01:09')
  await view.setProps({ serverTime: stamp(8) })
  expect(view.emitted('open')).toHaveLength(1)
  expect(view.get('time').text()).toBe('00:01:07')
})

it('提前关闭邀请后恢复顶部倒计时，开场时仍会提醒一次', async () => {
  const view = mountBanner()
  await view.get('button').trigger('click')
  await view.setProps({ activeId: 2 })
  await vi.advanceTimersByTimeAsync(2000)
  await view.setProps({ activeId: undefined })
  expect(view.get('time').text()).toBe('00:00:03')
  await vi.advanceTimersByTimeAsync(4000)
  expect(view.emitted('open')).toEqual([[2], [2]])
})

it('提前查看并留在邀请内不会重复弹出', async () => {
  const view = mountBanner()
  await view.get('button').trigger('click')
  await view.setProps({ activeId: 2 })
  await vi.advanceTimersByTimeAsync(6000)
  await view.setProps({ activeId: undefined })
  expect(view.emitted('open')).toEqual([[2]])
  expect(view.get('time').text()).toBe('00:01:09')
})

it('跟随改期和取消，其他活动占用时不抢焦点，过期不弹', async () => {
  const view = mountBanner()
  await view.setProps({ runs: [run(2, 50)], stacked: true })
  expect(view.get('aside').classes()).toContain('stacked')
  expect(view.get('time').text()).toBe('00:00:50')
  await view.setProps({ runs: [] })
  expect(view.find('aside').exists()).toBe(false)
  await view.setProps({ runs: [run(3, 5)], blocked: true, serverTime: stamp(10) })
  await view.setProps({ blocked: false, serverTime: stamp(40) })
  expect(view.emitted('open')).toBeUndefined()
})
