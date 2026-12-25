<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { domainPrice } from '@/utils/domainPrice'
import StudioLayout from '@/components/user/dashboard/studio/DashboardStudioLayout.vue'
import DomainApplications from '@/components/domains/DomainApplications.vue'
import DomainLoadMore from '@/components/domains/DomainLoadMore.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { domains, type DomainQuote } from '@/api/domains'
import { useAppStore } from '@/stores/app'
import { extractI18nErrorMessage } from '@/utils/apiError'

const app = useAppStore()
const { t } = useI18n()
const query = ref(''), error = ref('')
const names = ref<string[] | null>(null)
const quotes = ref(new Map<string, DomainQuote>())
const suffix = ref('')
const loadingMore = ref(false), moreError = ref('')
const extension = (name: string) => name.slice(name.indexOf('.'))
const suffixes = computed(() => [...new Set(names.value?.map(extension))])
const visibleNames = computed(() => (names.value ?? []).filter(name => !suffix.value || extension(name) === suffix.value))
const remaining = computed(() => visibleNames.value.filter(name => !quotes.value.has(name)))
const groups = computed(() => {
  const bySuffix = new Map<string, DomainQuote[]>()
  for (const name of visibleNames.value) {
    const quote = quotes.value.get(name)
    if (!quote) continue
    const key = extension(name)
    const group = bySuffix.get(key)
    if (group) group.push(quote)
    else bySuffix.set(key, [quote])
  }
  return bySuffix
})
const selected = ref<DomainQuote | null>(null)
const searching = ref(false), applying = ref(false)
const history = ref<InstanceType<typeof DomainApplications>>()

function clearSearch() {
  names.value = null
  quotes.value = new Map()
  suffix.value = error.value = moreError.value = ''
  loadingMore.value = false
}

async function search() {
  if (searching.value || !query.value.trim()) return
  searching.value = true
  clearSearch()
  try {
    const page = await domains.search(query.value.trim())
    names.value = [...page.items.map(item => item.name), ...page.remaining]
    for (const item of page.items) quotes.value.set(item.name, item)
  } catch (e) {
    error.value = extractI18nErrorMessage(e, t, 'domains.errors', t('common.error'))
  } finally {
    searching.value = false
  }
}

async function loadMore() {
  if (loadingMore.value || !remaining.value.length) return
  const current = quotes.value
  loadingMore.value = true
  moreError.value = ''
  try {
    const items = await domains.check(remaining.value.slice(0, 10))
    for (const item of items) current.set(item.name, item)
  } catch (e) {
    if (current === quotes.value) moreError.value = extractI18nErrorMessage(e, t, 'domains.errors', t('domains.moreError'))
  } finally {
    if (current === quotes.value) loadingMore.value = false
  }
}

function changeSuffix() {
  moreError.value = ''
  if (!groups.value.size) void loadMore()
}

async function submit() {
  if (applying.value || !selected.value) return
  applying.value = true
  try {
    const { id } = await domains.apply(selected.value)
    app.showSuccess(t('domains.sent', { id }))
    names.value = (names.value ?? []).filter(name => name !== selected.value?.name)
    if (!names.value.length) clearSearch()
    else if (suffix.value && !suffixes.value.includes(suffix.value)) suffix.value = ''
    void history.value?.reset()
  } catch (e) {
    clearSearch()
    error.value = extractI18nErrorMessage(e, t, 'domains.errors', t('common.error'))
  } finally {
    applying.value = false
    selected.value = null
  }
}
</script>

