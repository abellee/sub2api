import { computed, ref, watch, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { userGroupsAPI } from '@/api'
import { getPlatformSpec } from '@/constants/platformCatalog'
import type { AggregateKeyConfig, AggregateProtocol, GroupProtocol } from '@/types'
import type { GroupModels } from '@/api/groups'
import type { KeyGroupOption } from './KeyFormModal.vue'

type Protocol = Exclude<GroupProtocol, ''>
export const protocolNames: Record<Protocol, string> = {
  anthropic: 'Anthropic',
  openai: 'OpenAI',
  google: 'Google'
}
// 分组限制和模型白名单按厂商提供，聚合密钥按客户端调用的接口分别保存选择。
const routes = [
  { id: 'anthropic', provider: 'anthropic', path: '' },
  { id: 'chat_completions', provider: 'openai', path: '/v1/chat/completions' },
  { id: 'responses', provider: 'openai', path: '/v1/responses' },
  { id: 'google', provider: 'google', path: '' }
] as const satisfies ReadonlyArray<{ id: AggregateProtocol; provider: Protocol; path: string }>
type ModelList = GroupModels | 'loading' | 'error'
type Choice = { groupId: number; model: string | null }

// 旧版分组接口只返回模型名，供本地连接旧版后端时预览。
function modelProtocol(group: KeyGroupOption, model: string): Protocol | undefined {
  if (group.requiredProtocol) return group.requiredProtocol
  if (/(?:^|[/:._-])(?:claude|anthropic)/i.test(model)) return 'anthropic'
  if (/(?:^|[/:._-])(?:gemini|gemma|imagen|veo|nano-banana|google)/i.test(model)) return 'google'
  if (/(?:^|[/:._-])(?:openai|gpt|chatgpt|o[134]\b|codex|dall-e|sora|whisper|text-embedding|grok|deepseek|kimi|glm|minimax|qwen)/i.test(model)) return 'openai'
  if (group.platform === 'typesafe') return
  const gateway = getPlatformSpec(group.platform)?.gateway
  if (gateway === 'gemini') return 'google'
  if (gateway === 'openai' || gateway === 'anthropic') return gateway
}

export function useAggregateProtocols(
  groups: Ref<KeyGroupOption[]>,
  defaultGroupId: Ref<number | null>
) {
  const { t } = useI18n()
  const protocolRoutingEnabled = ref(false)
  const lists = ref(new Map<number, ModelList>())
  const choices = ref<Partial<Record<AggregateProtocol, Choice>>>({})

  async function loadModels(id: number) {
    // 每次打开弹窗使用独立缓存，旧请求完成后只会写入原缓存。
    const cache = lists.value
    cache.set(id, 'loading')
    try {
      cache.set(id, await userGroupsAPI.getModels(id))
    } catch {
      cache.set(id, 'error')
    }
  }

  watch([protocolRoutingEnabled, groups], ([enabled, selected]) => {
    for (const { id } of routes) {
      if (!selected.some(group => group.value === choices.value[id]?.groupId)) delete choices.value[id]
    }
    if (!enabled) return
    for (const group of selected) {
      if (!lists.value.has(group.value)) void loadModels(group.value)
    }
  })

  const loadingModels = computed(() => groups.value.some(group => lists.value.get(group.value) === 'loading'))
  const failedGroups = computed(() => groups.value.filter(group => lists.value.get(group.value) === 'error'))
  const aggregateProtocols = computed(() => {
    const candidates = groups.value.map(group => {
      const list = lists.value.get(group.value)
      const byProtocol: Partial<Record<Protocol, string[]>> = {}
      if (list && typeof list === 'object') {
        for (const model of list.models) {
          if (model.includes('*')) continue
          const id = list.providers ? list.providers[model] : modelProtocol(group, model)
          if (id) (byProtocol[id] ??= []).push(model)
        }
      }
      return { group, byProtocol }
    })

    return routes.flatMap(({ id, provider, path }) => {
      const matching = candidates.filter(item => item.byProtocol[provider])
      if (!matching.length) return []
      const choice = choices.value[id]
      const selected = matching.find(item => item.group.value === choice?.groupId)
        ?? matching.find(item => item.group.value === defaultGroupId.value)
        ?? matching[0]
      const groupId = selected.group.value
      const models = selected.byProtocol[provider]!.map(value => ({ value, label: value }))
      const model = choice?.groupId === groupId && models.some(item => item.value === choice.model)
        ? choice.model : null
      return [{
        id, path, provider,
        label: id === 'chat_completions' ? t('keys.aggregateOpenAICompatible')
          : id === 'responses' ? 'Responses' : protocolNames[provider],
        options: matching.map(item => item.group), groupId, models,
        model: model ?? (models.length === 1 ? models[0].value : null)
      }]
    })
  })

  function chooseProtocol(id: AggregateProtocol, groupId: number, model: string | null = null) {
    choices.value[id] = { groupId, model }
  }

  function resetProtocols(saved?: AggregateKeyConfig['protocols']) {
    lists.value = new Map()
    choices.value = {}
    protocolRoutingEnabled.value = !!saved && Object.keys(saved).length > 0
    for (const { id } of routes) {
      const route = saved?.[id]
      if (route) chooseProtocol(id, route.group_id, route.default_model)
    }
  }

  return { protocolRoutingEnabled, aggregateProtocols, loadingModels, failedGroups, loadModels, chooseProtocol, resetProtocols }
}
