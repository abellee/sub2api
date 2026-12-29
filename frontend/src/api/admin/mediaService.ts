import { apiClient } from '../client'

export type Fields = Record<string, string | number | boolean>
export interface ConfigView {
  settings: Fields
  active: Fields
  restart_required: boolean
  pending_fields: string[]
  memory_status?: { configured_limit_mib: number; container_limit_mib: number; process_used_mib: number; reserved_mib: number }
}
export interface Binding {
  group_id: number
  video_schema_id?: string
  schema_id: string
  estimate_kind: string
  enabled: boolean
}
export interface DownloadRecord { id: string; user_id: number; task_id: string; file_id: string; model: string; download_url: string; upstream_url?: string; content_type: string; size_bytes: number; created_at: string }
export interface UpstreamDomain { domain: string; count: number; whitelisted: boolean; last_seen_at?: string }
export interface UpstreamLink { url: string; task_id: string; file_id: string; recorded_at: string }
export interface UpstreamLinksPage { indexing?: boolean; incomplete?: boolean; domains: UpstreamDomain[]; links: UpstreamLink[]; domain: string; page: number; page_size: number; total: number }
export interface CreativeDailyStats {
  date: string
  timezone: string
  total: number
  succeeded: number
  failed: number
  pending: number
  images: number
  videos: number
  unclassified: number
}
const base = '/admin/media-service'
export interface MediaUpstreamError {
  phase: 'create' | 'query' | 'callback' | 'download' | 'upstream'
  http_status?: number
  code?: string
  message?: string
}
export interface MediaIssue {
  upstream_errors?: MediaUpstreamError[]
  videos?: { upstream_url: string; r2_url?: string }[]
  archive_error?: string
  task_id: string
  upstream_task_id: string
  user_id: string
  group_id: string
  model: string
  created_at: string
  kind: 'failed' | 'settlement' | 'timeout' | 'retrieval' | 'unknown'
  reason: string
  http_status?: number
  attempts: number
  needs_seconds: boolean
  seconds?: number
  busy: boolean
}
export interface IssuePage { tasks: MediaIssue[]; page: number; page_size: number; total: number; counts: Record<string, number> }
export const mediaServiceAPI = {
  async shouling(account: number, action: 'check' | 'enable' | 'disable'): Promise<{ error: string }> {
    return (await apiClient.post(`${base}/shouling/${account}/${action}`, {}, { timeout: 30000 })).data
  },
  async settleTask(id: string, seconds?: number): Promise<{ outcome: string }> {
    return (await apiClient.post(`${base}/tasks/${encodeURIComponent(id)}/settle`, { seconds }, { timeout: 610000 })).data
  },
  async creativeStats(): Promise<CreativeDailyStats> { return (await apiClient.get(`${base}/creative/stats`)).data },
  async records(userID: number): Promise<{ records: DownloadRecord[] }> { return (await apiClient.get(`${base}/records`, { params: { user_id: userID } })).data },
  async config(): Promise<ConfigView> { return (await apiClient.get(`${base}/config`)).data },
  async saveConfig(body: Fields): Promise<ConfigView> { return (await apiClient.put(`${base}/config`, body)).data },
  async bindings(): Promise<{ bindings: Binding[] }> { return (await apiClient.get(`${base}/bindings`)).data },
  async saveBinding(body: Binding): Promise<Binding> { return (await apiClient.put(`${base}/bindings/${body.group_id}`, body)).data },
  async deleteBinding(id: number): Promise<void> { await apiClient.delete(`${base}/bindings/${id}`) },
  async agent<T = Record<string, unknown>>(method: string, path: string, data?: unknown): Promise<T> {
    return (await apiClient.request({ method, url: `${base}/agent${path}`, data, timeout: 610000 })).data
  }
}
