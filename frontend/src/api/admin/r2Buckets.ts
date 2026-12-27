import { apiClient } from '../client'

export interface R2Account {
  capacity: number
  endpoint: string
  s3_api: string
  configured: boolean
  account_id: string
  name: string
}

export interface R2Bucket {
  name: string
  reserved_bytes: number
  jurisdiction: string
  location: string
  storage_class: string
  creation_date: string
  usage: {
    measured_at: string
    payload_bytes: number
    metadata_bytes: number
    objects: number
    uploads: number
  } | null
}

const base = '/admin/r2-buckets'

export interface R2Snapshot { buckets: R2Bucket[]; checked_at: string; account_usage?: R2Bucket['usage'] }
export interface R2APIUpload {
  enabled: boolean
  max_mib: number
  concurrency: number
  per_minute: number
  quota_mib: number
  upload_minutes: number
  retention_minutes: number
  min_balance: number
}
export interface R2Settings { minutes: number; cleanup_minutes: number; retention_minutes: number; api_upload: R2APIUpload }
export interface R2Keys { api_token: string; app_key: string; secret_app_key: string }
interface Ticket { id: string; urls: string[]; part_size: number }

export const r2BucketsAPI = {
  async accounts() {
    return (await apiClient.get<{ accounts: R2Account[]; capacity: number } & R2Settings>(base)).data
  },
  async settings(settings: R2Settings) {
    await apiClient.post(base + '/interval', settings)
  },
  async buckets(id: string, refresh = false) {
    return (await apiClient.get<R2Snapshot>(base + '/' + id, { params: refresh ? { refresh: 1 } : {} })).data
  },
  async save(account: R2Account, keys: R2Keys) {
    return (await apiClient.put<R2Snapshot>(base + '/' + account.account_id, {
      name: account.name, capacity: account.capacity, endpoint: account.endpoint, s3_api: account.s3_api, ...keys
    })).data
  },
  async remove(id: string) {
    await apiClient.delete(base + '/' + id)
  }
}

// Use a plain request so the site's Authorization header is never sent to R2.
function putPart(url: string, part: Blob, progress: (n: number) => void, signal: AbortSignal) {
  return new Promise<void>((resolve, reject) => {
    signal.throwIfAborted()
    const xhr = new XMLHttpRequest()
    xhr.open('PUT', url)
    const abort = () => xhr.abort()
    signal.addEventListener('abort', abort, { once: true })
    xhr.upload.onprogress = event => progress(event.loaded)
    xhr.onloadend = () => {
      signal.removeEventListener('abort', abort)
      if (xhr.status === 200) resolve()
      else reject({ reason: 'R2_TRANSFER' })
    }
    xhr.send(part)
  })
}

export async function uploadR2(account: R2Account, bucket: R2Bucket, file: File, progress: (percent: number) => void, signal: AbortSignal) {
  const path = base + '/uploads'
  const { data: ticket } = await apiClient.post<Ticket>(path, {
    account_id: account.account_id, bucket: bucket.name, jurisdiction: bucket.jurisdiction, name: file.name, size: file.size
  })
  const action = path + '/' + ticket.id
  try {
    let offset = 0
    for (const url of ticket.urls) {
      const part = file.slice(offset, offset + ticket.part_size)
      await putPart(url, part, n => progress(Math.min(99, Math.floor((offset + n) * 100 / file.size))), signal)
      offset += part.size
    }
    signal.throwIfAborted()
    const result = await apiClient.post<{url: string}>(action)
    progress(100)
    return result.data.url
  } catch (error) {
    await apiClient.delete(action).catch(() => undefined)
    throw error
  } finally {
    ticket.urls.length = 0
  }
}
