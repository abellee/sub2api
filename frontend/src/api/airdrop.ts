import { unwrap, type LotteryClient } from './lotteryClient'
import type { ConditionDef, VisibilitySettings, RepeatPolicy } from './lottery'
import type { ItemGrant } from './inventory'

export interface AirdropEntryCost { kind: 'none' | 'points' | 'item'; quantity?: number; item_id?: number; item_name?: string }
export interface AirdropPrize { item_id: number; name: string; quantity: number; probability: number; repeat_win_decay_percent?: number; prize_type?: 'item'; value?: number; weight?: number; stock?: number }
export interface AirdropConfig {
  draw_mode?: 'probability'
  repeat_win_decay_percent?: number
  id: number; name: string; enabled: boolean; mode: 'daily' | 'once'; date?: string
  timing?: 'fixed' | 'random'
  effect?: string
  audience?: 'all' | 'users'; user_ids?: number[]
  lid_image_asset?: string
  description?: string; max_participants?: number; show_participant_count?: boolean
  max_wins_per_user?: number
  max_searches_per_user?: number; extra_searches_per_user?: number; allow_extra_search?: boolean; extra_search_cost?: AirdropEntryCost
  entry_cost?: AirdropEntryCost; reentry_cost?: AirdropEntryCost
  repeat_policy?: RepeatPolicy; repeat_group?: string; visibility?: VisibilitySettings; blacklist?: string[]
  condition_match?: 'all' | 'any'; auto_bonus_percent?: number; conditions?: ConditionDef[]
  start_time: string; end_time: string; stay_seconds: number
  notify_preview?: ('browser' | 'group')[]
  notify_start: ('browser' | 'group')[]; notify_end: ('browser' | 'group')[]; prizes: AirdropPrize[]
}
export interface AirdropStockSummary { total: number | null; remaining: number | null; awarded: number; searches?: number; prizes?: (AirdropPrize & { remaining_stock: number })[] }
export interface AirdropPoolPrize extends Partial<Pick<ItemGrant, 'cover_asset' | 'description' | 'use_mode' | 'requires_event' | 'effect' | 'usage_scope'>> { item_id: number; name: string; quantity: number; total_quantity: number | null; remaining_quantity: number | null }
export interface AdminAirdrop extends AirdropConfig { participant_count?: number; stock_summary?: AirdropStockSummary; status?: 'pending' | 'active' | 'ended' | 'disabled' | 'exhausted' }
export interface AirdropRun { wins?: number; max_wins_per_user?: number; prize_pool?: AirdropPoolPrize[]; max_searches_per_user?: number; extra_searches_per_user?: number; allow_extra_search?: boolean; draw_count?: number; entry_count?: number; next_entry_cost?: AirdropEntryCost; search_blocked_reason?: string; id: number; name: string; description?: string; participant_count?: number; effect?: string; lid_image_asset?: string; starts_at: string; ends_at: string; entered_at?: string; minimized?: boolean }
export interface AirdropState { airdrops: AirdropRun[]; server_time: string }
export interface AirdropClaim { wins?: number; max_wins_per_user?: number; max_searches_per_user?: number; extra_searches_per_user?: number; allow_extra_search?: boolean; draw_count?: number; next_entry_cost?: AirdropEntryCost; search_blocked_reason?: string; run_id: number; won: boolean; item_id?: number; item?: ItemGrant; name?: string; quantity?: number; grant_id?: number; attempt_id?: string }
export function canSearchAirdrop(run: Pick<AirdropRun, 'max_searches_per_user' | 'allow_extra_search' | 'draw_count'>): boolean {
  return !run.max_searches_per_user || (run.draw_count || 0) < run.max_searches_per_user || !!run.allow_extra_search
}
export function listAdminAirdrops(client: LotteryClient) { return unwrap<{ airdrops: AdminAirdrop[] }>(client.http.get('/v1/admin/airdrops')) }
export interface AirdropParticipant { user_id: number; email: string; notes: string; search_count: number; win_count: number }
export interface AirdropParticipantPage { items: AirdropParticipant[]; total: number; page: number; page_size: number }
export function listAirdropParticipants(client: LotteryClient, id: number, page = 1) {
  return unwrap<AirdropParticipantPage>(client.http.get(`/v1/admin/airdrops/${id}/participants`, { params: { page } }))
}
export interface EmberParticipant { user_id: number; email: string; open_count: number; amount_cents: number; last_opened_at: string }
export interface EmberParticipantPage { items: EmberParticipant[]; total: number; page: number; page_size: number }
export function listEmberParticipants(client: LotteryClient, id: number, page = 1) {
  return unwrap<EmberParticipantPage>(client.http.get(`/v1/admin/embers/${id}/participants`, { params: { page } }))
}
export function campaignPayload<T extends Omit<AdminAirdrop, 'prizes'>>(value: T) {
  const payload = { ...value }
  delete payload.stock_summary
  delete payload.participant_count
  delete payload.status
  return payload
}
export function saveAirdrop(client: LotteryClient, value: AdminAirdrop) {
  const payload = campaignPayload(value)
  return unwrap<AirdropConfig>(value.id ? client.http.put(`/v1/admin/airdrops/${value.id}`, payload) : client.http.post('/v1/admin/airdrops', payload))
}
export function deleteAirdrop(client: LotteryClient, id: number) { return unwrap(client.http.delete(`/v1/admin/airdrops/${id}`)) }
export function activeAirdrops(client: LotteryClient) { return unwrap<AirdropState>(client.http.get('/v1/airdrops', { params: { include_upcoming: true } })) }
async function participateAirdrop<T>(client: LotteryClient, id: number, stage: string, attemptID?: string): Promise<T> {
  // Older servers ignore kind and could join an unrelated scheduled activity.
  const health = await unwrap<{ airdrop_entry_cost?: boolean }>(client.http.get('/health'))
  if (!health.airdrop_entry_cost) throw new Error('空投新玩法尚未上线，请等待服务更新')
  return unwrap<T>(client.http.post(`/v1/activities/${id}/participate?kind=airdrop&stage=${stage}`, undefined, attemptID ? { headers: { 'Idempotency-Key': attemptID } } : undefined))
}
export interface AirdropEntry { entered_at: string; entry_count: number; cost: AirdropEntryCost; next_entry_cost: AirdropEntryCost; search_blocked_reason?: string }
export function enterAirdrop(client: LotteryClient, id: number) { return airdropAttempt<AirdropEntry>(client, id, 'enter') }
export function closeAirdrop(client: LotteryClient, id: number) { return participateAirdrop(client, id, 'close') }
export function postponeAirdrop(client: LotteryClient, id: number) { return participateAirdrop(client, id, 'postpone') }
const pendingAttempts = new Map<string, string>()
async function airdropAttempt<T>(client: LotteryClient, id: number, stage: 'enter' | 'open'): Promise<T> {
  let userID = 0
  try { userID = JSON.parse(localStorage.getItem('auth_user') || 'null')?.id || 0 } catch { /* The backend verifies identity. */ }
  const storageKey = `airdrop_${stage}_${userID}_${id}`
  let attemptID = pendingAttempts.get(storageKey) || ''
  try { attemptID ||= sessionStorage.getItem(storageKey) || '' } catch { /* Retain the key in memory. */ }
  if (!attemptID) attemptID = crypto.randomUUID()
  pendingAttempts.set(storageKey, attemptID)
  try { sessionStorage.setItem(storageKey, attemptID) } catch { /* Retain the key in memory. */ }
  const clear = () => { pendingAttempts.delete(storageKey); try { sessionStorage.removeItem(storageKey) } catch { /* Storage is unavailable. */ } }
  try {
    const result = await participateAirdrop<T>(client, id, stage, attemptID)
    clear()
    return result
  } catch (error) {
    const status = (error as { status?: number; response?: { status?: number } }).status || (error as { response?: { status?: number } }).response?.status
    if (status && status >= 400 && status < 500) clear()
    throw error
  }
}
export function claimAirdrop(client: LotteryClient, id: number) { return airdropAttempt<AirdropClaim>(client, id, 'open') }
export function entryCostText(cost?: AirdropEntryCost): string {
  if (cost?.kind === 'points') return `${cost.quantity} 积分`
  if (cost?.kind === 'item') return `${cost.item_name || '指定道具'} ×${cost.quantity}（自动扣除）`
  return '免费'
}
function validEntryCost(cost?: AirdropEntryCost): boolean {
  if (!cost) return true
  if (cost.kind === 'none') return !cost.quantity && !cost.item_id
  if (!Number.isSafeInteger(cost.quantity) || cost.quantity! < 1) return false
  return cost.kind === 'points' ? cost.quantity! <= 1e12 && !cost.item_id : cost.kind === 'item' && cost.quantity! <= 1e6 && Number.isSafeInteger(cost.item_id) && cost.item_id! > 0
}
export function validCampaignFields(c: Omit<AirdropConfig, 'prizes'>): boolean {
  return validEntryCost(c.entry_cost) && validEntryCost(c.extra_search_cost) && (c.allow_extra_search === undefined || typeof c.allow_extra_search === 'boolean') && !!c.name.trim() && ['daily', 'once'].includes(c.mode) && (c.mode !== 'once' || !!c.date && /^\d{4}-\d{2}-\d{2}$/.test(c.date)) &&
    (!c.timing || ['fixed', 'random'].includes(c.timing)) &&
    (!c.audience || ['all', 'users'].includes(c.audience)) &&
    (c.audience === 'users' ? !!c.user_ids?.length && c.user_ids.length <= 500 && new Set(c.user_ids).size === c.user_ids.length && c.user_ids.every(id => Number.isSafeInteger(id) && id > 0) && ![c.notify_preview, c.notify_start, c.notify_end].some(channels => channels?.includes('group')) : !c.user_ids?.length) &&
    [c.start_time, c.end_time].every(v => /^([01]\d|2[0-3]):[0-5]\d$/.test(v)) && c.start_time !== c.end_time &&
    Number.isInteger(c.stay_seconds) && c.stay_seconds >= 1 && c.stay_seconds <= 604800 &&
    Number.isSafeInteger(c.max_participants ?? 0) && (c.max_participants ?? 0) >= 0 &&
    Number.isSafeInteger(c.max_wins_per_user ?? 1) && (c.max_wins_per_user ?? 1) >= 1 && (c.max_wins_per_user ?? 1) <= 1000000 &&
    Number.isSafeInteger(c.max_searches_per_user ?? 0) && (c.max_searches_per_user ?? 0) >= 0 && (c.max_searches_per_user ?? 0) <= 1000000 && Number.isSafeInteger(c.extra_searches_per_user ?? 0) && (c.extra_searches_per_user ?? 0) >= 0 && (c.extra_searches_per_user ?? 0) <= 1000000 && (!c.effect || c.effect !== 'ember-echo' || c.allow_extra_search || (c.extra_searches_per_user ?? 0) === 0) && (!c.effect || c.effect !== 'ember-echo' || !c.allow_extra_search || ((c.extra_searches_per_user ?? 0) > 0 && !!c.extra_search_cost && c.extra_search_cost.kind !== 'none')) &&
    ['unlimited', 'join_once', 'win_once'].includes(c.repeat_policy || 'unlimited') && (c.repeat_group?.trim().length ?? 0) <= 64 &&
    ['all', 'any'].includes(c.condition_match || 'all') && Number.isFinite(c.auto_bonus_percent ?? 0) && (c.auto_bonus_percent ?? 0) >= 0 && (c.auto_bonus_percent ?? 0) <= 1000
}
export function validAirdrop(c: AirdropConfig): boolean {
  return (!c.draw_mode || c.draw_mode === 'probability') && (c.draw_mode !== 'probability' || c.prizes.every(p => Number.isSafeInteger(p.probability) && p.probability >= 0 && p.probability <= 1000000) && new Set(c.prizes.map(p => p.item_id)).size === c.prizes.length) && validCampaignFields(c) &&
    Number.isFinite(c.repeat_win_decay_percent ?? 0) && (c.repeat_win_decay_percent ?? 0) >= 0 && (c.repeat_win_decay_percent ?? 0) <= 100 && (!(c.repeat_win_decay_percent ?? 0) || c.draw_mode === 'probability' && !!c.prizes[0]?.prize_type) &&
    c.prizes.every(p => Number.isFinite(p.repeat_win_decay_percent ?? 0) && (p.repeat_win_decay_percent ?? 0) >= 0 && (p.repeat_win_decay_percent ?? 0) <= 100 && (!(p.repeat_win_decay_percent ?? 0) || c.draw_mode === 'probability' && !!p.prize_type)) &&
    c.prizes.length >= 1 && c.prizes.length <= 20 &&
    (c.prizes[0]?.prize_type ? c.prizes.every(p => p.prize_type === 'item' && Number.isSafeInteger(p.item_id) && p.item_id > 0 && Number.isSafeInteger(p.value) && p.value! >= 1 && p.value! <= 1000000 && Number.isFinite(p.weight) && p.weight! >= 0 && Number.isSafeInteger(p.stock) && p.stock! > 0) :
      new Set(c.prizes.map(p => p.item_id)).size === c.prizes.length && c.prizes.every(p => !p.prize_type && Number.isSafeInteger(p.item_id) && p.item_id > 0 && Number.isInteger(p.quantity) && p.quantity >= 1 && p.quantity <= 1000000 && Number.isInteger(p.probability) && p.probability >= 0 && p.probability <= 1000000))
}
