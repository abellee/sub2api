export const LANDING_SECONDS = 3.2
export const OPENING_SECONDS = 2.8
export const CLOTH_SETTLE_SECONDS = 7
export const OPENING_ANIMATION_SECONDS = OPENING_SECONDS + CLOTH_SETTLE_SECONDS + 1
export const CLOTH_COLS = 64
export const CLOTH_ROWS = 18
const STEP = 1 / 120
const TOP = 1.67

// Conservative clearance includes the blue tarp, straps and metal frame.
export function collideOpeningCloth(p: Float32Array, i: number, angle: number) {
  const c = Math.cos(angle), s = Math.sin(angle)
  for (let pass = 0; pass < 3; pass++) {
    const y = p[i + 1]! - 1.5, z = p[i + 2]! + 0.87
    const normal = c * y + s * z, along = -s * y + c * z
    if (Math.abs(p[i]!) < 1.3 && along > -0.17 && along < 1.92 && normal < 0.21 && normal > -0.2) {
      const shift = 0.21 - normal
      p[i + 1] += c * shift; p[i + 2] += s * shift
    }
    if (Math.abs(p[i]!) < 1.3 && Math.abs(p[i + 2]!) < 1.08 && p[i + 1]! < 1.55) {
      const side = 1.3 - Math.abs(p[i]!), end = 1.08 - Math.abs(p[i + 2]!), top = 1.55 - p[i + 1]!
      if (side < Math.min(end, top)) p[i] = Math.sign(p[i] || 1) * 1.3
      else if (end < top) p[i + 2] = Math.sign(p[i + 2] || 1) * 1.08
      else p[i + 1] = 1.55
    }
    p[i + 1] = Math.max(0.012, p[i + 1]!)
  }
}

export function canopyPoint(u: number, v: number) {
  const angle = u * Math.PI * 2, theta = v * Math.PI / 2
  const radius = 1.8 * Math.sin(theta) + Math.cos(angle * 16) * 0.025 * Math.sin(theta)
  return { x: Math.cos(angle) * radius, y: 3.04 + 1.2 * Math.cos(theta), z: Math.sin(angle) * radius }
}

