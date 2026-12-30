import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import UserEditModal from '../UserEditModal.vue'

const { update, updateUserAttributeValues, showSuccess, showError } = vi.hoisted(() => ({
  update: vi.fn(),
  updateUserAttributeValues: vi.fn(),
  showSuccess: vi.fn(),
  showError: vi.fn()
}))

const auth = vi.hoisted(() => ({ isDeveloper: false }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    users: { update },
    userAttributes: { updateUserAttributeValues }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showSuccess, showError })
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({ copyToClipboard: vi.fn() })
}))

// useStepUp pulls in the API client, which needs the real i18n instance.
vi.mock('vue-i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({
    t: (key: string, params?: Record<string, unknown>) =>
      params ? `${key}:${JSON.stringify(params)}` : key
  })
}))

const mountModal = (concurrency: number) => mount(UserEditModal, {
  props: {
    show: true,
    user: { id: 7, email: 'user@example.test', username: 'user', notes: '', role: 'user', concurrency, rpm_limit: 0 } as never
  },
  global: {
    stubs: {
      BaseDialog: {
        props: ['show', 'title'],
        template: '<div v-if="show"><slot /><slot name="footer" /></div>'
      },
      Select: true,
      Icon: true,
      UserAttributeForm: true,
      TotpStepUpDialog: true
    }
  }
})

describe('UserEditModal concurrency', () => {
  it('allows admins to select developer and hides role changes for developers', async () => {
    const wrapper = mountModal(1)
    expect(wrapper.find('select-stub').exists()).toBe(true)
    expect((wrapper.vm as any).roleOptions.map((o: { value: string }) => o.value)).toContain('developer')
    wrapper.unmount()
    auth.isDeveloper = true
    try {
      const limited = mountModal(1)
      expect(limited.find('select-stub').exists()).toBe(false)
      expect(limited.find('[data-test="chat-group-user-id"]').exists()).toBe(false)
      await limited.get('form').trigger('submit')
      await flushPromises()
      expect(update.mock.calls[0][1]).not.toHaveProperty('chat_group_user_id')
      limited.unmount()
    } finally {
      auth.isDeveloper = false
    }
  })

  beforeEach(() => {
    update.mockReset()
    updateUserAttributeValues.mockReset()
    showSuccess.mockReset()
    showError.mockReset()
    update.mockResolvedValue({})
  })

  it('does not save a temporary adaptive limit when editing the user', async () => {
    const wrapper = mountModal(68)
    await wrapper.setProps({ user: { ...wrapper.props('user')!, adaptive_concurrency: { min: 50, max: 600 } } })
    expect(wrapper.get('[data-test="concurrency-input"]').attributes('disabled')).toBeDefined()
    expect(wrapper.text()).toContain('50–600')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(update).toHaveBeenCalledTimes(1)
    expect(update.mock.calls[0][1]).not.toHaveProperty('concurrency')
  })

  // Regression coverage for issue #5977: the gateway treats concurrency <= 0 as
  // unlimited (AcquireUserSlot) and both the batch limits endpoint and the bulk
  // edit modal accept 0, so this dialog must not be the only place that rejects
  // it — doing so blocked every other edit on such a user.
  it('saves an unlimited (0) concurrency instead of blocking the whole form', async () => {
    const wrapper = mountModal(0)

    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(showError).not.toHaveBeenCalled()
    expect(update).toHaveBeenCalledWith(7, expect.objectContaining({ concurrency: 0 }))
    expect(wrapper.emitted('success')).toBeTruthy()
  })

  it('preserves a long group identifier as text and allows clearing it', async () => {
    const wrapper = mountModal(1)
    await wrapper.get('[data-test="chat-group-user-id"]').setValue('001234567890123456789')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(update).toHaveBeenLastCalledWith(7, expect.objectContaining({ chat_group_user_id: '001234567890123456789' }))
    await wrapper.get('[data-test="chat-group-user-id"]').setValue('')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(update).toHaveBeenLastCalledWith(7, expect.objectContaining({ chat_group_user_id: '' }))
    wrapper.unmount()
  })

  it('still rejects a negative concurrency', async () => {
    const wrapper = mountModal(3)

    await wrapper.get('[data-test="concurrency-input"]').setValue('-1')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(showError).toHaveBeenCalledWith('admin.users.concurrencyNonNegative')
    expect(update).not.toHaveBeenCalled()
  })
})
