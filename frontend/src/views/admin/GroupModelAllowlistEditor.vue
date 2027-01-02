<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import type { ModelSeries } from '@/types'
import {
  addCustomModelAllowlistItem,
  assignModelSeries,
  invertModelAllowlistSelection,
  moveModelAllowlistItem,
  selectAllModelAllowlistItems,
  selectedModelAllowlistCount,
  type ModelAllowlistItem,
  type ModelAllowlistState,
} from './groupModelAllowlist'

const props = defineProps<{ state: ModelAllowlistState; loading: boolean }>()
const { t } = useI18n()
const manualOrder = ref(false)
const customEntry = ref('')
const customError = ref('')
const seriesName = ref('')
const nameInput = ref<HTMLInputElement>()
const editing = ref<ModelSeries>()
const collapsed = ref(new Set<string>())
const label = 'admin.groups.modelAllowlist.'
const duplicate = computed(() => props.state.series.some(series =>
  series !== editing.value && series.name.toLowerCase() === seriesName.value.trim().toLowerCase()
))
const grouped = computed(() => !manualOrder.value && props.state.series.length > 0)
const assignments = computed(() => {
  const result = new Map<string, string>()
  for (const series of props.state.series) {
    for (const id of series.models) result.set(id, series.name)
  }
  return result
})
const sections = computed(() => {
  const { items, series } = props.state
  if (!grouped.value) return [{ series: undefined, items }]
  const buckets = new Map<string, ModelAllowlistItem[]>()
  for (const entry of series) buckets.set(entry.name, [])
  const unassigned: ModelAllowlistItem[] = []
  for (const item of items) {
    const bucket = buckets.get(assignments.value.get(item.id) ?? '') ?? unassigned
    bucket.push(item)
  }
  return [
    ...series.map(entry => ({ series: entry, items: buckets.get(entry.name)! })),
    { series: undefined, items: unassigned },
  ]
})

function editSeries(series?: ModelSeries) {
  editing.value = series
  seriesName.value = series?.name ?? ''
  if (series) void nextTick(() => nameInput.value?.select())
}

function saveSeries() {
  const name = seriesName.value.trim()
  if (!name || duplicate.value) return
  const { series } = props.state
  if (editing.value) {
    collapsed.value.delete(editing.value.name)
    editing.value.name = name
  } else {
    series.push({ name, models: [] })
  }
  manualOrder.value = false
  editSeries()
}

function removeSeries(series: ModelSeries) {
  const list = props.state.series
  list.splice(list.indexOf(series), 1)
  collapsed.value.delete(series.name)
  collapsed.value.delete('')
  if (editing.value === series) editSeries()
}

function moveSeries(index: number, offset: number) {
  const list = props.state.series
  const [entry] = list.splice(index, 1)
  list.splice(index + offset, 0, entry)
}

function toggleSection(name: string) {
  if (!collapsed.value.delete(name)) collapsed.value.add(name)
}

function assign(id: string, event: Event) {
  const name = (event.target as HTMLSelectElement).value
  assignModelSeries(props.state, id, name)
  collapsed.value.delete(name)
}

function addCustom() {
  const error = addCustomModelAllowlistItem(props.state, customEntry.value)
  customError.value = error ? label + 'errors.' + error : ''
  if (!error) {
    customEntry.value = ''
    collapsed.value.delete('')
  }
}
</script>

