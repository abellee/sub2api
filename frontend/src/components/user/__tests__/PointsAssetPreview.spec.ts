import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import PointsAssetPreview from '../PointsAssetPreview.vue'

const api = vi.hoisted(() => ({ fetchPointsAnimation: vi.fn(), loadAnimation: vi.fn(), destroy: vi.fn(), addEventListener: vi.fn() }))
vi.mock('@/api/pointsShop', () => ({ fetchPointsAnimation: api.fetchPointsAnimation, pointsAssetURL: (id: string) => `/assets/${id}` }))
vi.mock('lottie-web/build/player/lottie_light', () => ({ default: { loadAnimation: api.loadAnimation } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.clearAllMocks()
  vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: false })))
  api.loadAnimation.mockReturnValue({ destroy: api.destroy, addEventListener: api.addEventListener })
})
afterEach(() => vi.unstubAllGlobals())

it('starts Lottie only after loading and destroys it when the original cover is restored', async () => {
  let resolve!: (data: unknown) => void
  api.fetchPointsAnimation.mockReturnValueOnce(new Promise(r => { resolve = r }))
  const wrapper = mount(PointsAssetPreview, { props: { asset: 'general', animation: true, fallbackAsset: 'cover' } })
  expect(wrapper.find('img').exists()).toBe(false)
  const data = { v: '5.7', layers: [] }
  resolve(data); await flushPromises()
  expect(api.loadAnimation).toHaveBeenCalledWith(expect.objectContaining({ animationData: data, loop: true, autoplay: true }))
  await wrapper.setProps({ asset: 'cover', animation: false })
  expect(api.destroy).toHaveBeenCalledOnce()
  expect(wrapper.get('img').attributes('src')).toBe('/assets/cover')
})

it('aligns use artwork to the bottom of its destination', async () => {
  api.fetchPointsAnimation.mockResolvedValue({ layers: [] })
  mount(PointsAssetPreview, { props: { asset: 'use', animation: true, alignBottom: true } })
  await flushPromises()
  expect(api.loadAnimation).toHaveBeenCalledWith(expect.objectContaining({ rendererSettings: { preserveAspectRatio: 'xMidYMax meet' } }))
})

it('plays SVG artwork as an image and falls back to the state artwork on animation failure', async () => {
  api.fetchPointsAnimation.mockResolvedValueOnce('<svg />')
  const wrapper = mount(PointsAssetPreview, { props: { asset: 'svg-animation', animation: true, fallbackAsset: 'expired' } })
  await flushPromises()
  expect(wrapper.get('img').attributes('src')).toBe('/assets/svg-animation')
  expect(api.loadAnimation).not.toHaveBeenCalled()
  await wrapper.get('img').trigger('error')
  expect(wrapper.get('img').attributes('src')).toBe('/assets/expired')
  api.fetchPointsAnimation.mockRejectedValueOnce(new Error('offline'))
  await wrapper.setProps({ asset: 'broken' }); await flushPromises()
  expect(wrapper.get('img').attributes('src')).toBe('/assets/expired')
})

it('ignores a late animation response after hovering ends', async () => {
  let resolve!: (data: unknown) => void
  api.fetchPointsAnimation.mockReturnValueOnce(new Promise(r => { resolve = r }))
  const wrapper = mount(PointsAssetPreview, { props: { asset: 'general', animation: true } })
  await wrapper.setProps({ asset: 'cover', animation: false })
  resolve({ layers: [] }); await flushPromises()
  expect(api.loadAnimation).not.toHaveBeenCalled()
  expect(wrapper.get('img').attributes('src')).toBe('/assets/cover')
})


it('plays a use animation once and reports its completion', async () => {
  api.fetchPointsAnimation.mockResolvedValue({ layers: [] })
  const wrapper = mount(PointsAssetPreview, { props: { asset: 'use', animation: true, once: true } })
  await flushPromises()
  expect(api.loadAnimation).toHaveBeenCalledWith(expect.objectContaining({ loop: false }))
  const complete = api.addEventListener.mock.calls.find(([event]) => event === 'complete')![1]
  complete()
  expect(wrapper.emitted('complete')).toHaveLength(1)
})

it('finishes SVG use animations after a short display without changing looping previews', async () => {
  vi.useFakeTimers()
  try {
    api.fetchPointsAnimation.mockResolvedValue('<svg />')
    const wrapper = mount(PointsAssetPreview, { props: { asset: 'use', animation: true, once: true } })
    await flushPromises()
    await wrapper.get('img').trigger('load')
    await vi.advanceTimersByTimeAsync(1800)
    expect(wrapper.emitted('complete')).toHaveLength(1)
  } finally { vi.useRealTimers() }
})
