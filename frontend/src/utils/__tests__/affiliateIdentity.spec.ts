import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { webcrypto } from 'node:crypto'

describe('affiliate browser fingerprint', () => {
  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })
  beforeEach(() => {
    vi.resetModules()
    vi.stubGlobal('crypto', webcrypto)
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null)
  })

  it('returns a stable SHA-256 signal without canvas support', async () => {
    const { getAffiliateFingerprint } = await import('../affiliateIdentity')
    const first = await getAffiliateFingerprint()
    expect(first).toMatch(/^[a-f0-9]{64}$/)
    expect(await getAffiliateFingerprint()).toBe(first)
  })

  it('fails softly when browser identification is unavailable', async () => {
    vi.stubGlobal('crypto', {})
    const { getAffiliateFingerprint } = await import('../affiliateIdentity')
    expect(await getAffiliateFingerprint()).toBe('')
  })
})
