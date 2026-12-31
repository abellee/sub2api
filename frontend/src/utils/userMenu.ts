import type { UserMenuSection } from '@/api/userMenu'

export const USER_MENU_ITEMS = [
  { path: '/dashboard', labelKey: 'nav.dashboard' },
  { path: '/keys', labelKey: 'nav.apiKeys' },
  { path: '/usage', labelKey: 'nav.usage' },
  { path: '/available-channels', labelKey: 'nav.availableChannels' },
  { path: '/monitor', labelKey: 'nav.channelStatus' },
  { path: '/subscriptions', labelKey: 'nav.mySubscriptions' },
  { path: '/purchase', labelKey: 'nav.buySubscription' },
  { path: '/domains', labelKey: 'domains.title' },
  { path: '/orders', labelKey: 'nav.myOrders' },
  { path: '/lottery', labelKey: 'nav.lottery' },
  { path: '/tasks', labelKey: 'nav.tasks' },
  { path: '/points-shop', labelKey: 'nav.pointsShop' },
  { path: '/item-center', labelKey: 'nav.itemCenter' },
  { path: '/affiliate', labelKey: 'nav.affiliate' },
  { path: '/profile', labelKey: 'nav.profile' },
  { path: '/model-plaza', labelKey: 'nav.modelPlaza' },
  { path: '/app-center', labelKey: 'nav.appCenter' },
  { path: '/media-library', labelKey: 'nav.mediaLibrary' },
  { path: '/settings/mcp', labelKey: 'mcp.title' },
  { path: '/docs/creative', labelKey: 'nav.creativeDocs' },
  { path: '/redeem', labelKey: 'nav.redeem' },
] as const

// Only the local console can preview MCP when the upstream service is off.
export function isMcpMenuPreview(enabled?: boolean): boolean {
  return import.meta.env.DEV && enabled === false
}

export interface UserNavSection<T> {
  id: string
  title: string
  items: T[]
}

/** Group only entries already allowed by the sidebar's feature and permission filters. */
export function groupUserMenu<T extends { path: string }>(
  items: T[], sections: UserMenuSection[], defaultTitle: string, hiddenItems: string[] = [],
): UserNavSection<T>[] {
  const hidden = new Set(hiddenItems)
  items = items.filter(item => !hidden.has(item.path))
  const available = new Map(items.map(item => [item.path, item]))
  // Existing menus may already place Model Plaza under a custom heading.
  const followPlaza = available.has('/app-center') && !sections.some(section => section.items.includes('/app-center'))
  const used = new Set<string>()
  const grouped: UserNavSection<T>[] = []
  for (const section of sections) {
    const members: T[] = []
    const paths = followPlaza && section.items.includes('/model-plaza')
      ? section.items.flatMap(path => path === '/model-plaza' ? [path, '/app-center'] : [path])
      : section.items
    for (const path of paths) {
      const item = available.get(path)
      if (item && !used.has(path)) {
        used.add(path)
        members.push(item)
      }
    }
    if (members.length) grouped.push({ id: section.id, title: section.title, items: members })
  }
  const unassigned = items.filter(item => !used.has(item.path))
  if (unassigned.length) grouped.push({ id: '__unassigned__', title: defaultTitle, items: unassigned })
  return grouped
}

/** Moving an entry removes its prior assignment and appends it under the chosen heading. */
export function assignUserMenuItem(sections: UserMenuSection[], path: string, sectionId: string): void {
  for (const section of sections) section.items = section.items.filter(item => item !== path)
  sections.find(section => section.id === sectionId)?.items.push(path)
}
