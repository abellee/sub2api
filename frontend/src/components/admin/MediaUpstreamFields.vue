<template>
  <section class="card space-y-5 p-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 class="text-lg font-medium">{{ t('mediaService.tabs.upstreamFields') }}</h2>
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="load">{{ t('mediaService.refresh') }}</button>
    </div>
    <p class="text-sm text-gray-500 dark:text-gray-400">{{ label('hint') }}</p>
    <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
    <form v-if="ready" class="space-y-4" @submit.prevent="save" @input="saved = false">
      <p v-if="!rules.length" class="py-3 text-sm text-gray-500">{{ label('empty') }}</p>
      <fieldset v-for="(rule, index) in rules" :key="index" :disabled="busy" class="min-w-0 space-y-3 rounded-lg border border-gray-200 p-4 dark:border-dark-700">
        <div class="flex items-center gap-4 text-sm">
          <span class="font-mono text-gray-500">#{{ index + 1 }}</span>
          <label class="flex items-center gap-2"><input v-model="rule.enabled" type="checkbox" />{{ label('enabled') }}</label>
          <button type="button" class="ml-auto text-red-600 dark:text-red-400" @click="remove(index)">{{ label('remove') }}</button>
        </div>
        <div class="grid gap-3 text-sm sm:grid-cols-2 xl:grid-cols-5">
          <label>{{ label('domain') }}<input v-model.trim="rule.domain" class="input mt-1 w-full" placeholder="api.example.com" required /></label>
          <label>{{ label('path') }}<input v-model.trim="rule.path" class="input mt-1 w-full" :placeholder="label('all')" /></label>
          <label>{{ label('field') }}<input v-model.trim="rule.field" class="input mt-1 w-full" placeholder="client_task_id" required /></label>
          <label>{{ label('type') }}
            <select v-model="rule.type" class="input mt-1 w-full" @change="resetValue(rule)">
              <option v-for="kind in types" :key="kind" :value="kind">{{ label(kind) }}</option>
            </select>
          </label>
          <label>{{ label('value') }}
            <select v-if="rule.type === 'variable'" v-model="rule.value" class="input mt-1 w-full" @change="rule.query_by_task_id = false">
              <option value="{task_id}">{{ label('task') }}</option>
              <option value="{model}">{{ label('model') }}</option>
            </select>
            <select v-else-if="rule.type === 'boolean'" v-model="rule.value" class="input mt-1 w-full">
              <option value="true">true</option><option value="false">false</option>
            </select>
            <input v-else v-model="rule.value" :inputmode="rule.type === 'number' ? 'decimal' : 'text'" :required="rule.type === 'number'" class="input mt-1 w-full" />
          </label>
        </div>
        <div v-if="rule.type === 'variable' && rule.value === '{task_id}'" class="space-y-1 text-sm">
          <label class="flex items-center gap-2"><input v-model="rule.query_by_task_id" type="checkbox" />{{ label('lookup') }}</label>
          <p class="pl-5 text-xs text-gray-500 dark:text-gray-400">{{ label('lookupHint') }}</p>
        </div>
      </fieldset>
      <div class="flex flex-wrap items-center gap-3">
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="add">{{ label('add') }}</button>
        <button type="submit" class="btn btn-primary" :disabled="busy">{{ label('save') }}</button>
        <span v-if="saved" role="status" class="text-sm text-green-600">{{ t('mediaService.saved') }}</span>
      </div>
      <p class="text-xs text-gray-500 dark:text-gray-400">{{ label('scope') }}</p>
    </form>
  </section>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { mediaServiceAPI as api } from '@/api/admin/mediaService'

const { t } = useI18n()
const label = (key: string) => t('mediaService.upstreamFields.' + key)
const types = ['variable', 'string', 'number', 'boolean'] as const
interface Rule {
  domain: string
  path: string
  field: string
  type: typeof types[number]
  value: string
  enabled: boolean
  query_by_task_id: boolean
}
interface View { settings: { upstream_fields?: Rule[] } }
const rules = ref<Rule[]>([])
const ready = ref(false), busy = ref(false), saved = ref(false), error = ref('')

function resetValue(rule: Rule) {
  rule.value = rule.type === 'variable' ? '{task_id}' : rule.type === 'boolean' ? 'false' : ''
  rule.query_by_task_id = false
}
function add() {
  saved.value = false
  rules.value.push({ domain: '', path: '', field: '', type: 'string', value: '', enabled: true, query_by_task_id: false })
}
function remove(index: number) {
  if (!window.confirm(label('confirm'))) return
  saved.value = false
  rules.value.splice(index, 1)
}
async function sync(method: 'GET' | 'PUT') {
  busy.value = true
  saved.value = false
  error.value = ''
  try {
    const view = method === 'GET' ? await api.agent<View>('GET', '/config')
      : await api.agent<View>('PUT', '/config', { upstream_fields: rules.value })
    if (!Array.isArray(view.settings?.upstream_fields)) throw new Error(label('unsupported'))
    rules.value = view.settings.upstream_fields
    ready.value = true
    saved.value = method === 'PUT'
  } catch (e) {
    error.value = (e as { message?: string })?.message || t('mediaService.failed')
  } finally {
    busy.value = false
  }
}
const load = () => sync('GET')
const save = () => sync('PUT')
onMounted(load)
</script>
