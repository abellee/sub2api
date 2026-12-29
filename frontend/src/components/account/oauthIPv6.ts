export interface OAuthIPv6Form {
  enabled: boolean
  strategy: 'session' | 'shared' | 'key'
  legacyAddress: string
  cidr: string
  interface: string
  interval_minutes: number
}

export function oauthIPv6Form(extra?: Record<string, unknown> | null): OAuthIPv6Form {
  const fixed = typeof extra?.openai_fixed_ipv6 === 'string' ? extra.openai_fixed_ipv6 : ''
  const pool = extra?.openai_ipv6_pool as Partial<OAuthIPv6Form> | undefined
  return {
    enabled: !!(fixed || pool),
    strategy: pool?.strategy === 'key' || pool?.strategy === 'session' ? pool.strategy : 'shared',
    legacyAddress: fixed,
    cidr: pool?.cidr ?? '',
    interface: pool?.interface ?? '',
    interval_minutes: pool?.interval_minutes ?? 60
  }
}

export function applyOAuthIPv6(extra: Record<string, unknown>, form?: OAuthIPv6Form) {
  delete extra.openai_fixed_ipv6
  delete extra.openai_ipv6_pool
  if (!form?.enabled) return
  const { strategy, interval_minutes, cidr } = form
  if (form.legacyAddress) {
    extra.openai_fixed_ipv6 = form.legacyAddress
    return
  }
  extra.openai_ipv6_pool = {
    strategy, cidr,
    ...(strategy === 'shared' ? { interval_minutes } : {}),
    ...(form.interface.trim() ? { interface: form.interface.trim() } : {})
  }
}
