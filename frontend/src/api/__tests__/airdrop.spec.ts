import { beforeEach, expect, it, vi } from 'vitest'
import { activeAirdrops, claimAirdrop, enterAirdrop, postponeAirdrop, closeAirdrop, saveAirdrop, canSearchAirdrop, validAirdrop, type AdminAirdrop, type AirdropConfig } from '../airdrop'
import type { LotteryClient } from '../lotteryClient'
beforeEach(() => { sessionStorage.clear(); localStorage.clear() })

it('requests upcoming airdrops and retains the server clock for the arrival banner', async () => {
  const data = { airdrops: [], server_time: '2026-12-08T00:00:00Z' }
  const get = vi.fn().mockResolvedValue({ data: { code: 0, data } })
  expect(await activeAirdrops({ http: { get } } as unknown as LotteryClient)).toEqual(data)
  expect(get).toHaveBeenCalledWith('/v1/airdrops', { params: { include_upcoming: true } })
})

it('accepts overlapping thresholds above 100% in total, with per-prize bounds and unique items', () => {
  const config: AirdropConfig = { id: 0, name: 'Overlap', enabled: true, mode: 'daily', start_time: '09:00', end_time: '18:00', stay_seconds: 60, notify_start: [], notify_end: [], prizes: [
    { item_id: 7, name: 'A', quantity: 1, probability: 600000 },
    { item_id: 8, name: 'B', quantity: 1, probability: 900000 }
  ] }
  for (const direct of [false, true]) {
    const c: AirdropConfig = direct ? { ...config, draw_mode: 'probability', prizes: config.prizes.map(p => ({ ...p, prize_type: 'item', value: 1, weight: 0, stock: 10 })) } : config
    expect(validAirdrop(c)).toBe(true)
    for (const probability of [-1, 1000001, NaN, 1.5]) expect(validAirdrop({ ...c, prizes: [{ ...c.prizes[0]!, probability }, c.prizes[1]!] })).toBe(false)
    expect(validAirdrop({ ...c, prizes: [c.prizes[0]!, { ...c.prizes[1]!, item_id: 7 }] })).toBe(false)
  }
})

it('separates search limits from extra search permission and validates their configuration', () => {
  expect(canSearchAirdrop({ draw_count: 100 })).toBe(true)
  expect(canSearchAirdrop({ max_searches_per_user: 2, draw_count: 1 })).toBe(true)
  expect(canSearchAirdrop({ max_searches_per_user: 2, draw_count: 2 })).toBe(false)
  expect(canSearchAirdrop({ max_searches_per_user: 2, draw_count: 3, allow_extra_search: true })).toBe(true)
  const config: AirdropConfig = { id: 0, name: 'Supply', enabled: true, mode: 'daily', start_time: '09:00', end_time: '18:00', stay_seconds: 60, notify_start: [], notify_end: [], prizes: [{ item_id: 7, name: 'Supply', quantity: 1, probability: 1000000 }] }
  expect(validAirdrop(config)).toBe(true)
  for (const count of [-1, 1.5, 1000001, NaN]) expect(validAirdrop({ ...config, max_searches_per_user: count })).toBe(false)
  expect(validAirdrop({ ...config, max_searches_per_user: 2, allow_extra_search: true, extra_search_cost: { kind: 'points', quantity: 10 } })).toBe(true)
  expect(validAirdrop({ ...config, extra_search_cost: { kind: 'points', quantity: -1 } })).toBe(false)
  const direct: AirdropConfig = { ...config, draw_mode: 'probability', prizes: [{ item_id: 7, name: 'Supply', quantity: 1, prize_type: 'item', value: 1, weight: 0, stock: 10, probability: 500000 }] }
  for (const rate of [0, 0.01, 50, 100]) expect(validAirdrop({ ...direct, repeat_win_decay_percent: rate })).toBe(true)
  for (const rate of [-1, 100.01, NaN, Infinity]) expect(validAirdrop({ ...direct, repeat_win_decay_percent: rate })).toBe(false)
  expect(validAirdrop({ ...direct, draw_mode: undefined, repeat_win_decay_percent: 50 })).toBe(false)
  expect(validAirdrop({ ...config, repeat_win_decay_percent: 50 })).toBe(false)
  const withPrizeRate = (rate: number): AirdropConfig => ({ ...direct, prizes: [{ ...direct.prizes[0]!, repeat_win_decay_percent: rate }] })
  for (const rate of [0, 0.01, 50, 100]) expect(validAirdrop(withPrizeRate(rate))).toBe(true)
  for (const rate of [-1, 100.01, NaN, Infinity]) expect(validAirdrop(withPrizeRate(rate))).toBe(false)
  expect(validAirdrop({ ...withPrizeRate(50), draw_mode: undefined })).toBe(false)
  expect(validAirdrop({ ...config, prizes: [{ ...config.prizes[0]!, repeat_win_decay_percent: 50 }] })).toBe(false)
})

