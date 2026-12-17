<script setup lang="ts">
import { computed, onMounted, ref, watch, toRaw } from 'vue'
import { useI18n } from 'vue-i18n'
import { creativeKinds, mcpAPI, type CreativeSettings, type CreativeDefaults, type CreativeFavorite as Favorite, type CreativeOption as Option, type CreativePreferences as Preferences } from '@/api/mcp'
import { Icon } from '@/components/icons'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Input from '@/components/common/Input.vue'
import TextArea from '@/components/common/TextArea.vue'
import Select, { type SelectOption } from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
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
const supportsBackupModels = ref(false)
const draft = ref<Favorite & { backup_ids: number[]; backup_models: Record<number, string> }>()
const original = ref<Favorite>()
const removing = ref<Favorite>()
const error = ref('')
const saved = ref(false)
const busy = ref(false)
const entries = (k: Family) => prefs.value?.entries.filter(f => f.type === k) ?? []
const option = (f: Favorite, id = f.id) => options.value.find(o => o.type === f.type && o.id === id)
const available = (k: Family) => options.value.filter(o => o.type === k)
const models = (f: Favorite, id = f.id) => [...new Set(option(f, id)?.capabilities.map(c => c.model))]
function modelLabel(f: Favorite) {
  if (f.preferred_model) return f.preferred_model
  const availableModels = models(f)
  return availableModels.length === 1 ? availableModels[0] : t('mcp.autoModel')
}
const groupOptions = computed(() => draft.value ? available(draft.value.type).map(o => ({
  value: o.id, label: o.name + ' · ×' + o.rate
})) : [])
function modelOptions(f: Favorite, id: number, model?: string) {
  const names = models(f, id)
  const auto = t('mcp.autoModel') + (names.length === 1 ? ' · ' + names[0] : '')
  const result: SelectOption[] = [{ value: '', label: auto }]
  if (model && !names.includes(model)) {
    result.push({ value: model, label: model + ' · ' + t('mcp.defaultUnavailable'), disabled: true })
  }
  return result.concat(names.map(value => ({ value, label: value })))
}
const backupOptions = computed(() => {
  const f = draft.value
  if (!f) return []
  return available(f.type)
    .filter(o => o.id !== f.id && !f.backup_ids.includes(o.id))
    .map(o => ({ value: o.id, label: groupLabel(o) }))
})
function groupLabel(group: Option) {
  return [group.name, ...new Set(group.capabilities.map(c => c.model)), '×' + group.rate].join(' · ')
}
function backupLabel(f: Favorite, id: number) {
  const group = option(f, id)
  if (!group) return t('mcp.unavailable')
  const names = models(f, id)
  const model = f.backup_models?.[id] || (names.length === 1 ? names[0] : t('mcp.autoModel'))
  return [group.name, model, '×' + group.rate].join(' · ')
}
function setBackupModel(id: number, value: SelectOption['value']) {
  const f = draft.value!
  if (value) f.backup_models[id] = String(value)
  else delete f.backup_models[id]
}
function removeBackup(id: number) {
  const f = draft.value!
  f.backup_ids = f.backup_ids.filter(other => other !== id)
  delete f.backup_models[id]
}
const hasBackupModels = (f: Favorite) => !!Object.keys(f.backup_models ?? {}).length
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
function changeGroup(value: SelectOption['value']) {
  const f = draft.value!
  if (value === f.id) return
  f.id = Number(value)
  removeBackup(f.id)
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
    prefs.value = result.preferences
    defaults.value = result.defaults
    options.value = result.options
    supportsGroupBackups.value = !!result.supports_group_backups
    supportsBackupModels.value = !!result.supports_backup_models
    supportsPreferredModel.value = !!result.supports_preferred_model
    platformModels.value = result.platform_models
    publish()
  } catch (e) { error.value = (e as Error).message || t('mcp.preferencesLoadFailed') }
  finally { busy.value = false }
}
onMounted(load)
function edit(k: Family, f?: Favorite) {
  original.value = f
  if (f) {
    draft.value = { preferred_model: '', ...f, backup_ids: [...(f.backup_ids ?? [])], backup_models: { ...f.backup_models } }
    return
  }
  const groups = available(k)
  const first = groups.find(o => !entries(k).some(row => row.id === o.id)) ?? groups[0]
  draft.value = { type: k, preferred_model: '', id: first.id, alias: '', description: '', default: !entries(k).length, backup_ids: [], backup_models: {} }
}
function makeDefault(f: Favorite) {
  for (const item of entries(f.type)) item.default = item === f
}
function apply() {
  const f = draft.value
  if (!prefs.value || !f || !selected.value || !f.alias.trim() || duplicate.value) return
  f.alias = f.alias.trim()
  f.description = f.description.trim()
  if (f.default) entries(f.type).forEach(row => { row.default = false })
  if (original.value) Object.assign(original.value, f)
  else prefs.value.entries.push(f)
  close()
}
function close() { draft.value = undefined; original.value = undefined }
function remove() {
  if (prefs.value) prefs.value.entries = prefs.value.entries.filter(f => f !== removing.value)
  removing.value = undefined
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
  if (!supportsBackupModels.value && prefs.value.entries.some(hasBackupModels)) {
    error.value = t('mcp.backupModelPending')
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
        <div v-for="f in entries(k)" :key="f.alias" class="personal-row flex flex-wrap items-center gap-x-4 gap-y-2">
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
      <CreativeExamples :settings="{ preferences: prefs, options, defaults, platform_models: platformModels }" />
    </template>
    <div class="flex flex-wrap items-center justify-end gap-3" :class="{ 'preference-actions sticky bottom-0 z-10 py-3 backdrop-blur': prefs.custom }">
      <span v-if="error" role="alert" class="mr-auto text-red-600">{{ error }}</span><span v-else-if="saved" role="status" class="mr-auto text-emerald-600">{{ t(preview?'mcp.savedDemo':'mcp.preferencesSaved') }}</span>
      <button class="btn btn-secondary" v-if="prefs.custom" @click="prefs.custom=false">{{ t('mcp.reset') }}</button>
      <button class="btn btn-primary" data-testid="save-preferences" @click="save">{{ t('mcp.savePreferences') }}</button>
    </div>
    <BaseDialog :show="!!draft" :title="t(original?'mcp.editGroup':'mcp.addGroup')" width="normal" @close="close">
      <form v-if="draft" id="personal-mcp" class="key-dialog space-y-4 text-sm" @submit.prevent="apply">
        <div class="space-y-2">
          <label for="personal-group">{{ t('mcp.historyGroup') }}</label>
          <Select id="personal-group" :model-value="draft.id" :options="groupOptions" :aria-label="t('mcp.historyGroup')"
            :placeholder="t('mcp.unavailable')" dropdown-class="creative-dropdown" @update:model-value="changeGroup" />
        </div>
        <div class="space-y-2">
          <label for="personal-model">{{ t('mcp.preferredModel') }}</label>
          <Select id="personal-model" v-model="draft.preferred_model" :options="modelOptions(draft, draft.id, draft.preferred_model)" :aria-label="t('mcp.preferredModel')"
            dropdown-class="creative-dropdown" data-testid="preferred-model" />
          <div class="flex flex-wrap gap-x-4 gap-y-1 text-xs">
            <span v-for="row in specifications" :key="row.kind" class="spec-label">{{ t('mcp.' + row.kind) }} · {{ row.specs.join(' / ') }}</span>
          </div>
          <p class="text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('mcp.preferredHint') }}</p>
          <p v-if="draft.preferred_model && !supportsPreferredModel" class="text-xs text-amber-600">{{ t('mcp.modelServerPending') }}</p>
        </div>
        <fieldset class="min-w-0 space-y-2">
          <legend class="font-medium">{{ t('mcp.groupBackups') }}</legend>
          <div v-for="(id, i) in draft.backup_ids" :key="id" class="backup-row space-y-2 py-2 text-xs">
            <div class="flex items-center gap-2">
              <span class="min-w-0 flex-1 break-words font-medium">{{ i + 1 }}. {{ option(draft, id)?.name || t('mcp.unavailable') }}
                <span v-if="option(draft, id)" class="ml-1 text-gray-500 dark:text-gray-400">×{{ option(draft, id)?.rate }}</span>
              </span>
              <button type="button" class="p-1 disabled:opacity-30" :disabled="!i" :aria-label="t('mcp.up')" @click="moveBackup(i, -1)"><Icon name="arrowUp" size="sm" /></button>
              <button type="button" class="p-1 disabled:opacity-30" :disabled="i === draft.backup_ids.length - 1" :aria-label="t('mcp.down')" @click="moveBackup(i, 1)"><Icon name="arrowDown" size="sm" /></button>
              <button type="button" class="p-1 text-red-500" @click="removeBackup(id)">{{ t('mcp.remove') }}</button>
            </div>
            <div v-if="option(draft, id)" class="flex items-center gap-3">
              <label :for="'backup-model-' + id" class="shrink-0">{{ t('mcp.backupModel') }}</label>
              <Select :id="'backup-model-' + id" class="min-w-0 flex-1" :model-value="draft.backup_models[id] || ''"
                :aria-label="option(draft, id)?.name + ' · ' + t('mcp.backupModel')" dropdown-class="creative-dropdown"
                :options="modelOptions(draft, id, draft.backup_models[id])" @update:model-value="setBackupModel(id, $event)" />
            </div>
          </div>
          <Select v-if="draft.backup_ids.length < 15" :model-value="null" :options="backupOptions"
            :placeholder="t(backupOptions.length ? 'mcp.backup' : 'mcp.noBackup')" :aria-label="t('mcp.backup')"
            :disabled="!backupOptions.length" dropdown-class="creative-dropdown" data-testid="add-backup"
            @update:model-value="draft.backup_ids.push(Number($event))" />
          <p class="text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('mcp.groupBackupsHint') }}</p>
          <p v-if="!supportsGroupBackups && draft.backup_ids.length" class="text-xs text-amber-600">{{ t('mcp.backupServerPending') }}</p>
          <p v-else-if="!supportsBackupModels && hasBackupModels(draft)" class="text-xs text-amber-600">{{ t('mcp.backupModelPending') }}</p>
        </fieldset>
        <Input id="personal-alias" v-model="draft.alias" :label="t('mcp.groupAlias')" required maxlength="40"
          :error="duplicate ? t('mcp.duplicate') : undefined" />
        <TextArea id="personal-description" v-model="draft.description" :label="t('mcp.groupDescription')" maxlength="160" rows="2" />
        <div class="flex items-center justify-between gap-3">
          <label for="personal-default" class="cursor-pointer">{{ t('mcp.setDefault') }}</label>
          <Toggle id="personal-default" v-model="draft.default" />
        </div>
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
#personal-mcp :deep(label), #personal-mcp legend { color: var(--key-form-ink); font-size: 13px; font-weight: 500; }
#personal-mcp :deep(.input),
#personal-mcp :deep(.select-trigger) {
  background: var(--key-form-field);
  border: 1px solid var(--key-form-line);
  color: var(--key-form-ink);
  border-radius: 10px;
  min-height: 40px;
  padding: 9px 12px;
  font-size: 13px;
  box-shadow: none;
}
#personal-mcp :deep(.input:focus),
#personal-mcp :deep(.select-trigger:focus-visible),
#personal-mcp :deep(.select-trigger-open) {
  border-color: var(--tf-console-active-ink);
  box-shadow: 0 0 0 3px var(--key-form-haze);
}
#personal-mcp :deep(.select-icon) { color: var(--key-form-muted); }
#personal-default[aria-checked="true"] { background: var(--tf-console-action-gradient); }
#personal-default[aria-checked="false"] { background: var(--key-form-line); }
.backup-row + .backup-row { border-top: 1px solid var(--key-form-line); }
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
