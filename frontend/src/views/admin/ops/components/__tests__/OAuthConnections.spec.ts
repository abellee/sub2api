import { flushPromises, mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import OAuthConnections from '../OAuthConnections.vue'

const getOAuthRequests = vi.hoisted(() => vi.fn())
vi.mock('@/api/admin/ops', () => ({ opsAPI: { getOAuthRequests } }))

vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string, args?: { count: number }) => key + (args?.count ?? '') })
}))

it('shows live connections and failure information alongside the existing concurrency limit', () => {
  const wrapper = mount(OAuthConnections, {
    props: {
      rows: [{
        account_id: 2, account_name: 'Test', platform: 'openai', group_id: 1, group_name: 'Group',
        current_in_use: 2, max_capacity: 8, waiting_in_queue: 4, load_percentage: 25,
        oauth: {
          http: 1, websockets: 5, failures: 3, local_ip: '2001:db8::2',
          last_failure: 'limit', last_failure_at: '2026-01-01T12:00:00Z'
        }
      }]
    }
  })
  const text = wrapper.get('article').text()
  for (const value of ['#2 · Test', '2/8', 'queued4', 'HTTP 1', 'WS 5', '2001:db8::2', 'failures3', 'oauth.limit']) {
    expect(text).toContain(value)
  }
})

it('refreshes live requests only for the expanded account and freezes completed durations', async () => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  const row = {
    account_id: 2, account_name: 'Test', platform: 'openai', group_id: 1, group_name: 'Group',
    current_in_use: 1, max_capacity: 8, waiting_in_queue: 0, load_percentage: 12.5,
    oauth: { http: 1, websockets: 0, failures: 0 }
  }
  const wrapper = mount(OAuthConnections, { props: { rows: [row, { ...row, account_id: 3 }] } })
  try {
    const request = {
      sequence: 42, request_id: 'request-42', transport: 'HTTP', started_at: '2026-01-01T12:00:00Z'
    }
    getOAuthRequests.mockResolvedValueOnce({
      enabled: true, requests: [{ ...request, active: true, elapsed_ms: 345 }]
    }).mockResolvedValueOnce({
      enabled: true, requests: [{ ...request, active: false, first_response_ms: 0, elapsed_ms: 1299 }]
    }).mockResolvedValue({ enabled: true, requests: [] })
    expect(getOAuthRequests).not.toHaveBeenCalled()
    const buttons = wrapper.findAll('button')
    await buttons[0].trigger('click')
    await flushPromises()
    expect(getOAuthRequests.mock.calls[0][0]).toBe(2)
    const first = wrapper.get('li').text()
    for (const text of ['request-42', '345 ms', 'oauth.elapsed', '—']) expect(first).toContain(text)
    await vi.advanceTimersByTimeAsync(1000)
    const finished = wrapper.get('li').text()
    for (const text of ['0 ms', '1299 ms', 'oauth.duration']) expect(finished).toContain(text)
    await buttons[1].trigger('click')
    await flushPromises()
    expect(wrapper.text()).not.toContain('request-42')
    expect(getOAuthRequests.mock.calls[2][0]).toBe(3)
    await buttons[1].trigger('click')
    await vi.advanceTimersByTimeAsync(2000)
    expect(getOAuthRequests).toHaveBeenCalledTimes(3)
    expect(getOAuthRequests.mock.calls[2][1].aborted).toBe(true)
  } finally {
    wrapper.unmount()
    vi.useRealTimers()
  }
})
