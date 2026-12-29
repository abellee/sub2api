const restrictedSections = new Set([
  'accounts', 'ipv6', 'channels', 'payment-service', 'orders', 'redeem', 'promo-codes'
])

export function isDeveloperRestricted(path: string): boolean {
  const [, area, section] = path.toLowerCase().split('/')
  return area === 'admin' && restrictedSections.has(section)
}
