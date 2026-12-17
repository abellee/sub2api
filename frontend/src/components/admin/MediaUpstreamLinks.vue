<template>
  <section class="card space-y-5 p-5" data-testid="upstream-links">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 class="text-lg font-medium">{{ t('mediaService.tabs.upstreamLinks') }}</h2>
      <button class="btn btn-secondary" :disabled="loading || saving" @click="load()">{{ t('mediaService.refresh') }}</button>
    </div>
    <p class="text-sm text-gray-500">{{ t('mediaService.upstreamLinks.hint') }}</p>
    <p v-if="available && indexStatus" role="status" class="text-sm text-amber-700 dark:text-amber-300">{{ t(indexStatus) }}</p>
    <p v-if="error" role="alert" class="rounded bg-red-50 p-3 text-sm text-red-700 dark:bg-red-950 dark:text-red-200">{{ error }}</p>
    <p v-if="notice" role="status" class="text-sm text-green-600">{{ notice }}</p>
    <form class="flex flex-wrap items-end gap-3" @submit.prevent="setAllowed(newDomain, true)">
      <label for="upstream-domain" class="min-w-64 flex-1 text-sm">{{ t('mediaService.upstreamLinks.domain') }}
        <input id="upstream-domain" v-model="newDomain" class="input mt-2 w-full" placeholder="example.com" required :disabled="saving" />
      </label>
      <button class="btn btn-primary" :disabled="loading || saving || !available">{{ t('mediaService.upstreamLinks.add') }}</button>
    </form>
    <div class="grid gap-5 lg:grid-cols-[minmax(240px,1fr)_minmax(0,2fr)]" :aria-busy="loading">
      <div class="space-y-2">
        <button class="btn w-full" :class="selected ? 'btn-secondary' : 'btn-primary'" :disabled="loading || saving" @click="selectDomain('')">{{ t('mediaService.upstreamLinks.all') }}</button>
        <div v-for="group in domains" :key="group.domain" class="rounded-lg border p-3 dark:border-dark-700" :class="selected === group.domain ? 'border-primary-500' : 'border-gray-200'" data-testid="upstream-domain-row">
          <div class="flex flex-wrap items-center gap-2">
            <button class="min-w-0 flex-1 break-all text-left text-sm font-medium" :disabled="loading || saving" @click="selectDomain(group.domain)">{{ group.domain }}</button>
            <button class="btn btn-secondary btn-sm shrink-0" :disabled="loading || saving" :data-testid="`allow-${group.domain}`" @click="setAllowed(group.domain, !group.whitelisted)">{{ t(group.whitelisted ? 'mediaService.upstreamLinks.remove' : 'mediaService.upstreamLinks.add') }}</button>
          </div>
          <p class="mt-2 text-xs text-gray-500">{{ t('mediaService.upstreamLinks.count', { count: group.count }) }} · {{ t(group.whitelisted ? 'mediaService.upstreamLinks.direct' : 'mediaService.upstreamLinks.proxy') }}</p>
        </div>
        <p v-if="available && !indexStatus && !domains.length" class="py-3 text-sm text-gray-500">{{ t('mediaService.upstreamLinks.noDomains') }}</p>
      </div>
      <div class="min-w-0 space-y-3">
        <h3 class="break-all text-sm font-medium">{{ selected || t('mediaService.upstreamLinks.all') }}</h3>
        <p v-if="loading" class="py-4 text-sm text-gray-500">{{ t('common.loading') }}</p>
        <template v-else>
          <article v-for="link in links" :key="`${link.task_id}/${link.file_id}`" class="space-y-2 rounded-lg border border-gray-200 p-3 dark:border-dark-700" data-testid="upstream-link-row">
            <a :href="link.url" target="_blank" rel="noreferrer noopener" class="block break-all text-sm text-primary-500 underline">{{ link.url }}</a>
            <div class="flex flex-wrap items-center gap-3 text-xs text-gray-500">
              <span class="font-mono">{{ link.task_id }} / {{ link.file_id }}</span>
              <span>{{ formatDateTime(link.recorded_at) }}</span>
              <button class="text-primary-500" @click="copyLink(link.url)">{{ t('mediaService.upstreamLinks.copy') }}</button>
            </div>
          </article>
          <p v-if="available && !selected" class="py-4 text-sm text-gray-500">{{ t('mediaService.upstreamLinks.selectDomain') }}</p>
          <p v-else-if="available && !indexStatus && !links.length" class="py-4 text-sm text-gray-500">{{ t('mediaService.upstreamLinks.noLinks') }}</p>
        </template>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatDateTime } from '@/utils/format'
import { mediaServiceAPI as api, type UpstreamDomain, type UpstreamLink, type UpstreamLinksPage } from '@/api/admin/mediaService'

const { t } = useI18n()
const domains = ref<UpstreamDomain[]>([]), links = ref<UpstreamLink[]>([])
const selected = ref(''), newDomain = ref('')
const indexStatus = ref('')
const loading = ref(false), saving = ref(false), available = ref(false), error = ref(''), notice = ref('')

async function load() {
  loading.value = true; error.value = ''
  try {
    const query = new URLSearchParams({ page_size: '10', domain: selected.value })
    const result = await api.agent<UpstreamLinksPage>('GET', `/upstream-links?${query}`)
    indexStatus.value = result.incomplete ? 'mediaService.upstreamLinks.incomplete' : result.indexing ? 'mediaService.upstreamLinks.indexing' : ''
    domains.value = result.domains; links.value = result.links; available.value = true
  } catch (e) {
    available.value = false; links.value = []
    error.value = `${t('mediaService.upstreamLinks.unavailable')} ${getMessage(e)}`
  } finally { loading.value = false }
}
async function selectDomain(domain: string) { selected.value = domain; await load() }
function getMessage(e: unknown) { return e instanceof Error ? e.message : (e as { message?: string })?.message || t('mediaService.failed') }
async function setAllowed(domain: string, allowed: boolean) {
  saving.value = true; error.value = ''; notice.value = ''
  try {
    await api.agent('PUT', '/upstream-links/whitelist', { domain, allowed })
    newDomain.value = ''; notice.value = t('mediaService.saved'); await load()
  } catch (e) { error.value = getMessage(e) } finally { saving.value = false }
}
async function copyLink(url: string) {
  try { await navigator.clipboard.writeText(url); notice.value = t('mediaService.upstreamLinks.copied') }
  catch (e) { error.value = getMessage(e) }
}
onMounted(() => load())
</script>
