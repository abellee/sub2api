export const levels = [
  { name: 'low', pixels: 1050000, sky: 0.42, air: 0.34, steps: 32, dust: 480, stars: 6500 },
  { name: 'medium', pixels: 1950000, sky: 0.56, air: 0.44, steps: 48, dust: 850, stars: 11000 },
  { name: 'high', pixels: 3300000, sky: 0.73, air: 0.55, steps: 72, dust: 1400, stars: 18000 }
]
export type Quality = (typeof levels)[number]

export function qualityControl() {
  const requested = new URLSearchParams(location.search).get('quality')
  const fixed = levels.findIndex((q) => q.name === requested)
  let level = fixed < 0 ? 2 : fixed
  let elapsed = 0, frames = 0, good = 0, cooldown = 0
  return {
    get current() { return levels[level] },
    // Downgrade on sustained load. Upgrades require four healthy windows.
    sample(dt: number) {
      if (fixed >= 0 || dt <= 0 || dt > 0.5) return false
      elapsed += dt
      frames++
      if (elapsed < 3) return false
      const fps = frames / elapsed
      frames = elapsed = 0
      cooldown = Math.max(0, cooldown - 1)
      good = fps > 55 && !cooldown ? good + 1 : 0
      const next = fps < 34 ? Math.max(0, level - 1) : good >= 4 ? Math.min(2, level + 1) : level
      if (next === level) return false
      if (next < level) cooldown = 12
      level = next
      good = 0
      return true
    }
  }
}
