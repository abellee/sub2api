import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import QqGroupBinding from '../QqGroupBinding.vue'

const { copy } = vi.hoisted(() => ({ copy: vi.fn() }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: copy }) }))

const wrappers: ReturnType<typeof mount>[] = []
function render(props = {}) {
  const wrapper = mount(QqGroupBinding, {
    props,
    attachTo: document.body,
    global: { stubs: { Teleport: true } },
  })
  wrappers.push(wrapper)
  return wrapper
}
beforeEach(() => vi.clearAllMocks())
afterEach(() => {
  wrappers.forEach(wrapper => wrapper.unmount())
  wrappers.length = 0
  document.body.innerHTML = ''
})

describe('QqGroupBinding', () => {
  it('opens the unavailable state without inventing a code or allowing actions', async () => {
    const wrapper = render()
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    expect(wrapper.get('.qq-member-button img').attributes('src')).toContain('qq-member-inactive.svg')
    await wrapper.get('.qq-member-button').trigger('click')
    expect(wrapper.emitted('opened')).toHaveLength(1)
    expect(wrapper.get('[role="status"]').text()).toBe('common.qqGroupBinding.unavailable')
    expect(wrapper.findAll('.qq-binding .btn').every(button => button.attributes('disabled') !== undefined)).toBe(true)
    expect(copy).not.toHaveBeenCalled()
  })

  it('copies the current code while never rendering it, and requests a reset', async () => {
    const wrapper = render({ bindingCode: 'test-binding-code' })
    await wrapper.get('.qq-member-button').trigger('click')
    expect(wrapper.get('.qq-binding-code strong').text()).toBe('•••• •••• ••••')
    expect(wrapper.html()).not.toContain('test-binding-code')
    await wrapper.get('.qq-binding-code-row button').trigger('click')
    expect(copy).toHaveBeenLastCalledWith('test-binding-code', 'common.qqGroupBinding.copied')
    await wrapper.get('.qq-binding-footer button').trigger('click')
    expect(wrapper.emitted('reset')).toHaveLength(1)
    await wrapper.setProps({ bindingCode: 'replacement-code', bound: true })
    await wrapper.get('.qq-binding-code-row button').trigger('click')
    expect(copy).toHaveBeenLastCalledWith('replacement-code', 'common.qqGroupBinding.copied')
    expect(wrapper.html()).not.toContain('replacement-code')
    expect(wrapper.get('.qq-member-button').classes()).toContain('is-bound')
    expect(wrapper.get('.qq-member-button img').attributes('src')).toContain('qq-member-active.svg')
    expect(wrapper.get('.qq-binding-status strong').text()).toBe('common.qqGroupBinding.bound')
  })

  it('disables copy and reset while loading, and closes with Escape', async () => {
    const wrapper = render({ bindingCode: 'test-binding-code', loading: true })
    await wrapper.get('.qq-member-button').trigger('click')
    expect(wrapper.get('.qq-binding-code-row').attributes('aria-busy')).toBe('true')
    await wrapper.get('.qq-binding-code-row button').trigger('click')
    await wrapper.get('.qq-binding-footer button').trigger('click')
    expect(copy).not.toHaveBeenCalled()
    expect(wrapper.emitted('reset')).toBeUndefined()
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await flushPromises()
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    expect(wrapper.get('.qq-member-button').attributes('aria-expanded')).toBe('false')
  })
})
