<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { domains, type DomainSettings } from '@/api/domains'
import { useAppStore } from '@/stores/app'
import AppLayout from '@/components/layout/AppLayout.vue'
import DomainApplications from '@/components/domains/DomainApplications.vue'
import UserSelector from './settings/OpenAIFastPolicyUserSelector.vue'
import { extractI18nErrorMessage } from '@/utils/apiError'

const { t } = useI18n()
const app = useAppStore()
const config = ref<DomainSettings>()
const token = ref(''), suffixes = ref('')
const clear = ref(false), busy = ref(false), editing = ref(false)
const account = ref('')
function populate(data: DomainSettings) {
  config.value = data
  account.value = data.account_id
  token.value = ''
  clear.value = false
  suffixes.value = data.suffixes.join(', ')
}
function onRateInput(event: Event) {
  if (config.value && (event.target as HTMLInputElement).valueAsNumber === 0) config.value.round_up = false
}
async function load() {
  busy.value = true
  try {
    populate(await domains.settings())
    editing.value = !config.value?.configured
  } catch {
    app.showError(t('domains.loadError'))
  } finally {
    busy.value = false
  }
}
async function save() {
  if (!config.value || busy.value) return
  busy.value = true
  try {
    const draft = { ...config.value, suffixes: suffixes.value.split(/[\s,，]+/).filter(Boolean) }
    populate(await domains.save(draft, clear.value ? '' : token.value.trim(), clear.value))
    app.showSuccess(t('common.saved'))
    editing.value = false
  } catch (e) {
    app.showError(extractI18nErrorMessage(e, t, 'domains.errors', t('common.error')))
  } finally {
    busy.value = false
  }
}
onMounted(load)
</script>

<template>
  <AppLayout>
    <div class="mx-auto max-w-6xl space-y-5 text-gray-900 dark:text-gray-100">
      <section class="card !overflow-visible p-5 sm:p-6">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="flex flex-wrap items-center gap-3">
            <h2 class="text-base font-semibold">{{ t('domains.settings') }}</h2>
            <span v-if="config" class="rounded-full px-2.5 py-1 text-xs" :class="config.configured ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-400' : 'bg-amber-500/10 text-amber-700 dark:text-amber-400'">
              {{ t(config.configured ? 'domains.ready' : 'domains.setup') }}
            </span>
          </div>
          <div class="flex gap-2">
            <router-link class="btn btn-secondary btn-sm" to="/domains">{{ t('domains.preview') }}</router-link>
            <button v-if="config" class="btn btn-secondary btn-sm" :aria-expanded="editing" @click="editing = !editing">
              {{ t(editing ? 'domains.collapse' : 'domains.edit') }}
            </button>
            <button v-else class="btn btn-secondary btn-sm" :disabled="busy" @click="load">{{ t(busy ? 'common.loading' : 'common.refresh') }}</button>
          </div>
        </div>
        <form v-if="config" v-show="editing" class="mt-5 border-t border-gray-100 pt-5 text-sm dark:border-dark-700" @submit.prevent="save">
          <fieldset :disabled="busy" class="space-y-6">
            <div class="grid gap-6 md:grid-cols-2">
              <div class="space-y-3">
                <h3 class="font-semibold">{{ t('domains.scope') }}</h3>
                <div class="flex flex-wrap gap-x-6 gap-y-2">
                  <label v-for="mode in ['all','selected']" :key="mode" class="flex cursor-pointer items-center gap-2">
                    <input v-model="config.visibility" type="radio" name="scope" :value="mode" />{{ t('domains.' + mode) }}
                  </label>
                </div>
                <p class="text-xs leading-relaxed text-gray-500 dark:text-gray-400">{{ t('domains.scopeHint') }}</p>
                <UserSelector v-if="config.visibility === 'selected'" v-model="config.user_ids" accounts-only />
              </div>
              <div class="space-y-3">
                <h3 class="font-semibold">Cloudflare Registrar</h3>
                <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('domains.readOnly') }}</p>
                <label class="block">Account ID
                  <input v-model.trim="config.account_id" class="input mt-1" :disabled="clear" maxlength="32" pattern="[0-9a-fA-F]{32}" autocomplete="off" :required="!!token || config.configured" />
                </label>
                <label class="block">API Token
                  <input v-model="token" type="password" class="input mt-1" autocomplete="new-password" :disabled="clear"
                    :placeholder="config.configured ? t('domains.keep') : 'Registrar Domains Read'" :required="!!config.account_id && config.account_id !== account" />
                </label>
                <label v-if="config.configured" class="flex items-center gap-2">
                  <input v-model="clear" type="checkbox" />{{ t('domains.clear') }}
                </label>
              </div>
            </div>
            <div class="space-y-3 border-t border-gray-100 pt-5 dark:border-dark-700">
              <h3 class="font-semibold">{{ t('domains.pricing') }}</h3>
              <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('domains.formula') }}</p>
              <div class="grid gap-4 sm:grid-cols-2 md:grid-cols-4">
                <label>{{ t('domains.multiplier') }}
                  <input v-model="config.multiplier" class="input mt-1" type="number" required min="0.0001" max="10000" step="0.0001" />
                </label>
                <label>{{ t('domains.fee') }}
                  <input v-model="config.fee" class="input mt-1" type="number" required min="0" max="1000000" step="0.01" />
                </label>
                <label>{{ t('domains.rate') }}
                  <input v-model="config.usd_to_cny_rate" name="usd_to_cny_rate" class="input mt-1" type="number"
                    required min="0" max="10000" step="0.000001" @input="onRateInput" />
                </label>
                <label class="flex items-center gap-2 sm:pt-5">
                  <input v-model="config.round_up" name="round_up" type="checkbox" :disabled="!(Number(config.usd_to_cny_rate) > 0)" />
                  {{ t('domains.roundUp') }}
                </label>
              </div>
              <p class="text-xs leading-relaxed text-gray-500 dark:text-gray-400">{{ t('domains.rateHint') }}</p>
              <label class="block">{{ t('domains.suffixes') }}
                <input v-model="suffixes" class="input mt-1" :placeholder="t('domains.suffixHint')" />
              </label>
            </div>
            <div class="flex justify-end">
              <button class="btn btn-primary" :disabled="busy">{{ t(busy ? 'common.submitting' : 'common.save') }}</button>
            </div>
          </fieldset>
        </form>
      </section>
      <DomainApplications admin />
    </div>
  </AppLayout>
</template>
