import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import ItemUseAnimation from '../ItemUseAnimation.vue'
import PointsAssetPreview from '../PointsAssetPreview.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../PointsAssetPreview.vue', () => ({ default: { props: { asset: String, animation: Boolean, once: Boolean }, emits: ['complete'], template: '<div />' } }))
enableAutoUnmount(afterEach)
beforeEach(() => vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: false }))))
afterEach(() => { delete (HTMLElement.prototype as Partial<HTMLElement>).animate; document.body.innerHTML = ''; vi.unstubAllGlobals(); vi.restoreAllMocks() })
it('flies to the live destination before mounting its one-shot effect and cleans up on completion', async () => {
  let land!: () => void
  const finished = new Promise<void>(resolve => { land = resolve })
  const cancel = vi.fn()
  const animate = vi.fn().mockImplementation(function (this: HTMLElement) { return { finished: this.classList.contains('item-use-flight') ? finished : Promise.resolve(), cancel } })
  vi.stubGlobal('Animation', Object)
  Object.defineProperty(HTMLElement.prototype, 'animate', { configurable: true, value: animate })
  const target = document.createElement('div')
  target.dataset.itemAnimationTarget = 'balance'
  vi.spyOn(target, 'getBoundingClientRect').mockReturnValue({ left: 100, top: 30, width: 80, height: 40, right: 180, bottom: 70 } as DOMRect)
  document.body.append(target)
  const wrapper = mount(ItemUseAnimation, { props: { cover: 'cover', asset: 'effect', target: 'balance', kind: 'grant_balance', origin: { x: 400, y: 300 } }, global: { stubs: { Teleport: true } } })
  await flushPromises()
  expect(wrapper.get('[data-testid="item-use-animation"]').attributes('data-phase')).toBe('flying')
  expect(wrapper.getComponent(PointsAssetPreview).props('asset')).toBe('cover')
  expect(animate.mock.calls[0]![0]).toEqual(expect.arrayContaining([expect.objectContaining({ transform: 'translate(140px, 50px) scale(.65)' })]))
  land(); await flushPromises()
  expect(wrapper.emitted('arrived')).toHaveLength(1)
  expect(wrapper.get('.item-use-result').classes()).toContain('item-use-anchored')
  expect(wrapper.get('.item-use-result').attributes('style')).toContain('top: 50px')
  expect(wrapper.text()).not.toContain('+$1')
  expect(wrapper.getComponent(PointsAssetPreview).props()).toMatchObject({ asset: 'effect', once: true, animation: true })
  wrapper.getComponent(PointsAssetPreview).vm.$emit('complete')
  expect(wrapper.emitted('complete')).toHaveLength(1)
  expect(cancel).toHaveBeenCalled()
  delete (HTMLElement.prototype as Partial<HTMLElement>).animate
})
it('uses the center without a visible anchor and skips flight for reduced motion', async () => {
  vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: true })))
  const wrapper = mount(ItemUseAnimation, { props: { cover: 'cover', asset: 'effect', target: 'points_sidebar', kind: 'grant_points' }, global: { stubs: { Teleport: true } } })
  await flushPromises()
  expect(wrapper.get('[data-testid="item-use-animation"]').attributes('data-phase')).toBe('playing')
  expect(wrapper.get('.item-use-result').attributes('style')).toContain(`left: ${innerWidth / 2}px`)
  expect(wrapper.get('.item-use-result').classes()).not.toContain('item-use-anchored')
})

it('plays directly in the bottom right without flight or highlighting page elements', async () => {
  const animate = vi.fn()
  Object.defineProperty(HTMLElement.prototype, 'animate', { configurable: true, value: animate })
  const wrapper = mount(ItemUseAnimation, { props: { cover: 'cover', asset: 'effect', target: 'bottom_right', kind: 'usage_credit', origin: { x: 100, y: 100 } }, global: { stubs: { Teleport: true } } })
  await flushPromises()
  expect(wrapper.find('.item-use-flight').exists()).toBe(false)
  expect(wrapper.get('.item-use-result').classes()).toContain('item-use-corner')
  expect(wrapper.get('.item-use-result').attributes('style')).toBeUndefined()
  expect(animate).not.toHaveBeenCalled()
  expect(wrapper.emitted('arrived')).toHaveLength(1)
  expect(wrapper.getComponent(PointsAssetPreview).props('asset')).toBe('effect')
})

it('renders no artwork and completes immediately for the none preview', async () => {
  const wrapper = mount(ItemUseAnimation, { props: { cover: 'cover', asset: 'effect', target: 'none', kind: 'usage_credit' }, global: { stubs: { Teleport: true } } })
  await flushPromises()
  expect(wrapper.find('[data-testid="item-use-animation"]').exists()).toBe(false)
  expect(wrapper.findComponent(PointsAssetPreview).exists()).toBe(false)
  expect(wrapper.emitted('arrived')).toHaveLength(1)
  expect(wrapper.emitted('complete')).toHaveLength(1)
})
