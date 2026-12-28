export interface OAuthIPv6Form {
  enabled: boolean
  strategy: 'session' | 'shared' | 'rotation'
  legacyAddress: string
  cidr: string
  interface: string
  interval_minutes: number
  batch_size: number
}

export function oauthIPv6Form(extra?: Record<string, unknown> | null): OAuthIPv6Form {
  const fixed = typeof extra?.openai_fixed_ipv6 === 'string' ? extra.openai_fixed_ipv6 : ''
  const pool = extra?.openai_ipv6_pool as Partial<OAuthIPv6Form> | undefined
  return {
    enabled: !!(fixed || pool),
    strategy: pool?.strategy ?? 'shared',
    legacyAddress: fixed,
    cidr: pool?.cidr ?? '',
    interface: pool?.interface ?? '',
    interval_minutes: pool?.interval_minutes ?? 60,
    batch_size: pool?.strategy === 'shared' ? 100 : pool?.batch_size ?? 100
  }
}

export function applyOAuthIPv6(extra: Record<string, unknown>, form?: OAuthIPv6Form) {
  delete extra.openai_fixed_ipv6
  delete extra.openai_ipv6_pool
  if (!form?.enabled) return
  const { strategy, interval_minutes, batch_size, cidr } = form
  if (form.legacyAddress) {
    extra.openai_fixed_ipv6 = form.legacyAddress
    return
  }
  extra.openai_ipv6_pool = {
    strategy, cidr,
    ...(strategy !== 'session' ? { interval_minutes } : {}),
    ...(strategy !== 'shared' ? { batch_size } : {}),
    ...(form.interface.trim() ? { interface: form.interface.trim() } : {})
  }
}
