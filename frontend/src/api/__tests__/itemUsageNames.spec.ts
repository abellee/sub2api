import { beforeEach, expect, it, vi } from 'vitest'
import { fetchItemUsageGroupNames, itemScopeModelName } from '../itemUsageNames'

const api = vi.hoisted(() => ({ getAvailable: vi.fn(), list: vi.fn() }))
vi.mock('../groups', () => ({ getAvailable: api.getAvailable }))
vi.mock('../admin/groups', () => ({ list: api.list }))
vi.mock('@/i18n', () => ({ getLocale: () => 'zh' }))
let identity = 0
beforeEach(() => { vi.resetAllMocks(); localStorage.clear(); localStorage.setItem('auth_token', `scope-test-${++identity}`) })

it('uses readable model names while preserving custom names and hiding numeric IDs', () => {
  for (const [value, name] of [
    ['gpt-6.2-astra', 'GPT-6.2 Astra'], ['models/gemini-3.1-pro-preview', 'Gemini 3.1 Pro Preview'],
    ['claude-sonnet-4-5', 'Claude Sonnet 4.5'], ['deepseek-v3', 'DeepSeek V3'], ['My custom model', 'My custom model'],
    ['174', ''], ['12345678-abcd-1234-abcd-123456789abc', '']
  ]) expect(itemScopeModelName(value!)).toBe(name)
})
it('shares name requests and caches them only for the current identity', async () => {
  api.getAvailable.mockResolvedValue([{ id: 174, name: 'Gemini Ultra' }, { id: 999, name: 'Private group', is_exclusive: true }])
  const [first, second] = await Promise.all([fetchItemUsageGroupNames(), fetchItemUsageGroupNames()])
  expect(first).toEqual([{ id: 174, name: 'Gemini Ultra' }]); expect(second).toEqual(first)
  expect(api.getAvailable).toHaveBeenCalledTimes(1)
  expect(api.getAvailable).toHaveBeenCalledWith({ excludeExclusive: true })
  localStorage.setItem('auth_token', 'another-user')
  await fetchItemUsageGroupNames()
  expect(api.getAvailable).toHaveBeenCalledTimes(2)
  expect(api.list).not.toHaveBeenCalled()
})
it('loads every admin group page instead of showing IDs for later or inactive groups', async () => {
  localStorage.setItem('auth_user', JSON.stringify({ role: 'admin' }))
  api.list.mockResolvedValueOnce({ items: [{ id: 1, name: 'First' }, { id: 999, name: 'Private group', is_exclusive: true }], page_size: 2, total: 3 }).mockResolvedValueOnce({ items: [{ id: 174, name: 'Inactive group' }], page_size: 2, total: 3 })
  expect(await fetchItemUsageGroupNames()).toEqual([{ id: 1, name: 'First' }, { id: 174, name: 'Inactive group' }])
  expect(api.list).toHaveBeenNthCalledWith(1, 1, 100, { is_exclusive: false })
  expect(api.list).toHaveBeenNthCalledWith(2, 2, 100, { is_exclusive: false })
  expect(api.getAvailable).not.toHaveBeenCalled()
})
it('allows retry after a failed name lookup', async () => {
  api.getAvailable.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce([{ id: 174, name: 'Restored' }])
  await expect(fetchItemUsageGroupNames()).rejects.toThrow('offline')
  expect(await fetchItemUsageGroupNames()).toEqual([{ id: 174, name: 'Restored' }])
})
