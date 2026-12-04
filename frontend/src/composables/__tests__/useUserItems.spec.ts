import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { refreshUserItems, setUserItemsIdentity, updateUserItems, useUserItems } from '../useUserItems'
import type { InventoryPage } from '@/api/inventory'

const api = vi.hoisted(() => ({ fetch: vi.fn() }))
vi.mock('@/api/inventory', () => ({ fetchInventory: api.fetch }))
const page = (count: number): InventoryPage => ({ items: [], total: 2, total_quantity: count, page: 1, page_size: 1 })
beforeEach(() => { setUserItemsIdentity(null); vi.resetAllMocks(); api.fetch.mockResolvedValue(page(12)) })
afterEach(() => setUserItemsIdentity(null))

it('shares the total stack quantity, deduplicates requests and updates after dialog loads', async () => {
  const sidebar = useUserItems(), dashboard = useUserItems()
  setUserItemsIdentity(2)
  await Promise.all([refreshUserItems(), refreshUserItems()])
  expect(api.fetch).toHaveBeenCalledOnce()
  expect(api.fetch).toHaveBeenCalledWith(2, false, 1, 1)
  expect(sidebar.count.value).toBe(12)
  expect(dashboard.count.value).toBe(12)
  updateUserItems(0, 2)
  expect(sidebar.count.value).toBe(0)
  expect(dashboard.count.value).toBe(0)
  await refreshUserItems()
  expect(api.fetch).toHaveBeenCalledOnce()
})

it('discards a previous identity and earlier requests after a dialog update', async () => {
  let resolve!: (value: InventoryPage) => void
  api.fetch.mockReturnValueOnce(new Promise<InventoryPage>(r => { resolve = r }))
  setUserItemsIdentity(2)
  const old = refreshUserItems()
  updateUserItems(4, 2)
  resolve(page(99)); await old
  expect(useUserItems().count.value).toBe(4)
  setUserItemsIdentity(null)
  updateUserItems(100, 2)
  expect(useUserItems().count.value).toBe('—')
})

it('clears the previous count on identity change and distinguishes errors from an empty inventory', async () => {
  let resolve!: (value: InventoryPage) => void
  api.fetch.mockReturnValueOnce(new Promise<InventoryPage>(r => { resolve = r }))
  setUserItemsIdentity(1)
  const old = refreshUserItems()
  api.fetch.mockRejectedValueOnce(new Error('offline'))
  setUserItemsIdentity(2)
  await refreshUserItems()
  resolve(page(90)); await old
  expect(useUserItems().count.value).toBe('—')
  api.fetch.mockResolvedValue(page(0))
  await refreshUserItems(true)
  expect(useUserItems().count.value).toBe(0)
})
