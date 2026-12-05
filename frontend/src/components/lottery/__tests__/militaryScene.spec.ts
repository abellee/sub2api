import { expect, it } from 'vitest'
import { canopyPoint, flutterLandedCloth, CLOTH_COLS, CLOTH_ROWS, createLandingCloth, createLooseRope, LANDING_SECONDS, OPENING_SECONDS, OPENING_ANIMATION_SECONDS } from '../airdrop/landingPhysics'
import { PerspectiveCamera, Vector3 } from 'three'
import { offscreenDropHeight, setAirdropCamera } from '../airdrop/militaryFraming'
import { resolveAirdropEffect } from '../airdrop/effects'

it('keeps old and unknown effect ids compatible with the 3D presentation', () => {
  expect(resolveAirdropEffect()).toBe('military')
  expect(resolveAirdropEffect('future-effect')).toBe('military')
  expect(resolveAirdropEffect('classic')).toBe('military')
  expect(resolveAirdropEffect('military')).toBe('military')
})
it('lets cloth fall under gravity without entering the soil or crate, independent of frame rate', () => {
  const cloth = createLandingCloth(), staggered = createLandingCloth()
  const start = canopyPoint(0, 0).y
  const first = cloth.advanceTo(0.2)
  expect(first[1]).toBeLessThan(start)
  expect(first[1]).toBeGreaterThan(3)
  const final = cloth.advanceTo(LANDING_SECONDS)
  for (const time of [0.07, 0.6, 1.4, 2.2, LANDING_SECONDS]) staggered.advanceTo(time)
  expect([...final].every(Number.isFinite)).toBe(true)
  expect([...staggered.positions]).toEqual([...final])
  let maxY = 0
  for (let i = 0; i < final.length; i += 3) {
    const x = final[i]!, y = final[i + 1]!, z = final[i + 2]!
    expect(y).toBeGreaterThanOrEqual(0)
    expect(Math.abs(x) >= 1.279 || Math.abs(z) >= 1.039 || y >= 1.669).toBe(true)
    maxY = Math.max(maxY, y)
  }
  expect(maxY).toBeLessThan(2.4)
  for (let row = 0; row <= CLOTH_ROWS; row++) {
    const first = row * (CLOTH_COLS + 1) * 3, last = first + CLOTH_COLS * 3
    expect(Math.hypot(final[first]! - final[last]!, final[first + 1]! - final[last + 1]!, final[first + 2]! - final[last + 2]!)).toBeLessThan(0.05)
  }
})
it('keeps loose rope ends attached as its middle sags onto the soil', () => {
  const top = { x: 2, y: 3, z: 0 }, bottom = { x: 2, y: 1.5, z: 0 }
  const rope = createLooseRope(top, bottom)
  const moved = { ...top, y: 1.6 }
  for (let t = 0.02; t <= LANDING_SECONDS; t += 0.02) rope.advanceTo(t, moved, bottom)
  expect([...rope.positions.slice(0, 3)]).toEqual([2, expect.closeTo(1.6), 0])
  expect([...rope.positions.slice(-3)]).toEqual([2, 1.5, 0])
  expect(rope.positions[19]).toBeLessThan(1.5)
  expect([...rope.positions].every(Number.isFinite)).toBe(true)
})
it('starts the whole crate above the screen in both portrait and landscape viewports', () => {
  for (const aspect of [0.45, 1, 1.8, 2.4]) {
    const camera = new PerspectiveCamera(42, aspect, 0.2, 60), fit = Math.max(1, 0.8 / aspect)
    setAirdropCamera(camera, fit, 0)
    const height = offscreenDropHeight(camera)
    for (const x of [-1.3, 1.3]) for (const z of [-1.1, 1.1]) {
      expect(new Vector3(x, height - 0.04, z).project(camera).y).toBeGreaterThan(1.14)
    }
  }
})
it('looks upward, retreats, then approaches a higher and more distant front quarter view', () => {
  const camera = new PerspectiveCamera(42, 1, 0.2, 60)
  setAirdropCamera(camera, 1, 0); expect(camera.getWorldDirection(new Vector3()).y).toBeGreaterThan(0)
  setAirdropCamera(camera, 1, 0.2); const beneath = camera.position.z
  setAirdropCamera(camera, 1, 0.6); const waiting = camera.position.z
  expect(waiting).toBeCloseTo(7.8)
  expect(waiting).toBeGreaterThan(beneath + 6.5)
  setAirdropCamera(camera, 1, 1, 0.18, 0, 0)
  expect(camera.position.z).toBeCloseTo(waiting)
  setAirdropCamera(camera, 1, 1, 1, 0, 0); expect(camera.getWorldDirection(new Vector3()).y).toBeLessThan(0)
  expect(camera.position.z).toBeLessThan(waiting - 1)
  expect(camera.position.z).toBeGreaterThan(4.5)
  expect(camera.position.z).toBeCloseTo(4.8)
  expect(camera.position.y).toBeCloseTo(2.85)
  expect(Math.abs(camera.position.x / camera.position.z)).toBeGreaterThan(0.2)
  expect(Math.abs(camera.position.x / camera.position.z)).toBeLessThan(0.5)
})
it('carries fabric with the opening lid and then lets it slide under gravity', () => {
  const cloth = createLandingCloth(); cloth.advanceTo(LANDING_SECONDS)
  let peak = 0, previous = cloth.positions.slice()
  let maxStep = 0, penetrations = 0
  const width = Math.max(...Array.from(previous).filter((_, i) => i % 3 === 0).map(Math.abs))
  for (let frame = 0; frame < OPENING_ANIMATION_SECONDS * 60; frame++) {
    const progress = Math.min(1, frame / (OPENING_SECONDS * 60)), angle = -1.9 * progress * progress * (3 - 2 * progress)
    cloth.simulate(1 / 60, angle)
    for (let i = 0; i < cloth.positions.length; i += 3) {
      peak = Math.max(peak, cloth.positions[i + 1]!)
      expect(Math.abs(cloth.positions[i]!)).toBeLessThanOrEqual(width + 0.00001)
      maxStep = Math.max(maxStep, Math.hypot(cloth.positions[i]! - previous[i]!, cloth.positions[i + 1]! - previous[i + 1]!, cloth.positions[i + 2]! - previous[i + 2]!))
      const x = cloth.positions[i]!, y = cloth.positions[i + 1]!, z = cloth.positions[i + 2]!
      if (Math.abs(x) < 1.2 && Math.abs(z) < 0.98 && y < 1.49) penetrations++
      const normal = Math.cos(angle) * (y - 1.5) + Math.sin(angle) * (z + 0.87)
      const along = -Math.sin(angle) * (y - 1.5) + Math.cos(angle) * (z + 0.87)
      if (Math.abs(x) < 1.25 && along > -0.12 && along < 1.92 && normal > -0.12 && normal < 0.16) penetrations++
    }
    if (frame === 30) expect(cloth.positions[1]).toBeGreaterThan(1.5)
    if (frame % 4 === 0) for (let row = 0; row < CLOTH_ROWS; row++) for (let col = 0; col < CLOTH_COLS; col++) {
      const n = row * (CLOTH_COLS + 1) + col
      for (const triangle of [[n, n + 1, n + CLOTH_COLS + 1], [n + 1, n + CLOTH_COLS + 2, n + CLOTH_COLS + 1]]) {
        const [x, y, z] = [0, 1, 2].map(axis => triangle.reduce((sum, vertex) => sum + cloth.positions[vertex * 3 + axis]!, 0) / 3) as [number, number, number]
        const normal = Math.cos(angle) * (y - 1.5) + Math.sin(angle) * (z + 0.87)
        const along = -Math.sin(angle) * (y - 1.5) + Math.cos(angle) * (z + 0.87)
        if (Math.abs(x) < 1.18 && Math.abs(z) < 0.965 && y < 1.49) penetrations++
        if (Math.abs(x) < 1.2 && along > -0.08 && along < 1.82 && normal > -0.1 && normal < 0.13) penetrations++
      }
    }
    previous = cloth.positions.slice()
  }
  expect(peak).toBeGreaterThan(1.9)
  expect(penetrations).toBe(0)
  expect(maxStep).toBeLessThan(0.12)
  let meanHeight = 0
  for (let i = 1; i < cloth.positions.length; i += 3) { expect(cloth.positions[i]).toBeGreaterThanOrEqual(0); meanHeight += cloth.positions[i]! }
  expect(meanHeight / (cloth.positions.length / 3)).toBeLessThan(0.15)
  expect(cloth.sleeping).toBe(true)
})
it('falls vertically with its original canopy shape before contacting the crate', () => {
  const cloth = createLandingCloth(), initial = cloth.positions.slice()
  for (const seconds of [0.2, 0.5, 0.8]) {
    cloth.advanceTo(seconds)
    for (let i = 0; i < cloth.positions.length; i += 3) {
      expect(cloth.positions[i]).toBeCloseTo(initial[i]!, 7)
      expect(cloth.positions[i + 2]).toBeCloseTo(initial[i + 2]!, 7)
      expect(cloth.positions[i + 1]).toBeCloseTo(initial[i + 1]! - 1.65 * seconds * seconds, 5)
    }
  }
})
it('holds at a shallow lid angle and slides progressively further as the lid tilts', () => {
  function localDistance(angle: number) {
    const cloth = createLandingCloth(); cloth.advanceTo(LANDING_SECONDS)
    for (let frame = 1; frame <= 180; frame++) cloth.simulate(1 / 60, angle * Math.min(1, frame / 60))
    return -Math.sin(angle) * (cloth.positions[1]! - 1.5) + Math.cos(angle) * (cloth.positions[2]! + 0.87)
  }
  const shallow = localDistance(-0.2), steep = localDistance(-0.9)
  expect(shallow).toBeGreaterThan(0.7)
  expect(steep).toBeLessThan(shallow - 0.2)
})
it('keeps the landed canopy exactly still until the lid opens', () => {
  const cloth = createLandingCloth(), landed = cloth.advanceTo(LANDING_SECONDS).slice()
  for (let frame = 0; frame < 600; frame++) cloth.simulate(1 / 60)
  expect(cloth.positions).toEqual(landed); expect(cloth.sleeping).toBe(true)
  cloth.simulate(0.1, -0.2)
  expect(cloth.sleeping).toBe(false)
})
it('adds varied breeze along the landed edges without moving the resting simulation or building up displacement', () => {
  const cloth = createLandingCloth(), rest = cloth.advanceTo(LANDING_SECONDS).slice(), target = rest.slice()
  let maxMotion = 0
  for (let time = 0; time < 60; time += 0.5) {
    flutterLandedCloth(target, rest, time)
    for (let i = 0; i < target.length; i += 3) {
      const motion = Math.hypot(target[i]! - rest[i]!, target[i + 1]! - rest[i + 1]!, target[i + 2]! - rest[i + 2]!)
      maxMotion = Math.max(maxMotion, motion)
      expect(motion).toBeLessThan(0.04)
      expect(target[i + 1]!).toBeGreaterThanOrEqual(0.012)
      if (Math.floor(i / 3 / (CLOTH_COLS + 1)) / CLOTH_ROWS <= 0.65) expect(target.slice(i, i + 3)).toEqual(rest.slice(i, i + 3))
    }
  }
  expect(maxMotion).toBeGreaterThan(0.018)
  expect(cloth.positions).toEqual(rest)
  flutterLandedCloth(target, rest, 5); const earlier = target.slice()
  flutterLandedCloth(target, rest, 10); flutterLandedCloth(target, rest, 5)
  expect(target).toEqual(earlier)
})
it('collapses onto the closed lid without reinflating or releasing stored compression', () => {
  const cloth = createLandingCloth()
  let previous = cloth.positions.slice()
  for (let frame = 0; frame <= LANDING_SECONDS * 60; frame++) {
    const positions = cloth.advanceTo(frame / 60)
    for (let i = 1; i < positions.length; i += 3) expect(positions[i]!).toBeLessThanOrEqual(previous[i]! + 0.00001)
    previous = positions.slice()
  }
  const rim = CLOTH_ROWS * (CLOTH_COLS + 1) * 3
  for (let i = rim + 1; i < cloth.positions.length; i += 3) expect(cloth.positions[i]!).toBeLessThan(1.2)
})
