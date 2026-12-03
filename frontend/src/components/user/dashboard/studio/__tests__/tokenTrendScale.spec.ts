import { describe, expect, it } from 'vitest'
import { tokenTrendScale } from '../tokenTrendScale'

describe('token trend linear scale', () => {
  it('uses rounded linear ticks enclosing the native values', () => {
    expect(tokenTrendScale([0, 63_500_000])).toEqual({ min: 0, max: 80_000_000, ticks: [0, 20_000_000, 40_000_000, 60_000_000, 80_000_000] })
    expect(tokenTrendScale([1200, 1600])).toEqual({ min: 1200, max: 1600, ticks: [1200, 1300, 1400, 1500, 1600] })
  })

  it('keeps a usable range for identical, empty, and invalid values', () => {
    for (const values of [[], [0, 0], [100, 100], [NaN, Infinity]]) {
      const scale = tokenTrendScale(values)
      expect(scale.max).toBeGreaterThan(scale.min)
      expect(scale.ticks.length).toBeGreaterThan(1)
      expect(scale.ticks.every(Number.isFinite)).toBe(true)
    }
    expect(tokenTrendScale([0]).min).toBe(-1)
    expect(tokenTrendScale([0]).max).toBe(1)
  })
})
