let fingerprint: Promise<string> | undefined

// shortcut: browser signals can be hidden or forged; add stronger identity checks if abuse persists.
export function getAffiliateFingerprint(): Promise<string> {
  fingerprint ??= Promise.resolve().then(async () => {
    const { load } = await import('@fingerprintjs/fingerprintjs')
    const agent = await load({ monitoring: false })
    const result = await agent.get()
    if (!result.visitorId) return ''
    // Similar hardware in different browsers must not become a cross-browser match.
    const browser = [
      'EdgiOS/', 'EdgA/', 'Edg/', 'OPR/', 'SamsungBrowser/', 'YaBrowser/', 'Vivaldi/',
      'FxiOS/', 'Firefox/', 'CriOS/', 'Chrome/', 'Safari/',
    ].find(token => navigator.userAgent.includes(token)) ?? navigator.userAgent
    // Include the algorithm version so incompatible fingerprints never collide.
    const signals = JSON.stringify(['fingerprintjs', result.version, browser, result.visitorId])
    const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(signals))
    return Array.from(new Uint8Array(digest), byte => byte.toString(16).padStart(2, '0')).join('')
  }).catch(() => '')
  return fingerprint
}
