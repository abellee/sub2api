import { expect, it } from 'vitest'
import { canopyPoint, CLOTH_COLS, CLOTH_ROWS, createLandingCloth, createLooseRope, LANDING_SECONDS } from '../airdrop/landingPhysics'
import { PerspectiveCamera, Vector3 } from 'three'
import { offscreenDropHeight, setAirdropCamera } from '../airdrop/militaryFraming'
import { resolveAirdropEffect } from '../airdrop/effects'

it('keeps old and unknown effect ids compatible with the classic presentation', () => {
  expect(resolveAirdropEffect()).toBe('classic')
  expect(resolveAirdropEffect('future-effect')).toBe('classic')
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
  expect(waiting).toBeGreaterThan(beneath + 5)
  setAirdropCamera(camera, 1, 1, 1, 0, 0); expect(camera.getWorldDirection(new Vector3()).y).toBeLessThan(0)
  expect(camera.position.z).toBeLessThan(waiting - 1)
  expect(camera.position.z).toBeGreaterThan(4.5)
  expect(camera.position.y).toBeCloseTo(2.85)
  expect(Math.abs(camera.position.x / camera.position.z)).toBeGreaterThan(0.2)
  expect(Math.abs(camera.position.x / camera.position.z)).toBeLessThan(0.5)
})
it('lifts only the held cloth point in proportion to the drag and falls again on release', () => {
  const cloth = createLandingCloth()
  const rest = cloth.advanceTo(LANDING_SECONDS), index = CLOTH_ROWS * (CLOTH_COLS + 1)
  const held = { index, x: rest[index * 3]!, y: rest[index * 3 + 1]!, z: rest[index * 3 + 2]! }
  cloth.simulate(0.1, 0, { ...held, y: held.y + 0.2 }); expect(cloth.positions[index * 3 + 1]).toBeCloseTo(held.y + 0.2)
  cloth.simulate(0.1, 0, { ...held, y: held.y + 0.6 }); expect(cloth.positions[index * 3 + 1]).toBeCloseTo(held.y + 0.6)
  for (let frame = 0; frame < 60; frame++) cloth.simulate(1 / 60)
  expect(cloth.positions[index * 3 + 1]).toBeLessThan(held.y + 0.5)
  expect([...cloth.positions].every(Number.isFinite)).toBe(true)
})
it('carries fabric with the opening lid and then lets it slide under gravity', () => {
  const cloth = createLandingCloth(); cloth.advanceTo(LANDING_SECONDS)
  let peak = 0
  for (let frame = 0; frame < 250; frame++) {
    const progress = Math.min(1, frame / 108), angle = -1.9 * progress * progress * (3 - 2 * progress)
    cloth.simulate(1 / 60, angle)
    if (frame < 108) for (let i = 1; i < cloth.positions.length; i += 3) peak = Math.max(peak, cloth.positions[i]!)
  }
  expect(peak).toBeGreaterThan(1.9)
  let meanHeight = 0
  for (let i = 1; i < cloth.positions.length; i += 3) { expect(cloth.positions[i]).toBeGreaterThanOrEqual(0); meanHeight += cloth.positions[i]! }
  expect(meanHeight / (cloth.positions.length / 3)).toBeLessThan(peak - 0.3)
})
it('keeps the landed canopy exactly still until dragged or opened and rests again after release', () => {
  const cloth = createLandingCloth(), landed = cloth.advanceTo(LANDING_SECONDS).slice()
  for (let frame = 0; frame < 600; frame++) cloth.simulate(1 / 60)
  expect(cloth.positions).toEqual(landed); expect(cloth.sleeping).toBe(true)
  const index = CLOTH_ROWS * (CLOTH_COLS + 1), start = index * 3
  cloth.simulate(0.1, 0, { index, x: landed[start]!, y: landed[start + 1]! + 0.5, z: landed[start + 2]! })
  expect(cloth.sleeping).toBe(false)
  for (let frame = 0; frame < 180; frame++) cloth.simulate(1 / 60)
  const resting = cloth.positions.slice(); expect(cloth.sleeping).toBe(true)
  for (let frame = 0; frame < 600; frame++) cloth.simulate(1 / 60)
  expect(cloth.positions).toEqual(resting)
})
