import { MathUtils } from 'three'

export const stages = ['IDLE', 'AWAKENING', 'CHARGING', 'FULLY_CHARGED', 'UNLOCKING', 'OPENING', 'REVEALING', 'OPEN'] as const
export const chestDefaults = {
  seconds: { IDLE: 1.6, AWAKENING: 2.3, CHARGING: 5.6, FULLY_CHARGED: 1.6, UNLOCKING: 2.4, OPENING: 3.4, REVEALING: 2.4 },
  particles: 480,
  beam: 1,
  angle: 103,
  autoplay: true
}
export type ChestOptions = Partial<Omit<typeof chestDefaults, 'seconds'>> & {
  seconds?: Partial<typeof chestDefaults.seconds>
}

export function chestSequence(options: ChestOptions = {}) {
  const config = { ...chestDefaults, ...options, seconds: { ...chestDefaults.seconds, ...options.seconds } }
  for (const seconds of Object.values(config.seconds)) {
    if (!Number.isFinite(seconds) || seconds <= 0) throw new RangeError('Chest stage duration must be positive')
  }
  let index = 0, elapsed = 0, target: number | null = null, playing = config.autoplay
  let paused = false, time = 0
  function reset() {
    index = elapsed = time = 0
    target = null
    playing = paused = false
  }
  function progress() {
    const state = stages[index]
    return state === 'OPEN' ? 1 : elapsed / config.seconds[state]
  }
  function phase(start: number) {
    return index > start ? 1 : index === start ? MathUtils.smoothstep(progress(), 0, 1) : 0
  }
  return {
    config,
    get state() { return stages[index] },
    get paused() { return paused },
    get time() { return time },
    get charge() { return 0.12 * phase(1) + 0.88 * phase(2) },
    get unlock() { return phase(4) },
    get opening() { return phase(5) },
    get release() { return index < 6 ? 0 : index === 6 ? progress() : 1 },
    get releaseTime() { return index < 6 ? -1 : index === 6 ? elapsed : elapsed + config.seconds.REVEALING },
    pause() { paused = true },
    resume() { paused = false },
    reset,
    play() {
      if (stages[index] === 'OPEN') reset()
      playing = true
      paused = false
      target = null
    },
    setProgress(value: number) {
      if (index > 2 || !Number.isFinite(value)) return
      target = MathUtils.clamp(value, 0, 1)
      playing = true
    },
    update(dt: number) {
      if (paused) return
      time += dt
      if (!playing) return
      // Keep the remainder when crossing a stage boundary, including on slow devices.
      while (dt > 0) {
        const state = stages[index]
        if (state === 'OPEN') {
          elapsed += dt
          break
        }
        const duration = config.seconds[state]
        if (state === 'CHARGING' && target !== null) {
          const goal = target * duration
          const delta = MathUtils.clamp(goal - elapsed, -dt * 2, dt * 2)
          elapsed += delta
          dt -= Math.abs(delta) / 2
          if (elapsed < duration) break
        } else {
          const step = Math.min(dt, duration - elapsed)
          elapsed += step
          dt -= step
          if (elapsed < duration) break
        }
        elapsed = 0
        index++
      }
    }
  }
}
export type ChestSequence = ReturnType<typeof chestSequence>
