import { createDefaultLotteryClient, unwrap } from './lotteryClient'

export interface UsageEffect {
  effect_id: string
  event_id: string
  kind: 'points' | 'item' | 'cost'
  item_id?: number
  value: string
  cost_before?: string
  cost_after?: string
  remaining_credit?: string
}

export interface UsageItemMetadata {
  id: number
  name: string
  cover_asset: string
  active_asset: string
  expired_asset?: string
}

const client = createDefaultLotteryClient()

export async function fetchUsageItemMetadata(ids: number[]): Promise<UsageItemMetadata[]> {
  const result = await unwrap<{ items: UsageItemMetadata[] }>(client.http.post('/v1/points/items/metadata', { ids }))
  return result.items
}
