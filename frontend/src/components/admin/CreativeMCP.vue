<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiClient } from '@/api/client'
import { getAll } from '@/api/admin/groups'
import type { Binding } from '@/api/admin/mediaService'
import type { AdminGroup } from '@/types'

const kinds = ['image', 'edit', 'video', 'animate'] as const
type Kind = typeof kinds[number]
type Defaults = { enabled: boolean; model: string; spec: string; count: number; duration: number; ratio: string }
type Rule = { selectable: boolean; enabled: boolean; name: string; kind: Kind; model: string; spec: string; groups: number[]; failover: boolean }
type Config = { enabled: boolean; version: number; defaults: Record<Kind, Defaults>; rules: Rule[] }
type View = { config: Config; endpoint: string; ready: boolean; bindings: Binding[] }
type Match = { rule: string; order: number[]; unbound: number[]; input: {model: string; size?: string; resolution?: string} }
const { t } = useI18n()
const path = '/admin/media-service/creative'
const view = ref<View>()
const cfg = computed(() => view.value?.config)
const groups = ref<AdminGroup[]>([])
const busy = ref(false)
const error = ref('')
const saved = ref(false)
const preview = reactive({kind: 'image' as Kind, model: '', spec: ''})
const match = ref<Match>()
const video = (k: Kind) => k === 'video' || k === 'animate'
const specs = (k: Kind) => video(k) ? ['480p', '720p', '1080p'] : ['1K', '2K', '4K']
const names = (ids: number[]) => ids.map(id => groups.value.find(g => g.id === id)?.name || `#${id}`).join(' → ')
const models = computed(() => Array.from(new Set(groups.value.flatMap(g => g.model_allowlist?.enabled ? g.model_allowlist.models : []))))
const options = computed(() => {
  const bindings = new Map(view.value?.bindings?.map(b => [b.group_id, b]))
  return (k: Kind) => groups.value.filter(g => {
    const b = bindings.get(g.id)
    if (!b?.enabled || g.subscription_type !== 'standard' || !['grok','openai','gemini'].includes(g.platform)) return false
    if (video(k)) return g.platform !== 'gemini' && b.video_schema_id
    return b.schema_id && b.estimate_kind !== 'video' && (g.platform !== 'gemini' || g.allow_image_generation)
  })
})
function label(g: AdminGroup, k: Kind) {
  const rate = video(k) ? (g.video_rate_independent ? g.video_rate_multiplier : g.rate_multiplier) : (g.image_rate_independent ? g.image_rate_multiplier : g.rate_multiplier)
  const prices = video(k) ? [g.video_price_480p,g.video_price_720p,g.video_price_1080p] : [g.image_price_1k,g.image_price_2k,g.image_price_4k]
  return [g.name, g.platform, `×${rate}`, ...prices.flatMap((p,i) => p == null ? [] : [`${specs(k)[i]} ${p}`]), ...(g.model_allowlist?.enabled ? g.model_allowlist.models : [])].join(' · ')
}
function move<T>(list: T[], index: number, offset: number) {
  list.splice(index + offset, 0, ...list.splice(index, 1))
}
function add(kind: Kind) {
  const c = cfg.value!
  c.rules.push({enabled:true, kind, name:`${t(`mcp.${kind}`)} ${c.rules.length+1}`, model:c.defaults[kind].model, spec:'', groups:[0], selectable:false, failover:false})
}
watch([cfg, preview], () => { match.value = undefined; saved.value = false; error.value = '' }, {deep:true, flush:'sync'})
async function run(action: 'load' | 'save' | 'preview') {
  busy.value = true
  error.value = ''
  saved.value = false
  try {
    if (action === 'load') {
      const [result, all] = await Promise.all([apiClient.get<View>(path), getAll()])
      groups.value = all
      view.value = result.data
    } else if (action === 'save') {
      view.value!.config = (await apiClient.put<Config>(path, cfg.value)).data
      saved.value = true
    } else {
      const {kind, model, spec} = preview
      const input = {model, [video(kind) ? 'resolution' : 'size']: spec}
      match.value = (await apiClient.post<Match>(`${path}/preview`, {config:cfg.value, kind, input})).data
    }
  } catch (e) {
    error.value = (e as {message?: string})?.message || t('mcp.fail')
  } finally { busy.value = false }
}
onMounted(() => run('load'))
</script>

