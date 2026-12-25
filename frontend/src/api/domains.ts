import { apiClient } from './client'
import type { PaginatedResponse } from '@/types'

export type DomainSettings = {
  visibility: 'all' | 'selected'
  user_ids: number[]
  account_id: string
  configured: boolean
  multiplier: string
  fee: string
  usd_to_cny_rate: string
  round_up: boolean
  suffixes: string[]
}
export type DomainPricing = {
  usd_to_cny_rate?: string
  round_up?: boolean
}
export type DomainQuote = DomainPricing & {
  name: string
  available: boolean
  registration?: string
  renewal?: string
  reason?: string
}
export type Decision = 'purchased' | 'rejected'
export type DomainApplication = DomainPricing & {
  id: number
  user_id: number
  email?: string
  domain: string
  registration: string
  renewal: string
  status: 'pending' | Decision
  created_at: string
  reviewed_at: string | null
  reviewed_by?: number
  balance_after?: string
  can_pay: boolean
  note: string
}

export const domains = {
  async access() {
    return (await apiClient.get<{ visible: boolean; configured: boolean }>('/domains/access')).data
  },
  async search(q: string) {
    const { data } = await apiClient.get<{ items: DomainQuote[]; remaining: string[] } | DomainQuote[]>(
      '/domains/search', { params: { q, expand: 1 } }
    )
    return Array.isArray(data) ? { items: data, remaining: [] } : data
  },
  async check(names: string[]) {
    return (await apiClient.post<DomainQuote[]>('/domains/check', { names })).data
  },
  async apply({ name, registration, renewal, usd_to_cny_rate, round_up }: DomainQuote) {
    return (await apiClient.post<{ id: number }>('/domains/applications', {
      name, registration, renewal, usd_to_cny_rate, round_up
    })).data
  },
  async list(admin: boolean, page: number, status: string) {
    const path = admin ? '/admin/domains/applications' : '/domains/applications'
    return (await apiClient.get<PaginatedResponse<DomainApplication>>(path, {
      params: { page, page_size: 20, status }
    })).data
  },
  async review(id: number, status: Decision, note: string) {
    await apiClient.post(`/admin/domains/applications/${id}/review`, { status, note })
  },
  async settings() {
    return (await apiClient.get<DomainSettings>('/admin/domains/settings')).data
  },
  async save(config: DomainSettings, token: string, clear: boolean) {
    return (await apiClient.put<DomainSettings>('/admin/domains/settings', {
      ...config, api_token: token, clear_credentials: clear
    })).data
  }
}
