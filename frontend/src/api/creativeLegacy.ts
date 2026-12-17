import { apiClient } from './client'
import { getAll } from './admin/groups'
import type { Binding } from './admin/mediaService'
import { getAvailable, getUserGroupRates } from './groups'
import { creativeKinds, type CreativeDefault, type CreativeDefaults, type CreativeKind, type CreativeSettings } from './mcp'

// Vite with a legacy server: read the signed-in admin's actual media bindings.
// Keep user-visible groups and the server's ability to save settings separate.
const path = '/admin/media-service/creative'
type Config = { defaults: Record<CreativeKind, CreativeDefault> }
type Match = { order: number[]; models: Record<number, string> }

async function platformDefaults(config: Config, names: Map<number, string>) {
  const defaults: CreativeDefaults = {}
  await Promise.all(creativeKinds.map(async kind => {
    const d = config.defaults[kind]
    if (!d?.enabled) return
    const { data } = await apiClient.post<Match>(path + '/preview', { config, kind, input: {} })
    const candidates = data.order.flatMap(id => {
      const name = names.get(id)
      return name ? [{ name, model: data.models[id] }] : []
    })
    if (candidates.length) defaults[kind] = { ...d, candidates }
  }))
  return defaults
}

export async function completeCreativeSettings(settings: CreativeSettings) {
  const [{ data: { config, bindings } }, groups] = await Promise.all([
    apiClient.get<{ config: Config; bindings?: Binding[] }>(path), getAvailable()
  ])
  const names = new Map(groups.map(g => [g.id, g.name]))
  if (!settings.defaults) settings.defaults = await platformDefaults(config, names).catch(() => undefined)
  if (!bindings?.length || settings.supports_backup_models) return

  const [all, rates] = await Promise.all([getAll(), getUserGroupRates()])
  const byId = new Map(all.map(g => [g.id, g]))
  for (const b of bindings) {
    const g = byId.get(b.group_id)
    const name = names.get(b.group_id)
    if (!b.enabled || !g || !name || g.subscription_type !== 'standard' || !['grok','openai','gemini'].includes(g.platform)) continue
    const images = b.schema_id && b.estimate_kind !== 'video' && (g.platform !== 'gemini' || g.allow_image_generation)
    const videos = b.video_schema_id && g.platform !== 'gemini'
    const models = g.model_allowlist?.enabled ? g.model_allowlist.models : []
    for (const type of ['image', 'video'] as const) {
      const video = type === 'video'
      if (video ? !videos : !images) continue
      const kinds = creativeKinds.filter(k => config.defaults[k]?.enabled && (k === 'video' || k === 'animate') === video)
      const specs = video ? ['480p', '720p', '1080p'] : ['1K', '2K', '4K']
      const current = settings.options.find(o => o.id === g.id && o.type === type)
      const capabilities = current?.capabilities ?? []
      for (const model of models) {
        if (model.includes('*') || capabilities.some(c => c.model === model)) continue
        if (images && videos && /video|^seedance|^veo-|^sora-/i.test(model) !== video) continue
        for (const kind of kinds) for (const spec of specs) capabilities.push({ kind, model, spec })
      }
      if (!current && capabilities.length) {
        const rate = video && g.video_rate_independent ? g.video_rate_multiplier
          : !video && g.image_rate_independent ? g.image_rate_multiplier : rates[g.id] ?? g.rate_multiplier
        settings.options.push({ id: g.id, type, name, rate, capabilities })
      }
    }
  }
}
