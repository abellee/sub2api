import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import DesktopSetupAuthorizeView from '../DesktopSetupAuthorizeView.vue'

const { post, query } = vi.hoisted(() => ({ post: vi.fn(), query: { request_id: '' } }))
vi.mock('vue-router', () => ({ useRoute: () => ({ query }) }))
vi.mock('@/api/client', () => ({ default: { post } }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { email: 'setup@example.test' } }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

beforeEach(() => { post.mockReset(); query.request_id = 'A'.repeat(43) })
describe('TokenFree Setup consent', () => {
  it('shows an actionable error and retries only the setup endpoint', async () => {
    post.mockRejectedValueOnce({ status: 503, message: 'Request failed with status code 503' })
      .mockResolvedValueOnce({ data: query })
    const view = mount(DesktopSetupAuthorizeView)
    await flushPromises()
    expect(view.text()).not.toMatch(/503|MCP/i)
    expect(view.text()).toContain('desktopSetup.back')
    await view.get('button').trigger('click')
    await flushPromises()
    expect(view.text()).toContain('AAAAAA')
    expect(post).toHaveBeenCalledWith('/user/desktop/setup/authorize', { request_id: query.request_id, approved: undefined })
    view.unmount()
  })
  it('rejects invalid links without sending requests', async () => {
    query.request_id = 'bad'
    const view = mount(DesktopSetupAuthorizeView)
    await flushPromises()
    expect(view.text()).toContain('desktopSetup.expired')
    expect(post).not.toHaveBeenCalled()
    view.unmount()
  })
  it('rejects redirects outside the desktop callback', async () => {
    post.mockResolvedValueOnce({ data: query }).mockResolvedValueOnce({ data: { redirect_url: 'https://example.test/callback?code=abc&state=xyz' } })
    const view = mount(DesktopSetupAuthorizeView)
    await flushPromises()
    await view.get('button').trigger('click')
    await flushPromises()
    expect(view.text()).toContain('desktopSetup.failed')
    expect(post).toHaveBeenLastCalledWith('/user/desktop/setup/authorize', { request_id: query.request_id, approved: true })
    view.unmount()
  })
})
