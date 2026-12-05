let fingerprint: Promise<string> | undefined

// shortcut: browser signals can be hidden or forged; add stronger identity checks if abuse persists.
export function getAffiliateFingerprint(): Promise<string> {
  fingerprint ??= Promise.resolve().then(async () => {
    const canvas = document.createElement('canvas')
    canvas.width = 240
    canvas.height = 40
    const context = canvas.getContext('2d')
    if (context) {
      context.font = '16px sans-serif'
      context.fillText('TokenFree browser 0123456789', 4, 24)
    }
    const signals = JSON.stringify([
      'v1', navigator.userAgent, navigator.language, navigator.languages,
      navigator.hardwareConcurrency, navigator.maxTouchPoints,
      screen.width, screen.height, screen.colorDepth,
      Intl.DateTimeFormat().resolvedOptions().timeZone,
      context ? canvas.toDataURL() : '',
    ])
    const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(signals))
    return Array.from(new Uint8Array(digest), byte => byte.toString(16).padStart(2, '0')).join('')
  }).catch(() => '')
  return fingerprint
}
