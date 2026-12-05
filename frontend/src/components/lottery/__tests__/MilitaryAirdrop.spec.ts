import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import MilitaryAirdrop from '../airdrop/MilitaryAirdrop.vue'
import { OPENING_SECONDS } from '../airdrop/landingPhysics'

const mock = vi.hoisted(() => ({ create: vi.fn() }))
vi.mock('../airdrop/militaryScene', () => ({ createMilitaryScene: mock.create }))
let pending: FrameRequestCallback | undefined
let time = 0
beforeEach(() => {
  pending = undefined; time = 0
  vi.spyOn(performance, 'now').mockImplementation(() => time)
  vi.stubGlobal('requestAnimationFrame', vi.fn((callback: FrameRequestCallback) => { pending = callback; return 1 }))
  vi.stubGlobal('cancelAnimationFrame', vi.fn(() => { pending = undefined }))
  vi.spyOn(window, 'matchMedia').mockReturnValue({ matches: false } as MediaQueryList)
})
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals() })
function tick(now: number) { time = now; const next = pending; pending = undefined; next?.(time) }
it('enters from outside the viewport, switches on contact, and disposes on removal', async () => {
  const scene = { canvas: document.createElement('canvas'), render: vi.fn(), setPhase: vi.fn(), setFlightProgress: vi.fn(), setDropHeight: vi.fn(), getEntryHeight: vi.fn(() => 8), resize: vi.fn(), dispose: vi.fn() }
  mock.create.mockReturnValue(scene)
  const wrapper = mount(MilitaryAirdrop); await flushPromises()
  tick(0); tick(1000)
  expect(scene.setDropHeight).toHaveBeenLastCalledWith(8)
  expect(scene.setPhase).toHaveBeenLastCalledWith('airborne', 1000)
  tick(6000)
  expect(scene.setDropHeight).toHaveBeenLastCalledWith(0)
  expect(scene.setPhase).toHaveBeenLastCalledWith('landing', 6000)
  expect(wrapper.emitted('ready')).toBeUndefined()
  tick(9200)
  expect(scene.setPhase).toHaveBeenLastCalledWith('landed', 9200)
  expect(wrapper.emitted('ready')).toHaveLength(1)
  expect(pending).toBeDefined()
  tick(15200)
  expect(scene.setPhase).toHaveBeenLastCalledWith('landed', 15200)
  expect(wrapper.emitted('ready')).toHaveLength(1)
  await wrapper.setProps({ result: 'empty' }); tick(15400)
  expect(scene.setPhase).toHaveBeenLastCalledWith('empty', 15400)
  expect(wrapper.emitted('opened')).toBeUndefined()
  tick(15200 + OPENING_SECONDS * 1000 - 1)
  expect(wrapper.emitted('opened')).toBeUndefined()
  tick(15200 + OPENING_SECONDS * 1000)
  expect(wrapper.emitted('opened')).toHaveLength(1)
  tick(21000)
  expect(wrapper.emitted('opened')).toHaveLength(1)
  wrapper.unmount(); expect(scene.dispose).toHaveBeenCalledOnce()
  expect(pending).toBeUndefined()
})
it('keeps claiming available if WebGL cannot be created', async () => {
  mock.create.mockImplementationOnce(() => { throw new Error('WebGL unavailable') })
  const wrapper = mount(MilitaryAirdrop); await flushPromises()
  expect(wrapper.find('.military-airdrop-fallback').exists()).toBe(true)
  expect(wrapper.emitted('ready')).toHaveLength(1)
  await wrapper.setProps({ result: 'won' })
  expect(wrapper.emitted('opened')).toHaveLength(1)
  wrapper.unmount()
})
it('disposes a scene that finishes loading after its view was closed', async () => {
  let finish: (value: unknown) => void = () => {}
  mock.create.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
  const wrapper = mount(MilitaryAirdrop); await flushPromises(); wrapper.unmount()
  const scene = { dispose: vi.fn() }; finish(scene); await flushPromises()
  expect(scene.dispose).toHaveBeenCalledOnce()
  expect(pending).toBeUndefined()
})
it('passes the uploaded image and ignores pointer input while waiting for the open button', async () => {
  const scene = { canvas: document.createElement('canvas'), render: vi.fn(), setPhase: vi.fn(), setFlightProgress: vi.fn(), setDropHeight: vi.fn(), getEntryHeight: vi.fn(() => 8), resize: vi.fn(), dispose: vi.fn(), pointer: vi.fn(() => true), revealCanopy: vi.fn() }
  mock.create.mockReturnValue(scene)
  const wrapper = mount(MilitaryAirdrop, { props: { lidImageUrl: '/assets/cover.png' } }); await flushPromises()
  const host = wrapper.get('.military-airdrop-canvas').element
  vi.spyOn(host, 'getBoundingClientRect').mockReturnValue({ left: 0, top: 0, width: 100, height: 100 } as DOMRect)
  expect(mock.create).toHaveBeenLastCalledWith(host, '/assets/cover.png', expect.any(Function))
  tick(0); tick(6000); tick(9200)
  const event = new MouseEvent('pointerdown', { clientX: 50, clientY: 50, bubbles: true, cancelable: true })
  document.dispatchEvent(event); expect(event.defaultPrevented).toBe(false)
  document.dispatchEvent(new MouseEvent('pointermove', { clientX: 80, clientY: 20, bubbles: true }))
  expect(scene.pointer).not.toHaveBeenCalled()
  expect(scene.setPhase).toHaveBeenLastCalledWith('landed', 9200)
  await wrapper.vm.$nextTick(); expect(wrapper.find('button').exists()).toBe(false)
  wrapper.unmount(); scene.pointer.mockClear()
  document.dispatchEvent(new MouseEvent('pointerdown', { clientX: 50, clientY: 50, bubbles: true }))
  expect(scene.pointer).not.toHaveBeenCalled()
})

it('builds and warms the scene while inactive, starts descent only after entry and pauses in the dock', async () => {
 const scene={canvas:document.createElement('canvas'),render:vi.fn(),setPhase:vi.fn(),setFlightProgress:vi.fn(),setDropHeight:vi.fn(),getEntryHeight:vi.fn(()=>8),resize:vi.fn(),dispose:vi.fn()}
 mock.create.mockReturnValue(scene)
 const wrapper=mount(MilitaryAirdrop,{props:{active:false}});await flushPromises()
 expect(scene.render).toHaveBeenCalledOnce()
 expect(wrapper.emitted('loaded')).toHaveLength(1)
 expect(wrapper.emitted('progress')?.at(-1)).toEqual([100])
 expect(wrapper.emitted('ready')).toBeUndefined()
 expect(pending).toBeUndefined()
 time=60000;await wrapper.setProps({active:true});tick(61000)
 expect(scene.setPhase).toHaveBeenLastCalledWith('airborne',61000)
 expect(scene.setDropHeight).toHaveBeenLastCalledWith(8)
 await wrapper.setProps({active:false});expect(pending).toBeUndefined()
 wrapper.unmount();expect(scene.dispose).toHaveBeenCalledOnce()
})
