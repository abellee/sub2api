/**
 * User Groups API endpoints (non-admin)
 * Handles group-related operations for regular users
 */

import { apiClient } from './client'
import type { BackgroundRequest } from './networkWorker'
import type { Group } from '@/types'
import type { GroupUsageTierProgress } from '@/types/usageTiers'

export async function getUsageTierProgress(request?: BackgroundRequest): Promise<Record<number, GroupUsageTierProgress[]>> {
  const { data } = await apiClient.get<Record<number, GroupUsageTierProgress[]>>('/groups/tier-progress', request)
  return data || {}
}

export interface GroupRecommendation {
  group_id: number
  name: string
  rate_multiplier: number
  reason: string
  rating: number
}

/**
 * Get available groups that the current user can bind to API keys
 * This returns groups based on user's permissions:
 * - Standard groups: public (non-exclusive) or explicitly allowed
 * - Subscription groups: user has active subscription
 * @returns List of available groups
 */
export async function getAvailable(options?: { excludeExclusive?: boolean, request?: BackgroundRequest }): Promise<Group[]> {
  const config = options?.excludeExclusive
    ? { ...options.request, params: { exclude_exclusive: true } }
    : options?.request
  const { data } = config
    ? await apiClient.get<Group[]>('/groups/available', config)
    : await apiClient.get<Group[]>('/groups/available')
  return data
}

/**
 * Get current user's custom group rate multipliers
 * @returns Map of group_id to custom rate_multiplier
 */
export async function getUserGroupRates(request?: BackgroundRequest): Promise<Record<number, number>> {
  const { data } = await apiClient.get<Record<number, number> | null>('/groups/rates', request)
  return data || {}
}

export async function getRecommendations(request?: BackgroundRequest): Promise<GroupRecommendation[]> {
  const { data } = await apiClient.get<GroupRecommendation[]>('/groups/recommendations', request)
  return data
}

export interface GroupCategory {
  id: string
  name: string
  description?: string
  sort_order?: number
}

export interface GroupTag {
  name: string
  description: string
}

export interface GroupCategorySnapshot {
  categories: GroupCategory[]
  assignments: Record<string, string>
  /** 分组上限倍率:分组 ID(十进制字符串)→ 倍率;与分类同库存储。 */
  group_caps?: Record<string, number>
  group_tags?: Record<string, GroupTag[]>
}

export async function getCategories(request?: BackgroundRequest): Promise<GroupCategorySnapshot> {
  const { data } = await apiClient.get<GroupCategorySnapshot>('/groups/categories', request)
  return {
    categories: data?.categories ?? [],
    assignments: data?.assignments ?? {},
    group_caps: data?.group_caps ?? {},
    group_tags: data?.group_tags ?? {}
  }
}

export interface GroupModels {
  models: string[]
  providers?: Record<string, Group['required_protocol']>
}

export async function getModels(groupId: number): Promise<GroupModels> {
  const { data } = await apiClient.get<GroupModels>(`/groups/${groupId}/models`, { params: { include_providers: true } })
  return data
}

export const userGroupsAPI = {
  getModels,
  getUsageTierProgress,
  getAvailable,
  getUserGroupRates,
  getRecommendations,
  getCategories
}

export default userGroupsAPI