<template>
  <fieldset v-if="cfg && view" :disabled="busy" class="min-w-0 space-y-4 text-sm">
    <section class="card space-y-3 p-5">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <label class="text-lg font-semibold"><input v-model="cfg.enabled" type="checkbox" class="mr-2" />{{ t('mcp.mediaTitle') }}</label>
        <code class="break-all text-xs">{{ view.endpoint }}</code>
      </div>
      <p class="text-gray-500">{{ t('mcp.configHint') }}</p>
      <p v-if="!view.ready" class="text-amber-600">{{ t('mcp.setup') }}</p>
      <datalist id="creative-models"><option v-for="m in models" :key="m" :value="m" /></datalist>
    </section>
    <section class="card space-y-4 p-5">
      <h3 class="font-semibold">{{ t('mcp.defaults') }}</h3>
      <div v-for="kind in kinds" :key="kind" class="grid items-end gap-3 sm:grid-cols-2 lg:grid-cols-[8rem_2fr_1fr_1fr_1fr]">
        <label class="py-2"><input v-model="cfg.defaults[kind].enabled" type="checkbox" class="mr-2" />{{ t(`mcp.${kind}`) }}</label>
        <label>{{ t('mcp.model') }}<input v-model.trim="cfg.defaults[kind].model" class="input w-full" list="creative-models" /></label>
        <label>{{ t('mcp.spec') }}<select v-model="cfg.defaults[kind].spec" class="input w-full"><option v-for="s in specs(kind)" :key="s">{{ s }}</option></select></label>
        <label>{{ t('mcp.ratio') }}<input v-model.trim="cfg.defaults[kind].ratio" class="input w-full" placeholder="16:9" /></label>
        <label v-if="video(kind)">{{ t('mcp.duration') }}<input v-model.number="cfg.defaults[kind].duration" type="number" min="1" max="15" class="input w-full" /></label>
        <label v-else>{{ t('mcp.count') }}<input v-model.number="cfg.defaults[kind].count" type="number" min="1" max="10" class="input w-full" /></label>
      </div>
    </section>
    <section class="card space-y-4 p-5">
      <h3 class="font-semibold">{{ t('mcp.route') }}</h3>
      <article v-for="(r,i) in cfg.rules" :key="i" class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
        <div class="flex flex-wrap items-center gap-2">
          <label class="mr-auto font-semibold"><input v-model="r.enabled" type="checkbox" class="mr-2" />{{ i+1 }} · {{ t(`mcp.${r.kind}`) }}</label>
          <button class="btn btn-secondary" :disabled="!i" @click="move(cfg.rules,i,-1)">{{ t('mcp.up') }}</button>
          <button class="btn btn-secondary" :disabled="i===cfg.rules.length-1" @click="move(cfg.rules,i,1)">{{ t('mcp.down') }}</button>
          <button class="btn btn-secondary" @click="cfg.rules.splice(i,1)">{{ t('mcp.remove') }}</button>
        </div>
        <div class="grid gap-3 sm:grid-cols-3">
          <label>{{ t('mcp.name') }}<input v-model.trim="r.name" class="input w-full" /></label>
          <label>{{ t('mcp.model') }}<input v-model.trim="r.model" class="input w-full" list="creative-models" /></label>
          <label>{{ t('mcp.spec') }}<select v-model="r.spec" class="input w-full"><option value="">{{ t('mcp.any') }}</option><option v-for="s in specs(r.kind)" :key="s">{{ s }}</option></select></label>
        </div>
        <p v-if="!options(r.kind).length" class="text-amber-600">{{ t('mcp.noBindings') }}</p>
        <div v-for="(id,j) in r.groups" v-show="!j || r.failover || r.selectable" :key="j" class="flex flex-wrap items-center gap-2">
          <label class="flex min-w-0 flex-1 items-center gap-3"><span class="shrink-0">{{ j ? `${t('mcp.alt')} ${j}` : t('mcp.primary') }}</span>
            <select v-model="r.groups[j]" class="input min-w-0 flex-1">
              <option :value="0" disabled>{{ t('mcp.choose') }}</option>
              <option v-if="id && !options(r.kind).some(g=>g.id===id)" :value="id" disabled>#{{ id }} · {{ t('mcp.unbound') }}</option>
              <option v-for="g in options(r.kind)" :key="g.id" :value="g.id" :disabled="g.id!==id && r.groups.includes(g.id)">{{ label(g,r.kind) }}</option>
            </select>
          </label>
          <template v-if="j">
            <button class="btn btn-secondary" @click="move(r.groups,j,-1)">{{ t('mcp.up') }}</button>
            <button class="btn btn-secondary" :disabled="j===r.groups.length-1" @click="move(r.groups,j,1)">{{ t('mcp.down') }}</button>
            <button class="btn btn-secondary" @click="r.groups.splice(j,1)">{{ t('mcp.remove') }}</button>
          </template>
        </div>
        <label class="mr-4"><input v-model="r.selectable" type="checkbox" class="mr-2" />{{ t('mcp.selectable') }}</label>
        <label><input v-model="r.failover" type="checkbox" class="mr-2" />{{ t('mcp.fallback') }}</label>
        <button v-if="r.failover || r.selectable" class="btn btn-secondary ml-3" :disabled="r.groups.length>=Math.min(options(r.kind).length,16)" @click="r.groups.push(0)">+ {{ t('mcp.backup') }}</button>
      </article>
      <div class="flex flex-wrap gap-2"><button v-for="k in kinds" :key="k" class="btn btn-secondary" :data-testid="`add-${k}`" @click="add(k)">+ {{ t(`mcp.${k}`) }} · {{ t('mcp.add') }}</button></div>
    </section>
    <section class="card space-y-3 p-5">
      <h3 class="font-semibold">{{ t('mcp.preview') }}</h3>
      <p class="text-gray-500">{{ t('mcp.previewHint') }}</p>
      <div class="flex flex-wrap gap-2">
        <select v-model="preview.kind" class="input" @change="preview.spec='' "><option v-for="k in kinds" :key="k" :value="k">{{ t(`mcp.${k}`) }}</option></select>
        <input v-model.trim="preview.model" class="input flex-1" :placeholder="t('mcp.model')" list="creative-models" />
        <select v-model="preview.spec" class="input"><option value="">{{ t('mcp.defaultValue') }}</option><option v-for="s in specs(preview.kind)" :key="s">{{ s }}</option></select>
        <button class="btn btn-secondary" data-testid="preview" @click="run('preview')">{{ t('mcp.preview') }}</button>
      </div>
      <div v-if="match" role="status" class="space-y-1 rounded bg-gray-50 p-3 dark:bg-dark-800">
        <p>{{ match.rule }} · {{ match.input.model }} · {{ match.input.size || match.input.resolution }}</p>
        <strong>{{ names(match.order) || t('mcp.noMatch') }}</strong>
        <p v-if="match.unbound.length" class="text-amber-600">{{ t('mcp.unbound') }} · {{ names(match.unbound) }}</p>
      </div>
    </section>
    <div class="flex items-center gap-3"><button class="btn btn-primary" data-testid="save" @click="run('save')">{{ t('mcp.save') }}</button><span v-if="saved" role="status" class="text-green-600">{{ t('mcp.saved') }}</span></div>
  </fieldset>
  <p v-else-if="busy">{{ t('mcp.configLoading') }}</p>
  <p v-if="error" role="alert" class="text-red-600">{{ error }}</p>
</template>
