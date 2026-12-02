import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import ErrorPassthroughRulesModal from '../ErrorPassthroughRulesModal.vue'

const mocks = vi.hoisted(() => ({ list: vi.fn(), toggleEnabled: vi.fn(), create: vi.fn(), update: vi.fn(), showError: vi.fn(), showSuccess: vi.fn() }))
vi.mock('@/api/admin', () => ({ adminAPI: { errorPassthrough: mocks } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: mocks.showError, showSuccess: mocks.showSuccess }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
afterEach(() => vi.restoreAllMocks())
beforeEach(() => vi.resetAllMocks())

function rule(enabled: boolean) {
  return { id: 7, name: 'Rule', enabled, priority: 1, error_codes: [429], keywords: [],
    regex_patterns: [] as string[],
    platforms: [], match_mode: 'any', passthrough_code: true, passthrough_body: true, skip_monitoring: false }
}

async function openRules(enabled = true) {
  mocks.list.mockResolvedValue([rule(enabled)])
  const wrapper = mount(ErrorPassthroughRulesModal, {
    props: { show: false },
    global: { stubs: {
      BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /></div>' },
      ConfirmDialog: true, Icon: true
    } }
  })
  await wrapper.setProps({ show: true })
  await flushPromises()
  return wrapper
}

describe('error passthrough enabled state', () => {
  it.each([true, false])('keeps the server state after two pending clicks (enabled=%s)', async (enabled) => {
    const finishes: Array<(value: unknown) => void> = []
    mocks.toggleEnabled.mockImplementation(() => new Promise(resolve => { finishes.push(resolve) }))
    const wrapper = await openRules(enabled)
    const toggle = wrapper.get('tbody button.relative')
    await toggle.trigger('click')
    await toggle.trigger('click')
    expect(mocks.toggleEnabled.mock.calls).toEqual([[7, !enabled], [7, !enabled]])
    for (const finish of finishes) {
      finish(rule(!enabled))
      await flushPromises()
      expect(toggle.classes().includes('bg-primary-600')).toBe(!enabled)
    }
  })

  it('allows sequential toggles in both directions', async () => {
    mocks.toggleEnabled.mockImplementation((_id: number, enabled: boolean) => Promise.resolve(rule(enabled)))
    const wrapper = await openRules()
    const toggle = wrapper.get('tbody button.relative')
    await toggle.trigger('click')
    await flushPromises()
    expect(toggle.classes()).not.toContain('bg-primary-600')
    await toggle.trigger('click')
    await flushPromises()
    expect(toggle.classes()).toContain('bg-primary-600')
    expect(mocks.toggleEnabled.mock.calls).toEqual([[7, false], [7, true]])
  })

  it('keeps the original state when saving fails', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    mocks.toggleEnabled.mockRejectedValue(new Error('offline'))
    const wrapper = await openRules()
    const toggle = wrapper.get('tbody button.relative')
    await toggle.trigger('click')
    await flushPromises()
    expect(toggle.classes()).toContain('bg-primary-600')
    expect(mocks.showError).toHaveBeenCalledWith('admin.errorPassthrough.failedToToggle')
  })
})

describe('error passthrough regex form', () => {
  it('loads and clears existing regex patterns when editing', async () => {
    const wrapper = await openRules()
    const existing = { ...rule(true), regex_patterns: ['(?i)example\\.com'] }
    mocks.list.mockResolvedValue([existing])
    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true })
    await flushPromises()
    await wrapper.get('button[title="common.edit"]').trigger('click')
    expect((wrapper.get('#error-regex-patterns').element as HTMLTextAreaElement).value).toBe('(?i)example\\.com')
    await wrapper.get('#error-regex-patterns').setValue('')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.update).toHaveBeenCalledWith(7, expect.objectContaining({ regex_patterns: [] }))
  })

  it('saves a regex-only rule and does not split regex commas', async () => {
    const wrapper = await openRules()
    const create = wrapper.findAll('button').find(b => b.text().includes('admin.errorPassthrough.createRule'))!
    await create.trigger('click')
    await wrapper.get('form input[type="text"]').setValue('Hide domains')
    await wrapper.get('#error-regex-patterns').setValue('(?i)\\b[a-z]{2,63}\\.com\\b')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.create).toHaveBeenCalledWith(expect.objectContaining({
      error_codes: [], keywords: [], regex_patterns: ['(?i)\\b[a-z]{2,63}\\.com\\b']
    }))
  })

  it('adds each regex example once', async () => {
    const wrapper = await openRules()
    await wrapper.findAll('button').find(b => b.text().includes('admin.errorPassthrough.createRule'))!.trigger('click')
    const domain = wrapper.findAll('button').find(b => b.text().includes('addDomainPattern'))!
    await domain.trigger('click')
    await domain.trigger('click')
    await wrapper.findAll('button').find(b => b.text().includes('addEmailPattern'))!.trigger('click')
    const patterns = (wrapper.get('#error-regex-patterns').element as HTMLTextAreaElement).value.split('\n')
    expect(patterns).toHaveLength(2)
    expect(patterns[0]).toContain('(?i)')
    expect(patterns[1]).toContain('@')
  })

  it('shows backend regex syntax errors', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    mocks.create.mockRejectedValue({ message: 'regex_patterns: expression 1 is invalid' })
    const wrapper = await openRules()
    await wrapper.findAll('button').find(b => b.text().includes('admin.errorPassthrough.createRule'))!.trigger('click')
    await wrapper.get('form input[type="text"]').setValue('Invalid regex')
    await wrapper.get('#error-regex-patterns').setValue('[')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.showError).toHaveBeenCalledWith('regex_patterns: expression 1 is invalid')
    expect(wrapper.find('#error-regex-patterns').exists()).toBe(true)
  })
})
