import { beforeEach, expect, it, vi } from 'vitest'
import { changeInventory, discardInventory, fetchInventory } from '../inventory'

const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
vi.mock('../lotteryClient', async () => ({ ...await vi.importActual('../lotteryClient'), createDefaultLotteryClient: () => ({ http: api }) }))
beforeEach(() => { vi.clearAllMocks(); api.get.mockResolvedValue({ data: { code: 0, data: {} } }); api.post.mockResolvedValue({ data: { code: 0, data: { applied: true } } }) })
it('keeps user and administrator routes separate and sends exact mutation identities', async () => {
  await fetchInventory(2, false); expect(api.get).toHaveBeenLastCalledWith('/v1/me/items', { params: { page: 1, page_size: 20 } })
  await fetchInventory(2, true, 2); expect(api.get).toHaveBeenLastCalledWith('/v1/admin/users/2/items', { params: { page: 2, page_size: 20 } })
  const change = { operation: 'grant' as const, item_id: 7, quantity: 3, request_id: 'id' }
  await changeInventory(2, change); expect(api.post).toHaveBeenCalledWith('/v1/admin/users/2/items', change)
  const discard = { request_id: 'discard-id', item_id: 7, quantity: 3 }
  await discardInventory(discard); expect(api.post).toHaveBeenLastCalledWith('/v1/me/items/discard', discard)
})
