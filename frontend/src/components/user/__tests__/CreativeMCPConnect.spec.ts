import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it, vi } from 'vitest'
import zh from '@/i18n/locales/zh/mcp'
import en from '@/i18n/locales/en/mcp'
import CreativeMCPConnect from '../CreativeMCPConnect.vue'

const copyToClipboard = vi.hoisted(() => vi.fn())
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard }) }))

describe('Creative MCP installation', () => {
  it.each(['zh', 'en'] as const)('uses the same %s prompt for preview, launch and copy', async locale => {
    const endpoint = 'https://creative.example.org:8443/api/v1/mcp/media'
    const command = 'codex mcp add tokenfree_mcp --url ' + endpoint
    const i18n = createI18n({ legacy: false, locale, messages: { zh: { mcp: zh }, en: { mcp: en } } })
    const wrapper = mount(CreativeMCPConnect, {
      props: { endpoint, preview: false },
      global: { plugins: [i18n] }
    })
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
    expect(wrapper.get('details').element.open).toBe(true)
    await wrapper.get('[data-testid="copy-prompt"]').trigger('click')
    expect(copyToClipboard).toHaveBeenLastCalledWith(prompt)
    await wrapper.get('[data-testid="copy-command"]').trigger('click')
    expect(copyToClipboard).toHaveBeenLastCalledWith(command)
    await wrapper.get('[data-testid="copy-media"]').trigger('click')
    expect(copyToClipboard).toHaveBeenLastCalledWith(endpoint)
    wrapper.unmount()
  })
})
