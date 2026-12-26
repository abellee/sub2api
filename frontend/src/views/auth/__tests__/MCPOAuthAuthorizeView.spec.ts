import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { nextTick, reactive } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import MCPOAuthAuthorizeView from '../MCPOAuthAuthorizeView.vue'
import type { MCPAuthorization, MCPConsent } from '@/api/mcp'

const { auth, previewAuthorization, authorize, exchangeComplete, routeState, assign } = vi.hoisted(() => ({
  auth: { isAdmin: false, user: { email: 'user@example.com' } },
  previewAuthorization: vi.fn(), authorize: vi.fn(), exchangeComplete: vi.fn(), assign: vi.fn(),
  routeState: { current: {} as { fullPath: string; query: Record<string, unknown> } }
}))
vi.mock('vue-router', () => ({ useRoute: () => routeState.current }))
vi.mock('@/api/mcp', () => ({ mcpAPI: { previewAuthorization, authorize, exchangeComplete } }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/components/auth/TotpStepUpDialog.vue', () => ({
  default: {
    props: ['controller'],
    template: '<div v-if="controller.visible.value" data-testid="step-up"><button data-testid="step-up-verify" @click="controller.onVerified()">Verify</button><button data-testid="step-up-cancel" @click="controller.onCancel()">Cancel</button></div>'
  }
}))
const request: MCPAuthorization = {
  response_type: 'code', client_id: 'client-1', redirect_uri: 'https://client.example.com/callback?workspace=team',
  scope: 'mcp', state: 'opaque+value&with=reserved?characters', code_challenge: 'a'.repeat(43),
  code_challenge_method: 'S256', resource: 'https://api.example.com/api/v1/mcp'
}
const consent: MCPConsent = {
  client_id: request.client_id, client_name: 'Desktop assistant', redirect_uri: request.redirect_uri,
  resource: request.resource, scope: 'mcp'
}
const redirectURL = `${request.redirect_uri}&code=opaque-code&state=encoded-state`
const originalLocation = window.location
const replace = vi.fn()
const mounted: ReturnType<typeof mount>[] = []
function render() {
  const wrapper = mount(MCPOAuthAuthorizeView, { global: { stubs: { Icon: true, RouterLink: true } } })
  mounted.push(wrapper)
  return wrapper
}
// The scope/permission pickers are common Select instances; their panels teleport to body.
// Closed panels linger in the DOM until their leave transition ends (two rAF frames in jsdom),
// so close any open panel first, wait it out, and expect exactly one portal afterwards.
async function openDropdown(wrapper: VueWrapper, id: string) {
  for (const trigger of wrapper.findAll('button[aria-haspopup="true"]')) {
    if (trigger.attributes('aria-expanded') === 'true') await trigger.trigger('click')
  }
  await nextTick()
  await new Promise(resolve => setTimeout(resolve, 50))
  await wrapper.get(`#${id}`).trigger('click')
  await nextTick()
  const portals = document.body.querySelectorAll<HTMLElement>('.select-dropdown-portal')
  expect(portals.length, `expected exactly one open dropdown portal for #${id}, got ${portals.length}`).toBe(1)
  return portals[0]
}

async function pickOption(wrapper: VueWrapper, id: string, label: string) {
  const dropdown = await openDropdown(wrapper, id)
  const option = [...dropdown.querySelectorAll('.select-option')].find((el) => el.textContent?.includes(label))
  expect(option, `option containing "${label}" not found`).toBeDefined()
  ;(option as HTMLElement).click()
  await nextTick()
}
beforeEach(() => {
  vi.clearAllMocks()
  auth.isAdmin = false
  routeState.current = reactive({ fullPath: '/oauth/mcp/authorize?request=1', query: { ...request } })
  previewAuthorization.mockResolvedValue({ ...consent })
  authorize.mockResolvedValue({ redirect_url: redirectURL })
  Object.defineProperty(window, 'location', { configurable: true, value: { ...originalLocation, assign, replace } })
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  mounted.splice(0).forEach(wrapper => wrapper.unmount())
  document.body.innerHTML = ''
  Object.defineProperty(window, 'location', { configurable: true, value: originalLocation })
})

