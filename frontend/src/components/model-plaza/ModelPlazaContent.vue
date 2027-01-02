<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { createReusableTemplate, useElementSize, useScroll } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { modelPlazaAPI, type ModelPlazaGroup } from '@/api/modelPlaza'
import { getAvailable, getCategories, type GroupCategorySnapshot } from '@/api/groups'
import { extractApiErrorMessage } from '@/utils/apiError'
import PlazaPricingInfo from './PlazaPricingInfo.vue'
import Select from '@/components/common/Select.vue'
import ModelIcon from '@/components/common/ModelIcon.vue'
import NewGroupBadge from '@/components/common/NewGroupBadge.vue'
import { useNewGroupIds } from '@/composables/useNewGroupIds'
import { modelPlazaProviderForGroup } from './modelPlaza'
import PlazaGroupSection from '@/components/modelPlaza/PlazaGroupSection.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { keysAPI } from '@/api/keys'
import { useClipboard } from '@/composables/useClipboard'
import { useAppStore } from '@/stores/app'
import { maskApiKey } from '@/utils/maskApiKey'

type Language = 'zh' | 'en'

const props = withDefaults(defineProps<{
  variant?: 'console' | 'home'
  language?: Language
  authenticated?: boolean
  initialGroupId?: number
}>(), { variant: 'console' })
const signedIn = computed(() => props.variant === 'console' || props.authenticated)
const emit = defineEmits<{ timestamp: [label: string] }>()
const { locale } = useI18n()
const groups = ref<ModelPlazaGroup[]>([])
const newGroupIds = useNewGroupIds(groups)
const categorySnapshot = ref<GroupCategorySnapshot>({ categories: [], assignments: {} })
const selectedCategory = ref<string | null>(null)
const selectedProvider = ref<string>('all')
const sidebar = ref<HTMLElement | null>(null)
const providerGrid = ref<HTMLElement | null>(null)
const providerBar = ref<HTMLElement | null>(null)
const { y: sidebarScroll } = useScroll(sidebar)
const { height: gridHeight } = useElementSize(providerGrid)
const { height: barHeight } = useElementSize(providerBar)
const compactProviders = computed(() => sidebarScroll.value > 0 && sidebarScroll.value >= gridHeight.value - barHeight.value)
const [DefineProviderButtons, ProviderButtons] = createReusableTemplate<{ dataCompact: boolean }>()
const selectedGroup = ref(props.initialGroupId)
const query = ref('')
const loading = ref(true)
const error = ref('')
const updatedAt = ref<Date | null>(null)
const creatingKey = ref(false)
const createdKey = ref('')
const showCreatedKey = ref(false)
const { copyToClipboard } = useClipboard()
const appStore = useAppStore()
const language = computed<Language>(() => props.language ?? (locale.value.startsWith('zh') ? 'zh' : 'en'))
const text = computed(() => language.value === 'zh' ? {
  updated: '数据更新时间',
  connecting: '正在连接...',
  pending: '等待接口返回',
  placeholder: '搜索模型、系列或分组',
  clear: '清空搜索',
  provider: '模型厂商',
  category: '分组分类',
  allCategories: '全部分类',
  noGroupsForProvider: '该厂商暂无可展示的分组',
  groups: '个分组',
  createKey: '创建密钥',
  creatingKey: '创建中…',
  keyCreated: '密钥已创建',
  keyCopy: '复制密钥',
  keyCopied: '密钥已复制',
  keyNameSuffix: '密钥',
  retry: '重新加载',
  failed: '暂时无法加载模型价格',
  empty: '没有符合条件的模型',
  emptyHint: '请更换分组或搜索关键词。',
} : {
  updated: 'Data updated',
  connecting: 'Connecting...',
  pending: 'Waiting for response',
  placeholder: 'Search models, series or groups',
  clear: 'Clear search',
  provider: 'Model provider',
  category: 'Group category',
  allCategories: 'All categories',
  noGroupsForProvider: 'No groups are available for this provider',
  groups: 'groups',
  createKey: 'Create key',
  creatingKey: 'Creating…',
  keyCreated: 'Key created',
  keyCopy: 'Copy key',
  keyCopied: 'Key copied',
  keyNameSuffix: 'key',
  retry: 'Retry',
  failed: 'Model pricing is temporarily unavailable',
  empty: 'No matching models',
  emptyHint: 'Try another group or search term.',
})

