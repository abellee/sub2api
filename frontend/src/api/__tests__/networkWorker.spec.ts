import axios from 'axios'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { backgroundRequest, type NetworkMessage, type NetworkResult } from '../networkWorker'

class TestWorker {
  static current: TestWorker
  messages: NetworkMessage[] = []
  onmessage!: (event: { data: NetworkResult }) => void
  onerror!: () => void
  terminate = vi.fn()
  constructor() { TestWorker.current = this }
  postMessage(message: NetworkMessage) { this.messages.push(message) }
  respond(index: number, data: unknown, status = 200) {
    this.onmessage({ data: {
      id: this.messages[index].id, status, data, statusText: 'Test', headers: 'retry-after: 8'
    } })
  }
}

describe('network worker adapter', () => {
  afterEach(() => {
    TestWorker.current?.onerror()
    vi.unstubAllGlobals()
  })

  it('routes parallel JSON responses and preserves query formatting, headers and error context', async () => {
    vi.stubGlobal('Worker', TestWorker)
    const client = axios.create({ baseURL: '/api/v1', withCredentials: true, timeout: 5000 })
    const first = client.get('/groups', {
      ...backgroundRequest(), params: { id: [1, 2] }, paramsSerializer: { serialize: () => 'id=1&id=2' },
      headers: { 'X-Custom': 'hello' }
    })
    const second = client.post('/usage', { ids: [2] }, backgroundRequest())
    const worker = TestWorker.current
    expect(worker.messages[0]).toMatchObject({
      url: expect.stringMatching(/api\/v1\/groups\?id=1&id=2$/), withCredentials: true, timeout: 5000,
      headers: expect.objectContaining({ 'X-Custom': 'hello' })
    })
    expect(worker.messages[1]).toMatchObject({ method: 'post', body: '{"ids":[2]}' })
    worker.respond(1, { total: 4 })
    worker.respond(0, { code: 'expired' }, 401)
    await expect(second).resolves.toMatchObject({ data: { total: 4 } })
    await expect(first).rejects.toMatchObject({
      config: { url: '/groups' },
      response: { status: 401, data: { code: 'expired' }, headers: { 'retry-after': '8' } }
    })
  })

  it('cancels only the specified request and ignores late replies', async () => {
    vi.stubGlobal('Worker', TestWorker)
    const controller = new AbortController()
    const canceled = axios.get('/first', backgroundRequest(controller.signal))
    const active = axios.get('/second', backgroundRequest())
    const worker = TestWorker.current
    controller.abort()
    expect(worker.messages[2]).toEqual({ cancel: true, id: worker.messages[0].id })
    worker.respond(0, 'late')
    worker.respond(1, 'fresh')
    await expect(canceled).rejects.toMatchObject({ code: 'ERR_CANCELED' })
    await expect(active).resolves.toMatchObject({ data: 'fresh' })
  })

  it('releases all pending requests on worker failure without replaying writes', async () => {
    vi.stubGlobal('Worker', TestWorker)
    const pending = [axios.post('/one', {}, backgroundRequest()), axios.get('/two', backgroundRequest())]
    const worker = TestWorker.current
    worker.onerror()
    expect(worker.terminate).toHaveBeenCalledOnce()
    expect(worker.messages).toHaveLength(2)
    for (const request of pending) await expect(request).rejects.toMatchObject({ code: 'ERR_NETWORK' })
    const retry = axios.get('/three', backgroundRequest())
    expect(TestWorker.current).not.toBe(worker)
    TestWorker.current.respond(0, { ok: true })
    await expect(retry).resolves.toMatchObject({ data: { ok: true } })
  })
})
