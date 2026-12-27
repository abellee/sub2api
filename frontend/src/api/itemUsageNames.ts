import { getAvailable } from './groups'
import { list } from './admin/groups'
import { getLocale } from '@/i18n'

let cached: { key: string; until: number; request: Promise<{ id: number; name: string }[]> } | undefined

export function fetchItemUsageGroupNames(): Promise<{ id: number; name: string }[]> {
  const identity = localStorage.getItem('auth_user') || ''
  const key = `${localStorage.getItem('auth_token') || ''}:${identity}:${getLocale()}`
  if (cached?.key === key && cached.until > Date.now()) return cached.request
  const request = (async () => {
    let admin = false
    try { admin = ['admin', 'developer'].includes(JSON.parse(identity)?.role) } catch { /* Use the user endpoint. */ }
    if (!admin) return (await getAvailable({ excludeExclusive: true })).filter(group => !group.is_exclusive)
    const groups: { id: number; name: string }[] = []
    for (let page = 1; ; page++) {
      const result = await list(page, 100, { is_exclusive: false })
      groups.push(...result.items.filter(group => !group.is_exclusive).map(group => ({ id: group.id, name: group.name })))
      if (page * result.page_size >= result.total || !result.items.length) return groups
    }
  })()
  cached = { key, until: Date.now() + 60000, request }
  void request.catch(() => { if (cached?.request === request) cached = undefined })
  return request
}

export function itemScopeModelName(value: string): string {
  const model = value.replace(/^models\//, '').trim()
  if (!model || /^\d+$/.test(model) || /^[\da-f]{8}-[\da-f-]{27,}$/i.test(model)) return ''
  const prefixes: Record<string, string> = { gpt: 'GPT', claude: 'Claude', gemini: 'Gemini', deepseek: 'DeepSeek', grok: 'Grok', kimi: 'Kimi', qwen: 'Qwen', glm: 'GLM' }
  const match = model.match(/^(gpt|claude|gemini|deepseek|grok|kimi|qwen|glm)-(.+)$/i)
  if (!match) return model
  const suffix = match[2]!.replace(/(?<!\d)([1-9])-(\d)(?=-|$)/g, '$1.$2').split(/[-_]/).map(word => word ? word[0]!.toUpperCase() + word.slice(1) : '').join(' ')
  return `${prefixes[match[1]!.toLowerCase()]}${match[1]!.toLowerCase() === 'gpt' ? '-' : ' '}${suffix}`
}