function compareGroups(a: ModelPlazaGroup, b: ModelPlazaGroup): number {
  // 后台分类按降序，分类内分组按升序，未分类排在最后。
  return (b.category_sort_order ?? Number.MIN_SAFE_INTEGER) - (a.category_sort_order ?? Number.MIN_SAFE_INTEGER)
    || (a.sort_order ?? 0) - (b.sort_order ?? 0)
    || a.id - b.id
}

const sections = computed(() => {
  const { categories, assignments } = categorySnapshot.value
  const ordered = [...categories]
    .sort((a, b) => (b.sort_order ?? 0) - (a.sort_order ?? 0))
    .map(({ id, name }) => ({ id, name, groups: [] as ModelPlazaGroup[] }))
  const byId = new Map(ordered.map(section => [section.id, section]))
  const other = { id: '__uncategorized__', name: categories.length ? (language.value === 'zh' ? '未分类' : 'Other groups') : (language.value === 'zh' ? '全部分组' : 'All groups'), groups: [] as ModelPlazaGroup[] }
  for (const group of [...groups.value].sort(compareGroups)) {
    const section = byId.get(assignments[String(group.id)]) ?? other
    section.groups.push(group)
  }
  return [...ordered, other].filter(section => section.groups.length)
})
const categoryOptions = computed(() => [
  { value: null, label: text.value.allCategories },
  ...sections.value.map(({ id, name }) => ({ value: id, label: name })),
])
const selectedSections = computed(() => selectedCategory.value === null
  ? sections.value
  : sections.value.filter(section => section.id === selectedCategory.value))
const providers = computed(() => [...new Set(selectedSections.value.flatMap(section =>
  section.groups.map(modelPlazaProviderForGroup)
))].sort())

// 切换分类时保留仍可用的厂商，避免旧选择把新分类筛空。
watch(selectedCategory, () => {
  if (!providers.value.includes(selectedProvider.value)) selectedProvider.value = 'all'
})

const sidebarGroups = computed(() => {
  const term = query.value.trim().toLowerCase()
  return selectedSections.value.map(section => {
    const matches: ModelPlazaGroup[] = []
    for (const group of section.groups) {
      const provider = modelPlazaProviderForGroup(group)
      if (selectedProvider.value !== 'all' && provider !== selectedProvider.value) continue
      if (!term || group.name.toLowerCase().includes(term) || providerLabel(provider).toLowerCase().includes(term)) {
        matches.push(group)
        continue
      }
      const models = group.models.filter(model =>
        model.name.toLowerCase().includes(term) || model.series?.toLowerCase().includes(term)
      )
      if (models.length) matches.push({ ...group, models })
    }
    return { ...section, groups: matches }
  }).filter(section => section.groups.length)
})
const visibleGroups = computed(() => sidebarGroups.value.flatMap(category => category.groups))
const displayedGroup = computed(() => visibleGroups.value.find(group => group.id === selectedGroup.value) ?? visibleGroups.value[0])

watch([selectedCategory, selectedProvider, query], () => {
  if (!sidebar.value) return
  sidebar.value.scrollTop = compactProviders.value ? gridHeight.value - barHeight.value : 0
}, { flush: 'post' })

function toggleProvider(provider: string): void {
  selectedProvider.value = selectedProvider.value === provider ? 'all' : provider
}

