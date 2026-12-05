import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { webcrypto } from 'node:crypto'

const { load, get } = vi.hoisted(() => ({ load: vi.fn(), get: vi.fn() }))
vi.mock('@fingerprintjs/fingerprintjs', () => ({ load }))

describe('affiliate browser fingerprint', () => {
  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })
  beforeEach(() => {
    vi.resetModules()
    vi.clearAllMocks()
    vi.stubGlobal('crypto', webcrypto)
    load.mockResolvedValue({ get })
    get.mockResolvedValue({ visitorId: 'stable-browser-id', version: '5.3.0' })
  })

  it('uses FingerprintJS locally, disables monitoring and caches one identification', async () => {
    const { getAffiliateFingerprint } = await import('../affiliateIdentity')
    const first = await getAffiliateFingerprint()
    expect(first).toMatch(/^[a-f0-9]{64}$/)
    expect(await getAffiliateFingerprint()).toBe(first)
    expect(load).toHaveBeenCalledTimes(1)
    expect(load).toHaveBeenCalledWith({ monitoring: false })
    expect(get).toHaveBeenCalledOnce()
  })

  it('does not treat similar hardware in Chrome and Firefox as the same browser', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla Chrome/140.0 Safari/537.36')
    const first = await (await import('../affiliateIdentity')).getAffiliateFingerprint()
    vi.resetModules()
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla Firefox/140.0')
    const second = await (await import('../affiliateIdentity')).getAffiliateFingerprint()
    expect(first).not.toBe(second)
  })

  it('keeps the same browser identity across version-only changes', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla Chrome/140.0 Safari/537.36')
    const first = await (await import('../affiliateIdentity')).getAffiliateFingerprint()
    vi.resetModules()
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla Chrome/141.0 Safari/537.36')
    const second = await (await import('../affiliateIdentity')).getAffiliateFingerprint()
    expect(second).toBe(first)
  })

  it('distinguishes Edge from Chrome despite the Chrome compatibility token', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla Chrome/140.0 Safari/537.36 Edg/140.0')
    const first = await (await import('../affiliateIdentity')).getAffiliateFingerprint()
    vi.resetModules()
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla Chrome/140.0 Safari/537.36')
    const second = await (await import('../affiliateIdentity')).getAffiliateFingerprint()
    expect(first).not.toBe(second)
  })

  it('fails softly when FingerprintJS cannot identify the browser', async () => {
    load.mockRejectedValue(new Error('browser identification blocked'))
    const { getAffiliateFingerprint } = await import('../affiliateIdentity')
    expect(await getAffiliateFingerprint()).toBe('')
  })

  it('does not turn an empty identifier into a common fingerprint', async () => {
    get.mockResolvedValue({ visitorId: '', version: '5.3.0' })
    const { getAffiliateFingerprint } = await import('../affiliateIdentity')
    expect(await getAffiliateFingerprint()).toBe('')
  })

  it('fails softly when browser identification is unavailable', async () => {
    vi.stubGlobal('crypto', {})
    const { getAffiliateFingerprint } = await import('../affiliateIdentity')
    expect(await getAffiliateFingerprint()).toBe('')
  })
})
