export const LANDING_SECONDS = 3.2
export const CLOTH_COLS = 64
export const CLOTH_ROWS = 18
const STEP = 1 / 120
const TOP = 1.67

export function canopyPoint(u: number, v: number) {
  const angle = u * Math.PI * 2, theta = v * Math.PI / 2
  const radius = 1.8 * Math.sin(theta) + Math.cos(angle * 16) * 0.025 * Math.sin(theta)
  return { x: Math.cos(angle) * radius, y: 3.04 + 1.2 * Math.cos(theta), z: Math.sin(angle) * radius }
}

// Keep cloth and loose lines outside the crate and above the soil.
export function collide(p: Float32Array, i: number, top = TOP) {
  p[i + 1] = Math.max(0, p[i + 1]!)
  const x = p[i]!, y = p[i + 1]!, z = p[i + 2]!
  if (Math.abs(x) >= 1.28 || Math.abs(z) >= 1.04 || y >= top) return
  const dx = 1.28 - Math.abs(x), dz = 1.04 - Math.abs(z)
  if (top - y <= Math.min(dx, dz)) p[i + 1] = top
  else if (dx < dz) p[i] = Math.sign(x || 1) * 1.28
  else p[i + 2] = Math.sign(z || 1) * 1.04
}

export interface ClothGrab { index: number; x: number; y: number; z: number }
export function collideLid(p: Float32Array, i: number, angle: number) {
  collide(p, i, 1.5)
  const c = Math.cos(angle), s = Math.sin(angle), y = p[i + 1]! - 1.5, z = p[i + 2]! + 0.87
  const localY = c * y + s * z, localZ = -s * y + c * z
  if (Math.abs(p[i]!) > 1.28 || localZ < -0.17 || localZ > 1.95 || localY >= 0.17 || localY < -0.35) return
  p[i + 1] = 1.5 + c * 0.17 - s * localZ
  p[i + 2] = -0.87 + s * 0.17 + c * localZ
}

export function flutterCloth(rest: Float32Array, seconds: number, output: Float32Array, lidAngle = 0) {
  output.set(rest)
  for (let i = 0; i < rest.length; i += 3) {
    const x = rest[i]!, z = rest[i + 2]!
    const loose = Math.min(1, Math.max(0, Math.max(Math.abs(x) / 1.28, Math.abs(z) / 1.04) - 1) * 2.5)
    const wave = Math.sin(seconds * 2.1 + x * 2 + z * 2.8)
    output[i] += loose * wave * 0.018
    output[i + 1] += loose * (wave * 0.018 + Math.sin(seconds * 3.3 + z * 4) * 0.007)
    output[i + 2] += loose * wave * 0.012
    collideLid(output, i, lidAngle)
  }
}