async function createKeyForGroup(group: ModelPlazaGroup): Promise<void> {
  if (creatingKey.value) return
  creatingKey.value = true
  try {
    const keyName = `${group.name} ${text.value.keyNameSuffix}`
    const result = await keysAPI.create(keyName, group.id)
    createdKey.value = result.key
    showCreatedKey.value = true
    appStore.showSuccess(text.value.keyCreated)
  } catch (createError) {
    appStore.showError(extractApiErrorMessage(createError, language.value === 'zh' ? '密钥创建失败' : 'Failed to create key'))
  } finally {
    creatingKey.value = false
  }
}

function closeCreatedKey(): void {
  showCreatedKey.value = false
  createdKey.value = ''
}

const updatedLabel = computed(() => {
  if (loading.value) return text.value.connecting
  if (!updatedAt.value) return text.value.pending
  return updatedAt.value.toLocaleString(language.value === 'zh' ? 'zh-CN' : 'en-US', { hour12: false })
})

function providerLabel(provider: string) { return ({ anthropic: 'Claude', openai: 'OpenAI', gemini: 'Gemini', google: 'Gemini', grok: 'Grok', deepseek: 'DeepSeek', kimi: 'Kimi', moonshot: 'Kimi', zhipu: '智谱 GLM', glm: '智谱 GLM', minimax: 'MiniMax', doubao: '豆包' } as Record<string, string>)[provider] ?? provider }
function formatRate(value: number) { return `${Number(value).toFixed(4).replace(/\.?0+$/, '')}x` }

// 公开接口只提供当前可见分组的分类信息。
function visibleCategories(items: ModelPlazaGroup[]): GroupCategorySnapshot {
  const categories = new Map<string, GroupCategorySnapshot['categories'][number]>()
  const assignments: Record<string, string> = {}
  for (const group of items) {
    if (!group.category_id || !group.category_name) continue
    categories.set(group.category_id, { id: group.category_id, name: group.category_name, sort_order: group.category_sort_order })
    assignments[group.id] = group.category_id
  }
  return { categories: [...categories.values()], assignments }
}

// 旧版广场接口没有创建时间。仅在控制台补齐已有分组的时间，不阻塞价格展示。
async function loadGroupCreationDates() {
  const available = await getAvailable().catch(() => [])
  const dates = new Map(available.map(group => [group.id, group.created_at]))
  for (const group of groups.value) {
    group.created_at ??= dates.get(group.id)
  }
}

async function loadData() {
  loading.value = true
  error.value = ''
  try {
    const plaza = await modelPlazaAPI.getModelPlaza()
    const snapshot = visibleCategories(plaza.groups)
    categorySnapshot.value = signedIn.value && !snapshot.categories.length
      ? await getCategories().catch(() => snapshot)
      : snapshot
    groups.value = plaza.groups
    if (signedIn.value && groups.value.length && !groups.value[0].created_at) {
      void loadGroupCreationDates()
    }
    updatedAt.value = new Date()
  } catch (loadError) {
    error.value = extractApiErrorMessage(loadError, text.value.failed)
    groups.value = []
  } finally {
    loading.value = false
  }
}
const timestamp = computed(() => text.value.updated + ' ' + updatedLabel.value)
watch(timestamp, label => emit('timestamp', label), { immediate: true })
onMounted(loadData)
</script>

