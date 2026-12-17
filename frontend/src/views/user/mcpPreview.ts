import type { CreativeOption, CreativePreferences } from '@/api/mcp'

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
  const preferences: CreativePreferences = { version: 0, custom: true, fallback: false, entries: [
    {type:'image',id:1,alias:'日常画图',description:'随手画、日常配图',default:true,models:[]},
    {type:'image',id:2,alias:'精品画图',description:'商业海报、电商主图',default:false,models:[]},
    {type:'image',id:3,alias:'香蕉',description:'参考图编辑',default:false,models:[]},
    {type:'video',id:5,alias:'日常视频',description:'动态短片',default:true,models:[]},
    {type:'video',id:6,alias:'精品视频',description:'产品展示',default:false,models:[]}
  ] }
  return { options, preferences }
}
const sample = previewSettings()
export const previewHistory = sample.preferences.entries.map((f, i) => {
  const o = sample.options.find(o => o.id === f.id)!
  return {app: ['Claude Code','Codex','Cursor'][i%3],created_at:new Date(Date.now()-(i+1)*1440000).toISOString(),model:o.capabilities[0].model,kind:f.type,spec:f.type==='image'?'2K':'720p',alias:f.alias,group:o.name,status:i?'completed':'processing',cost:i?i*0.12:null,url:null}
})