<template>
  <StudioLayout>
    <div class="mx-auto max-w-5xl space-y-5 text-gray-900 dark:text-gray-100">
      <section class="card relative overflow-hidden p-5 sm:p-8">
        <div class="pointer-events-none absolute inset-x-0 top-0 h-40 bg-gradient-to-br from-primary-500/10 via-transparent to-transparent"></div>
        <div class="relative">
          <h2 class="text-xl font-semibold tracking-tight">{{ t('domains.searchTitle') }}</h2>
          <p class="mt-2 text-sm text-gray-500 dark:text-gray-400">{{ t('domains.searchHint') }}</p>
          <form class="mt-5 flex gap-2" @submit.prevent="search">
            <input v-model="query" type="search" :disabled="searching" required maxlength="100" autocomplete="off" autocapitalize="off" :spellcheck="false"
              class="input min-w-0 flex-1" :placeholder="t('domains.placeholder')" :aria-label="t('domains.searchTitle')" @input="clearSearch" />
            <button class="btn btn-primary shrink-0 gap-2" :disabled="searching || !query.trim()">
              <Icon name="search" size="sm" />{{ t(searching ? 'domains.checking' : 'domains.search') }}
            </button>
          </form>
          <p class="mt-3 text-xs leading-relaxed text-gray-500 dark:text-gray-400">{{ t('domains.terms') }}</p>
          <p v-if="error" role="alert" class="mt-4 text-sm text-red-500">{{ error }}</p>
          <div v-if="names" aria-live="polite" class="mt-5">
            <p v-if="!names.length" class="py-5 text-center text-sm">{{ t('domains.noResults') }}</p>
            <select v-if="suffixes.length > 1" v-model="suffix" class="input mb-2 w-auto max-w-full text-sm"
              :aria-label="t('domains.suffixFilter')" :disabled="loadingMore" @change="changeSuffix">
              <option value="">{{ t('domains.allSuffixes') }} ({{ names.length }})</option>
              <option v-for="key in suffixes" :key="key" :value="key">{{ key }}</option>
            </select>
            <div v-if="names.length" :key="suffix" class="max-h-[60dvh] overflow-y-auto pr-1">
              <section v-for="[key, items] in groups" :key="key" class="mt-3">
                <h3 v-if="suffixes.length > 1 && !suffix" class="sticky top-0 z-10 break-all rounded-lg bg-gray-50 px-3 py-2 text-sm font-semibold dark:bg-dark-800">{{ key }}</h3>
                <div class="divide-y divide-gray-100 dark:divide-dark-700">
                  <div v-for="quote in items" :key="quote.name" class="flex flex-wrap items-center gap-3 py-4">
                    <span class="min-w-0 flex-1 basis-44 break-all font-semibold">{{ quote.name }}</span>
                    <template v-if="quote.available">
                      <div class="text-sm tabular-nums">
                        {{ t('domains.first') }} <strong class="text-primary-600 dark:text-primary-400">{{ domainPrice(quote, quote.registration) }}</strong>
                        <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('domains.annual') }} {{ domainPrice(quote, quote.renewal) }}</p>
                      </div>
                      <button class="btn btn-secondary btn-sm" @click="selected = quote">{{ t('domains.apply') }}</button>
                    </template>
                    <span v-else class="text-sm text-gray-500 dark:text-gray-400">{{ t('domains.' + quote.reason) }}</span>
                  </div>
                </div>
              </section>
              <DomainLoadMore v-if="remaining.length" :key="quotes.size" :loading="loadingMore" :error="moreError" @load="loadMore" />
              <p v-else-if="visibleNames.length > 1" class="pt-3 text-center text-xs text-gray-500">{{ t('domains.end') }}</p>
            </div>
          </div>
        </div>
      </section>
      <DomainApplications ref="history" />
    </div>
    <BaseDialog :show="!!selected" :title="t('domains.apply')" width="narrow" @close="!applying && (selected = null)">
      <div v-if="selected" class="space-y-3 text-sm">
        <p class="break-all text-lg font-semibold">{{ selected.name }}</p>
        <p>{{ t('domains.first') }} <strong>{{ domainPrice(selected, selected.registration) }}</strong> · {{ t('domains.annual') }} {{ domainPrice(selected, selected.renewal) }}</p>
        <p>{{ t('domains.consent', { amount: domainPrice(selected, selected.registration) }) }}</p>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button class="btn btn-secondary" :disabled="applying" @click="selected = null">{{ t('common.cancel') }}</button>
          <button class="btn btn-primary" :disabled="applying" @click="submit">{{ t(applying ? 'common.submitting' : 'domains.submit') }}</button>
        </div>
      </template>
    </BaseDialog>
  </StudioLayout>
</template>
