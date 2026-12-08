import { expect, it } from 'vitest'
import { networkRecoveryCountdown } from '../threeNetworkEndpoint'

it('uses calendar days until the recovery date and remaining hours on that date', () => {
  const reset = new Date(2026, 11, 12, 12).toISOString()
  expect(networkRecoveryCountdown(reset, new Date(2026, 11, 9, 20).getTime())).toBe('3d')
  expect(networkRecoveryCountdown(reset, new Date(2026, 11, 11, 23).getTime())).toBe('1d')
  expect(networkRecoveryCountdown(reset, new Date(2026, 11, 12, 0).getTime())).toBe('12h')
  expect(networkRecoveryCountdown(reset, new Date(2026, 11, 12, 11, 20).getTime())).toBe('1h')
  expect(networkRecoveryCountdown(reset, new Date(2026, 11, 12, 13).getTime())).toBe('0h')
  expect(networkRecoveryCountdown(null, Date.now())).toBe('—')
})
