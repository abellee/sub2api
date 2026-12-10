import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { getCacheClients, type MonitorCacheClients } from '@/api/channelMonitorV2'
import StudioCacheClientsDialog from '../StudioCacheClientsDialog.vue'

vi.mock('@/api/channelMonitorV2', () => ({ getCacheClients: vi.fn() }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isAdmin: false }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))

const props = { groupId: 2, groupName: 'Test group', platform: 'openai', range: '90m' as const, initialMode: 'sync' as const }
const response = {
  coverage: {},
  items: [
    { request_type: 'sync', client: 'codex_cli_rs/1.0 (Windows)', request_share: .75, input_token_share: .25, cache_rate: .6 },
    { request_type: 'stream', client: 'claude-cli/2.0', request_share: 1, input_token_share: 1, cache_rate: 0 },
  ],
} as MonitorCacheClients
let wrapper: VueWrapper | undefined
const create = () => (wrapper = mount(StudioCacheClientsDialog, {
  props,
  global: { stubs: { BaseDialog: { template: '<div><slot /></div>' } } },
}))
beforeEach(() => vi.mocked(getCacheClients).mockReset())
afterEach(() => wrapper?.unmount())

describe('cache client distribution', () => {
  it('sorts each mode by cache rate descending with missing rates last', async () => {
    const items = [
      { ...response.items[0], client: 'missing', cache_rate: undefined },
      { ...response.items[0], client: 'zero', cache_rate: 0 },
      { ...response.items[0], client: 'low', cache_rate: .2 },
      { ...response.items[0], client: 'high', cache_rate: .9 },
      { ...response.items[1], client: 'stream-low', cache_rate: .1 },
      { ...response.items[1], client: 'stream-high', cache_rate: .8 },
    ]
    vi.mocked(getCacheClients).mockResolvedValue({ ...response, items })
    const dialog = create()
    await flushPromises()
    const names = () => dialog.findAll('tbody tr').map(row => row.find('td').text())
    expect(names()).toEqual(['high', 'low', 'zero', 'missing'])
    await dialog.findAll('[aria-pressed]')[0].trigger('click')
    expect(names()).toEqual(['stream-high', 'stream-low'])
    expect(items.map(item => item.client)).toEqual(['missing', 'zero', 'low', 'high', 'stream-low', 'stream-high'])
  })

  it('loads only the selected group and switches modes without another request', async () => {
    vi.mocked(getCacheClients).mockResolvedValue(response)
    const dialog = create()
    expect(dialog.find('[aria-busy="true"]').exists()).toBe(true)
    await flushPromises()
    expect(getCacheClients).toHaveBeenCalledWith({ range: '90m', groupIds: [2], platforms: ['openai'], models: [] }, false, expect.any(AbortSignal))
    expect(dialog.find('tbody').text()).toContain('codex_cli_rs')
    expect(dialog.find('tbody').text()).not.toContain('/1.0 (Windows)')
    expect(dialog.find('tbody').text()).toContain('60.0%')
    expect(dialog.find('thead').text()).toContain('channelMonitorV2.metrics.cacheRate')
    expect(dialog.find('tbody').text()).not.toContain('75.0%')
    expect(dialog.find('tbody').text()).not.toContain('25.0%')
    const buttons = dialog.findAll('[aria-pressed]')
    await buttons[0].trigger('click')
    expect(dialog.find('tbody').text()).toContain('claude-cli')
    expect(dialog.find('tbody').text()).not.toContain('/2.0')
    expect(dialog.find('tbody').text()).not.toContain('codex_cli_rs')
    expect(dialog.find('tbody').text()).toContain('0.00%')
    expect(getCacheClients).toHaveBeenCalledTimes(1)
  })

  it('offers retry after failure and distinguishes no samples from loading', async () => {
    vi.mocked(getCacheClients).mockRejectedValueOnce(new Error('offline'))
    const dialog = create()
    await flushPromises()
    expect(dialog.find('[role="alert"]').exists()).toBe(true)
    vi.mocked(getCacheClients).mockResolvedValueOnce({ coverage: { coverage_complete: false }, items: [] } as unknown as MonitorCacheClients)
    await dialog.find('[role="alert"] button').trigger('click')
    await flushPromises()
    expect(dialog.text()).toContain('channelMonitorV2.cacheClients.empty')
    expect(dialog.text()).toContain('channelMonitorV2.cacheClients.partial')
    expect(dialog.find('table').exists()).toBe(false)
  })

  it('cancels stale group requests and aborts when closed', async () => {
    let finish!: (value: MonitorCacheClients) => void
    vi.mocked(getCacheClients).mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const dialog = create()
    const firstSignal = vi.mocked(getCacheClients).mock.calls[0][2]!
    vi.mocked(getCacheClients).mockResolvedValueOnce({ coverage: {}, items: [{ request_type: 'sync', client: '', request_share: 1, input_token_share: 1 }] } as unknown as MonitorCacheClients)
    await dialog.setProps({ groupId: 9 })
    await flushPromises()
    expect(firstSignal.aborted).toBe(true)
    finish(response)
    await flushPromises()
    expect(dialog.text()).toContain('unknown')
    expect(dialog.text()).not.toContain('codex_cli_rs')
    const signal = vi.mocked(getCacheClients).mock.calls[1][2]!
    dialog.unmount()
    wrapper = undefined
    expect(signal.aborted).toBe(true)
  })
})
