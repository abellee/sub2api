import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { apiClient } from '@/api/client'
import { pendingMail, postMail } from '@/api/mailCaptcha'
import MailCaptchaDialog from '../MailCaptchaDialog.vue'

vi.mock('@/api/client', () => ({ apiClient: { get: vi.fn(), post: vi.fn() } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

function mountDialog() {
  return mount(MailCaptchaDialog, {
    global: { stubs: { BaseDialog: { props: ['show'], template: '<div v-if="show"><button id="close" @click="$emit(\'close\')"/><slot /></div>' } } }
  })
}

describe('mail image verification', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    vi.mocked(apiClient.get).mockResolvedValue({ data: { id: 'first', image: 'data:image/png;base64,AA==' } })
  })

  it('waits for input, changes the image on failure and sends with the new code', async () => {
    const wrapper = mountDialog()
    const body = { email: 'test@example.invalid' }
    const result = postMail('/auth/forgot-password', body)
    await flushPromises()
    expect(wrapper.get('button[type="submit"]').attributes('disabled')).toBeDefined()
    expect(apiClient.post).not.toHaveBeenCalled()
    vi.mocked(apiClient.post).mockRejectedValueOnce({ reason: 'IMAGE_CAPTCHA_INVALID' }).mockResolvedValueOnce({ data: { message: 'ok' } })
    vi.mocked(apiClient.get).mockResolvedValueOnce({ data: { id: 'second', image: 'data:image/png;base64,AQ==' } })
    await wrapper.get('input').setValue('00000')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('auth.imageCaptchaInvalid')
    expect(wrapper.get('input').element.value).toBe('')
    expect(apiClient.get).toHaveBeenCalledTimes(2)
    await wrapper.get('input').setValue('ab234')
    await wrapper.get('form').trigger('submit')
    await expect(result).resolves.toEqual({ message: 'ok' })
    expect(apiClient.post).toHaveBeenLastCalledWith('/auth/forgot-password', body, { headers: { 'X-Image-Captcha': 'second.ab234' } })
    expect(pendingMail.value).toBeNull()
    wrapper.unmount()
  })

  it('does not send on load failure, refresh or cancellation', async () => {
    vi.mocked(apiClient.get).mockRejectedValueOnce(new Error('offline'))
    const wrapper = mountDialog()
    const result = postMail('/auth/send-verify-code', { email: 'test@example.invalid' })
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('auth.imageCaptchaLoadFailed')
    await wrapper.get('button[type="button"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('img').exists()).toBe(true)
    await wrapper.get('#close').trigger('click')
    await expect(result).resolves.toBeNull()
    expect(apiClient.post).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})
