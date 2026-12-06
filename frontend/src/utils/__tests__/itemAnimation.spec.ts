import { afterEach, expect, it, vi } from 'vitest'
import { resolveItemAnimationTarget, visibleItemAnchor } from '../itemAnimation'

afterEach(() => { document.body.innerHTML = ''; vi.restoreAllMocks() })
function anchor(target: string, rect: Partial<DOMRect> = {}) {
  const element = document.createElement('div')
  element.dataset.itemAnimationTarget = target
  vi.spyOn(element, 'getBoundingClientRect').mockReturnValue({ left: 20, right: 100, top: 20, bottom: 60, width: 80, height: 40, ...rect } as DOMRect)
  document.body.append(element)
  return element
}
it('resolves automatic targets by effect', () => {
  expect(resolveItemAnimationTarget('auto', 'grant_balance')).toBe('balance')
  expect(resolveItemAnimationTarget('auto', 'grant_points')).toBe('points_overview')
  expect(resolveItemAnimationTarget('auto', 'grant_item')).toBe('items_overview')
  expect(resolveItemAnimationTarget('items_sidebar', 'grant_balance')).toBe('items_sidebar')
})
it('prefers the selected entry, falls back only within its resource and skips hidden or offscreen entries', () => {
  const overview = anchor('points_overview'), sidebar = anchor('points_sidebar')
  expect(visibleItemAnchor('points_sidebar')).toBe(sidebar)
  sidebar.setAttribute('inert', '')
  expect(visibleItemAnchor('points_sidebar')).toBe(overview)
  vi.spyOn(overview, 'getBoundingClientRect').mockReturnValue({ left: 0, right: 80, top: -100, bottom: -60, width: 80, height: 40 } as DOMRect)
  anchor('items_sidebar')
  expect(visibleItemAnchor('points_sidebar')).toBeNull()
  expect(visibleItemAnchor('center')).toBeNull()
})
