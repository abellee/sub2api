import { creativeKinds, type CreativeDefault, type CreativeDefaults, type CreativeKind, type CreativeOption, type CreativePreferences } from '@/api/mcp'
import { apiClient } from '@/api/client'
import { getAvailable } from '@/api/groups'

// Use the server's read-only matching preview while Vite points to an older API.
export async function previewPlatformDefaults(): Promise<CreativeDefaults> {
  const path = '/admin/media-service/creative'
  type Config = { defaults: Record<CreativeKind, CreativeDefault> }
  type Match = { order: number[]; models: Record<number, string> }
  const [{ data: { config } }, groups] = await Promise.all([
    apiClient.get<{ config: Config }>(path), getAvailable()
  ])
  const names = new Map(groups.map(group => [group.id, group.name]))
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

export function previewSettings() {
  const options: CreativeOption[] = [
    { id: 1, name: 'GPT Image 普惠组', model: 'gpt-image-2', rate: 0.5 },
    { id: 2, name: 'GPT Image 官方组', model: 'gpt-image-2', rate: 1 },
    { id: 3, name: 'Gemini 创意组', model: 'Nano Banana Pro', rate: 0.8 },
    { id: 4, name: 'GPT Image 高速组', model: 'gpt-image-2', rate: 1.2 },
    { id: 5, name: 'Grok 视频标准组', model: 'grok-imagine-video', rate: 0.6 },
    { id: 6, name: 'Grok 视频官方组', model: 'grok-imagine-video', rate: 1 },
    { id: 7, name: 'Grok 视频高速组', model: 'grok-imagine-video', rate: 1.5 }
  ].map(({ id, name, model, rate }) => {
    const video = id >= 5
    return { id, name, rate, type: video ? 'video' : 'image', capabilities: (video ? ['video','animate'] : ['image','edit']).flatMap(kind => (video ? ['480p','720p','1080p'] : ['1K','2K','4K']).map(spec => ({ kind, spec, model }))) }
  })
  for (const group of options.filter(o => [1, 2, 4].includes(o.id))) {
    group.capabilities.push(...group.capabilities.map(c => ({ ...c, model: 'gpt-image-2.5-flare' })))
  }
  const videoGroup = options.find(o => o.id === 6)!
  videoGroup.capabilities.push(...videoGroup.capabilities.map(c => ({ ...c, model: 'grok-imagine-video-1.5' })))
  const preferences: CreativePreferences = { version: 0, custom: true, entries: [
    {type:'image',id:1,alias:'日常画图',preferred_model:'gpt-image-2',description:'随手画、日常配图',default:true},
    {type:'image',id:2,alias:'精品画图',description:'商业海报、电商主图',default:false},
    {type:'image',id:3,alias:'香蕉',description:'参考图编辑',default:false},
    {type:'video',id:5,alias:'日常视频',description:'动态短片',default:true},
    {type:'video',id:6,alias:'精品视频',description:'产品展示',default:false}
  ] }
  const candidate = (id: number) => {
    const group = options.find(o => o.id === id)!
    return { name: group.name, model: group.capabilities[0].model }
  }
  const defaults: CreativeDefaults = {
    image: { enabled: true, model: 'gpt-image-2', spec: '2K', count: 1, duration: 0, ratio: '1:1', failover: true, candidates: [candidate(1), candidate(2), candidate(3)] },
    edit: { enabled: true, model: 'Nano Banana Pro', spec: '4K', count: 2, duration: 0, ratio: '', failover: false, candidates: [candidate(3)] },
    video: { enabled: true, model: 'grok-imagine-video', spec: '720p', count: 0, duration: 5, ratio: '16:9', failover: true, candidates: [candidate(5), candidate(6)] },
    animate: { enabled: true, model: 'grok-imagine-video', spec: '1080p', count: 0, duration: 8, ratio: '9:16', failover: true, candidates: [candidate(7)] }
  }
  return { options, preferences, defaults, supports_group_backups: true, supports_backup_models: true, supports_preferred_model: true,
    platform_models: { image: ['gpt-image-2', 'gpt-image-2.5-flare'], video: ['grok-imagine-video'] } }
}
const sample = previewSettings()
export const previewHistory = sample.preferences.entries.map((f, i) => {
  const o = sample.options.find(o => o.id === f.id)!
  return {app: ['Claude Code','Codex','Cursor'][i%3],created_at:new Date(Date.now()-(i+1)*1440000).toISOString(),model:o.capabilities[0].model,kind:f.type,spec:f.type==='image'?'2K':'720p',alias:f.alias,group:o.name,status:i?'completed':'processing',cost:i?i*0.12:null,url:null}
})
