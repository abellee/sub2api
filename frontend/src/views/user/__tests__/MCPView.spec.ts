import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import MCPView from '../MCPView.vue'
import type { MCPGrant } from '@/api/mcp'

const { getConnectionConfig, getCreativeHistory, listGrants, revokeGrant, copyToClipboard, showSuccess } = vi.hoisted(() => ({
  getConnectionConfig: vi.fn(), getCreativeHistory: vi.fn(), listGrants: vi.fn(), revokeGrant: vi.fn(), copyToClipboard: vi.fn(), showSuccess: vi.fn()
}))
const auth = vi.hoisted(() => ({ isAdmin: false }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/api/client', () => ({ apiClient: {} }))
vi.mock('@/api/mcp', async importOriginal => ({
  ...await importOriginal<typeof import('@/api/mcp')>(),
  mcpAPI: { getConnectionConfig, getCreativeHistory, listGrants, revokeGrant, getCreativePreferences: async () => ({ preferences: { custom: false, entries: [] }, options: [] }) }
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess }) }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard }) }))
vi.mock('@/utils/format', () => ({ formatDate: (value: string) => value }))
vi.mock('@/components/user/dashboard/studio/DashboardStudioLayout.vue', () => ({ default: { template: '<main class="studio-workspace"><slot /></main>' } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

const item: MCPGrant = {
  id: 'grant-1', client_id: 'client-1', client_name: 'Desktop assistant', scope: 'user', read_only: true,
  created_at: '2026-10-28T00:00:00Z', expires_at: '2099-11-27T00:00:00Z', last_used_at: null,
  revoked_at: null, invalidated: false
}
const mounted: ReturnType<typeof mount>[] = []
function render(preview = false) {
  const wrapper = mount(MCPView, {
    props: { preview },
    global: {
      stubs: {
        BaseDialog: {
          props: ['show', 'title'], emits: ['close'],
          template: '<section v-if="show" role="dialog" :aria-label="title"><slot /><slot name="footer" /></section>'
        },
        Icon: true
      }
    }
  })
  mounted.push(wrapper)
  return wrapper
}
beforeEach(() => {
  vi.clearAllMocks()
  auth.isAdmin = false
  getConnectionConfig.mockResolvedValue({ resource: 'https://mcp.example.com/api/v1/mcp' })
  listGrants.mockResolvedValue([])
  revokeGrant.mockResolvedValue(undefined)
})
afterEach(() => { mounted.splice(0).forEach(wrapper => wrapper.unmount()) })

describe('MCP OAuth connections', () => {
  it('limits history to the newest ten even with a legacy server', async () => {
    getCreativeHistory.mockResolvedValueOnce(Array.from({ length: 15 }, (_, i) => ({
      app: 'Codex', kind: 'image', model: 'model-' + i, status: 'completed', created_at: item.created_at
    })))
    const wrapper = render()
    await flushPromises()
    await wrapper.get('[data-testid="tab-history"]').trigger('click')
    await flushPromises()
    expect(wrapper.findAll('tbody tr')).toHaveLength(10)
    expect(wrapper.get('tbody').text()).toContain('model-9')
    expect(wrapper.get('tbody').text()).not.toContain('model-10')
  })
  it('edits aliases, preserves drafts across tabs and isolates preview from account APIs', async () => {
    const wrapper = render(true)
    await vi.dynamicImportSettled()
    await flushPromises()
    await wrapper.get('[data-testid="add-image"]').trigger('click')
    const alias = wrapper.get('#personal-mcp input[maxlength="40"]')
    await alias.setValue('日常画图')
    expect(wrapper.text()).toContain('mcp.duplicate')
    await alias.setValue('速写')
    await wrapper.get('#personal-mcp').trigger('submit')
    await wrapper.get('[data-testid="tab-history"]').trigger('click')
    await vi.dynamicImportSettled()
    await flushPromises()
    expect(wrapper.get('tbody').text()).toContain('$0.12')
    expect(wrapper.get('tbody tr td:nth-child(5)').text()).toBe('—')
    await wrapper.get('[data-testid="tab-preferences"]').trigger('click')
    expect(wrapper.text()).toContain('速写')
    await wrapper.get('[data-testid="save-preferences"]').trigger('click')
    expect(wrapper.text()).toContain('mcp.savedDemo')
    expect(getConnectionConfig).not.toHaveBeenCalled()
    expect(listGrants).not.toHaveBeenCalled()
  })
  it('does not show preview data when creative MCP is disabled', async () => {
    const wrapper = render()
    await flushPromises()
    expect(wrapper.classes()).toContain('studio-workspace')
    expect(wrapper.find('[data-testid="install-codex"]').exists()).toBe(false)
    await wrapper.get('[data-testid="tab-preferences"]').trigger('click')
    expect(wrapper.text()).toContain('mcp.creativeClosed')
    expect(wrapper.text()).not.toContain('日常画图')
  })
  it('ignores old manual upload links and keeps the requested tab', async () => {
    window.history.replaceState(null, '', '?upload=legacy&tab=history')
    const wrapper = render(true)
    window.history.replaceState(null, '', '/')
    await vi.dynamicImportSettled()
    await flushPromises()
    expect(wrapper.get('[data-testid="tab-history"]').attributes('aria-current')).toBe('page')
    expect(wrapper.find('input[type=file]').exists()).toBe(false)
  })
  it('does not offer to install the sample server in preview mode', async () => {
    const wrapper = render(true)
    await vi.dynamicImportSettled()
    await flushPromises()
    await wrapper.get('[data-testid="tab-connect"]').trigger('click')
    expect(wrapper.get('[data-testid="install-codex"]').attributes('href')).toBeUndefined()
    expect(wrapper.get('[data-testid="copy-prompt"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-testid="method-cli"]').setValue()
    expect(wrapper.get('[data-testid="copy-command"]').attributes('disabled')).toBeDefined()
  })
  it.each(['', 'https://mcp.example.com/api/v1/mcp/media'])('hides management setup for regular users with creative endpoint "%s"', async media => {
    getConnectionConfig.mockResolvedValue({ resource: 'https://mcp.example.com/api/v1/mcp', media_resource: media })
    listGrants.mockResolvedValue([item])
    const wrapper = render()
    await flushPromises()
    expect(wrapper.find('[data-testid="management-mcp"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="install-codex"]').exists()).toBe(Boolean(media))
    expect(wrapper.text().includes('mcp.creativeClosed')).toBe(!media)
    await wrapper.get('[data-testid="tab-grants"]').trigger('click')
    expect(wrapper.find('[data-grant-id="grant-1"] button').exists()).toBe(true)
  })
  it('copies a distinct creative resource and labels paid grants', async () => {
    auth.isAdmin = true
    const resource = 'https://mcp.example.com/api/v1/mcp'
    getConnectionConfig.mockResolvedValue({resource, media_resource: resource + '/media'})
    listGrants.mockResolvedValue([{...item, creative: true, read_only: false}])
    const wrapper = render()
    await flushPromises()
    expect(wrapper.text()).toContain('mcp.mediaAccess')
    expect(wrapper.get('[data-testid="management-mcp"]').attributes('open')).toBeUndefined()
    await wrapper.get('[data-testid="method-cli"]').setValue()
    expect(wrapper.get('[data-testid="codex-command"]').text()).toBe('codex mcp add tokenfree_mcp --url ' + resource + '/media')
    await wrapper.get('[data-testid="method-manual"]').setValue()
    await wrapper.get('[data-testid="copy-media"]').trigger('click')
    expect(copyToClipboard).toHaveBeenLastCalledWith(resource + '/media')
    await wrapper.get('[data-testid="copy-endpoint"]').trigger('click')
    expect(copyToClipboard).toHaveBeenLastCalledWith(resource)
  })
  it('shows all three connection methods when only the creative endpoint is enabled', async () => {
    const media = 'https://media.example.org/api/v1/mcp/media'
    getConnectionConfig.mockResolvedValue({ resource: '', media_resource: media })
    const wrapper = render()
    await flushPromises()
    expect(wrapper.find('[data-testid="management-mcp"]').exists()).toBe(false)
    expect(wrapper.findAll('input[name="creative-method"]')).toHaveLength(3)
    await wrapper.get('[data-testid="method-manual"]').setValue()
    await wrapper.get('[data-testid="tab-grants"]').trigger('click')
    await wrapper.get('[data-testid="tab-connect"]').trigger('click')
    expect(wrapper.get('[data-testid="creative-endpoint"]').text()).toBe(media)
    expect(getConnectionConfig).toHaveBeenCalledTimes(1)
  })
  it('shows OAuth instructions and only copies the server URL, without static credential creation', async () => {
    auth.isAdmin = true
    const wrapper = render()
    await flushPromises()
    expect(getConnectionConfig).toHaveBeenCalledTimes(1)
    expect(listGrants).toHaveBeenCalledTimes(1)
    expect((wrapper.get('#mcp-endpoint').element as HTMLInputElement).value).toBe('https://mcp.example.com/api/v1/mcp')
    expect(wrapper.get('[data-testid="management-mcp"]').attributes('open')).toBeDefined()
    expect(wrapper.text()).toContain('mcp.connectStep2')
    expect(wrapper.text()).toContain('mcp.empty')
    expect(wrapper.find('form').exists()).toBe(false)
    expect(wrapper.find('[data-testid="create-token"]').exists()).toBe(false)
    expect(wrapper.find('textarea').exists()).toBe(false)
    expect(wrapper.html()).not.toMatch(/Bearer|mcp-new-token|mcp-secret/)
    await wrapper.get('[data-testid="copy-endpoint"]').trigger('click')
    expect(copyToClipboard).toHaveBeenCalledWith('https://mcp.example.com/api/v1/mcp')
  })

  it('does not guess the resource when server configuration fails and keeps grants usable', async () => {
    auth.isAdmin = true
    getConnectionConfig.mockRejectedValueOnce({ message: 'MCP public URL is not configured correctly' })
    listGrants.mockResolvedValue([item])
    const wrapper = render()
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('MCP public URL is not configured correctly')
    expect(wrapper.find('[data-testid="install-codex"]').exists()).toBe(false)
    expect(wrapper.find('#mcp-endpoint').exists()).toBe(false)
    expect(wrapper.find('[data-testid="copy-endpoint"]').exists()).toBe(false)
    expect(wrapper.find('[data-grant-id="grant-1"] button').exists()).toBe(true)
    await wrapper.get('[data-testid="retry-connection"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect((wrapper.get('#mcp-endpoint').element as HTMLInputElement).value).toBe('https://mcp.example.com/api/v1/mcp')
    expect((wrapper.get('[data-testid="copy-endpoint"]').element as HTMLButtonElement).disabled).toBe(false)
    expect(listGrants).toHaveBeenCalledTimes(1)
  })

  it('hides URL copying while configuration is loading independently from grants', async () => {
    auth.isAdmin = true
    let resolveConfig!: (value: { resource: string }) => void
    getConnectionConfig.mockReturnValueOnce(new Promise<{ resource: string }>(resolve => { resolveConfig = resolve }))
    const wrapper = render()
    await flushPromises()
    expect(wrapper.text()).toContain('mcp.empty')
    expect(wrapper.find('[data-testid="copy-endpoint"]').exists()).toBe(false)
    resolveConfig({ resource: 'https://configured.example.com/api/v1/mcp' })
    await flushPromises()
    expect((wrapper.get('#mcp-endpoint').element as HTMLInputElement).value).toBe('https://configured.example.com/api/v1/mcp')
  })

  it('loads authorized applications and shows their permissions', async () => {
    listGrants.mockResolvedValue([item, { ...item, id: 'grant-2', scope: 'admin', read_only: false }])
    const wrapper = render()
    await flushPromises()
    expect(wrapper.get('[data-grant-id="grant-1"]').text()).toContain('Desktop assistant')
    expect(wrapper.get('[data-grant-id="grant-1"]').text()).toContain('mcp.readOnly')
    expect(wrapper.get('[data-grant-id="grant-2"]').text()).toContain('mcp.adminScope')
    expect(wrapper.get('[data-grant-id="grant-2"]').text()).toContain('mcp.readWrite')
  })

  it('keeps loading failures visible and can refresh', async () => {
    listGrants.mockRejectedValueOnce({ message: 'Service unavailable' }).mockResolvedValueOnce([item])
    const wrapper = render()
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('Service unavailable')
    await wrapper.get('[data-testid="refresh-grants"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(wrapper.find('[data-grant-id="grant-1"]').exists()).toBe(true)
  })

  it('labels read-only monitor grants and revokes only after confirmation', async () => {
    listGrants.mockResolvedValue([{ ...item, monitor: true, scope: 'admin', read_only: true }])
    const wrapper = render()
    await flushPromises()
    await wrapper.get('[data-grant-id="grant-1"] button').trigger('click')
    expect(wrapper.get('[data-grant-id="grant-1"]').text()).toContain('mcp.monitorTitle')
    expect(wrapper.get('[data-grant-id="grant-1"]').text()).toContain('mcp.readOnly')
    expect(revokeGrant).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="confirm-revoke"]').trigger('click')
    await flushPromises()
    expect(revokeGrant).toHaveBeenCalledWith(item.id)
    expect(wrapper.get('[data-grant-id="grant-1"]').text()).toContain('mcp.revoked')
    expect(wrapper.find('[data-grant-id="grant-1"] button').exists()).toBe(false)
    expect(showSuccess).toHaveBeenCalledWith('mcp.revokeSuccess')
  })

  it('keeps the revoke dialog and grant active when revocation fails', async () => {
    listGrants.mockResolvedValue([item])
    revokeGrant.mockRejectedValue({ message: 'Try again later' })
    const wrapper = render()
    await flushPromises()
    await wrapper.get('[data-grant-id="grant-1"] button').trigger('click')
    await wrapper.get('[data-testid="confirm-revoke"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('Try again later')
    expect(wrapper.get('[data-grant-id="grant-1"]').text()).toContain('mcp.active')
    expect(wrapper.find('[data-testid="confirm-revoke"]').exists()).toBe(true)
  })

  it('shows invalidated and expired grants as inactive while allowing revocation', async () => {
    listGrants.mockResolvedValue([
      { ...item, invalidated: true },
      { ...item, id: 'grant-2', expires_at: '2000-01-01T00:00:00Z' }
    ])
    const wrapper = render()
    await flushPromises()
    expect(wrapper.get('[data-grant-id="grant-1"]').text()).toContain('mcp.invalidated')
    expect(wrapper.get('[data-grant-id="grant-2"]').text()).toContain('mcp.expired')
    expect(wrapper.find('[data-grant-id="grant-1"] button').exists()).toBe(true)
  })
})