<template>
  <section class="model-plaza" :class="`model-plaza--${variant}`">
    <DefineProviderButtons v-slot="{ dataCompact: compact }">
      <div role="radiogroup" :aria-label="text.provider" :class="compact ? 'model-plaza__provider-strip' : 'model-plaza__console-providers'">
        <button
          v-for="provider in providers" :key="provider" type="button" role="radio"
          :aria-label="providerLabel(provider)" :title="providerLabel(provider)"
          :aria-checked="selectedProvider === provider"
          :class="{ 'model-plaza__console-provider': !compact, active: selectedProvider === provider }"
          @click="toggleProvider(provider)"
        >
          <ModelIcon :model="provider" :data-provider="provider" :size="compact ? '12px' : '19px'"
            :class="compact ? 'model-plaza__provider-strip-logo' : 'model-plaza__console-provider-logo'" aria-hidden="true" />
          <span v-if="!compact" class="model-plaza__console-provider-name">{{ providerLabel(provider) }}</span>
        </button>
      </div>
    </DefineProviderButtons>
    <PlazaPricingInfo v-if="variant === 'home'" class="model-plaza__updated" :timestamp="timestamp" :language="language" />
    <div class="model-plaza__console-toolbar" :class="{ 'has-categories': sections.length > 1 }">
      <Select
        v-if="sections.length > 1"
        v-model="selectedCategory"
        class="model-plaza__category-filter"
        :class="{ 'is-selected': selectedCategory !== null }"
        :aria-label="text.category"
        :options="categoryOptions"
        clearable
      >
        <template #selected="{ option }">
          <span class="model-plaza__category-value">
            <Icon name="filter" size="sm" aria-hidden="true" />
            <span>{{ option?.label }}</span>
          </span>
        </template>
      </Select>
      <div class="model-plaza__search-wrap">
        <svg class="model-plaza__search-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/></svg>
        <input v-model="query" class="model-plaza__search" type="search" role="searchbox" inputmode="search" :placeholder="text.placeholder" autocomplete="off">
        <button v-if="query" class="model-plaza__clear" type="button" :title="text.clear" :aria-label="text.clear" @click="query = ''"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="m18 6-12 12M6 6l12 12"/></svg></button>
      </div>
    </div>

    <div class="model-plaza__console-layout">
      <aside ref="sidebar" class="model-plaza__console-sidebar" :class="{ 'is-compact': compactProviders }" :aria-label="text.provider">
        <div ref="providerGrid" class="model-plaza__provider-grid" :inert="compactProviders">
          <div class="model-plaza__console-provider-heading">
            <p class="model-plaza__console-heading">{{ text.provider }}</p>
            <small class="model-plaza__console-group-count">{{ visibleGroups.length }} {{ text.groups }}</small>
          </div>
          <ProviderButtons :data-compact="false" />
        </div>
        <div ref="providerBar" class="model-plaza__provider-anchor">
          <Transition name="provider-strip">
            <ProviderButtons v-if="compactProviders" :data-compact="true" />
          </Transition>
        </div>
        <div v-for="category in sidebarGroups" :key="category.id" class="model-plaza__console-category">
          <p class="model-plaza__console-category-heading"><span aria-hidden="true"></span>{{ category.name }}</p>
          <button v-for="group in category.groups" :key="group.id" type="button" class="sidebar-link model-plaza__console-group" :class="{ 'sidebar-link-active': displayedGroup?.id === group.id }" :title="group.name" @click="selectedGroup = group.id">
            <NewGroupBadge v-if="newGroupIds.has(group.id)" />
            <ModelIcon :model="modelPlazaProviderForGroup(group)" size="16px" class="model-plaza__console-group-logo" aria-hidden="true" />
            <span class="model-plaza__console-group-name">{{ group.name }}</span><small>{{ formatRate(group.user_rate_multiplier ?? group.rate_multiplier) }}</small>
          </button>
        </div>
        <p v-if="!loading && !visibleGroups.length" class="model-plaza__no-groups">{{ query ? text.empty : text.noGroupsForProvider }}</p>
      </aside>

      <section :key="displayedGroup?.id" class="model-plaza__console-detail" :aria-label="displayedGroup?.name">
        <div v-if="loading" class="model-plaza__loading"><span></span></div>
        <div v-else-if="error" class="model-plaza__state"><strong>{{ text.failed }}</strong><span>{{ error }}</span><button type="button" @click="loadData">{{ text.retry }}</button></div>
        <div v-else-if="!displayedGroup || displayedGroup.models.length === 0" class="model-plaza__state"><strong>{{ text.empty }}</strong><span>{{ text.emptyHint }}</span></div>
        <template v-else>
          <div class="model-plaza__console-price-frame">
            <div class="model-plaza__console-table-heading">
              <div class="model-plaza__console-detail-title">
                <ModelIcon :model="modelPlazaProviderForGroup(displayedGroup)" :data-provider="modelPlazaProviderForGroup(displayedGroup)" size="22px" aria-hidden="true" />
                <h2>{{ displayedGroup.name }}</h2>
              </div>
              <button v-if="variant === 'console'" type="button" class="model-plaza__create-key" :disabled="creatingKey" @click="createKeyForGroup(displayedGroup)">
                <Icon name="plus" size="sm" />{{ creatingKey ? text.creatingKey : text.createKey }}
              </button>
            </div>
            <PlazaGroupSection :group="displayedGroup" dialog />
          </div>
        </template>
      </section>
    </div>
    <BaseDialog v-if="variant === 'console'" :show="showCreatedKey" :title="text.keyCreated" width="normal" @close="closeCreatedKey">
      <div class="model-plaza__created-key-panel">
        <p>{{ language === 'zh' ? '后续可在 API 密钥页面查看此密钥。' : 'You can find this key later on the API Keys page.' }}</p>
        <div class="model-plaza__created-key-row">
          <code>{{ maskApiKey(createdKey) }}</code>
          <button type="button" class="model-plaza__created-key-copy" @click="copyToClipboard(createdKey, text.keyCopied)"><Icon name="clipboard" size="sm" />{{ text.keyCopy }}</button>
        </div>
      </div>
    </BaseDialog>
  </section>