export function flutterLandedCloth(target: Float32Array, rest: Float32Array, seconds: number) {
  target.set(rest)
  for (let i = 0; i < rest.length; i += 3) {
    const x = rest[i]!, y = rest[i + 1]!, z = rest[i + 2]!
    const row = Math.floor(i / 3 / (CLOTH_COLS + 1))
    const edge = Math.max(0, (row / CLOTH_ROWS - 0.65) / 0.35) ** 2
    const gust = 0.62 + 0.23 * Math.sin(seconds * 0.43 + x * 1.9) + 0.15 * Math.sin(seconds * 0.79 + z * 2.3)
    const wave = Math.sin(seconds * 1.7 + x * 5.3 + z * 4.1) * edge * gust
    // Only the hanging hem flutters tangentially; its radial footprint never expands.
    if (Math.abs(x) > Math.abs(z)) target[i + 2] += wave * 0.028
    else target[i] += wave * 0.028
    target[i + 1] += Math.sin(seconds * 2.1 + x * 4.7 - z * 3.9) * edge * gust * 0.022
    if (y < 0.04) target[i + 1] = Math.max(0.012, target[i + 1]!)
  }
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

export function createLandingCloth(rotation = 0) {
  const positions = new Float32Array((CLOTH_COLS + 1) * (CLOTH_ROWS + 1) * 3)
  const draped = new Float32Array(positions.length)
  let arc = 0
  for (let j = 0; j <= CLOTH_ROWS; j++) for (let i = 0; i <= CLOTH_COLS; i++) {
    const p = canopyPoint(i / CLOTH_COLS, j / CLOTH_ROWS), n = (j * (CLOTH_COLS + 1) + i) * 3
    if (i === 0 && j > 0) {
      const last = canopyPoint(0, (j - 1) / CLOTH_ROWS)
      arc += Math.hypot(p.x - last.x, p.y - last.y)
    }
    positions[n] = p.x * Math.cos(rotation) - (p.y - 3.04) * Math.sin(rotation)
    positions[n + 1] = 3.04 + p.x * Math.sin(rotation) + (p.y - 3.04) * Math.cos(rotation)
    positions[n + 2] = p.z
    const angle = i / CLOTH_COLS * Math.PI * 2, c = Math.cos(angle), s = Math.sin(angle)
    const edge = Math.min(1.32 / Math.max(0.001, Math.abs(c)), 1.08 / Math.max(0.001, Math.abs(s)))
    const overhang = Math.max(0, arc - edge), fold = Math.sin(angle * 16 + j * 0.65)
    const radius = Math.min(arc, edge) + Math.min(1, overhang * 5) * (0.035 + 0.025 * fold)
    draped[n] = c * radius
    draped[n + 1] = TOP + 0.012 + 0.018 * (1 + fold) * Math.sin(j / CLOTH_ROWS * Math.PI) - overhang
    draped[n + 2] = s * radius
  }
  const initial = positions.slice()
  const contactAt = new Float32Array(CLOTH_COLS + 1)
  for (let col = 0; col <= CLOTH_COLS; col++) {
    let row = 0
    while (row < CLOTH_ROWS) {
      const next = ((row + 1) * (CLOTH_COLS + 1) + col) * 3
      if (Math.abs(initial[next]!) > 1.28 || Math.abs(initial[next + 2]!) > 1.04) break
      row++
    }
    contactAt[col] = Math.sqrt((initial[(row * (CLOTH_COLS + 1) + col) * 3 + 1]! - TOP) / 1.65)
  }
  let time = 0, dynamic = false, targetTime = LANDING_SECONDS
  let lidAngle = 0, nextLidAngle = 0, slide = 0, slideSpeed = 0
  let settling = 0, sleeping = true
  function advanceTo(seconds: number) {
    if (!dynamic) {
      time = Math.min(LANDING_SECONDS, Math.max(0, seconds))
      // Preserve the airborne shape until its supporting strip reaches the crate.
      for (let i = 0; i < positions.length; i += 3) {
        const contact = contactAt[(i / 3) % (CLOTH_COLS + 1)]!
        const fold = Math.max(0, Math.min(1, (time - contact) / 0.95))
        const spread = fold * fold * (3 - 2 * fold)
        positions[i] = initial[i]! + (draped[i]! - initial[i]!) * spread
        positions[i + 1] = Math.max(draped[i + 1]!, initial[i + 1]! - 1.65 * time * time)
        positions[i + 2] = initial[i + 2]! + (draped[i + 2]! - initial[i + 2]!) * spread
        collide(positions, i)
      }
      return positions
    }
    const end = Math.max(time, seconds)
    const start = time, oldAngle = lidAngle
    while (time + STEP <= end + 1e-8) {
      time += STEP
      lidAngle = oldAngle + (nextLidAngle - oldAngle) * Math.min(1, (time - start) / Math.max(STEP, end - start))
      const tilt = Math.abs(lidAngle), c = Math.cos(lidAngle), s = Math.sin(lidAngle)
      const downhill = 9.81 * Math.sin(tilt), normal = 9.81 * Math.abs(c)
      // Static friction holds shallow angles; air drag limits the speed of the loose fabric.
      if (slideSpeed > 0 || downhill > 0.55 * normal) {
        slideSpeed = Math.max(0, (slideSpeed + (downhill - 0.38 * normal) * STEP) * Math.exp(-2.5 * STEP))
        slide += slideSpeed * STEP
      }
      for (let i = 0; i < positions.length; i += 3) {
        const overhang = draped[i + 1]! - TOP
        const hingeY = 1.5 + c * 0.22, hingeZ = -0.87 + s * 0.22
        const ground = 0.012 + 0.008 * (1 + Math.sin(draped[i]! * 11 + draped[i + 2]! * 9))
        const side = Math.abs(draped[i]!) >= 1.28
        const front = draped[i + 2]! > 1.04
        const rear = draped[i + 2]! < -0.87
        const material = front ? 2 + Math.max(0, -overhang) : rear ? 0 : draped[i + 2]! + 0.87
        const along = material - slide
        positions[i] = draped[i]!
        // Follow the top, front edge and rear hinge as one continuous cloth path.
        const supported = Math.max(0, Math.min(2, along))
        const edgeFold = Math.max(0, Math.min(1, (Math.abs(draped[i]!) - 1.28) / 0.08))
        const sag = rear ? overhang : front ? Math.max(0, overhang) : side ? overhang * edgeFold * edgeFold * (3 - 2 * edgeFold) : Math.max(0, overhang)
        const frontHang = Math.max(0, along - 2)
        positions[i + 1] = Math.max(ground, hingeY - s * supported + Math.min(0, along) - c * frontHang + sag)
        const bend = Math.max(0, Math.min(1, 1 - along / 0.35))
        const lift = Math.min(1, Math.max(tilt / 0.4, slide / 0.3))
        const transition = lift * lift * (3 - 2 * lift)
        const rearOffset = (-1.12 - hingeZ) * bend * bend * (3 - 2 * bend) * (rear ? 1 : transition)
        positions[i + 2] = hingeZ + c * supported - s * frontHang + rearOffset - (along < 0 ? 0.3 * (1 - Math.exp(-along * along)) : 0)
        if (along > 2) {
          const clearance = Math.max(0, Math.min(1, (1.75 - positions[i + 1]!) / 0.2))
          positions[i + 2] += Math.max(0, 1.1 - positions[i + 2]!) * clearance * clearance * (3 - 2 * clearance)
        }
        if (side) {
          positions[i + 1] = draped[i + 1]! + (positions[i + 1]! - draped[i + 1]!) * transition
          positions[i + 2] = draped[i + 2]! + (positions[i + 2]! - draped[i + 2]!) * transition
        }
        else if (rear) positions[i + 2] = draped[i + 2]! + (positions[i + 2]! - draped[i + 2]!) * transition
        collideOpeningCloth(positions, i, lidAngle)
      }
    }
    return positions
  }
  function simulate(seconds: number, angle = 0) {
    if (!dynamic) { advanceTo(LANDING_SECONDS); dynamic = true }
    const delta = Math.max(0, Math.min(0.1, seconds))
    if (Math.abs(angle - nextLidAngle) > 0.00001) settling = CLOTH_SETTLE_SECONDS
    else settling = Math.max(0, settling - delta)
    sleeping = settling === 0
    if (sleeping) return positions
    targetTime += delta; nextLidAngle = angle
    return advanceTo(targetTime)
  }
  return { positions, advanceTo, simulate, get sleeping() { return sleeping } }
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
