import { apiClient } from './client'

export interface MediaFile {
  id: string
  task_id: string
  file_id: string
  model: string
  download_url: string
  content_type: string
  size_bytes: number
  remote?: boolean
  created_at: string
  expires_at: string | null
}

export interface MediaTask {
  task_id: string
  model: string
  kind: string
  status: string
  progress: number | null
  created_at: string
  completed_at: string | null
}

interface LibraryPage {
  items: MediaFile[]
  tasks?: MediaTask[]
  watch_cursor?: string
  next_cursor: string
}

export interface MediaCallbackSettings {
  url: string
  secret?: string
}

export const mediaLibraryAPI = {
  async callback(): Promise<{ url: string }> {
    return (await apiClient.get('/media-files/callback')).data
  },
  async saveCallback(settings: MediaCallbackSettings): Promise<{ url: string }> {
    return (await apiClient.put('/media-files/callback', settings)).data
  },
  async testCallback(settings: MediaCallbackSettings): Promise<{ http_status: number }> {
    return (await apiClient.post('/media-files/callback/test', settings)).data
  },
  async deleteCallback(): Promise<void> {
    await apiClient.delete('/media-files/callback')
  },
  async retention(signal?: AbortSignal): Promise<{ file_retention_minutes: number; disk_usage_threshold_percent?: number }> {
    return (await apiClient.get('/media-files/retention', { signal })).data
  },
  async list(after = '', signal?: AbortSignal, kind?: string, ids?: string[], watch?: string): Promise<LibraryPage> {
    // Clearing uses the original file cursor, independent of the active task filter.
    const params = { after, view: kind ? 'tasks' : undefined, kind: kind === 'all' ? '' : kind, ids: ids?.join(','), watch }
    return (await apiClient.get('/media-files', { params, signal })).data
  },
  async delete(ids: string[]): Promise<{ deleted_ids: string[]; failed_ids: string[]; busy_ids?: string[] }> {
    return (await apiClient.post('/media-files/delete', { ids })).data
  }
}
