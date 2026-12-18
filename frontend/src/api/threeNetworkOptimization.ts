import { apiClient } from './client'
import { backgroundRequest } from './networkWorker'

export interface ThreeNetworkEndpointStatus {
  mode: 'unknown' | 'optimized' | 'direct'
  quota: { total_bytes: number; used_bytes: number; remaining_bytes: number; next_reset_at: string } | null
  resumes_at: string | null
  server_time: string
}

export async function fetchThreeNetworkEndpointStatus(): Promise<ThreeNetworkEndpointStatus> {
  return (await apiClient.get<ThreeNetworkEndpointStatus>('/user/three-network-optimization', backgroundRequest())).data
}
