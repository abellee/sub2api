import { describe, expect, it } from 'vitest'
import { chestSequence, stages } from '../chestSequence'

describe('chest sequence', () => {
  it('visits each stage once and holds the fully open pose', () => {
    const chest = chestSequence()
    const seen = [chest.state]
    for (let frame = 0; frame < 900; frame++) {
      const charge = chest.charge, opening = chest.opening
      chest.update(0.033)
      if (seen[seen.length - 1] !== chest.state) seen.push(chest.state)
      expect(chest.charge).toBeGreaterThanOrEqual(charge)
      expect(chest.opening - opening).toBeLessThan(0.016)
    }
    expect(seen).toEqual(stages)
    expect(chest.opening).toBe(1)
    expect(chest.release).toBe(1)
  })

  it('pauses all chest time, resets, and carries excess time between phases', () => {
    const chest = chestSequence({ seconds: { IDLE: 1, AWAKENING: 1, CHARGING: 2 } })
    chest.update(3)
    expect(chest.charge).toBeCloseTo(0.56)
    chest.pause()
    chest.update(18)
    expect(chest.time).toBe(3)
    chest.resume()
    chest.update(1)
    expect(chest.state).toBe('FULLY_CHARGED')
    chest.reset()
    chest.update(30)
    expect(chest.state).toBe('IDLE')
    expect(chest.charge).toBe(0)
    expect(chest.opening).toBe(0)
  })

  it('holds external charge, eases toward new values and opens only after completion', () => {
    const chest = chestSequence({ autoplay: false })
    chest.setProgress(0.5)
    chest.update(60)
    expect(chest.state).toBe('CHARGING')
    expect(chest.charge).toBeCloseTo(0.56)
    chest.setProgress(1)
    chest.update(0.01)
    expect(chest.charge).toBeLessThan(0.58)
    chest.update(20)
    expect(chest.state).toBe('OPEN')
    chest.setProgress(0.2)
    chest.update(2)
    expect(chest.state).toBe('OPEN')
  })
})
