<script setup lang="ts">
import { computed, onMounted, ref, watch, toRaw } from 'vue'
import { useI18n } from 'vue-i18n'
import { creativeKinds, mcpAPI, type CreativeSettings, type CreativeDefaults, type CreativeFavorite as Favorite, type CreativeOption as Option, type CreativePreferences as Preferences } from '@/api/mcp'
import { Icon } from '@/components/icons'
import BaseDialog from '@/components/common/BaseDialog.vue'
import CreativeExamples from './CreativeExamples.vue'
import '@/styles/key-dialog.css'

const props = defineProps<{ preview?: boolean }>()
const { t } = useI18n()
const emit = defineEmits<{ settings: [value: CreativeSettings] }>()
const platformModels = ref<CreativeSettings['platform_models']>()
const supportsPreferredModel = ref(false)
const types = ['image', 'video'] as const
type Family = typeof types[number]
const prefs = ref<Preferences>()
const defaults = ref<CreativeDefaults>()
const platformRows = computed(() => creativeKinds.map(kind => ({
  kind,
  settings: defaults.value?.[kind],
  video: kind === 'video' || kind === 'animate'
})))
const options = ref<Option[]>([])
const supportsGroupBackups = ref(false)
const draft = ref<Favorite & { backup_ids: number[] }>()
const original = ref<Favorite>()
const removing = ref<Favorite>()
const error = ref('')
const saved = ref(false)
const busy = ref(false)
const entries = (k: Family) => prefs.value?.entries.filter(f => f.type === k) ?? []
const option = (f: Favorite) => options.value.find(o => o.type === f.type && o.id === f.id)
const available = (k: Family) => options.value.filter(o => o.type === k && !entries(k).some(f => f !== original.value && f.id === o.id))
const models = (f: Favorite) => [...new Set(option(f)?.capabilities.map(c => c.model))]
function modelLabel(f: Favorite) {
  if (f.preferred_model) return f.preferred_model
  const availableModels = models(f)
  return availableModels.length === 1 ? availableModels[0] : t('mcp.autoModel')
}
const allModels = (k: Family) => [...new Set(entries(k).flatMap(models))]
const backupOptions = computed(() => {
  const f = draft.value
  return f ? options.value.filter(o => o.type === f.type && o.id !== f.id && !f.backup_ids.includes(o.id)) : []
})
function backupLabel(f: Favorite, id: number) {
  const group = options.value.find(o => o.type === f.type && o.id === id)
  if (!group) return t('mcp.unavailable')
  return [group.name, ...new Set(group.capabilities.map(c => c.model)), '×' + group.rate].join(' · ')
}
function addBackup(event: Event) {
  const select = event.target as HTMLSelectElement
  draft.value?.backup_ids.push(Number(select.value))
  select.value = ''
}
function moveBackup(i: number, offset: number) {
  const list = draft.value!.backup_ids
  list.splice(i + offset, 0, ...list.splice(i, 1))
}
const selected = computed(() => draft.value && option(draft.value))
const duplicate = computed(() => prefs.value?.entries.some(f => f !== original.value && f.alias.toLowerCase() === draft.value?.alias.trim().toLowerCase()))
function publish() {
  if (!prefs.value) return
  emit('settings', { preferences: structuredClone(toRaw(prefs.value)), defaults: defaults.value, options: options.value, platform_models: platformModels.value })
}
function changeGroup() {
  const f = draft.value!
  f.backup_ids = f.backup_ids.filter(id => id !== f.id)
  f.preferred_model = ''
}
const specifications = computed(() => {
  const caps = selected.value?.capabilities.filter(c => !draft.value?.preferred_model || c.model === draft.value.preferred_model) ?? []
  return [...new Set(caps.map(c => c.kind))].map(kind => ({
    kind, specs: [...new Set(caps.filter(c => c.kind === kind).map(c => c.spec))]
  }))
})
watch(prefs, () => { saved.value = false }, { deep: true, flush: 'sync' })
async function load() {
  busy.value = true
  error.value = ''
  try {
    const result = import.meta.env.DEV && props.preview ? (await import('@/views/user/mcpPreview')).previewSettings() : await mcpAPI.getCreativePreferences()
    for (const entry of result.preferences.entries) entry.models ??= []
    prefs.value = result.preferences
    defaults.value = result.defaults
    options.value = result.options
    supportsGroupBackups.value = !!result.supports_group_backups
    supportsPreferredModel.value = !!result.supports_preferred_model
    platformModels.value = result.platform_models
    publish()
  } catch (e) { error.value = (e as Error).message || t('mcp.preferencesLoadFailed') }
  finally { busy.value = false }
}
onMounted(load)
function edit(k: Family, f?: Favorite) {
  original.value = f
  draft.value = f ? {preferred_model:'', ...f, models:[...f.models], backup_ids:[...(f.backup_ids ?? [])]} : { type:k, preferred_model:'', id:available(k)[0].id, alias:'', description:'', default:!entries(k).length, models:[], backup_ids:[] }
}
function makeDefault(f: Favorite) {
  for (const item of entries(f.type)) item.default = item === f
}
function apply() {
  const f = draft.value
  if (!prefs.value || !f || !selected.value || !f.alias.trim() || duplicate.value) return
  if (f.default) entries(f.type).forEach(row => { row.default = false })
  f.models = f.models.filter(model => models(f).includes(model))
  if (original.value) Object.assign(original.value, f)
  else prefs.value.entries.push(f)
  close()
}
function close() { draft.value = undefined; original.value = undefined }
function remove() {
  if (prefs.value) prefs.value.entries = prefs.value.entries.filter(f => f !== removing.value)
  removing.value = undefined
}
function move(f: Favorite, offset: number) {
  const list = prefs.value!.entries
  const filtered = entries(f.type)
  const i = list.indexOf(f), j = list.indexOf(filtered[filtered.indexOf(f) + offset])
  if (j >= 0) [list[i], list[j]] = [list[j], list[i]]
}
function changeModel(k: Family, model: string, e: Event) {
  const id = Number((e.target as HTMLSelectElement).value)
  for (const f of entries(k)) {
    f.models = f.models.filter(m => m !== model)
    if (f.id === id) f.models.push(model)
  }
}
async function save() {
  if (!prefs.value) return
  if (!supportsPreferredModel.value && prefs.value.entries.some(f => f.preferred_model)) {
    error.value = t('mcp.modelServerPending')
    return
  }
  if (!supportsGroupBackups.value && prefs.value.entries.some(f => f.backup_ids?.length)) {
    error.value = t('mcp.backupServerPending')
    return
  }
  busy.value = true
  error.value = ''
  try {
    if (!props.preview) prefs.value = await mcpAPI.saveCreativePreferences(prefs.value)
    publish()
    saved.value = true
  } catch (e) { error.value = (e as Error).message || t('mcp.fail') }
  finally { busy.value = false }
}
</script>

