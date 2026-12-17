import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import MediaUpstreamLinks from '../MediaUpstreamLinks.vue'

const agent = vi.hoisted(() => vi.fn())
vi.mock('@/api/admin/mediaService', () => ({ mediaServiceAPI: { agent } }))
vi.mock('vue-i18n', async (importOriginal) => ({ ...(await importOriginal<typeof import('vue-i18n')>()), useI18n: () => ({ t: (key: string) => key }) }))

const domains = [
  { domain: 'example.com', count: 21, whitelisted: false },
  { domain: 'example.net', count: 1, whitelisted: true },
]
const url = 'https://cdn.example.com/image.png?signature=original%2Fvalue&expires=24'
const link = { url, task_id: 'mtask_1', file_id: 'f0000', recorded_at: '2026-12-08T00:00:00Z' }

describe('Media upstream domains', () => {
  beforeEach(() => {
    agent.mockReset()
    agent.mockImplementation((_method, path) => {
      if (path === '/upstream-links/whitelist') return Promise.resolve({ domains: [] })
      const query = new URLSearchParams(path.split('?')[1])
      return Promise.resolve({ domains, links: query.get('domain') ? [link] : [], total: 22, domain: query.get('domain') || '', page: 1, page_size: 10 })
    })
  })

  it('loads domains first, fetches ten links on selection, and retains signed URLs', async () => {
    const wrapper = mount(MediaUpstreamLinks)
    await flushPromises()
    expect(wrapper.findAll('[data-testid=upstream-domain-row]')).toHaveLength(2)
    expect(agent).toHaveBeenLastCalledWith('GET', '/upstream-links?page_size=10&domain=')
    expect(wrapper.findAll('[data-testid=upstream-link-row]')).toHaveLength(0)
    expect(wrapper.text()).toContain('mediaService.upstreamLinks.selectDomain')
    await wrapper.findAll('[data-testid=upstream-domain-row]')[0].get('button').trigger('click')
    await flushPromises()
    expect(agent).toHaveBeenLastCalledWith('GET', '/upstream-links?page_size=10&domain=example.com')
    expect(wrapper.get('[data-testid=upstream-link-row] a').attributes('href')).toBe(url)
    await wrapper.findAll('[data-testid=upstream-domain-row]')[1].get('button').trigger('click')
    await flushPromises()
    expect(agent).toHaveBeenLastCalledWith('GET', '/upstream-links?page_size=10&domain=example.net')
    await wrapper.get('.space-y-2 > button').trigger('click')
    await flushPromises()
    expect(agent).toHaveBeenLastCalledWith('GET', '/upstream-links?page_size=10&domain=')
    expect(wrapper.findAll('[data-testid=upstream-link-row]')).toHaveLength(0)
    await wrapper.get('[data-testid="allow-example.com"]').trigger('click')
    await flushPromises()
    expect(agent).toHaveBeenCalledWith('PUT', '/upstream-links/whitelist', { domain: 'example.com', allowed: true })
    await wrapper.get('[data-testid="allow-example.net"]').trigger('click')
    await flushPromises()
    expect(agent).toHaveBeenCalledWith('PUT', '/upstream-links/whitelist', { domain: 'example.net', allowed: false })
    wrapper.unmount()
  })

  it.each(['indexing', 'incomplete'])('shows %s instead of an empty catalog until refresh', async (status) => {
    agent.mockResolvedValueOnce({ domains: [], links: [], [status]: true })
    const wrapper = mount(MediaUpstreamLinks)
    await flushPromises()
    expect(wrapper.get('[role=status]').text()).toBe('mediaService.upstreamLinks.' + status)
    expect(wrapper.text()).not.toContain('mediaService.upstreamLinks.noDomains')
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(wrapper.find('[role=status]').exists()).toBe(false)
    expect(wrapper.findAll('[data-testid=upstream-domain-row]')).toHaveLength(2)
    wrapper.unmount()
  })

  it('allows adding a hostname even without historical links', async () => {
    const wrapper = mount(MediaUpstreamLinks)
    await flushPromises()
    await wrapper.get('#upstream-domain').setValue('images.new.example')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(agent).toHaveBeenCalledWith('PUT', '/upstream-links/whitelist', { domain: 'images.new.example', allowed: true })
    expect((wrapper.get('#upstream-domain').element as HTMLInputElement).value).toBe('')
    wrapper.unmount()
  })

  it('shows a backend availability error and never fabricates links', async () => {
    agent.mockRejectedValueOnce(new Error('404'))
    const wrapper = mount(MediaUpstreamLinks)
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('mediaService.upstreamLinks.unavailable')
    expect(wrapper.findAll('[data-testid=upstream-link-row]')).toHaveLength(0)
    expect(wrapper.get('form button').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })
})