</template>

<style scoped>
.model-plaza{
  --plaza-columns:clamp(278px,29%,312px) minmax(0,1fr);
  --plaza-gap:20px;
  width:100%;min-width:0;color:var(--mp-text)
}
.model-plaza *{box-sizing:border-box}
.model-plaza :is(button,input){font-family:inherit}
.model-plaza__console-group:hover{background-color:var(--tf-console-hover)}
.model-plaza__console-group.sidebar-link-active{color:var(--tf-console-active-ink);background:var(--tf-console-active-bg);box-shadow:inset 0 0 0 1px rgb(137 155 255 / 18%)}
.model-plaza__console-toolbar{margin-bottom:16px}
.model-plaza__console-toolbar.has-categories,.model-plaza__console-layout{
  display:grid;grid-template-columns:var(--plaza-columns);gap:var(--plaza-gap)
}
.model-plaza__category-filter{min-width:0}
.model-plaza__category-filter :deep(.select-trigger){
  height:48px;border:1px solid var(--mp-line-strong);border-radius:12px;padding:0 14px;
  background:var(--mp-bg);color:var(--mp-text);font-size:13px;font-weight:500
}
.model-plaza__category-filter.is-selected :deep(.select-trigger),
.model-plaza__category-filter :deep(.select-trigger:is(:hover,:focus-visible,.select-trigger-open)){
  border-color:var(--mp-accent);color:var(--mp-accent)
}
.model-plaza__category-value{display:flex;align-items:center;gap:10px}
.model-plaza__category-value svg{flex:none;color:var(--mp-accent)}
.model-plaza__category-value span{overflow:hidden;white-space:nowrap;text-overflow:ellipsis}
@media (min-width:761px) {
  .model-plaza--console{grid-template-rows:auto minmax(0,1fr)}
  .model-plaza--home{grid-template-rows:auto auto minmax(0,1fr)}
  .model-plaza{display:grid;grid-template-columns:minmax(0,1fr);min-height:0}
  .model-plaza__console-layout{grid-template-rows:minmax(0,1fr);min-height:min(200px,50dvh)}
  .model-plaza__console-sidebar,.model-plaza__console-detail{overscroll-behavior-y:contain}
}
.model-plaza__console-sidebar,.model-plaza__console-detail{
  min-width:0;min-height:0;overflow-y:auto;
  scrollbar-width:thin;scrollbar-color:var(--mp-line-strong) transparent;
}
.model-plaza__console-sidebar{
  --provider-bar-height:46px;
  padding:0 12px 12px;border:1px solid var(--mp-line-strong);border-radius:12px;background:var(--mp-bg);
  scroll-padding-top:calc(var(--provider-bar-height) + 34px);
}
.model-plaza__console-provider-heading{display:flex;align-items:center;justify-content:space-between;gap:8px;padding-top:12px;margin-bottom:8px}
.model-plaza__console-heading{margin:0;color:var(--mp-muted);font-size:11px;font-weight:700;letter-spacing:.06em}
/* 收起时保留网格占位，避免滚动高度突变把列表推回顶部。 */
.model-plaza__provider-grid{transition:opacity .18s,transform .22s;transform-origin:bottom center}
.model-plaza__provider-grid[inert]{opacity:0;transform:scale(.88)}
.model-plaza__provider-anchor{
  position:sticky;top:0;z-index:3;height:var(--provider-bar-height);
  margin-top:calc(-1 * var(--provider-bar-height));pointer-events:none;
}
.model-plaza__provider-strip{
  display:flex;align-items:center;justify-content:space-evenly;gap:0;height:100%;overflow:hidden;
  background:var(--mp-bg);border-bottom:1px solid var(--mp-line-strong);pointer-events:auto;
}
.model-plaza__provider-strip button{
  display:grid;place-items:center;flex:1 1 0;min-width:0;max-width:none;height:24px;border-radius:7px;
  border:1px solid transparent;background:transparent;
}
.model-plaza__provider-strip button:hover{border-color:var(--mp-line-strong)}
.model-plaza__provider-strip button[aria-checked=true]{border-color:var(--mp-accent);background:var(--mp-accent-soft)}
.provider-strip-enter-active,.provider-strip-leave-active{transition:opacity .18s,transform .22s var(--studio-ease,ease)}
.provider-strip-enter-from,.provider-strip-leave-to{opacity:0;transform:translateY(6px) scale(.92)}
@media (prefers-reduced-motion:reduce){
  .model-plaza__provider-grid,.provider-strip-enter-active,.provider-strip-leave-active{transition:none}
}
.model-plaza__console-providers{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:6px;padding-bottom:14px;border-bottom:1px solid var(--mp-line-strong)}
.model-plaza__console-provider{position:relative;display:flex;min-width:0;min-height:46px;align-items:center;justify-content:flex-start;gap:8px;padding:7px 9px;border:1px solid var(--mp-line);border-radius:9px;color:var(--mp-muted);background:transparent;cursor:pointer;transition:background-color .15s,border-color .15s,color .15s}
.model-plaza__console-provider:hover{border-color:var(--mp-line-strong);color:var(--mp-text)}
.model-plaza__console-provider.active{border-color:var(--mp-accent);background:var(--mp-accent-soft);color:var(--mp-text)}
.dark .model-plaza .model-icon:is([data-provider="kimi"],[data-provider="moonshot"],[data-provider="zhipu"],[data-provider="glm"]){filter:invert(1)}
.model-plaza__console-provider:focus-visible,.model-plaza__provider-strip button:focus-visible{outline:2px solid var(--mp-accent);outline-offset:-2px}
.model-plaza__console-provider-logo{display:grid;width:28px;height:28px;flex:none;place-items:center;border-radius:7px;background:transparent;color:currentColor}
.model-plaza__console-provider-logo.model-icon-fallback{background:transparent;color:var(--mp-accent);font-size:14px!important}
.model-plaza__provider-strip-logo{display:grid;width:16px;height:16px;flex:none;place-items:center;border-radius:0;background:transparent}
.model-plaza__console-provider-name{max-width:100%;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:11px;font-weight:600}
.model-plaza__console-group small{color:var(--mp-muted);font-size:10px;font-variant-numeric:tabular-nums}
.model-plaza__console-category{padding-top:8px}
.model-plaza__console-category-heading{position:sticky;top:-1px;z-index:2;display:flex;align-items:center;gap:7px;margin:0;padding:9px 8px 7px;color:var(--mp-muted);background:var(--mp-bg);font-size:11px;font-weight:700;letter-spacing:.04em}
.model-plaza__console-sidebar.is-compact .model-plaza__console-category-heading{top:var(--provider-bar-height)}
.model-plaza__console-category-heading span{width:3px;height:13px;border-radius:2px;background:var(--mp-accent)}
.model-plaza__console-group{width:100%;min-width:0;min-height:36px;justify-content:flex-start;gap:9px;margin:1px 0;padding:7px 10px;border-radius:9px;font-size:13px;text-align:left}
.model-plaza__console-group-logo{flex:none;color:inherit;background:none}
.model-plaza__console-group:has(> .new-group-badge){position:relative;padding-top:16px;padding-bottom:5px}
.model-plaza__console-group-logo :deep(path){fill:currentColor}
.model-plaza :deep(.model-icon path[fill="#000000"]){fill:currentColor}
.model-plaza__console-group-name{min-width:0;flex:1;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.model-plaza__console-group small{flex:none}
.model-plaza__console-group-count{color:var(--mp-muted);font-size:11px;font-weight:600}
.model-plaza__console-detail{scrollbar-gutter:stable}
.model-plaza__console-table-heading{display:flex;min-height:56px;align-items:center;justify-content:space-between;gap:12px;padding:9px 12px;border-bottom:1px solid var(--mp-line-strong);background:var(--mp-subtle)}
.model-plaza__console-detail-title{display:flex;min-width:0;align-items:center;gap:10px;color:var(--mp-text)}
.model-plaza__console-detail-title svg{flex:none}
.model-plaza__console-detail-title h2{min-width:0;margin:0;overflow-wrap:anywhere;font-size:16px;font-weight:700;line-height:1.35}
.model-plaza__create-key,.model-plaza__created-key-copy{text-decoration:none;display:inline-flex;min-height:44px;align-items:center;justify-content:center;gap:7px;padding:12px 16px;border:0;border-radius:10px;color:#fff;background:#536eff;font-size:12px;font-weight:500;white-space:nowrap;cursor:pointer;transition:filter .15s,opacity .15s}
.model-plaza__create-key:hover:not(:disabled),.model-plaza__created-key-copy:hover{filter:brightness(1.08)}
.model-plaza__create-key:disabled{opacity:.65;cursor:wait}
.model-plaza__console-price-frame{--key-form-surface:var(--mp-bg);overflow:clip;border:1px solid var(--mp-line-strong);border-radius:10px;background:var(--mp-bg)}
.model-plaza__console-price-frame :deep(.pricing-dialog-group > header){padding:12px 14px}
.model-plaza__console-detail :deep(.pricing-dialog-group){--key-form-ink:var(--mp-text);--key-form-muted:var(--mp-muted);--key-form-line:var(--mp-line-strong);--key-form-field:var(--mp-subtle);--key-form-haze:var(--mp-accent-soft);border:0;border-radius:0}
.model-plaza__created-key-panel{padding:2px 0;color:var(--key-form-ink)}
.model-plaza__created-key-panel p{margin:0 0 12px;color:var(--key-form-muted);font-size:13px;line-height:1.5}
.model-plaza__created-key-row{display:flex;min-width:0;align-items:center;gap:8px}
:global(.modal-content:has(.model-plaza__created-key-panel)){--key-form-surface:#fff;--key-form-field:#f7f8fc;--key-form-ink:#20273e;--key-form-muted:#69748d;--key-form-line:#dce2f0;--key-form-haze:#536de512;--checkin-accent:#536eff;border:1px solid var(--key-form-line);border-radius:16px;background:var(--key-form-surface);color:var(--key-form-ink)}
:global(html.dark .modal-content:has(.model-plaza__created-key-panel)){--key-form-surface:#1b1e32;--key-form-field:#15192b;--key-form-ink:#e9edfa;--key-form-muted:#a0abc4;--key-form-line:#353d58;--key-form-haze:#6f84ed16;--checkin-accent:#9aabff}
:global(.modal-content:has(.model-plaza__created-key-panel) .modal-header){border-bottom:1px solid var(--key-form-line)}
:global(.modal-content:has(.model-plaza__created-key-panel) .modal-footer){display:none}
:global(.modal-content:has(.model-plaza__created-key-panel) .modal-title){color:var(--key-form-ink)}
.model-plaza__created-key-row code{min-width:0;flex:1;overflow-wrap:anywhere;padding:10px;border:1px solid var(--key-form-line);border-radius:10px;color:var(--key-form-ink);background:var(--key-form-field);font-size:14px;text-align:left}
.model-plaza__created-key-copy{flex:none}
:global(html.dark .model-plaza__create-key),:global(html.dark .model-plaza__created-key-copy){color:#161b33;background:#9aabff}
@media(max-width:760px){
  .model-plaza{--plaza-columns:minmax(0,1fr);--plaza-gap:14px}
  .model-plaza__console-toolbar.has-categories{gap:8px}
  .model-plaza__category-filter :deep(.select-trigger){height:44px}
  .model-plaza__console-sidebar{max-height:min(44dvh,400px)}
  .model-plaza__console-detail{max-height:75dvh;scrollbar-gutter:auto}
  .model-plaza__console-providers{grid-template-columns:repeat(2,minmax(0,1fr));gap:5px}
  .model-plaza__console-provider{min-height:44px;padding-inline:7px}
  .model-plaza__console-provider-logo{width:26px;height:26px}
  .model-plaza__provider-strip-logo{width:12px;height:12px}
  .model-plaza__console-table-heading{align-items:flex-start}
  .model-plaza__console-detail-title h2{font-size:16px}
}

.model-plaza__updated{margin-bottom:12px}
.model-plaza__search-wrap{position:relative;min-width:0}
.model-plaza__search-icon{position:absolute;left:14px;top:50%;width:18px;height:18px;color:var(--mp-muted);transform:translateY(-50%);pointer-events:none}
.model-plaza__search{width:100%;height:48px;padding:0 44px 0 42px;border:1px solid var(--mp-line-strong);border-radius:12px;outline:none;color:var(--mp-text);background:var(--mp-bg);font-size:12px}
.model-plaza__search:focus{border-color:var(--mp-accent);box-shadow:0 0 0 3px color-mix(in srgb,var(--mp-accent) 16%,transparent)}
.model-plaza__search::placeholder{color:var(--mp-muted)}
.model-plaza__clear{position:absolute;right:7px;top:50%;display:flex;width:30px;height:30px;padding:0;align-items:center;justify-content:center;border:0;border-radius:5px;color:var(--mp-muted);background:transparent;line-height:0;transform:translateY(-50%);cursor:pointer}
.model-plaza__clear:hover{color:var(--mp-text);background:var(--mp-subtle)}
.model-plaza__clear svg{display:block;width:16px;height:16px;flex:none}
.model-plaza__loading{height:250px;overflow:hidden;border:1px solid var(--mp-line);border-radius:8px;background:var(--mp-bg)}
.model-plaza__loading span{display:block;width:34%;height:2px;background:var(--mp-accent);animation:mp-loading 1s infinite ease-in-out}
@keyframes mp-loading{from{transform:translateX(-110%)}to{transform:translateX(310%)}}
.model-plaza__state{display:grid;min-height:250px;padding:30px;place-items:center;align-content:center;border:1px dashed var(--mp-line-strong);border-radius:8px;color:var(--mp-muted);background:var(--mp-bg);text-align:center}
.model-plaza__state strong{color:var(--mp-text);font-size:14px}
.model-plaza__state span{max-width:420px;margin-top:8px;font-size:12px;line-height:1.7}
.model-plaza__state button{margin-top:16px;padding:8px 13px;border:1px solid var(--mp-line-strong);border-radius:6px;color:var(--mp-text);background:var(--mp-bg);cursor:pointer}
.model-plaza__no-groups{padding:24px 12px;border:1px dashed var(--mp-line-strong);color:var(--mp-muted);font-size:12px;text-align:center}
</style>
