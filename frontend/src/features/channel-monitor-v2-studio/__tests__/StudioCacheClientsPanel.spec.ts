import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount, type VueWrapper } from '@vue/test-utils'
import { getCacheClients, type MonitorCacheClients } from '@/api/channelMonitorV2'
import StudioCacheClientsPanel from '../StudioCacheClientsPanel.vue'
import type { StudioGroupCard } from '../useStudioGroupCards'
vi.mock('@/api/channelMonitorV2', () => ({ getCacheClients: vi.fn() }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isAdmin: false }) }))
vi.mock('vue-i18n', async (original) => ({ ...await original<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key }) }))
const group = { groupId: 2, label: 'Selected group', platform: 'openai' } as StudioGroupCard
const response = { coverage: {}, items: [
  { client: 'codex_cli_rs/1.0 (Windows)', request_type: 'sync', request_share: .75, input_token_share: .25, cache_rate: .9 },
  { client: 'codex_cli_rs/1.0 (Windows)', request_type: 'stream', request_share: .5, input_token_share: .5, cache_rate: .2 },
  { client: 'unknown', request_type: 'stream', request_share: .5, input_token_share: .5, cache_rate: 0 },
] } as MonitorCacheClients
let wrapper: VueWrapper | undefined
beforeEach(() => { vi.useFakeTimers(); vi.mocked(getCacheClients).mockReset() })
afterEach(() => { wrapper?.unmount(); vi.useRealTimers() })
const create = (selected: StudioGroupCard | null = group) => (wrapper = mount(StudioCacheClientsPanel, { props: { group: selected, range: '90m' } }))
describe('hover client rates', () => {
  it('keeps clients beyond four available in the keyboard-scrollable chart', async () => {
    vi.mocked(getCacheClients).mockResolvedValue({ ...response, items: Array.from({ length: 6 }, (_, index) => ({ ...response.items[0], client: `Client ${index + 1}` })) })
    const panel = create()
    await vi.advanceTimersByTimeAsync(181)
    expect(panel.findAll('.client-rate-group')).toHaveLength(6)
    expect(panel.get('.client-rates-chart').attributes('tabindex')).toBe('0')
  })
  it('does not request unselected groups or transient hovers', async () => {
    const panel = create(null)
    expect(panel.find('section').exists()).toBe(false)
    await panel.setProps({ group })
    await vi.advanceTimersByTimeAsync(100)
    await panel.setProps({ group: null })
    await vi.advanceTimersByTimeAsync(200)
    expect(getCacheClients).not.toHaveBeenCalled()
  })
  it('joins sync and streaming cache rates by client and preserves zero versus missing', async () => {
    vi.mocked(getCacheClients).mockResolvedValue(response)
    const panel = create()
    await vi.advanceTimersByTimeAsync(181)
    const rows = panel.findAll('.client-rate-group')
    expect(rows).toHaveLength(2)
    expect(rows[0].text()).toContain('codex_cli_rs')
    expect(rows[0].text()).not.toContain('/1.0 (Windows)')
    expect(rows[0].findAll('strong').map(x => x.text())).toEqual(['20.0%', '90.0%'])
    expect(rows[1].findAll('strong').map(x => x.text())).toEqual(['0.00%', '—'])
    expect(rows[0].findAll('.client-rate-bar')[1].attributes('style')).toContain('height: 90%')
    expect(rows[0].findAll('.client-rate-bar')[0].classes()).toContain('tone-critical')
    expect(rows[1].findAll('.client-rate-bar')[1].classes()).toContain('tone-unknown')
    expect(rows[0].findAll('strong')[0].classes().join(' ')).toContain('red')
    await panel.setProps({ group: null })
    await panel.setProps({ group })
    await vi.advanceTimersByTimeAsync(181)
    expect(getCacheClients).toHaveBeenCalledTimes(1)
  })
  it('aborts stale requests when the hovered group changes', async () => {
    let finish!: (data: MonitorCacheClients) => void
    vi.mocked(getCacheClients).mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const panel = create()
    await vi.advanceTimersByTimeAsync(181)
    const first = vi.mocked(getCacheClients).mock.calls[0][2]!
    vi.mocked(getCacheClients).mockResolvedValueOnce({ coverage: {}, items: [] } as unknown as MonitorCacheClients)
    await panel.setProps({ group: { ...group, groupId: 9, label: 'Next group' } })
    await vi.advanceTimersByTimeAsync(181)
    finish(response)
    await vi.advanceTimersByTimeAsync(0)
    expect(first.aborted).toBe(true)
    expect(panel.text()).not.toContain('codex_cli_rs')
    expect(panel.text()).toContain('Next group')
  })
})