export function createLandingCloth(rotation = 0) {
  const positions = new Float32Array((CLOTH_COLS + 1) * (CLOTH_ROWS + 1) * 3)
  const links: { a: number; b: number; length: number }[] = []
  for (let j = 0; j <= CLOTH_ROWS; j++) for (let i = 0; i <= CLOTH_COLS; i++) {
    const p = canopyPoint(i / CLOTH_COLS, j / CLOTH_ROWS), n = (j * (CLOTH_COLS + 1) + i) * 3
    positions[n] = p.x * Math.cos(rotation) - (p.y - 3.04) * Math.sin(rotation)
    positions[n + 1] = 3.04 + p.x * Math.sin(rotation) + (p.y - 3.04) * Math.cos(rotation)
    positions[n + 2] = p.z
  }
  const previous = positions.slice()
  function link(a: number, b: number) {
    a *= 3; b *= 3
    links.push({ a, b, length: Math.hypot(positions[a]! - positions[b]!, positions[a + 1]! - positions[b + 1]!, positions[a + 2]! - positions[b + 2]!) })
  }
  for (let j = 0; j <= CLOTH_ROWS; j++) for (let i = 0; i <= CLOTH_COLS; i++) {
    const n = j * (CLOTH_COLS + 1) + i
    if (i < CLOTH_COLS) link(n, n + 1)
    if (j < CLOTH_ROWS) {
      link(n, n + CLOTH_COLS + 1)
      if (i < CLOTH_COLS) { link(n, n + CLOTH_COLS + 2); link(n + 1, n + CLOTH_COLS + 1) }
    }
    if (i === CLOTH_COLS) link(n, n - CLOTH_COLS)
  }
  let time = 0
  let dynamic = false, targetTime = LANDING_SECONDS, lidAngle = 0, nextLidAngle = 0
  let grab: ClothGrab | undefined
  function advanceTo(seconds: number) {
    const end = dynamic ? Math.max(time, seconds) : Math.min(LANDING_SECONDS, Math.max(0, seconds))
    const start = time, oldAngle = lidAngle
    while (time + STEP <= end + 1e-8) {
      time += STEP
      const fromAngle = lidAngle
      lidAngle = oldAngle + (nextLidAngle - oldAngle) * Math.min(1, (time - start) / Math.max(STEP, end - start))
      // Residual air drag slows the canopy first; gravity then folds it onto the box.
      const gravity = 9.81 * (1 - 0.72 * Math.exp(-time * 3))
      for (let i = 0; i < positions.length; i += 3) {
        if (dynamic && Math.abs(lidAngle - fromAngle) > 0.00001 && Math.abs(lidAngle) < 0.95) {
          const c = Math.cos(fromAngle), s = Math.sin(fromAngle), y = positions[i + 1]! - 1.5, z = positions[i + 2]! + 0.87
          const ly = c * y + s * z, lz = -s * y + c * z
          if (Math.abs(positions[i]!) < 1.28 && Math.abs(ly - 0.17) < 0.065 && lz > -0.17 && lz < 1.95) {
            const carry = Math.max(0, 1 - Math.abs(lidAngle) / 0.95)
            const dy = (1.5 + Math.cos(lidAngle) * ly - Math.sin(lidAngle) * lz - positions[i + 1]!) * carry
            const dz = (-0.87 + Math.sin(lidAngle) * ly + Math.cos(lidAngle) * lz - positions[i + 2]!) * carry
            positions[i + 1] += dy; positions[i + 2] += dz; previous[i + 1] += dy; previous[i + 2] += dz
          }
        }
        for (let axis = 0; axis < 3; axis++) {
          const k = i + axis, value = positions[k]!
          positions[k] = value + (value - previous[k]!) * (axis === 1 ? 0.992 : 0.975)
          previous[k] = value
        }
        positions[i] += 0.22 * STEP * STEP * Math.exp(-time)
        positions[i + 1] -= gravity * STEP * STEP
      }
      for (let iteration = 0; iteration < 7; iteration++) {
        for (const { a, b, length } of links) {
          const x = positions[b]! - positions[a]!, y = positions[b + 1]! - positions[a + 1]!, z = positions[b + 2]! - positions[a + 2]!
          const distance = Math.hypot(x, y, z)
          if (distance < 1e-9) continue
          const correction = (distance - length) / distance * 0.5
          positions[a] += x * correction; positions[a + 1] += y * correction; positions[a + 2] += z * correction
          positions[b] -= x * correction; positions[b + 1] -= y * correction; positions[b + 2] -= z * correction
        }
        for (let i = 0; i < positions.length; i += 3) collideLid(positions, i, lidAngle)
        if (grab) {
          const index = Math.max(0, Math.min(positions.length - 3, grab.index * 3))
          positions.set([grab.x, grab.y, grab.z], index); collideLid(positions, index, lidAngle)
        }
      }
      for (let i = 0; i < positions.length; i += 3) {
        // Contact friction removes sliding energy without making the cloth bounce.
        if (positions[i + 1]! < 0.002 || Math.abs(positions[i + 1]! - TOP) < 0.002) {
          previous[i] += (positions[i]! - previous[i]!) * 0.7
          previous[i + 2] += (positions[i + 2]! - previous[i + 2]!) * 0.7
        }
      }
    }
    return positions
  }
  function simulate(seconds: number, angle = 0, held?: ClothGrab) {
    if (!dynamic) { advanceTo(LANDING_SECONDS); dynamic = true }
    targetTime += Math.max(0, Math.min(0.1, seconds)); nextLidAngle = angle; grab = held
    return advanceTo(targetTime)
  }
  return { positions, advanceTo, simulate }
}

export function createLooseRope(upper: { x: number; y: number; z: number }, lower: { x: number; y: number; z: number }) {
  const positions = new Float32Array(39), previous = new Float32Array(39)
  const length = Math.hypot(upper.x - lower.x, upper.y - lower.y, upper.z - lower.z) / 12
  for (let i = 0; i <= 12; i++) {
    const f = i / 12
    positions.set([upper.x * (1 - f) + lower.x * f + 0.02 * Math.sin(f * Math.PI), upper.y * (1 - f) + lower.y * f, upper.z * (1 - f) + lower.z * f], i * 3)
  }
  previous.set(positions)
  let time = 0
  function advanceTo(seconds: number, top: typeof upper, bottom: typeof lower) {
    while (time + STEP <= seconds + 1e-8) {
      time += STEP
      for (let i = 3; i < 36; i++) {
        const value = positions[i]!
        positions[i] = value + (value - previous[i]!) * 0.97 - (i % 3 === 1 ? 9.81 * STEP * STEP : 0)
        if (i % 3 === 0) positions[i] += 0.25 * STEP * STEP
        previous[i] = value
      }
      for (let iteration = 0; iteration < 10; iteration++) {
        for (let i = 0; i < 12; i++) {
          const a = i * 3, b = a + 3
          const dx = positions[b]! - positions[a]!, dy = positions[b + 1]! - positions[a + 1]!, dz = positions[b + 2]! - positions[a + 2]!
          const distance = Math.hypot(dx, dy, dz) || 1
          const correction = (distance - length) / distance * 0.5
          positions[a] += dx * correction; positions[a + 1] += dy * correction; positions[a + 2] += dz * correction
          positions[b] -= dx * correction; positions[b + 1] -= dy * correction; positions[b + 2] -= dz * correction
        }
        for (let i = 3; i < 36; i += 3) collide(positions, i)
        positions.set([top.x, top.y, top.z], 0); positions.set([bottom.x, bottom.y, bottom.z], 36)
      }
    }
    return positions
  }
  return { positions, advanceTo }
}
