import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import MediaUpstreamLinks from '../MediaUpstreamLinks.vue'
import Pagination from '@/components/common/Pagination.vue'

const agent = vi.hoisted(() => vi.fn())
vi.mock('@/api/admin/mediaService', () => ({ mediaServiceAPI: { agent } }))
vi.mock('vue-i18n', async (importOriginal) => ({ ...(await importOriginal<typeof import('vue-i18n')>()), useI18n: () => ({ t: (key: string) => key }) }))

const domains = [
  { domain: 'cdn.example.com', count: 21, whitelisted: false },
  { domain: 'other.example.com', count: 1, whitelisted: true },
]
const url = 'https://cdn.example.com/image.png?signature=original%2Fvalue&expires=24'
const link = { url, task_id: 'mtask_1', file_id: 'f0000', recorded_at: '2026-12-08T00:00:00Z' }

describe('Media upstream domains', () => {
  beforeEach(() => {
    agent.mockReset()
    agent.mockImplementation((_method, path) => {
      if (path === '/upstream-links/whitelist') return Promise.resolve({ domains: [] })
      const query = new URLSearchParams(path.split('?')[1])
      return Promise.resolve({ domains, links: [link], total: 22, domain: query.get('domain') || '', page: Number(query.get('page') || 1), page_size: 20 })
    })
  })

  it('groups by hostname, paginates on the server, and retains signed URLs', async () => {
    const wrapper = mount(MediaUpstreamLinks)
    await flushPromises()
    expect(wrapper.findAll('[data-testid=upstream-domain-row]')).toHaveLength(2)
    expect(wrapper.get('[data-testid=upstream-link-row] a').attributes('href')).toBe(url)
    await wrapper.findAll('[data-testid=upstream-domain-row]')[0].get('button').trigger('click')
    await flushPromises()
    expect(agent).toHaveBeenLastCalledWith('GET', expect.stringContaining('domain=cdn.example.com'))
    wrapper.findComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    expect(agent).toHaveBeenLastCalledWith('GET', expect.stringContaining('page=2'))
    await wrapper.get('[data-testid="allow-cdn.example.com"]').trigger('click')
    await flushPromises()
    expect(agent).toHaveBeenCalledWith('PUT', '/upstream-links/whitelist', { domain: 'cdn.example.com', allowed: true })
    await wrapper.get('[data-testid="allow-other.example.com"]').trigger('click')
    await flushPromises()
    expect(agent).toHaveBeenCalledWith('PUT', '/upstream-links/whitelist', { domain: 'other.example.com', allowed: false })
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
