import { describe, expect, it } from 'vitest'
import { isDeveloperRestricted } from '@/utils/adminAccess'

describe('developer admin links', () => {
  it.each(['accounts', 'channels/pricing', 'channels/monitor', 'channels/visibility', 'payment-service', 'orders', 'orders/dashboard', 'orders/plans', 'redeem', 'promo-codes', 'ACCOUNTS/'])('rejects /admin/%s', (path) => {
    expect(isDeveloperRestricted('/admin/' + path)).toBe(true)
  })

  it.each(['/orders', '/redeem', '/admin/groups', '/admin/users', '/admin/usage', '/admin/account-matching'])('keeps %s', (path) => {
    expect(isDeveloperRestricted(path)).toBe(false)
  })
})
