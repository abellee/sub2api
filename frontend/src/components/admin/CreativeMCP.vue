<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiClient } from '@/api/client'
import { creativeKinds as kinds, type CreativeKind as Kind, type CreativeDefault as Defaults } from '@/api/mcp'
import { getAll } from '@/api/admin/groups'
import type { Binding } from '@/api/admin/mediaService'
import type { AdminGroup } from '@/types'

type Rule = { selectable: boolean; enabled: boolean; name: string; kind: Kind; model: string; spec: string; groups: number[]; backup_models?: Record<number, string>; failover: boolean }
type Upload = { enabled: boolean; max_mib: number; minutes: number }
type Config = { image_profiles?: Record<number, string>; upload: Upload; enabled: boolean; version: number; defaults: Record<Kind, Defaults>; rules: Rule[] }
type View = { config: Config; endpoint: string; ready: boolean; bindings: Binding[] }
type Match = { rule: string; order: number[]; unbound: number[]; models?: Record<number, string>; issues?: Record<number, string>; input: {model: string; size?: string; resolution?: string} }
const { t } = useI18n()
const path = '/admin/media-service/creative'
const view = ref<View>()
const cfg = computed(() => view.value?.config)
const groups = ref<AdminGroup[]>([])
const busy = ref(false)
const supportsUpload = ref(false)
const error = ref('')
const saved = ref(false)
const preview = reactive({kind: 'image' as Kind, model: '', spec: ''})
const match = ref<Match>()
const video = (k: Kind) => k === 'video' || k === 'animate'
function specs(k: Kind, model?: string) {
  if (video(k)) return ['480p', '720p', '768p', '1080p', '4k']
  return model === 'gemini-nano-banana-3' ? ['1K', '2K', '4K', '8K'] : ['1K', '2K', '4K']
}
const groupName = (id: number) => groups.value.find(g => g.id === id)?.name || '#' + id
const groupModels = computed(() => new Map(groups.value.map(g => [
  g.id, g.model_allowlist?.enabled ? g.model_allowlist.models : []
] as const)))
function backupChoices(id: number) {
  const list = groupModels.value.get(id) ?? []
  return list.some(m => m.includes('*')) ? [] : list
}
const models = computed(() => Array.from(new Set(Array.from(groupModels.value.values()).flat())))
const options = computed(() => {
  const bindings = new Map(view.value?.bindings?.map(b => [b.group_id, b]))
  return (k: Kind) => groups.value.filter(g => {
    const b = bindings.get(g.id)
    if (!b?.enabled || g.subscription_type !== 'standard' || !['grok','openai','gemini'].includes(g.platform)) return false
    if (video(k)) return g.platform !== 'gemini' && b.video_schema_id
    return b.schema_id && b.estimate_kind !== 'video' && (g.platform !== 'gemini' || g.allow_image_generation)
  })
})
const gptGroups = computed(() => options.value('image').filter(g => !g.model_allowlist?.enabled || g.model_allowlist.models.some(m => m.includes('*') || m.startsWith('gpt-image-'))))
function setProfile(id: number, profile: string) {
  const profiles: Record<number, string> = cfg.value!.image_profiles ??= {}
  if (profile) profiles[id] = profile
  else delete profiles[id]
}
function label(g: AdminGroup, k: Kind) {
  const rate = video(k) ? (g.video_rate_independent ? g.video_rate_multiplier : g.rate_multiplier) : (g.image_rate_independent ? g.image_rate_multiplier : g.rate_multiplier)
  const prices = video(k)
    ? { '480p': g.video_price_480p, '720p': g.video_price_720p, '1080p': g.video_price_1080p, '8K': g.video_price_8k }
    : { '1K': g.image_price_1k, '2K': g.image_price_2k, '4K': g.image_price_4k, '8K': g.image_price_8k }
  return [g.name, g.platform, `×${rate}`, ...Object.entries(prices).flatMap(([tier,p]) => p == null ? [] : [`${tier} ${p}`]), ...(g.model_allowlist?.enabled ? g.model_allowlist.models : [])].join(' · ')
}
function move<T>(list: T[], index: number, offset: number) {
  list.splice(index + offset, 0, ...list.splice(index, 1))
}
function setBackupModel(r: Rule, id: number, model: string) {
  if (!model) {
    delete r.backup_models?.[id]
    return
  }
  r.backup_models ??= {}
  r.backup_models[id] = model
}
function replaceGroup(r: Rule, index: number, id?: number) {
  delete r.backup_models?.[r.groups[index]]
  if (id === undefined) r.groups.splice(index, 1)
  else r.groups[index] = id
}
function moveGroup(r: Rule, index: number, offset: number) {
  const id = r.groups[index]
  const model = r.backup_models?.[id]
  if (index + offset === 0 && model) {
    setBackupModel(r, r.groups[0], r.model)
    delete r.backup_models?.[id]
    r.model = model
  }
  move(r.groups, index, offset)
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
      supportsUpload.value = !!result.data.config.upload
      result.data.config.upload ??= { enabled: false, max_mib: 10, minutes: 30 }
      view.value = result.data
    } else if (action === 'save') {
      const upload = cfg.value!.upload
      if (upload.enabled && !supportsUpload.value) throw new Error(t('mcp.uploadPending'))
      if (upload.enabled && (!Number.isSafeInteger(upload.max_mib) || upload.max_mib < 1 || !Number.isSafeInteger(upload.minutes) || upload.minutes < 1)) {
        throw new Error(t('mcp.uploadLimits'))
      }
      const { data } = await apiClient.put<Config>(path, cfg.value)
      view.value!.config = { ...data, upload: data.upload ?? upload }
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
      <div class="space-y-3 border-t border-gray-200 pt-4 dark:border-dark-700">
        <label class="flex cursor-pointer items-center gap-3 font-medium">
          <input v-model="cfg.upload.enabled" class="peer sr-only" role="switch" type="checkbox" data-testid="auto-upload" />
          <span class="w-10 rounded-full bg-gray-300 p-1 transition after:block after:h-4 after:w-4 after:rounded-full after:bg-white after:transition peer-checked:bg-primary-500 peer-checked:after:translate-x-4 peer-focus-visible:ring-2 dark:bg-dark-600"></span>
          {{ t('mcp.autoUpload') }}
        </label>
        <p class="text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('mcp.uploadHint') }}</p>
        <div v-if="cfg.upload.enabled" class="grid gap-4 sm:grid-cols-2">
          <label>{{ t('mcp.uploadSize') }}<input v-model.number="cfg.upload.max_mib" type="number" min="1" class="input mt-1 w-full" data-testid="upload-size" /></label>
          <label>{{ t('mcp.uploadMinutes') }}<input v-model.number="cfg.upload.minutes" type="number" min="1" class="input mt-1 w-full" data-testid="upload-minutes" /></label>
          <p class="text-xs text-gray-500 sm:col-span-2">{{ t('mcp.uploadLifetimeHint') }}</p>
          <p v-if="!supportsUpload" class="text-xs text-amber-600 sm:col-span-2">{{ t('mcp.uploadPending') }}</p>
        </div>
      </div>
      <details v-if="gptGroups.length" class="space-y-3">
        <summary class="cursor-pointer font-medium">{{ t('mcp.imageProfiles') }}</summary>
        <p class="text-xs text-gray-500">{{ t('mcp.profileHint') }}</p>
        <label v-for="g in gptGroups" :key="g.id" class="flex items-center justify-between gap-3">
          {{ g.name }}
          <select class="input max-w-48" :value="cfg.image_profiles?.[g.id] || ''" @change="setProfile(g.id, ($event.target as HTMLSelectElement).value)">
            <option value="">{{ t('mcp.detectProfile') }}</option><option value="gpt">GPT</option><option value="adobe">Adobe</option>
          </select>
        </label>
      </details>
      <datalist id="creative-models"><option v-for="m in models" :key="m" :value="m" /></datalist>
    </section>
    <section class="card space-y-4 p-5">
      <h3 class="font-semibold">{{ t('mcp.defaults') }}</h3>
      <div v-for="kind in kinds" :key="kind" class="grid items-end gap-3 sm:grid-cols-2 lg:grid-cols-[8rem_2fr_1fr_1fr_1fr]">
        <label class="py-2"><input v-model="cfg.defaults[kind].enabled" type="checkbox" class="mr-2" />{{ t(`mcp.${kind}`) }}</label>
        <label>{{ t('mcp.model') }}<input v-model.trim="cfg.defaults[kind].model" class="input w-full" list="creative-models" /></label>
        <label>{{ t('mcp.spec') }}<select v-model="cfg.defaults[kind].spec" class="input w-full"><option v-for="s in specs(kind, cfg.defaults[kind].model)" :key="s">{{ s }}</option></select></label>
        <label>{{ t('mcp.ratio') }}<input v-model.trim="cfg.defaults[kind].ratio" class="input w-full" placeholder="16:9" /></label>
        <label v-if="video(kind)">{{ t('mcp.duration') }}<input v-model.number="cfg.defaults[kind].duration" type="number" min="1" max="60" class="input w-full" /></label>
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
          <label>{{ t('mcp.spec') }}<select v-model="r.spec" class="input w-full"><option value="">{{ t('mcp.any') }}</option><option v-for="s in specs(r.kind, r.model)" :key="s">{{ s }}</option></select></label>
        </div>
        <p v-if="!options(r.kind).length" class="text-amber-600">{{ t('mcp.noBindings') }}</p>
        <div v-for="(id,j) in r.groups" v-show="!j || r.failover || r.selectable" :key="j" class="flex flex-wrap items-center gap-2">
          <label class="flex min-w-[min(100%,16rem)] flex-1 items-center gap-3"><span class="shrink-0">{{ j ? `${t('mcp.alt')} ${j}` : t('mcp.primary') }}</span>
            <select :value="id" class="input min-w-0 flex-1" @change="replaceGroup(r, j, Number(($event.target as HTMLSelectElement).value))">
              <option :value="0" disabled>{{ t('mcp.choose') }}</option>
              <option v-if="id && !options(r.kind).some(g=>g.id===id)" :value="id" disabled>#{{ id }} · {{ t('mcp.unbound') }}</option>
              <option v-for="g in options(r.kind)" :key="g.id" :value="g.id" :disabled="g.id!==id && r.groups.includes(g.id)">{{ label(g,r.kind) }}</option>
            </select>
          </label>
          <template v-if="j">
            <label class="flex w-full items-center gap-2 sm:w-80">
              <span class="shrink-0">{{ t('mcp.backupModel') }}</span>
              <select v-if="backupChoices(id).length" class="input min-w-0 flex-1" data-testid="backup-model"
                :value="r.backup_models?.[id] || ''" @change="setBackupModel(r, id, ($event.target as HTMLSelectElement).value)">
                <option value="">{{ t('mcp.inheritModel') }} · {{ r.model }}</option>
                <option v-if="r.backup_models?.[id] && !backupChoices(id).includes(r.backup_models[id])" :value="r.backup_models[id]" disabled>{{ r.backup_models[id] }}</option>
                <option v-for="model in backupChoices(id)" :key="model" :value="model">{{ model }}</option>
              </select>
              <input v-else class="input min-w-0 flex-1" data-testid="backup-model" :disabled="!id"
                :value="r.backup_models?.[id] || ''" :placeholder="r.model || t('mcp.inheritModel')"
                @input="setBackupModel(r, id, ($event.target as HTMLInputElement).value.trim())" />
            </label>
            <button class="btn btn-secondary" :disabled="!id || !r.groups[j-1]" @click="moveGroup(r,j,-1)">{{ t('mcp.up') }}</button>
            <button class="btn btn-secondary" :disabled="j===r.groups.length-1" @click="moveGroup(r,j,1)">{{ t('mcp.down') }}</button>
            <button class="btn btn-secondary" @click="replaceGroup(r,j)">{{ t('mcp.remove') }}</button>
          </template>
        </div>
        <p v-if="r.groups.length > 1 && (r.failover || r.selectable)" class="text-xs text-gray-500">{{ t('mcp.backupModelHint') }}</p>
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
        <select v-model="preview.spec" class="input"><option value="">{{ t('mcp.defaultValue') }}</option><option v-for="s in specs(preview.kind, preview.model || cfg.defaults[preview.kind].model)" :key="s">{{ s }}</option></select>
        <button class="btn btn-secondary" data-testid="preview" @click="run('preview')">{{ t('mcp.preview') }}</button>
      </div>
      <div v-if="match" role="status" class="space-y-1 rounded bg-gray-50 p-3 dark:bg-dark-800">
        <p>{{ match.rule }} · {{ match.input.model }} · {{ match.input.size || match.input.resolution }}</p>
        <ol v-if="match.order.length" class="list-inside list-decimal">
          <li v-for="id in match.order" :key="id">{{ groupName(id) }} · <strong>{{ match.models?.[id] || match.input.model }}</strong></li>
        </ol>
        <strong v-else>{{ t('mcp.noMatch') }}</strong>
        <p v-for="id in match.unbound" :key="id" class="text-amber-600">{{ t('mcp.skipped') }} · {{ groupName(id) }} {{ match.issues?.[id] || t('mcp.unbound') }}</p>
      </div>
    </section>
    <div class="flex items-center gap-3"><button class="btn btn-primary" data-testid="save" @click="run('save')">{{ t('mcp.save') }}</button><span v-if="saved" role="status" class="text-green-600">{{ t('mcp.saved') }}</span></div>
  </fieldset>
  <p v-else-if="busy">{{ t('mcp.configLoading') }}</p>
  <p v-if="error" role="alert" class="text-red-600">{{ error }}</p>
</template>