<template>
  <div v-if="!prefs" class="py-6 text-sm"><p v-if="busy">{{ t('mcp.configLoading') }}</p><p v-else role="alert">{{ error }} <button class="btn btn-secondary" @click="load">{{ t('common.refresh') }}</button></p></div>
  <fieldset v-else class="min-w-0 space-y-5 text-sm" :disabled="busy">
    <section class="flex flex-wrap items-center justify-between gap-3">
      <div class="min-w-0 sm:flex-1">
        <h2 id="creative-mode" class="text-base font-semibold">{{ t(prefs.custom ? 'mcp.preferencesTitle' : 'mcp.defaults') }}</h2>
        <p class="mt-1 text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t(prefs.custom ? 'mcp.preferencesHint' : 'mcp.followHint') }}</p>
      </div>
      <div class="mode-switch" role="group" aria-labelledby="creative-mode">
        <button v-for="mode in [false, true]" :key="String(mode)" :aria-pressed="prefs.custom === mode" @click="prefs.custom = mode">
          {{ t(mode ? 'mcp.customPreferences' : 'mcp.followPlatform') }}
        </button>
      </div>
    </section>
    <section v-if="!prefs.custom" aria-labelledby="creative-mode" data-testid="platform-defaults">
      <p v-if="!defaults" class="py-4 text-gray-500 dark:text-gray-400">{{ t('mcp.defaultsMissing') }}</p>
      <div v-else class="platform-list">
        <div class="default-row hidden text-xs text-gray-500 dark:text-gray-400 md:grid" aria-hidden="true">
          <span>{{ t('mcp.operation') }}</span>
          <span>{{ t('mcp.defaults') }}</span>
          <span>{{ t('mcp.groupOrder') }}</span>
        </div>
        <div v-for="{ kind, settings, video } in platformRows" :key="kind" :data-testid="'default-' + kind" class="default-row grid">
          <h3 class="font-semibold">{{ t('mcp.' + kind) }}</h3>
          <template v-if="settings?.enabled">
            <div>
              <div class="font-medium"><span class="sr-only">{{ t('mcp.model') }}</span>{{ settings.model }}</div>
              <div class="mt-1 flex flex-wrap gap-x-2 text-xs leading-5 text-gray-500 dark:text-gray-400">
                <span><span class="sr-only">{{ t('mcp.spec') }}</span>{{ settings.spec }}</span>
                <span aria-hidden="true">·</span>
                <span><span class="sr-only">{{ t('mcp.aspectRatio') }}</span>{{ settings.ratio || t('mcp.autoRatio') }}</span>
                <span aria-hidden="true">·</span>
                <span>{{ video ? t('mcp.secondsValue', { n: settings.duration }) : t('mcp.imageCountValue', { n: settings.count }) }}</span>
              </div>
            </div>
            <ol class="group-order" :aria-label="t('mcp.groupOrder')">
              <li v-for="(candidate, index) in settings.candidates" :key="index">
                <span class="order-label">{{ index ? t('mcp.backupChoice', { n: index }) : t('mcp.firstChoice') }}</span>
                <span>{{ candidate.name }}</span>
                <span class="text-xs text-gray-500 dark:text-gray-400">{{ candidate.model }}</span>
              </li>
              <li v-if="settings.candidates.length === 1" class="text-xs text-gray-500 dark:text-gray-400">
                <span class="col-span-full">{{ t(settings.failover === false ? 'mcp.backupDisabled' : 'mcp.noBackup') }}</span>
              </li>
            </ol>
          </template>
          <span v-else class="text-gray-500 dark:text-gray-400 md:col-span-2">{{ t('mcp.defaultUnavailable') }}</span>
        </div>
      </div>
    </section>
    <template v-else>
      <p v-if="!options.length" class="text-amber-600">{{ t('mcp.noOptions') }}</p>
      <section v-for="k in types" :key="k" class="personal-section">
        <header class="flex items-center gap-3 py-4">
          <span class="rounded-xl p-2.5" :class="k==='image' ? 'bg-sky-50 text-sky-600 dark:bg-sky-900/40 dark:text-sky-300' : 'bg-violet-50 text-violet-600 dark:bg-violet-900/40 dark:text-violet-300'">
            <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><template v-if="k==='image'"><rect x="3" y="3" width="18" height="18" rx="4"/><circle cx="9" cy="9" r="2"/><path d="M4 18l5-5 3 3 4-5 5 5"/></template><template v-else><rect x="2" y="5" width="14" height="14" rx="3"/><path d="M16 10l6-4v12l-6-4z"/></template></svg>
          </span>
          <h3 class="font-semibold">{{ t(k==='image'?'mcp.imageGroups':'mcp.videoGroups') }}</h3>
          <span class="text-xs text-gray-400">{{ entries(k).length }}</span>
          <button class="btn btn-secondary btn-sm ml-auto gap-1.5" :data-testid="`add-${k}`" :disabled="!available(k).length" @click="edit(k)"><Icon name="plus" size="sm"/>{{ t('mcp.addGroup') }}</button>
        </header>
        <div v-if="!entries(k).length" class="pb-4 text-xs text-gray-500">{{ t('mcp.followPlatform') }}</div>
        <div v-for="f in entries(k)" :key="f.id" class="personal-row flex flex-wrap items-center gap-x-4 gap-y-2">
          <button :title="t(f.default?'mcp.defaultGroup':'mcp.setDefault')" :aria-label="`${f.alias} · ${t('mcp.setDefault')}`" :aria-pressed="f.default" class="rounded-lg p-1 transition hover:bg-amber-50" :class="f.default?'text-amber-400':'text-gray-300 hover:text-amber-400 dark:text-gray-600'" @click="makeDefault(f)">
            <svg width="21" height="21" viewBox="0 0 24 24" stroke="currentColor" :fill="f.default?'currentColor':'none'" stroke-width="1.7" stroke-linejoin="round"><path d="M12 2l3 6.4 7 1-5 5 1.2 7L12 18l-6.2 3.4 1.2-7-5-5 7-1z"/></svg>
          </button>
          <div class="min-w-0 flex-1 break-words">
            <div class="flex flex-wrap items-center gap-2"><strong class="font-medium">{{ f.alias }}</strong><span v-if="f.default" class="rounded-md bg-primary-50 px-2 py-0.5 text-xs text-primary-700 dark:bg-primary-900/30 dark:text-primary-300">{{ t('mcp.defaultGroup') }}</span><span v-if="f.description" class="text-xs text-gray-400">{{ f.description }}</span></div>
            <div v-if="option(f)" class="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-gray-500 dark:text-gray-400"><span>{{ option(f)?.name }}</span><span>·</span><span>{{ t('mcp.preferredModel') }} · {{ modelLabel(f) }}</span><span class="rounded bg-gray-100 px-1.5 py-0.5 font-mono dark:bg-dark-700">×{{ option(f)?.rate }}</span></div>
            <p v-else class="text-xs text-red-500">{{ t('mcp.unavailable') }}</p>
            <p v-for="(id, i) in f.backup_ids" :key="id" class="mt-1.5 break-words text-xs text-gray-500 dark:text-gray-400">
              <span class="mr-2 text-primary-600 dark:text-primary-300">{{ t('mcp.backupChoice', { n: i + 1 }) }}</span>{{ backupLabel(f, id) }}
            </p>
          </div>
          <div class="flex w-full items-center gap-4 pl-11 text-xs sm:w-auto sm:pl-0"><button v-if="!f.default" class="text-primary-600 hover:underline dark:text-primary-300" @click="makeDefault(f)">{{ t('mcp.setDefault') }}</button><button class="text-gray-500 hover:text-primary-500 dark:text-gray-400" @click="edit(k,f)">{{ t('mcp.editGroup') }}</button><button class="text-gray-500 hover:text-red-500 dark:text-gray-400" @click="removing=f">{{ t('mcp.deleteGroup') }}</button></div>
        </div>
      </section>
      <details class="personal-section pt-5">
        <summary class="cursor-pointer font-semibold">{{ t('mcp.advanced') }}</summary>
        <label class="mt-5 flex items-center gap-2"><input v-model="prefs.fallback" type="checkbox"/>{{ t('mcp.groupFallback') }}</label>
        <p class="mt-2 text-xs text-gray-500">{{ t('mcp.fallbackHint') }}</p>
        <div class="mt-5 grid gap-6 md:grid-cols-2">
          <div v-for="k in types" :key="k" class="space-y-3">
            <h4 class="font-medium">{{ t(k==='image'?'mcp.imageGroups':'mcp.videoGroups') }}</h4>
            <div v-if="prefs.fallback" class="space-y-1">
              <div v-for="(f,i) in entries(k)" :key="f.id" class="flex items-center gap-3"><span class="mr-auto break-all">{{ i+1 }}. {{ f.alias }}</span><button :aria-label="t('mcp.up')" :disabled="i===0" class="disabled:opacity-30" @click="move(f,-1)"><Icon name="arrowUp" size="sm"/></button><button :aria-label="t('mcp.down')" :disabled="i===entries(k).length-1" class="disabled:opacity-30" @click="move(f,1)"><Icon name="arrowDown" size="sm"/></button></div>
            </div>
            <label v-for="m in allModels(k)" :key="m" class="block text-xs">{{ m }} · {{ t('mcp.defaultGroup') }}<select class="input mt-1 w-full" :value="entries(k).find(f=>f.models.includes(m))?.id || 0" @change="changeModel(k,m,$event)"><option value="0">{{ t('mcp.defaultValue') }}</option><option v-for="f in entries(k).filter(f=>models(f).includes(m))" :key="f.id" :value="f.id">{{ f.alias }}</option></select></label>
          </div>
        </div>
      </details>
      <CreativeExamples :settings="{ preferences: prefs, options, defaults, platform_models: platformModels }" />
    </template>
    <div class="flex flex-wrap items-center justify-end gap-3" :class="{ 'preference-actions sticky bottom-0 z-10 py-3 backdrop-blur': prefs.custom }">
      <span v-if="error" role="alert" class="mr-auto text-red-600">{{ error }}</span><span v-else-if="saved" role="status" class="mr-auto text-emerald-600">{{ t(preview?'mcp.savedDemo':'mcp.preferencesSaved') }}</span>
      <button class="btn btn-secondary" v-if="prefs.custom" @click="prefs.custom=false">{{ t('mcp.reset') }}</button>
      <button class="btn btn-primary" data-testid="save-preferences" @click="save">{{ t('mcp.savePreferences') }}</button>
    </div>
    <BaseDialog :show="!!draft" :title="t(original?'mcp.editGroup':'mcp.addGroup')" width="normal" @close="close">
      <form v-if="draft" id="personal-mcp" class="key-dialog space-y-4 text-sm" @submit.prevent="apply">
        <label class="block">{{ t('mcp.historyGroup') }}<select v-model="draft.id" class="input mt-1 w-full" @change="changeGroup"><option v-for="o in available(draft.type)" :key="o.id" :value="o.id">{{ o.name }} · ×{{ o.rate }}</option></select></label>
        <div class="space-y-2">
          <label class="block">{{ t('mcp.preferredModel') }}
            <select v-model="draft.preferred_model" class="input mt-1 w-full" data-testid="preferred-model">
              <option value="">{{ t('mcp.autoModel') }}{{ models(draft).length === 1 ? ' · ' + models(draft)[0] : '' }}</option>
              <option v-if="draft.preferred_model && !models(draft).includes(draft.preferred_model)" :value="draft.preferred_model" disabled>{{ draft.preferred_model }} · {{ t('mcp.defaultUnavailable') }}</option>
              <option v-for="m in models(draft)" :key="m" :value="m">{{ m }}</option>
            </select>
          </label>
          <div class="flex flex-wrap gap-x-4 gap-y-1 text-xs">
            <span v-for="row in specifications" :key="row.kind" class="spec-label">{{ t('mcp.' + row.kind) }} · {{ row.specs.join(' / ') }}</span>
          </div>
          <p class="text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('mcp.preferredHint') }}</p>
          <p v-if="draft.preferred_model && !supportsPreferredModel" class="text-xs text-amber-600">{{ t('mcp.modelServerPending') }}</p>
        </div>
        <fieldset class="min-w-0 space-y-2">
          <legend class="font-medium">{{ t('mcp.groupBackups') }}</legend>
          <div v-for="(id, i) in draft.backup_ids" :key="id" class="flex items-center gap-2 text-xs">
            <span class="min-w-0 flex-1 break-words">{{ i + 1 }}. {{ backupLabel(draft, id) }}</span>
            <button type="button" class="p-1 disabled:opacity-30" :disabled="!i" :aria-label="t('mcp.up')" @click="moveBackup(i, -1)"><Icon name="arrowUp" size="sm" /></button>
            <button type="button" class="p-1 disabled:opacity-30" :disabled="i === draft.backup_ids.length - 1" :aria-label="t('mcp.down')" @click="moveBackup(i, 1)"><Icon name="arrowDown" size="sm" /></button>
            <button type="button" class="p-1 text-red-500" @click="draft.backup_ids.splice(i, 1)">{{ t('mcp.remove') }}</button>
          </div>
          <select v-if="draft.backup_ids.length < 15" data-testid="add-backup" class="input w-full" :aria-label="t('mcp.backup')" :disabled="!backupOptions.length" @change="addBackup">
            <option value="" selected disabled>{{ t(backupOptions.length ? 'mcp.backup' : 'mcp.noBackup') }}</option>
            <option v-for="o in backupOptions" :key="o.id" :value="o.id">{{ backupLabel(draft, o.id) }}</option>
          </select>
          <p class="text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('mcp.groupBackupsHint') }}</p>
          <p v-if="!supportsGroupBackups && draft.backup_ids.length" class="text-xs text-amber-600">{{ t('mcp.backupServerPending') }}</p>
        </fieldset>
        <label class="block">{{ t('mcp.groupAlias') }}<input v-model.trim="draft.alias" class="input mt-1 w-full" required maxlength="40" /></label>
        <p v-if="duplicate" class="text-xs text-red-500">{{ t('mcp.duplicate') }}</p>
        <label class="block">{{ t('mcp.groupDescription') }}<textarea v-model.trim="draft.description" class="input mt-1 w-full" maxlength="160" rows="2" /></label>
        <label class="flex items-center gap-2"><input v-model="draft.default" type="checkbox"/>{{ t('mcp.setDefault') }}</label>
      </form>
      <template #footer><div class="key-dialog-actions"><button class="key-dialog-button key-dialog-cancel" @click="close">{{ t('common.cancel') }}</button><button class="key-dialog-button key-dialog-primary" form="personal-mcp" :disabled="!selected || !draft?.alias.trim() || duplicate || !specifications.length" type="submit">{{ t('common.confirm') }}</button></div></template>
    </BaseDialog>
    <BaseDialog :show="!!removing" :title="t('mcp.removeGroupTitle')" width="narrow" @close="removing=undefined">
      <div class="key-dialog key-confirm"><span class="key-confirm-symbol"><Icon name="trash" size="md"/></span><p class="key-confirm-message">{{ t('mcp.removeGroupConfirm',{name:removing?.alias}) }}</p></div>
      <template #footer><div class="key-dialog-actions"><button class="key-dialog-button key-dialog-cancel" @click="removing=undefined">{{ t('common.cancel') }}</button><button class="key-dialog-button key-dialog-danger" @click="remove">{{ t('mcp.deleteGroup') }}</button></div></template>
    </BaseDialog>
  </fieldset>
