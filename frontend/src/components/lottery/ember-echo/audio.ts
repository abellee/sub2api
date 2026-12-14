import type { ChestSequence } from './chestSequence'

const tracks = ['whispers', 'wake', 'current', 'crest', 'clasp', 'lift', 'reveal'] as const
type Track = (typeof tracks)[number]

// Created only in the confirmation button's click handler.
export function sceneAudio() {
  const context = new AudioContext()
  const master = context.createGain()
  master.gain.value = 0.5
  master.connect(context.destination)
  const controller = new AbortController()
  const buffers = new Map<Track, AudioBuffer>()
  const effects = new Set<AudioBufferSourceNode>()
  let current: GainNode | undefined
  let previousLevel = 0
  let stage: ChestSequence['state'] | undefined
  let unlock = 0, paused = false

  function play(name: Track, level: number, rate = 1) {
    const source = context.createBufferSource()
    source.buffer = buffers.get(name)!
    source.playbackRate.value = rate
    source.loop = name === 'whispers' || name === 'current'
    const gain = context.createGain()
    gain.gain.value = level
    source.connect(gain).connect(master)
    if (!source.loop) {
      effects.add(source)
      source.onended = () => effects.delete(source)
    }
    source.start()
    return gain
  }

  function update(chest: ChestSequence) {
    if (!current) return
    // Join at the current pose without replaying earlier cues after a late opt-in.
    if (!stage) {
      stage = chest.state
      unlock = chest.unlock
    }
    if (paused !== chest.paused) {
      paused = chest.paused
      void (paused ? context.suspend() : context.resume())
    }
    if (paused) return
    if (stage !== chest.state) {
      stage = chest.state
      switch (stage) {
        case 'IDLE':
          for (const source of effects) source.stop()
          effects.clear()
          break
        case 'AWAKENING': play('wake', 0.78); break
        case 'FULLY_CHARGED': play('crest', 0.68); break
        case 'OPENING': play('lift', 0.87); break
        case 'REVEALING': play('reveal', 0.95); break
      }
    }
    const u = chest.unlock
    if (unlock < 0.32 && u >= 0.32) play('clasp', 0.89)
    if (unlock < 0.58 && u >= 0.58) play('clasp', 0.89, 0.91)
    unlock = u
    const level = 0.39 * chest.charge * (1 - u)
    if (level !== previousLevel) {
      current.gain.setTargetAtTime(level, context.currentTime, 0.09)
      previousLevel = level
    }
  }

  async function start() {
    const load = async (name: Track) => {
      const response = await fetch(`/campaign/ember-echo/assets/audio/${name}.flac`, { signal: controller.signal })
      if (!response.ok) throw new Error(`${name}.flac: HTTP ${response.status}`)
      buffers.set(name, await context.decodeAudioData(await response.arrayBuffer()))
    }
    await Promise.all([context.resume(), ...tracks.map(load)])
    if (controller.signal.aborted) return
    const music = play('whispers', 0)
    music.gain.linearRampToValueAtTime(0.57, context.currentTime + 0.55)
    current = play('current', 0)
  }

  function stop() {
    controller.abort()
    master.disconnect()
    void context.close()
  }
  return { start, update, stop }
}