<template>
  <div class="overflow-hidden rounded-lg border border-gray-200 bg-gray-50/50 text-xs text-gray-700 dark:border-dark-600 dark:bg-dark-800/40 dark:text-gray-300">
    <div class="space-y-2 border-b border-gray-200 px-3 py-2 dark:border-dark-600">
      <div class="flex flex-wrap items-center gap-2">
        <input ref="nameInput" v-model="seriesName" class="entry" :placeholder="t(label + 'seriesName')" :aria-label="t(label + 'seriesName')"
          @keydown.enter.prevent="saveSeries" />
        <button type="button" class="action text-primary-600 dark:text-primary-400" :disabled="!seriesName.trim() || duplicate" @click="saveSeries">
          {{ editing ? t('common.save') : t(label + 'addSeries') }}
        </button>
        <button v-if="editing" type="button" class="action" @click="editSeries()">{{ t('common.cancel') }}</button>
      </div>
      <p v-if="duplicate" class="text-red-500" role="alert">{{ t(label + 'duplicateSeries') }}</p>
      <p v-else class="text-gray-500 dark:text-gray-400">{{ t(label + 'seriesHint') }}</p>
      <div v-if="!loading && state.items.length" class="flex flex-wrap items-center gap-2">
        <span class="mr-auto tabular-nums">{{ t(label + 'selectedSummary', { selected: selectedModelAllowlistCount(state), total: state.items.length }) }}</span>
        <button v-if="state.series.length" type="button" class="action" @click="manualOrder = !manualOrder">
          {{ t(label + (manualOrder ? 'bySeries' : 'manualOrder')) }}
        </button>
        <button type="button" class="action" @click="selectAllModelAllowlistItems(state)">{{ t(label + 'selectAll') }}</button>
        <button type="button" class="action" @click="invertModelAllowlistSelection(state)">{{ t(label + 'invertSelection') }}</button>
      </div>
    </div>
    <div class="max-h-80 space-y-2 overflow-y-auto p-2">
      <p v-if="loading">{{ t(label + 'loading') }}</p>
      <template v-else>
        <p v-if="!state.items.length">{{ t(label + 'empty') }}</p>
        <section v-for="(section, index) in sections" :key="section.series?.name ?? ''" class="space-y-1">
          <div v-if="grouped && (section.series || section.items.length)" class="flex items-center gap-1 rounded bg-gray-100 px-2 py-1 dark:bg-dark-700">
            <button type="button" class="flex min-w-0 flex-1 items-center gap-1 py-1 text-left font-semibold"
              :aria-expanded="!collapsed.has(section.series?.name ?? '')" @click="toggleSection(section.series?.name ?? '')">
              <Icon :name="collapsed.has(section.series?.name ?? '') ? 'chevronRight' : 'chevronDown'" size="sm" />
              <span class="break-all">{{ section.series?.name ?? t('common.unassignedModels') }}</span>
              <span class="font-normal tabular-nums text-gray-500 dark:text-gray-400">{{ section.items.filter(item => item.selected).length }}/{{ section.items.length }}</span>
            </button>
            <template v-if="section.series">
              <button type="button" class="action" :title="t(label + 'renameSeries')" @click="editSeries(section.series)"><Icon name="edit" size="sm" /></button>
              <button type="button" class="action" :disabled="index === 0" :title="t(label + 'moveUp', { model: section.series.name })" @click="moveSeries(index, -1)"><Icon name="arrowUp" size="sm" /></button>
              <button type="button" class="action" :disabled="index === state.series.length - 1" :title="t(label + 'moveDown', { model: section.series.name })" @click="moveSeries(index, 1)"><Icon name="arrowDown" size="sm" /></button>
              <button type="button" class="action hover:text-red-500" :title="t(label + 'removeSeries')" @click="removeSeries(section.series)"><Icon name="trash" size="sm" /></button>
            </template>
          </div>
          <template v-if="!grouped || !collapsed.has(section.series?.name ?? '')">
            <div v-for="(item, row) in section.items" :key="item.id" class="flex items-center gap-1 rounded border border-gray-200 bg-white px-2 py-1.5 dark:border-dark-600 dark:bg-dark-800">
              <label class="flex min-w-0 flex-1 items-center gap-2 text-sm">
                <input v-model="item.selected" type="checkbox" class="h-4 w-4 shrink-0 rounded border-gray-300 text-primary-600 focus:ring-primary-500" />
                <span class="break-all">{{ item.id }}
                  <span v-if="item.id.includes('*')" class="rounded bg-primary-50 px-1 text-xs text-primary-600 dark:bg-primary-900/30 dark:text-primary-400">{{ t(label + 'wildcardTag') }}</span>
                </span>
              </label>
              <select v-if="grouped" :disabled="!item.selected" :aria-label="t(label + 'assignSeries', { model: item.id })"
                :value="assignments.get(item.id) ?? ''" class="w-1/3 max-w-44 truncate rounded border-gray-200 bg-transparent py-1 text-xs disabled:opacity-40 dark:border-dark-600 dark:bg-dark-800" @change="assign(item.id, $event)">
                <option value="">{{ t('common.unassignedModels') }}</option>
                <option v-for="series in state.series" :key="series.name" :value="series.name">{{ series.name }}</option>
              </select>
              <template v-else>
                <button type="button" class="action" :disabled="row === 0" :title="t(label + 'moveUp', { model: item.id })" @click="moveModelAllowlistItem(state, row, row - 1)"><Icon name="arrowUp" size="sm" /></button>
                <button type="button" class="action" :disabled="row === state.items.length - 1" :title="t(label + 'moveDown', { model: item.id })" @click="moveModelAllowlistItem(state, row, row + 1)"><Icon name="arrowDown" size="sm" /></button>
              </template>
            </div>
          </template>
        </section>
      </template>
    </div>
    <div class="border-t border-gray-200 px-3 py-2 dark:border-dark-600">
      <div class="flex items-center gap-2">
        <input v-model="customEntry" class="entry" :placeholder="t(label + 'customPlaceholder')" :disabled="loading" @keydown.enter.prevent="addCustom" />
        <button type="button" class="rounded bg-primary-600 px-3 py-1.5 font-medium text-white hover:bg-primary-700" :disabled="loading" @click="addCustom">
          {{ t(label + 'addCustom') }}
        </button>
      </div>
      <p v-if="customError" class="mt-1 text-red-500" role="alert">{{ t(customError) }}</p>
    </div>
  </div>
</template>

<style scoped>
.entry {
  @apply min-w-0 flex-1 rounded border border-gray-300 bg-white px-2 py-1.5 text-sm focus:border-primary-500 focus:outline-none dark:border-dark-500 dark:bg-dark-700;
}
.action {
  @apply rounded p-1 font-medium hover:bg-gray-200 disabled:opacity-40 dark:hover:bg-dark-600;
}
</style>