it('never submits read-only stock statistics when saving an airdrop', async () => {
  const put = vi.fn().mockResolvedValue({ data: { code: 0, data: { id: 8 } } })
  const value = { id: 8, name: 'Supply', notify_preview: ['browser'], participant_count: 0, status: 'active', stock_summary: { total: 16, remaining: 10, awarded: 6 } } as AdminAirdrop
  await saveAirdrop({ http: { put } } as unknown as LotteryClient, value)
  expect(put).toHaveBeenCalledWith('/v1/admin/airdrops/8', { id: 8, name: 'Supply', notify_preview: ['browser'] })
  expect(value.stock_summary?.remaining).toBe(10)
})
function mockClient() {
  const get = vi.fn().mockResolvedValue({ data: { code: 0, data: { airdrop_entry_cost: true } } })
  const post = vi.fn().mockResolvedValue({ data: { code: 0, data: { won: false } } })
  return { get, post, client: { http: { get, post } } as unknown as LotteryClient }
}
it('uses existing participation for entry, postponing and repeated opening', async () => {
  const { client, post } = mockClient()
  await enterAirdrop(client, 8); await postponeAirdrop(client, 8); await closeAirdrop(client, 8); await claimAirdrop(client, 8); await claimAirdrop(client, 8)
  expect(post.mock.calls.map(call => call[0])).toEqual(['enter', 'postpone', 'close', 'open', 'open'].map(stage => `/v1/activities/8/participate?kind=airdrop&stage=${stage}`))
  const keys = post.mock.calls.slice(3).map(call => call[2].headers['Idempotency-Key'])
  expect(keys[0]).toBeTruthy(); expect(keys[1]).not.toBe(keys[0])
})
it('reuses the pending request key after a timeout and refresh', async () => {
  const { client, post } = mockClient()
  post.mockRejectedValueOnce(new Error('timeout'))
  await expect(claimAirdrop(client, 8)).rejects.toThrow('timeout')
  const pending = post.mock.calls[0]![2].headers['Idempotency-Key']
  expect(sessionStorage.getItem('airdrop_open_0_8')).toBe(pending)
  await claimAirdrop(client, 8)
  expect(post.mock.calls[1]![2].headers['Idempotency-Key']).toBe(pending)
  expect(sessionStorage.getItem('airdrop_open_0_8')).toBeNull()
})
it('never participates in an unrelated scheduled activity against older production servers', async () => {
  const { client, get, post } = mockClient()
  get.mockResolvedValue({ data: { code: 0, data: { airdrop_participation: true } } })
  await expect(enterAirdrop(client, 8)).rejects.toThrow('尚未上线')
  await expect(claimAirdrop(client, 8)).rejects.toThrow('尚未上线')
  expect(post).not.toHaveBeenCalled()
})

it('deduplicates timed-out entry requests and starts a fresh request after a rejected charge',async()=>{
 const {client,post}=mockClient()
 post.mockRejectedValueOnce(new Error('timeout'))
 await expect(enterAirdrop(client,9)).rejects.toThrow('timeout')
 const key=post.mock.calls[0]![2].headers['Idempotency-Key']
 await enterAirdrop(client,9)
 expect(post.mock.calls[1]![2].headers['Idempotency-Key']).toBe(key)
 post.mockRejectedValueOnce(Object.assign(new Error('积分不足'),{status:409}))
 await expect(enterAirdrop(client,9)).rejects.toThrow('积分不足')
 const rejected=post.mock.calls[2]![2].headers['Idempotency-Key']
 await enterAirdrop(client,9)
 expect(post.mock.calls[3]![2].headers['Idempotency-Key']).not.toBe(rejected)
})
