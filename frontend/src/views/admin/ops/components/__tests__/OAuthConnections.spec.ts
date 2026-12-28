import { mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import OAuthConnections from '../OAuthConnections.vue'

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
