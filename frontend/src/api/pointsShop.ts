import type { ItemAnimationTarget } from '@/utils/itemAnimation'
import type { ItemEffectKind } from '@/utils/itemEffects'
import { getModelStats } from './admin/dashboard'
import { list as listGroups } from './admin/groups'
import { createDefaultLotteryClient, unwrap } from './lotteryClient'

export interface ItemTimeWindow { mode: 'daily' | 'date' | 'date_range'; start_time: string; end_time: string; start_date?: string; end_date?: string }
export interface ItemDeductionLimit { amount: string; duration: number; unit: 'hour' | 'day' }
export interface ItemUsageScope { long_context_only?: boolean; models?: string[]; request_types?: string[]; billing_modes?: string[]; group_ids?: number[]; time_window?: ItemTimeWindow | null; cache_rate_below?: number; first_token_above_ms?: number; deduction_limit?: ItemDeductionLimit; deduction_limits?: ItemDeductionLimit[] }

export interface ManagedItem {
  id: number
  code: string
  name: string
  description: string
  status?: string
  cover_asset: string
  active_asset: string
  expired_asset: string
  animation_asset: string
  general_animation_asset?: string
  animation_target?: ItemAnimationTarget
  usage_scope?: ItemUsageScope
  use_mode?: 'passive' | 'active'
  requires_event?: boolean
  effect?: { kind: 'none' | ItemEffectKind; amount?: string; credit?: string; min_percent?: number; exhaust_percent?: number; points?: number; item_id?: number; quantity?: number }
}
export interface ShopProduct {
  id: number
  kind: 'item' | 'custom'
  item_id: number | null
  icon_asset: string
  name: string
  description: string
  price: string
  status: 'draft' | 'published'
  sort_order: number
}
export type AssetSlot = 'cover' | 'active' | 'expired' | 'animation' | 'icon'
const client = createDefaultLotteryClient()
export interface ItemAnimationSettings { interval_seconds: number }
export function fetchItemAnimationSettings(): Promise<ItemAnimationSettings> {
  return unwrap(client.http.get('/v1/admin/points/items/settings'))
}
export function saveItemAnimationSettings(settings: ItemAnimationSettings): Promise<ItemAnimationSettings> {
  return unwrap(client.http.put('/v1/admin/points/items/settings', settings))
}
export function pointsAssetURL(id: string) {
  return `${client.baseURL.replace(/\/$/, '')}/v1/points/assets/${encodeURIComponent(id)}`
}
export async function uploadPointsAsset(file: File, slot: AssetSlot): Promise<{ id: string; kind: string }> {
  const body = new FormData()
  body.append('file', file)
  body.append('slot', slot)
  return unwrap(client.http.post('/v1/admin/points/assets', body))
}
export async function fetchPointsAnimation(id: string): Promise<unknown> {
  return (await client.http.get(`/v1/points/assets/${encodeURIComponent(id)}`)).data
}
export async function fetchManagedItems(activeOnly = false): Promise<ManagedItem[]> {
  const request = activeOnly ? client.http.get('/v1/admin/points/items', { params: { status: 'active' } }) : client.http.get('/v1/admin/points/items')
  return (await unwrap<{ items: ManagedItem[] }>(request)).items
}
export function saveManagedItem(item: ManagedItem): Promise<ManagedItem> {
  return unwrap(item.id ? client.http.put(`/v1/admin/points/items/${item.id}`, item) : client.http.post('/v1/admin/points/items', item))
}
export function duplicateManagedItem(id: number): Promise<{ id: number }> {
  return unwrap(client.http.post(`/v1/admin/points/items/${id}/duplicate`))
}
export async function fetchShopProducts(admin = false): Promise<ShopProduct[]> {
  return (await unwrap<{ items: ShopProduct[] }>(client.http.get(admin ? '/v1/admin/points/products' : '/v1/points/shop'))).items
}
export function saveShopProduct(product: ShopProduct): Promise<ShopProduct> {
  return unwrap(product.id ? client.http.put(`/v1/admin/points/products/${product.id}`, product) : client.http.post('/v1/admin/points/products', product))
}
export function setShopProductStatus(id: number, status: ShopProduct['status']): Promise<{ saved: boolean }> {
  return unwrap(client.http.put(`/v1/admin/points/products/${id}/status`, { status }))
}

export async function fetchItemUsageOptions(): Promise<{ models: string[]; groups: { id: number; name: string }[] }> {
 const [modelStats, groups] = await Promise.all([getModelStats({ model_source: 'requested' }), listGroups(1, 1000, { is_exclusive: false })])
 return { models: [...new Set(modelStats.models.map(item => item.model).filter(Boolean))].sort(), groups: groups.items.filter(group => !group.is_exclusive).map(group => ({ id: group.id, name: group.name })) }
}
