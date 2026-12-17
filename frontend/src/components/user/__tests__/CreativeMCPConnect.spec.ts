import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, describe, expect, it, vi } from 'vitest'
import zh from '@/i18n/locales/zh/mcp'
import en from '@/i18n/locales/en/mcp'
import { previewSettings } from '@/views/user/mcpPreview'
import CreativeMCPConnect from '../CreativeMCPConnect.vue'

const copyToClipboard = vi.hoisted(() => vi.fn())
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard }) }))

describe('Creative MCP installation', () => {
  afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals() })
  it.each(['zh', 'en'] as const)('copies the displayed %s group queries with the correct service', async locale => {
    const i18n = createI18n({ legacy: false, locale, messages: { zh: { mcp: zh }, en: { mcp: en } } })
    const wrapper = mount(CreativeMCPConnect, {
      props: { endpoint: 'https://creative.example.org/api/v1/mcp/media', preview: false },
      global: { plugins: [i18n] }
    })
    const copyQuery = async (key: string, pattern: RegExp) => {
      const text = wrapper.get('[data-testid="example-' + key + '"]').text()
      expect(text).toMatch(pattern)
      expect(text).not.toContain('tokenfree_mcp')
      await wrapper.get('[data-testid="copy-' + key + '"]').trigger('click')
      expect(copyToClipboard).toHaveBeenLastCalledWith(text)
    }
    expect(wrapper.find('[data-testid="example-models"]').exists()).toBe(false)
    await copyQuery('allModels', /TokenFree (创作|Creative) MCP.*(模型白名单|model allowlists)/)
    await copyQuery('modelsById', /TokenFree (管理|Management) MCP.*(第一个分组|first group)/)
    const settings = previewSettings()
    settings.preferences.custom = false
    settings.defaults.image?.candidates.reverse()
    await wrapper.setProps({ settings })
    await copyQuery('models', /TokenFree (创作|Creative) MCP.*Gemini 创意组/)
    await copyQuery('modelsById', /TokenFree (管理|Management) MCP.*ID.*3/)
    wrapper.unmount()
  })
  it.each(['zh', 'en'] as const)('uses the same %s prompt for preview, launch and copy', async locale => {
    vi.useFakeTimers()
    vi.stubGlobal('matchMedia', () => ({ matches: false }))
    const endpoint = 'https://creative.example.org:8443/api/v1/mcp/media'
    const command = 'codex mcp add tokenfree_mcp --url ' + endpoint
    const i18n = createI18n({ legacy: false, locale, messages: { zh: { mcp: zh }, en: { mcp: en } } })
    const wrapper = mount(CreativeMCPConnect, {
      props: { endpoint, preview: false },
      global: { plugins: [i18n] }
    })
    const header = wrapper.get('header').element
    const scroll = vi.fn()
    wrapper.get('details').element.scrollIntoView = scroll
    const example = wrapper.get('[data-testid="usage-example"]').text()
    expect(example).toMatch(/TokenFree (创作|Creative) MCP/)
    expect(example).not.toContain('tokenfree_mcp')
    await wrapper.get('[data-testid="copy-example"]').trigger('click')
    expect(copyToClipboard).toHaveBeenLastCalledWith(example)
    expect(wrapper.find('[data-testid="copy-command"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="copy-media"]').exists()).toBe(false)
    const link = wrapper.get('[data-testid="install-codex"]')
    const url = new URL(link.attributes('href'))
    const prompt = wrapper.get('[data-testid="codex-prompt"]').text()
    expect(url.protocol).toBe('codex:')
    expect(url.host).toBe('new')
    expect(Array.from(url.searchParams.entries())).toEqual([['prompt', prompt]])
    expect(prompt.split('\n')).toContain(command)
    expect(prompt).toContain('codex mcp login tokenfree_mcp')
    expect(wrapper.get('details').element.open).toBe(false)
    link.element.addEventListener('click', event => event.preventDefault(), { once: true })
    await link.trigger('click')
    window.dispatchEvent(new Event('pagehide'))
    await vi.advanceTimersByTimeAsync(1800)
    expect(scroll).not.toHaveBeenCalled()
    link.element.addEventListener('click', event => event.preventDefault(), { once: true })
    await link.trigger('click')
    await vi.advanceTimersByTimeAsync(1800)
    expect(scroll).toHaveBeenCalledWith({ block: 'start', behavior: 'smooth' })
    expect(wrapper.get('details').element.open).toBe(true)
    await wrapper.get('[data-testid="copy-prompt"]').trigger('click')
    expect(copyToClipboard).toHaveBeenLastCalledWith(prompt)
    await wrapper.get('[data-testid="method-cli"]').setValue()
    expect(wrapper.find('[data-testid="install-codex"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="codex-command"]').text()).toBe(command)
    expect(wrapper.get('ol').text()).toContain('codex mcp login tokenfree_mcp')
    await wrapper.get('[data-testid="copy-command"]').trigger('click')
    expect(copyToClipboard).toHaveBeenLastCalledWith(command)
    await wrapper.get('[data-testid="method-manual"]').setValue()
    expect(wrapper.get('header').element).toBe(header)
    expect(wrapper.get('[data-testid="usage-example"]').text()).toBe(example)
    expect(wrapper.find('[data-testid="copy-command"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="creative-endpoint"]').text()).toBe(endpoint)
    expect(wrapper.get('ol').text()).toContain('Streamable HTTP')
    await wrapper.get('[data-testid="copy-media"]').trigger('click')
    expect(copyToClipboard).toHaveBeenLastCalledWith(endpoint)
    wrapper.unmount()
  })
})
