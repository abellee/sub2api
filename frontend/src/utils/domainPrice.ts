import type { DomainPricing } from '@/api/domains'

export function domainPrice(pricing: DomainPricing, amount?: string) {
  if (!amount) return '—'
  if (!(Number(pricing.usd_to_cny_rate) > 0)) return '$' + amount
  return '¥' + (pricing.round_up ? amount.replace(/\.00$/, '') : amount)
}