describe('MCP OAuth consent', () => {
  const uri = 'http://127.0.0.1:8877/callback'
  const destination = uri + '?code=temporary&state=state'

  it('limits desktop monitoring to read-only administrator consent', async () => {
    auth.isAdmin = true
    const resource = 'https://api.example.com/api/v1/monitor'
    const scope = 'monitor:read'
    routeState.current.query = { ...request, resource, scope, redirect_uri: uri }
    previewAuthorization.mockResolvedValueOnce({ ...consent, resource, scope, redirect_uri: uri })
    authorize.mockResolvedValueOnce({ redirect_url: destination })
    const wrapper = render()
    await flushPromises()
    expect(wrapper.text()).toContain('mcp.monitorAccess')
    expect(wrapper.find('#mcp-consent-scope').exists()).toBe(false)
    expect(wrapper.find('#mcp-consent-permissions').exists()).toBe(false)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(authorize).toHaveBeenCalledWith(expect.objectContaining({ scope: 'admin', read_only: true }))
    expect(assign).toHaveBeenCalledWith(destination)
  })

  it('requests explicit consent for monitor configuration sync', async () => {
    auth.isAdmin = true
    const resource = 'https://api.example.com/api/v1/monitor/sync'
    const scope = 'monitor:sync'
    routeState.current.query = { ...request, resource, scope, redirect_uri: uri }
    previewAuthorization.mockResolvedValueOnce({ ...consent, resource, scope, redirect_uri: uri })
    authorize.mockResolvedValueOnce({ redirect_url: destination })
    const wrapper = render()
    await flushPromises()
    expect(wrapper.text()).toContain('mcp.syncAccess')
    expect(wrapper.find('#mcp-consent-scope').exists()).toBe(false)
    expect(wrapper.find('#mcp-consent-permissions').exists()).toBe(false)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(authorize).toHaveBeenCalledWith(expect.objectContaining({ scope: 'admin', read_only: false }))
    expect(assign).toHaveBeenCalledWith(destination)
  })

  async function connectLocal(client = 'Codex') {
    routeState.current.query = { ...request, redirect_uri: uri }
    previewAuthorization.mockResolvedValueOnce({ ...consent, client_name: client, redirect_uri: uri })
    vi.spyOn(window, 'open').mockReturnValue(null)
    authorize.mockResolvedValueOnce({ redirect_url: destination, receipt: 'receipt' })
    const wrapper = render()
    await flushPromises()
    vi.useFakeTimers()
    await wrapper.get('form').trigger('submit')
    await vi.advanceTimersByTimeAsync(0)
    expect(window.open).not.toHaveBeenCalled()
    return wrapper
  }

  it.each(['connected', 'timeout'] as const)('sends one silent callback and waits for redemption when %s', async outcome => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ type: 'opaque' }))
    exchangeComplete.mockResolvedValue(outcome === 'connected')
    const wrapper = await connectLocal()
    expect(fetch).toHaveBeenCalledWith(destination, expect.objectContaining({
      mode: 'no-cors', credentials: 'omit', cache: 'no-store', referrerPolicy: 'no-referrer'
    }))
    expect(wrapper.text()).toContain('mcp.exchange.waiting')
    expect(wrapper.find('[data-testid="open-codex"]').exists()).toBe(false)
    await vi.advanceTimersByTimeAsync(17000)
    expect(exchangeComplete).toHaveBeenCalledWith('receipt')
    expect(exchangeComplete).toHaveBeenCalledTimes(outcome === 'connected' ? 1 : 12)
    expect(fetch).toHaveBeenCalledTimes(1)
    expect(wrapper.text()).toContain(outcome === 'connected' ? 'mcp.exchange.complete' : 'mcp.exchange.unconfirmed')
    expect(wrapper.get('[data-testid="open-codex"]').attributes('href')).toBe('codex://')
    expect(wrapper.html()).not.toContain('temporary')
    expect(assign).not.toHaveBeenCalled()
    expect(replace).not.toHaveBeenCalled()
    expect(window.open).not.toHaveBeenCalled()
  })

  it('only navigates in this tab on explicit fallback after blocked local access', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('blocked')))
    exchangeComplete.mockResolvedValue(false)
    const wrapper = await connectLocal('rmcp/1.0')
    await vi.advanceTimersByTimeAsync(2100)
    expect(wrapper.html()).not.toContain('temporary')
    expect(replace).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="continue-codex"]').trigger('click')
    await vi.advanceTimersByTimeAsync(17000)
    expect(replace).toHaveBeenCalledWith(destination)
    expect(exchangeComplete).toHaveBeenCalledTimes(2)
    expect(fetch).toHaveBeenCalledTimes(1)
    expect(window.open).not.toHaveBeenCalled()
  })

  it('accepts a late receipt even when the browser hid the callback response', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('blocked')))
    exchangeComplete.mockResolvedValueOnce(false).mockResolvedValueOnce(false).mockResolvedValue(true)
    const wrapper = await connectLocal()
    await vi.advanceTimersByTimeAsync(3500)
    expect(wrapper.text()).toContain('mcp.exchange.complete')
    expect(wrapper.find('[data-testid="continue-codex"]').exists()).toBe(false)
    expect(fetch).toHaveBeenCalledTimes(1)
    expect(replace).not.toHaveBeenCalled()
  })

  it('cancels pending callback and receipt checks when the consent changes', async () => {
    const notify = vi.fn().mockReturnValue(new Promise(() => {}))
    vi.stubGlobal('fetch', notify)
    const wrapper = await connectLocal()
    routeState.current.query = { ...request }
    routeState.current.fullPath = '/oauth/mcp/authorize?request=2'
    await vi.advanceTimersByTimeAsync(17000)
    expect(notify.mock.calls[0][1].signal.aborted).toBe(true)
    expect(exchangeComplete).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="client-name"]').text()).toBe(consent.client_name)
  })

  it('keeps the normal redirect for other local clients', async () => {
    vi.stubGlobal('fetch', vi.fn())
    await connectLocal('Desktop assistant')
    expect(fetch).not.toHaveBeenCalled()
    expect(assign).toHaveBeenCalledWith(destination)
  })

  it('explains media billing and limits even an administrator to personal creation', async () => {
    auth.isAdmin = true
    const media = { ...request, resource: request.resource + '/media' }
    routeState.current.query = media
    previewAuthorization.mockResolvedValue({ ...consent, resource: media.resource })
    const wrapper = render()
    await flushPromises()
    expect(wrapper.text()).toContain('mcp.mediaConsent')
    expect(wrapper.find('#mcp-consent-scope').exists()).toBe(false)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(authorize).toHaveBeenCalledWith({ authorization: media, approved: true, scope: 'user', read_only: false })
  })
  it('previews the exact query, displays the client and full return address, and waits for explicit consent', async () => {
    const wrapper = render()
    await flushPromises()
    expect(previewAuthorization).toHaveBeenCalledWith(request)
    expect(wrapper.get('[data-testid="client-name"]').text()).toBe(consent.client_name)
    expect(wrapper.get('[data-testid="redirect-origin"]').text()).toBe('https://client.example.com')
    expect(wrapper.get('[data-testid="redirect-uri"]').text()).toBe(request.redirect_uri)
    expect(wrapper.text()).toContain('mcp.untrustedApplicationHint')
    expect(authorize).not.toHaveBeenCalled()
    expect(assign).not.toHaveBeenCalled()
    const scopeLabels = [...(await openDropdown(wrapper, 'mcp-consent-scope')).querySelectorAll('.select-option-label')].map((el) => el.textContent?.trim())
    expect(scopeLabels).toEqual(['mcp.userScope'])
    await wrapper.get('#mcp-consent-scope').trigger('click')
    await nextTick()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(authorize).toHaveBeenCalledWith({ authorization: request, approved: true, scope: 'user', read_only: true })
    expect(assign).toHaveBeenCalledWith(redirectURL)
  })

  it('renders the scope and permission pickers as themed custom dropdown panels', async () => {
    const wrapper = render()
    await flushPromises()
    const permissionsLabels = [...(await openDropdown(wrapper, 'mcp-consent-permissions')).querySelectorAll('.select-option-label')].map((el) => el.textContent?.trim())
    expect(permissionsLabels).toEqual(['mcp.readOnly', 'mcp.readWrite'])
    const scopeLabels = [...(await openDropdown(wrapper, 'mcp-consent-scope')).querySelectorAll('.select-option-label')].map((el) => el.textContent?.trim())
    expect(scopeLabels).toEqual(['mcp.userScope'])
  })

  it('allows an omitted OAuth scope without adding or changing request parameters', async () => {
    delete routeState.current.query.scope
    const wrapper = render()
    await flushPromises()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    const { scope: _scope, ...expected } = request
    expect(previewAuthorization).toHaveBeenCalledWith(expected)
    expect(authorize.mock.calls[0][0].authorization).toEqual(expected)
  })

  it('escapes untrusted application names', async () => {
    previewAuthorization.mockResolvedValue({ ...consent, client_name: '<img src=x onerror=alert(1)>' })
    const wrapper = render()
    await flushPromises()
    expect(wrapper.get('[data-testid="client-name"]').text()).toBe('<img src=x onerror=alert(1)>')
    expect(wrapper.find('[data-testid="client-name"] img').exists()).toBe(false)
  })

  it.each([
    { client_id: ['client-1', 'attacker'] },
    { state: null },
    { resource: undefined },
    { response_type: 'token' },
    { code_challenge_method: 'plain' },
    { code_challenge: 'short' },
    { scope: 'mcp admin' },
    { extra: 'unsupported' }
  ])('blocks malformed requests before preview: %j', async (override) => {
    Object.assign(routeState.current.query, override)
    const wrapper = render()
    await flushPromises()
    expect(previewAuthorization).not.toHaveBeenCalled()
    expect(wrapper.get('[role="alert"]').text()).toBe('mcp.invalidRequest')
    expect(wrapper.find('[data-testid="approve"]').exists()).toBe(false)
    expect(authorize).not.toHaveBeenCalled()
    expect(assign).not.toHaveBeenCalled()
  })

  it('does not offer approval or follow client redirect when preview is rejected', async () => {
    previewAuthorization.mockRejectedValue({ message: 'Unregistered redirect URI' })
    const wrapper = render()
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('Unregistered redirect URI')
    expect(wrapper.find('[data-testid="approve"]').exists()).toBe(false)
    expect(authorize).not.toHaveBeenCalled()
    expect(assign).not.toHaveBeenCalled()
  })

  it('rejects a preview whose client or redirect differs from the request', async () => {
    previewAuthorization.mockResolvedValue({ ...consent, redirect_uri: 'https://unexpected.example/callback' })
    const wrapper = render()
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('mcp.invalidRequest')
    expect(wrapper.find('form').exists()).toBe(false)
  })

  it('denies with the original authorization and follows only the server result', async () => {
    const deniedURL = `${request.redirect_uri}&error=access_denied&state=encoded-state`
    authorize.mockResolvedValue({ redirect_url: deniedURL })
    const wrapper = render()
    await flushPromises()
    await wrapper.get('[data-testid="deny"]').trigger('click')
    await flushPromises()
    expect(authorize).toHaveBeenCalledWith({ authorization: request, approved: false, scope: 'user', read_only: true })
    expect(assign).toHaveBeenCalledWith(deniedURL)
  })

  it('requires admin step-up before retrying approval and keeps selected permissions', async () => {
    auth.isAdmin = true
    authorize.mockRejectedValueOnce({ reason: 'STEP_UP_REQUIRED' }).mockResolvedValueOnce({ redirect_url: redirectURL })
    const wrapper = render()
    await flushPromises()
    expect(wrapper.get('#mcp-consent-scope').text()).toContain('mcp.userScope')
    await pickOption(wrapper, 'mcp-consent-scope', 'mcp.adminScope')
    await pickOption(wrapper, 'mcp-consent-permissions', 'mcp.readWrite')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(authorize).toHaveBeenCalledTimes(1)
    expect(assign).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="step-up-verify"]').trigger('click')
    await flushPromises()
    expect(authorize).toHaveBeenCalledTimes(2)
    expect(authorize.mock.calls[1][0]).toEqual({ authorization: request, approved: true, scope: 'admin', read_only: false })
    expect(assign).toHaveBeenCalledWith(redirectURL)
  })

  it('explains that administrator write access always needs two-factor verification', async () => {
    auth.isAdmin = true
    const wrapper = render()
    await flushPromises()
    expect(wrapper.find('[data-testid="admin-write-hint"]').exists()).toBe(false)
    await pickOption(wrapper, 'mcp-consent-permissions', 'mcp.readWrite')
    expect(wrapper.find('[data-testid="admin-write-hint"]').exists()).toBe(false)
    await pickOption(wrapper, 'mcp-consent-scope', 'mcp.adminScope')
    expect(wrapper.get('[data-testid="admin-write-hint"]').text()).toBe('mcp.adminWriteHint')
    await pickOption(wrapper, 'mcp-consent-permissions', 'mcp.readOnly')
    expect(wrapper.find('[data-testid="admin-write-hint"]').exists()).toBe(false)
  })

  it('cancels admin step-up without granting access', async () => {
    auth.isAdmin = true
    authorize.mockRejectedValue({ reason: 'STEP_UP_REQUIRED' })
    const wrapper = render()
    await flushPromises()
    await pickOption(wrapper, 'mcp-consent-scope', 'mcp.adminScope')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    await wrapper.get('[data-testid="step-up-cancel"]').trigger('click')
    await flushPromises()
    expect(authorize).toHaveBeenCalledTimes(1)
    expect(assign).not.toHaveBeenCalled()
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect((wrapper.get('[data-testid="approve"]').element as HTMLButtonElement).disabled).toBe(false)
  })

  it('reports submission failures without navigating', async () => {
    authorize.mockRejectedValue({ message: 'Permission denied' })
    const wrapper = render()
    await flushPromises()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('Permission denied')
    expect(assign).not.toHaveBeenCalled()
  })

  it.each(['https://attacker.example/callback', 'javascript:alert(1)', 'https://client.example.com/other'])('rejects unexpected server redirects: %s', async (destination) => {
    authorize.mockResolvedValue({ redirect_url: destination })
    const wrapper = render()
    await flushPromises()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('mcp.invalidRedirect')
    expect(assign).not.toHaveBeenCalled()
  })

  it('submits the query captured at preview even if its source object changes', async () => {
    const wrapper = render()
    await flushPromises()
    routeState.current.query.state = 'changed-after-preview'
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(authorize.mock.calls[0][0].authorization).toEqual(request)
  })

  it('clears old consent on route changes and ignores a late preview response', async () => {
    let resolveFirst!: (value: MCPConsent) => void
    previewAuthorization.mockReturnValueOnce(new Promise(resolve => { resolveFirst = resolve }))
    const wrapper = render()
    routeState.current.query = { ...request, client_id: 'client-2' }
    routeState.current.fullPath = '/oauth/mcp/authorize?request=2'
    previewAuthorization.mockResolvedValueOnce({ ...consent, client_id: 'client-2', client_name: 'Second client' })
    await flushPromises()
    expect(wrapper.get('[data-testid="client-name"]').text()).toBe('Second client')
    resolveFirst(consent)
    await flushPromises()
    expect(wrapper.get('[data-testid="client-name"]').text()).toBe('Second client')
  })
})
