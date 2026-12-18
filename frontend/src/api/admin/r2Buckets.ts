import { apiClient } from '../client'

export interface R2Account {
  account_id: string
  name: string
}

export interface R2Bucket {
  name: string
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

export const r2BucketsAPI = {
  async accounts() {
    return (await apiClient.get<R2Account[]>(base)).data
  },
  async buckets(id: string) {
    return (await apiClient.get<R2Bucket[]>(base + '/' + id)).data
  },
  async save(account: R2Account, token: string) {
    return (await apiClient.put<R2Bucket[]>(base + '/' + account.account_id, {
      name: account.name, api_token: token
    })).data
  },
  async remove(id: string) {
    await apiClient.delete(base + '/' + id)
  }
}