</template>

<style scoped>
.personal-section { border-top: 1px solid var(--tf-console-line); }
.personal-row { padding: 16px; background: var(--tf-console-surface); overflow-wrap: anywhere; }
.personal-row:first-of-type { border-radius: 16px 16px 0 0; }
.personal-row + .personal-row { border-top: 1px solid var(--tf-console-line); }
.personal-row:last-child { border-radius: 0 0 16px 16px; }
.personal-row:only-of-type { border-radius: 16px; }
.preference-actions { background: var(--studio-nav-bg, var(--tf-console-chrome)); }
#personal-mcp .input {
  background: var(--key-form-field);
  border: 1px solid var(--key-form-line);
  color: var(--key-form-ink);
  border-radius: 10px;
  min-height: 40px;
  padding: 9px 12px;
  font-size: 13px;
  box-shadow: none;
}
#personal-mcp .input:focus { border-color: var(--tf-console-active-ink); }
#personal-mcp input[type=checkbox] { accent-color: #536eff; border-radius: 5px; }
.spec-label { color: var(--tf-console-active-ink); }

.mode-switch {
  @apply grid w-full grid-cols-2 gap-1 rounded-xl p-1 text-xs font-medium sm:w-auto;
  background: var(--tf-console-table-head);
  color: var(--studio-muted, #69748d);
}
.mode-switch button { @apply rounded-lg px-3 py-2 transition; }
.mode-switch button[aria-pressed="true"] {
  background: var(--tf-console-surface);
  color: var(--tf-console-active-ink);
  box-shadow: var(--tf-console-card-shadow);
}
.platform-list {
  overflow: hidden;
  border-radius: 16px;
  background: var(--tf-console-surface);
  box-shadow: var(--tf-console-card-shadow);
}
.default-row {
  @apply gap-3 px-4 py-4 md:gap-5 md:px-5 md:py-5;
  overflow-wrap: anywhere;
}
.default-row:first-child { background: var(--tf-console-table-head); padding-block: 12px; }
.default-row + .default-row { border-top: 1px solid var(--tf-console-line); }
.group-order { display: grid; gap: 8px; container-type: inline-size; }
.group-order li {
  display: grid;
  grid-template-columns: 5.9em 1fr 1fr;
  align-items: center;
  column-gap: 10px;
  font-size: 13px;
}
.order-label {
  @apply rounded-md px-1 py-0.5 text-center text-xs;
  background: var(--tf-console-hover);
  color: var(--studio-muted, #69748d);
}
.group-order li:first-child .order-label {
  background: var(--tf-console-active-bg);
  color: var(--tf-console-active-ink);
}
@media (min-width: 768px) {
  .default-row { grid-template-columns: 1.1fr 2fr 4fr; }
}
@media (max-width: 767px) {
  .default-row:nth-child(2) { border: 0; }
}
@container (max-width: 425px) {
  .group-order li { grid-template-columns: 5.9em 1fr; }
  .group-order li > :nth-child(3) { grid-column: 2; }
}
</style>
