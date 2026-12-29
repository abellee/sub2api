export interface OAuthIPv6Form {
  strategy: '' | 'fixed' | 'session' | 'shared' | 'key'
  legacyAddress: string
}

export function oauthIPv6Form(extra?: Record<string, unknown> | null): OAuthIPv6Form {
  const fixed = typeof extra?.openai_fixed_ipv6 === 'string' ? extra.openai_fixed_ipv6 : ''
  const pool = extra?.openai_ipv6_pool as { strategy?: string } | undefined
  const strategy = pool?.strategy === 'rotation' ? 'session' : pool?.strategy
  return {
    strategy: fixed ? 'fixed' : strategy === 'key' || strategy === 'session' || strategy === 'shared' ? strategy : '',
    legacyAddress: fixed
  }
}

export function applyOAuthIPv6(extra: Record<string, unknown>, form?: OAuthIPv6Form) {
  delete extra.openai_fixed_ipv6
  delete extra.openai_ipv6_pool
  if (!form?.strategy) return
  if (form.strategy === 'fixed') {
    extra.openai_fixed_ipv6 = form.legacyAddress
  } else {
    extra.openai_ipv6_pool = { strategy: form.strategy }
  }
}
