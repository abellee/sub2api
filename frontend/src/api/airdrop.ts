import { unwrap, type LotteryClient } from './lotteryClient'

export interface AirdropPrize { item_id: number; name: string; quantity: number; probability: number }
export interface AirdropConfig {
  id: number; name: string; enabled: boolean; mode: 'daily' | 'once'; date?: string
  effect?: string
  audience?: 'all' | 'users'; user_ids?: number[]
  lid_image_asset?: string
  start_time: string; end_time: string; stay_seconds: number
  notify_start: ('browser' | 'group')[]; notify_end: ('browser' | 'group')[]; prizes: AirdropPrize[]
}
export interface AirdropRun { id: number; name: string; effect?: string; lid_image_asset?: string; starts_at: string; ends_at: string }
export interface AirdropState { airdrops: AirdropRun[]; server_time: string }
export interface AirdropClaim { run_id: number; won: boolean; item_id?: number; name?: string; quantity?: number; grant_id?: number }
export function listAdminAirdrops(client: LotteryClient) { return unwrap<{ airdrops: AirdropConfig[] }>(client.http.get('/v1/admin/airdrops')) }
export function saveAirdrop(client: LotteryClient, value: AirdropConfig) { return unwrap<AirdropConfig>(value.id ? client.http.put(`/v1/admin/airdrops/${value.id}`, value) : client.http.post('/v1/admin/airdrops', value)) }
export function deleteAirdrop(client: LotteryClient, id: number) { return unwrap(client.http.delete(`/v1/admin/airdrops/${id}`)) }
export function activeAirdrops(client: LotteryClient) { return unwrap<AirdropState>(client.http.get('/v1/airdrops')) }
export function claimAirdrop(client: LotteryClient, id: number) { return unwrap<AirdropClaim>(client.http.post(`/v1/airdrops/${id}/claim`)) }
export function validAirdrop(c: AirdropConfig): boolean {
  return !!c.name.trim() && ['daily', 'once'].includes(c.mode) && (c.mode !== 'once' || !!c.date && /^\d{4}-\d{2}-\d{2}$/.test(c.date)) &&
    (!c.audience || ['all', 'users'].includes(c.audience)) &&
    (c.audience === 'users' ? !!c.user_ids?.length && c.user_ids.length <= 500 && new Set(c.user_ids).size === c.user_ids.length && c.user_ids.every(id => Number.isSafeInteger(id) && id > 0) && ![...(c.notify_start || []), ...(c.notify_end || [])].includes('group') : !c.user_ids?.length) &&
    [c.start_time, c.end_time].every(v => /^([01]\d|2[0-3]):[0-5]\d$/.test(v)) && c.start_time !== c.end_time &&
    Number.isInteger(c.stay_seconds) && c.stay_seconds >= 1 && c.stay_seconds <= 604800 &&
    c.prizes.length >= 1 && c.prizes.length <= 20 && new Set(c.prizes.map(p => p.item_id)).size === c.prizes.length &&
    c.prizes.every(p => Number.isSafeInteger(p.item_id) && p.item_id > 0 && Number.isInteger(p.quantity) && p.quantity >= 1 && p.quantity <= 1000000 && Number.isInteger(p.probability) && p.probability >= 0 && p.probability <= 1000000) && c.prizes.reduce((sum, p) => sum + p.probability, 0) <= 1000000
}
