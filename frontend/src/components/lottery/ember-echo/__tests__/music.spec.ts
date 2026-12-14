import { DOMWrapper, enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import EmberEchoLayout from '../EmberEchoLayout.vue'
import { createPreviewPool, type PreviewPool } from '../rewards'
import { sceneAudio } from '../audio'

enableAutoUnmount(afterEach)
const start = vi.fn(), stop = vi.fn()
vi.mock('../audio', () => ({ sceneAudio: vi.fn(() => ({ start, stop })) }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 2 } }) }))

function visit(runId = 'preview-01', pool?: PreviewPool) {
  const view = mount(EmberEchoLayout, {
    props: { runId, pool },
    global: { stubs: { EmberScene: true } }
  })
  const layer = new DOMWrapper(document.querySelector('.ember-layer')!)
  const dialog = layer.get('dialog').element as HTMLDialogElement
  return { view, layer, dialog }
}

describe('余烬回响音乐提示', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    sessionStorage.clear()
    HTMLDialogElement.prototype.showModal = function () { this.open = true }
    HTMLDialogElement.prototype.close = function () { this.open = false }
  })

  it('邀请和开箱共用本期余额，金额含千分位，耗尽显示零，正式场次不借用预览金额', async () => {
    const pool = createPreviewPool({ budget: 1200.5, ranges: [{ min: 1200.5, max: 1200.5, probability: 100 }] })
    const { view, layer } = visit('preview-01', pool)
    expect(layer.get('.pool-balance strong').text()).toBe('$1,200.50')
    pool.draw()
    await view.vm.$nextTick()
    expect(layer.get('.pool-balance strong').text()).toBe('$0.00')
    await view.setProps({ runId: '12' })
    expect(layer.find('.pool-balance').exists()).toBe(false)
    await view.setProps({ remainingAmount: 7.1 })
    expect(layer.get('.pool-balance strong').text()).toBe('$7.10')
  })

  it('首次静音，取消后进入场景或刷新不重复询问，仍可手动开关', async () => {
    const { view, layer, dialog } = visit()
    expect(dialog.open).toBe(true)
    await layer.get('dialog button').trigger('click')
    expect(layer.get('.enter-button').attributes('disabled')).toBeDefined()
    view.getComponent({ name: 'EmberScene' }).vm.$emit('ready')
    await view.vm.$nextTick()
    await layer.get('.enter-button').trigger('click')
    await vi.waitFor(() => expect(layer.find('.invite').exists()).toBe(false))
    expect(view.getComponent({ name: 'EmberScene' }).props('active')).toBe(true)
    expect(dialog.open).toBe(false)
    expect(sceneAudio).not.toHaveBeenCalled()
    await layer.get('.sound-toggle').trigger('click')
    expect(start).toHaveBeenCalledTimes(1)
    await layer.get('.sound-toggle').trigger('click')
    expect(stop).toHaveBeenCalledTimes(1)
    view.unmount()
    const again = visit()
    expect(again.dialog.open).toBe(false)
    again.view.unmount()
  })

  it('确认后延续播放，新场次停止旧音乐并重新询问', async () => {
    const { view, layer, dialog } = visit('12')
    expect(dialog.open).toBe(true)
    await layer.get('.confirm').trigger('click')
    await view.vm.$nextTick()
    expect(dialog.open).toBe(false)
    expect(layer.get('.sound-toggle').attributes('aria-pressed')).toBe('true')
    expect(start).toHaveBeenCalledTimes(1)
    expect(stop).not.toHaveBeenCalled()
    await view.setProps({ runId: '13' })
    expect(stop).toHaveBeenCalledTimes(1)
    expect(dialog.open).toBe(true)
    expect(layer.get('.sound-toggle').attributes('aria-pressed')).toBe('false')
    await layer.get('.confirm').trigger('click')
    view.unmount()
    expect(stop).toHaveBeenCalledTimes(2)
  })
})
