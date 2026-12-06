import type { ItemAnimationTarget } from '@/utils/itemAnimation'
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
  use_mode?: 'passive' | 'active'
  requires_event?: boolean
  effect?: { kind: 'none' | 'grant_balance' | 'usage_credit' | 'grant_points' | 'grant_item'; amount?: string; credit?: string; min_percent?: number; exhaust_percent?: number; points?: number; item_name?: string; quantity?: number }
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
  effect?: ItemGrant['effect']
  usage_scope?: ItemUsageScope
  use_mode?: 'passive' | 'active'
  requires_event?: boolean
  animation_target?: ItemAnimationTarget
  using?: boolean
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
export interface InventoryActivation { request_id: string; item_id: number; batch_id: number }
const client = createDefaultLotteryClient()
export interface ItemGrantRecord {
  id: number; user_id: number; email: string; notes: string; item_id: number; name: string; quantity: number; created_at: string
}
export interface ItemGrantRecordPage { items: ItemGrantRecord[]; total: number; page: number; page_size: number }
export function fetchItemGrantRecords(page = 1, airdropID?: number, connection = client): Promise<ItemGrantRecordPage> {
  return unwrap(connection.http.get(airdropID ? `/v1/admin/airdrops/${airdropID}/grants` : '/v1/admin/points/items/grants', { params: { page } }))
}
export function fetchInventory(userID: number, admin: boolean, page = 1, pageSize = 20): Promise<InventoryPage> {
  return unwrap(client.http.get(admin ? `/v1/admin/users/${userID}/items` : '/v1/me/items', { params: { page, page_size: pageSize } }))
}
export function changeInventory(userID: number, change: InventoryChange): Promise<{ applied: boolean }> {
  return unwrap(client.http.post(`/v1/admin/users/${userID}/items`, change))
}
export function discardInventory(change: InventoryDiscard): Promise<{ applied: boolean }> {
  return unwrap(client.http.post('/v1/me/items/discard', change))
}
export function activateInventory(change: InventoryActivation): Promise<{ applied: boolean }> {
  return unwrap(client.http.post('/v1/me/items/activate', change))
}

export interface ItemEffectReceipt {
  id: string
  user_id: number
  item_id: number
  name: string
  kind: string
  value: string
  cover_asset: string
  animation_asset: string
  target: ItemAnimationTarget
  completed_at: string
}
export async function fetchItemEffects(): Promise<ItemEffectReceipt[]> {
  return (await unwrap<{ items: ItemEffectReceipt[] }>(client.http.get('/v1/me/items/effects'))).items
}
