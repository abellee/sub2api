export const imageTiers = ['1K', '2K', '4K', '8K'] as const
type Rule = { model: string; size: typeof imageTiers[number]; target: string }
type Mode = 'off' | 'auto' | 'custom'
export type ImageRouting = { mode: Mode; rules: Rule[] }

export function supportsImageRouting(platform: string, type: string) {
  return type === 'apikey' || ['openai', 'grok', 'antigravity', 'gemini'].includes(platform)
}

export function defaultImageMode(platform: string, type: string): Mode {
  return platform === 'gemini' && type === 'apikey' ? 'auto' : 'off'
}

export function readImageRouting(platform: string, type: string, extra?: Record<string, unknown>): ImageRouting {
  const saved = extra?.image_model_routing as ImageRouting | undefined
  return {
    mode: saved?.mode ?? defaultImageMode(platform, type),
    rules: saved?.rules?.map(rule => ({ ...rule })) ?? []
  }
}

export function imageRoutingError(config: ImageRouting) {
  if (config.mode !== 'custom') return
  if (!config.rules.length) return 'incomplete'
  const seen = new Set<string>()
  for (const rule of config.rules) {
    if (!rule.model.trim() || !rule.target.trim()) return 'incomplete'
    const key = JSON.stringify([rule.model.trim(), rule.size])
    if (seen.has(key)) return 'duplicate'
    seen.add(key)
  }
}

export function imageRoutingPayload(config: ImageRouting) {
  if (config.mode !== 'custom') return { mode: config.mode }
  return {
    mode: config.mode,
    rules: config.rules.map(({ model, size, target }) => ({ model: model.trim(), size, target: target.trim() }))
  }
}
