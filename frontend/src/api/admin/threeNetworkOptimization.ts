import { apiClient } from '../client'

export interface ThreeNetworkNotice {
  browser: boolean
  group: boolean
  body: string
}

export interface ThreeNetworkRouteNotices {
  warning: ThreeNetworkNotice
  starting: ThreeNetworkNotice
  completed: ThreeNetworkNotice
}

export interface ThreeNetworkNotifications {
  warning_threshold_gib: number
  direct: ThreeNetworkRouteNotices
  optimized: ThreeNetworkRouteNotices
}

export const defaultThreeNetworkNotifications = (): ThreeNetworkNotifications => ({
  warning_threshold_gib: 200,
  direct: { warning: { browser: false, group: false, body: '' }, starting: { browser: false, group: false, body: '' }, completed: { browser: false, group: false, body: '' } },
  optimized: { warning: { browser: false, group: false, body: '' }, starting: { browser: false, group: false, body: '' }, completed: { browser: false, group: false, body: '' } }
})

export interface ThreeNetworkStatus {
  domain: string
  interval_minutes: number
  direct_threshold_gib: number
  api_key_configured: boolean
  dns_configured: boolean
  quota: {
    total_bytes: number
    used_bytes: number
    remaining_bytes: number
    next_reset_at: string
  } | null
  mode: 'unknown' | 'optimized' | 'direct'
  last_checked_at: string | null
  next_check_at: string | null
  last_switched_at: string | null
  waiting_for_reset: boolean
  last_error: string
  notifications: ThreeNetworkNotifications
  notifications_configured: boolean
  notification_error: string
}

export interface ThreeNetworkSettingsUpdate {
  api_key: string
  interval_minutes: number
  direct_threshold_gib: number
  notifications: ThreeNetworkNotifications
}

export const threeNetworkOptimizationAPI = {
  async status(signal?: AbortSignal): Promise<ThreeNetworkStatus> {
    const { data } = await apiClient.get<ThreeNetworkStatus>('/admin/three-network-optimization', { signal })
    return data
  },
  async save(settings: ThreeNetworkSettingsUpdate): Promise<ThreeNetworkStatus> {
    const { data } = await apiClient.put<ThreeNetworkStatus>('/admin/three-network-optimization/settings', settings)
    return data
  }
}
