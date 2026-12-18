import axios, { AxiosError, AxiosHeaders, CanceledError, type AxiosAdapter } from 'axios'

export type NetworkMessage =
  | { id: number, cancel: true }
  | { id: number, url: string, method: string, headers: Record<string, string>, body?: string, timeout?: number, withCredentials?: boolean }

export type NetworkResult =
  | { id: number, error: string, code: string }
  | { id: number, status: number, statusText: string, headers: string, data: unknown }

let worker: Worker | undefined
let sequence = 0
const pending = new Map<number, (result: NetworkResult) => void>()

function getWorker() {
  if (worker) return worker
  if (typeof Worker === 'undefined') return
  try {
    worker = new Worker(new URL('./network.worker.ts', import.meta.url), { type: 'module' })
  } catch {
    return
  }
  worker.onmessage = ({ data }: MessageEvent<NetworkResult>) => pending.get(data.id)?.(data)
  worker.onerror = worker.onmessageerror = () => {
    worker?.terminate()
    worker = undefined
    for (const [id, finish] of pending) {
      finish({ id, code: 'ERR_NETWORK', error: 'Network worker stopped' })
    }
  }
  return worker
}

// Opt in per JSON request. Axios still handles auth, URL serialization and response interceptors.
export const networkWorkerAdapter: AxiosAdapter = (config) => {
  const { method, data, signal, responseType, timeout, withCredentials } = config
  const supported = (!responseType || responseType === 'json') && (data == null || typeof data === 'string')
    && !config.cancelToken && !config.onUploadProgress && !config.onDownloadProgress && !config.auth
  const transport = supported && getWorker()
  if (!transport) return axios.getAdapter(axios.defaults.adapter)(config)

  const id = ++sequence
  const request: NetworkMessage = {
    id, method: method || 'get', timeout, withCredentials, body: data,
    url: new URL(axios.getUri(config), document.baseURI).href,
    headers: config.headers.toJSON(true) as Record<string, string>,
  }
  return new Promise((resolve, reject) => {
    function cleanup() {
      pending.delete(id)
      signal?.removeEventListener?.('abort', cancel)
    }
    const cancel = () => {
      cleanup()
      transport.postMessage({ id, cancel: true } satisfies NetworkMessage)
      reject(new CanceledError('canceled', config))
    }

    pending.set(id, result => {
      cleanup()
      if ('error' in result) {
        reject(new AxiosError(result.error, result.code, config))
        return
      }
      const { status, statusText, headers, data } = result
      const response = { status, statusText, headers: new AxiosHeaders(headers), data, config }
      if (!config.validateStatus || config.validateStatus(status)) {
        resolve(response)
      } else {
        const code = status >= 500 ? 'ERR_BAD_RESPONSE' : 'ERR_BAD_REQUEST'
        reject(new AxiosError(`Request failed with status code ${status}`, code, config, undefined, response))
      }
    })
    signal?.addEventListener?.('abort', cancel)
    transport.postMessage(request)
  })
}

export type BackgroundRequest = ReturnType<typeof backgroundRequest>

export function backgroundRequest(signal?: AbortSignal) {
  return { adapter: networkWorkerAdapter, signal }
}
