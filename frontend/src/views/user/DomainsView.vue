<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import StudioLayout from '@/components/user/dashboard/studio/DashboardStudioLayout.vue'
import DomainApplications from '@/components/domains/DomainApplications.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { domains, type DomainQuote } from '@/api/domains'
import { useAppStore } from '@/stores/app'
import { extractI18nErrorMessage } from '@/utils/apiError'

const app = useAppStore()
const { t } = useI18n()
const query = ref(''), error = ref('')
const results = ref<DomainQuote[] | null>(null)
const selected = ref<DomainQuote | null>(null)
const searching = ref(false), applying = ref(false)
const history = ref<InstanceType<typeof DomainApplications>>()

async function search() {
  if (searching.value || !query.value.trim()) return
  searching.value = true
  results.value = null
  error.value = ''
  try {
    results.value = await domains.search(query.value.trim())
  } catch (e) {
    error.value = extractI18nErrorMessage(e, t, 'domains.errors', t('common.error'))
  } finally {
    searching.value = false
  }
}

async function submit() {
  if (applying.value || !selected.value) return
  applying.value = true
  try {
    const { id } = await domains.apply(selected.value)
    app.showSuccess(t('domains.sent', { id }))
    results.value = results.value?.filter(q => q.name !== selected.value?.name) || null
    if (!results.value?.length) results.value = null
    void history.value?.reset()
  } catch (e) {
    results.value = null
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
              class="input min-w-0 flex-1" :placeholder="t('domains.placeholder')" :aria-label="t('domains.searchTitle')" @input="results = null; error = ''" />
            <button class="btn btn-primary shrink-0 gap-2" :disabled="searching || !query.trim()">
              <Icon name="search" size="sm" />{{ t(searching ? 'domains.checking' : 'domains.search') }}
            </button>
          </form>
          <p class="mt-3 text-xs leading-relaxed text-gray-500 dark:text-gray-400">{{ t('domains.terms') }}</p>
          <p v-if="error" role="alert" class="mt-4 text-sm text-red-500">{{ error }}</p>
          <div v-if="results" aria-live="polite" class="mt-5 divide-y divide-gray-100 dark:divide-dark-700">
            <p v-if="!results.length" class="py-5 text-center text-sm">{{ t('domains.noResults') }}</p>
            <div v-for="quote in results" :key="quote.name" class="flex flex-wrap items-center gap-3 py-4">
              <span class="min-w-0 flex-1 basis-44 break-all font-semibold">{{ quote.name }}</span>
              <template v-if="quote.available">
                <div class="text-sm tabular-nums">
                  {{ t('domains.first') }} <strong class="text-primary-600 dark:text-primary-400">${{ quote.registration }}</strong>
                  <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('domains.annual') }} ${{ quote.renewal }}</p>
                </div>
                <button class="btn btn-secondary btn-sm" @click="selected = quote">{{ t('domains.apply') }}</button>
              </template>
              <span v-else class="text-sm text-gray-500 dark:text-gray-400">{{ t('domains.' + quote.reason) }}</span>
            </div>
          </div>
        </div>
      </section>
      <DomainApplications ref="history" />
    </div>
    <BaseDialog :show="!!selected" :title="t('domains.apply')" width="narrow" @close="!applying && (selected = null)">
      <div v-if="selected" class="space-y-3 text-sm">
        <p class="break-all text-lg font-semibold">{{ selected.name }}</p>
        <p>{{ t('domains.first') }} <strong>${{ selected.registration }}</strong> · {{ t('domains.annual') }} ${{ selected.renewal }}</p>
        <p>{{ t('domains.consent', { amount: selected.registration }) }}</p>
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
