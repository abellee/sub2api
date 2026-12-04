import type { ItemUsageScope } from './pointsShop'
import { createDefaultLotteryClient, unwrap } from './lotteryClient'

export interface ItemGrant {
  id: number
  user_id: number
  item_id: number
  name: string
  description: string
  cover_asset: string
  general_animation_asset: string
  quantity: number
  expires_at?: string
  created_at: string
  usage_scope?: ItemUsageScope
  effect?: { kind: 'none' | 'usage_credit' | 'grant_points' | 'grant_item'; credit?: string; min_percent?: number; exhaust_percent?: number; points?: number; item_name?: string; quantity?: number }
}

export interface InventoryItem {
  id: number
  batch_id?: number
  expires_at?: string
  name: string
  description: string
  cover_asset: string
  active_asset: string
  expired_asset?: string
  animation_asset?: string
  general_animation_asset?: string
  expired?: boolean
  status: string
  quantity: number
  initial_credit?: string
  remaining_credit?: string
}
export interface InventoryPage {
  items: InventoryItem[]
  total: number
  total_quantity: number
  page: number
  page_size: number
}
export interface InventoryChange {
  request_id: string
  item_id: number
  quantity: number
  operation: 'grant' | 'delete'
  batch_id?: number
}
export interface InventoryDiscard {
  request_id: string
  item_id: number
  quantity: number
}
const client = createDefaultLotteryClient()
export function fetchInventory(userID: number, admin: boolean, page = 1, pageSize = 20): Promise<InventoryPage> {
  return unwrap(client.http.get(admin ? `/v1/admin/users/${userID}/items` : '/v1/me/items', { params: { page, page_size: pageSize } }))
}
export function changeInventory(userID: number, change: InventoryChange): Promise<{ applied: boolean }> {
  return unwrap(client.http.post(`/v1/admin/users/${userID}/items`, change))
}
export function discardInventory(change: InventoryDiscard): Promise<{ applied: boolean }> {
  return unwrap(client.http.post('/v1/me/items/discard', change))
}
