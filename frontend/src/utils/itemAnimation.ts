export const itemAnimationTargets = ['auto', 'balance', 'points_overview', 'points_sidebar', 'items_overview', 'items_sidebar', 'center', 'none', 'bottom_right'] as const
export type ItemAnimationTarget = typeof itemAnimationTargets[number]
export interface AnimationPoint { x: number; y: number }

export function resolveItemAnimationTarget(target: ItemAnimationTarget, kind: string): ItemAnimationTarget {
  if (target !== 'auto') return target
  if (kind === 'grant_balance' || kind === 'usage_credit') return 'balance'
  if (kind === 'grant_points') return 'points_overview'
  if (kind === 'grant_item') return 'items_overview'
  return 'center'
}

export function visibleItemAnchor(target: ItemAnimationTarget, root: ParentNode = document): HTMLElement | null {
  if (target === 'auto' || target === 'center' || target === 'none' || target === 'bottom_right') return null
  const candidates: string[] = [target]
  if (target.startsWith('points_')) candidates.push(target === 'points_overview' ? 'points_sidebar' : 'points_overview')
  if (target.startsWith('items_')) candidates.push(target === 'items_overview' ? 'items_sidebar' : 'items_overview')
  for (const candidate of candidates) {
    for (const element of root.querySelectorAll<HTMLElement>(`[data-item-animation-target="${candidate}"]`)) {
      const rect = element.getBoundingClientRect()
      const style = getComputedStyle(element)
      if (rect.width > 0 && rect.height > 0 && rect.bottom > 0 && rect.top < innerHeight && rect.right > 0 && rect.left < innerWidth && style.visibility !== 'hidden' && !element.closest('[inert], [aria-hidden="true"]')) return element
    }
  }
  return null
}

export function itemAnchorPoint(element: Element): AnimationPoint {
  const rect = element.getBoundingClientRect()
  return { x: rect.left + rect.width / 2, y: rect.top + rect.height / 2 }
}

const origins = new Map<string, { point: AnimationPoint; at: number }>()
export function rememberItemAnimationOrigin(userID: number, itemID: number, element: Element) {
  for (const [key, value] of origins) if (Date.now() - value.at > 900_000) origins.delete(key)
  origins.set(`${userID}:${itemID}`, { point: itemAnchorPoint(element), at: Date.now() })
}
export function takeItemAnimationOrigin(userID: number, itemID: number): AnimationPoint | undefined {
  const key = `${userID}:${itemID}`, value = origins.get(key)
  origins.delete(key)
  return value && Date.now() - value.at <= 900_000 ? value.point : undefined
}

export const ITEM_EFFECT_COMPLETED_EVENT = 'item-effect-completed'
export const CLOSE_USER_ITEMS_EVENT = 'close-user-items-after-effect'
