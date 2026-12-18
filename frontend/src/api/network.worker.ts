import type { NetworkMessage, NetworkResult } from './networkWorker'

const requests = new Map<number, XMLHttpRequest>()

self.onmessage = ({ data }: MessageEvent<NetworkMessage>) => {
  const { id } = data
  if ('cancel' in data) {
    requests.get(id)?.abort()
    return
  }

  const xhr = new XMLHttpRequest()
  const reply = (result: NetworkResult) => self.postMessage(result)
  xhr.open(data.method, data.url)
  xhr.timeout = data.timeout ?? 0
  xhr.withCredentials = !!data.withCredentials
  for (const [name, value] of Object.entries(data.headers)) xhr.setRequestHeader(name, value)
  xhr.onload = () => {
    let body: unknown = xhr.responseText
    try {
      body = JSON.parse(xhr.responseText)
    } catch {
      // Preserve empty bodies and non-JSON error pages for the API interceptor.
    }
    reply({ id, status: xhr.status, statusText: xhr.statusText, headers: xhr.getAllResponseHeaders(), data: body })
  }
  xhr.onerror = () => reply({ id, code: 'ERR_NETWORK', error: 'Network Error' })
  xhr.ontimeout = () => reply({ id, code: 'ECONNABORTED', error: `timeout of ${xhr.timeout}ms exceeded` })
  xhr.onloadend = () => requests.delete(id)
  requests.set(id, xhr)
  xhr.send(data.body)
}
