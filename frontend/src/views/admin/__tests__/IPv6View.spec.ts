import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { adminAPI } from '@/api/admin'
import IPv6View from '../IPv6View.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('@/api/admin', () => ({
  adminAPI: {
    settings: {
      getOAuthIPv6PoolSettings: vi.fn(async () => ({
        scope: 'oauth', model_brands: [], cidr: '', interface: '', interval_minutes: 60,
        initial_size: 100, min_free: 20, grow_by: 100, idle_minutes: 60, max_size: 5000
      })),
      updateOAuthIPv6PoolSettings: vi.fn(async (settings) => ({ ...settings }))
    }
  }
}))

describe('IPv6 egress settings', () => {
  it('loads and saves scope, network, shared interval and pool limits together', async () => {
    const wrapper = mount(IPv6View)
    await flushPromises()
    const scope = wrapper.get<HTMLSelectElement>('[name="ipv6-scope"]')
    expect(scope.element.value).toBe('oauth')
    expect(scope.findAll('option').map(option => option.element.value)).toEqual(['all', 'apikey', 'oauth'])
    expect(wrapper.get('[name="ipv6-all-brands"]').attributes('aria-pressed')).toBe('true')
    await wrapper.get('[name="ipv6-brand"][value="openai"]').setValue(true)
    await wrapper.get('[name="ipv6-brand"][value="anthropic"]').setValue(true)
    expect(wrapper.get('[name="ipv6-all-brands"]').attributes('aria-pressed')).toBe('false')
    await scope.setValue('apikey')
    await wrapper.get('[name="ipv6-cidr"]').setValue('2001:db8::/64')
    await wrapper.get('[name="ipv6-interface"]').setValue('eth0')
    await wrapper.get('[name="ipv6-interval"]').setValue('15')
    await wrapper.get('[name="ipv6-min_free"]').setValue('15')
    await wrapper.get('[name="ipv6-grow_by"]').setValue('50')
    await wrapper.get('[name="ipv6-idle_minutes"]').setValue('30')
    await wrapper.get('[name="ipv6-max_size"]').setValue('2000')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(adminAPI.settings.updateOAuthIPv6PoolSettings).toHaveBeenCalledWith({
      scope: 'apikey', model_brands: ['openai', 'anthropic'], cidr: '2001:db8::/64', interface: 'eth0', interval_minutes: 15,
      initial_size: 100, min_free: 15, grow_by: 50, idle_minutes: 30, max_size: 2000
    })
    expect(wrapper.get('[role="status"]').text()).toContain('admin.accounts.ipv6.saved')
  })

  it('restores selected brands and can switch back to all brands', async () => {
    const api = adminAPI.settings
    const settings = await api.getOAuthIPv6PoolSettings()
    vi.mocked(api.getOAuthIPv6PoolSettings).mockResolvedValueOnce({
      ...settings, cidr: '2001:db8::/64', model_brands: ['gemini', 'other']
    })
    const wrapper = mount(IPv6View)
    await flushPromises()
    expect(wrapper.get<HTMLInputElement>('[value="gemini"]').element.checked).toBe(true)
    expect(wrapper.get<HTMLInputElement>('[value="other"]').element.checked).toBe(true)
    await wrapper.get('[name="ipv6-all-brands"]').trigger('click')
    expect(wrapper.findAll('[name="ipv6-brand"]:checked')).toHaveLength(0)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.updateOAuthIPv6PoolSettings).toHaveBeenLastCalledWith(expect.objectContaining({ model_brands: [] }))
  })

  it('allows retrying a failed load without offering to overwrite settings', async () => {
    vi.mocked(adminAPI.settings.getOAuthIPv6PoolSettings).mockRejectedValueOnce(new Error('load failed'))
    const wrapper = mount(IPv6View)
    await flushPromises()
    expect(wrapper.find('form').exists()).toBe(false)
    expect(wrapper.get('button').text()).toBe('common.refresh')
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(wrapper.get<HTMLSelectElement>('[name="ipv6-scope"]').element.value).toBe('oauth')
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })

  it('warns before replacing conflicting legacy networks and keeps edits on failure', async () => {
    const api = adminAPI.settings
    const settings = await api.getOAuthIPv6PoolSettings()
    vi.mocked(api.getOAuthIPv6PoolSettings).mockResolvedValueOnce({ ...settings, legacy_multiple: true })
    vi.mocked(api.updateOAuthIPv6PoolSettings).mockRejectedValueOnce(new Error('invalid network'))
    const wrapper = mount(IPv6View)
    await flushPromises()
    expect(wrapper.text()).toContain('admin.accounts.ipv6.multiple')
    await wrapper.get('[name="ipv6-cidr"]').setValue('test')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.text()).toContain('invalid network')
    expect(wrapper.get<HTMLInputElement>('[name="ipv6-cidr"]').element.value).toBe('test')
  })
})
