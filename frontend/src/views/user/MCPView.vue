<template>
  <component :is="standalone ? 'main' : AppLayout" :class="standalone ? 'tokenfree-console min-h-screen bg-gray-50 p-4 dark:bg-dark-950 sm:p-8' : ''">
    <div class="mx-auto max-w-5xl space-y-5 text-gray-900 dark:text-gray-100">
      <header v-if="standalone" class="flex flex-wrap items-center justify-between gap-4">
        <div class="flex items-center gap-3"><span class="rounded-2xl bg-primary-600 p-3 text-white"><Icon name="mcp" size="lg"/></span><div><h1 class="text-xl font-semibold">{{ t('mcp.title') }}</h1><p class="mt-1 text-xs text-gray-500">{{ t('mcp.description') }}</p></div></div>
        <div class="flex flex-wrap items-center gap-3 text-xs"><span class="rounded-lg bg-amber-50 px-3 py-2 text-amber-800">{{ t('mcp.demo') }}</span><a class="text-primary-600" href="/settings/mcp">{{ t('mcp.live') }} →</a></div>
      </header>
      <div v-else-if="demo" class="rounded-lg bg-amber-50 px-4 py-3 text-sm text-amber-800 dark:bg-amber-900/30 dark:text-amber-200">{{ t('mcp.demo') }}</div>
      <nav class="flex gap-2 overflow-x-auto border-b border-gray-200 dark:border-dark-700" :aria-label="t('mcp.title')">
        <button v-for="item in tabs" :key="item.id" :data-testid="'tab-'+item.id" class="flex shrink-0 items-center gap-2 border-b-2 px-2 py-3 text-sm font-medium transition sm:px-4" :class="tab===item.id ? 'border-primary-600 text-primary-600 dark:text-primary-300' : 'border-transparent text-gray-500 hover:text-primary-500'" :aria-current="tab===item.id ? 'page' : undefined" @click="switchTab(item.id)"><Icon class="hidden sm:block" :name="item.icon" size="sm"/>{{ t(item.label) }}</button>
      </nav>
      <div v-if="openedPrefs" v-show="tab==='preferences'">
        <CreativePreferences v-if="mediaEndpoint" :preview="demo" />
        <section v-else class="card p-5 text-sm">
          <p>{{ connectionError || t(connectionLoading ? 'mcp.configLoading' : 'mcp.creativeClosed') }}</p>
          <button v-if="connectionError" class="btn btn-secondary mt-3" @click="loadConnection">{{ t('common.refresh') }}</button>
          <a v-if="dev && !connectionLoading" class="mt-3 block text-primary-600" href="/__preview/mcp">{{ t('mcp.demo') }} →</a>
        </section>
      </div>
      <section v-if="tab==='history'" class="card overflow-hidden p-5">
        <div class="mb-4 flex items-center justify-between"><h2 class="font-semibold">{{ t('mcp.historyTitle') }}</h2><button class="btn btn-secondary btn-sm" :disabled="historyLoading" @click="loadHistory">{{ t('common.refresh') }}</button></div>
        <p v-if="historyError" class="text-sm text-red-500" role="alert">{{ historyError }}</p>
        <p v-else-if="historyLoading || !records.length" class="py-10 text-center text-sm text-gray-500">{{ t(historyLoading?'mcp.loadingCalls':'mcp.historyEmpty') }}</p>
        <div v-else class="overflow-x-auto"><table class="w-full whitespace-nowrap text-left text-sm">
          <thead class="text-xs text-gray-500"><tr><th v-for="key in ['historyApp','model','historyGroup','jobStatus','historyCost','historyOutput']" :key="key" class="p-3">{{ t('mcp.'+key) }}</th></tr></thead>
          <tbody><tr v-for="(row,i) in records" :key="i" class="border-t border-gray-100 dark:border-dark-700">
            <td class="p-3">{{ row.app }}<div class="mt-1 text-xs text-gray-500">{{ formatDate(row.created_at) }}</div></td>
            <td class="p-3">{{ row.model }}<div class="mt-1 text-xs text-gray-500">{{ t('mcp.'+row.kind) }} · {{ row.spec }}</div></td>
            <td class="p-3">{{ row.alias || row.group || '—' }}<div v-if="row.alias" class="mt-1 text-xs text-gray-500">{{ row.group }}</div></td>
            <td class="p-3" :class="row.status==='completed'?'text-emerald-600':'text-gray-500'">{{ t('mcp.jobs.'+row.status) }}</td>
            <td class="p-3 font-mono">{{ row.cost == null ? '—' : '$'+row.cost }}</td>
            <td class="p-3"><a v-if="row.url" class="text-primary-600" :href="row.url" target="_blank" rel="noopener noreferrer">{{ t('mcp.historyOpen') }}</a><span v-else>—</span></td>
          </tr></tbody></table></div>
      </section>
      <div v-show="tab==='connect'" class="space-y-5">
      <CreativeUpload v-if="uploadId" :id="uploadId" />
      <section v-if="mediaEndpoint" class="card space-y-3 p-5 sm:p-6">
        <h2 class="text-lg font-semibold">{{ t('mcp.mediaTitle') }}</h2>
        <p class="text-sm text-gray-500">{{ t('mcp.mediaInfo') }}</p>
        <div class="flex flex-wrap gap-2">
          <input class="input min-w-0 flex-1 font-mono text-sm" :aria-label="t('mcp.mediaTitle')" :value="mediaEndpoint" readonly />
          <button data-testid="copy-media" class="btn btn-secondary" @click="copyToClipboard(mediaEndpoint)">{{ t('mcp.copyEndpoint') }}</button>
        </div>
      </section>
      <section v-if="!endpoint && !mediaEndpoint && !connectionError && !connectionLoading" class="card p-5 text-sm" :aria-busy="connectionLoading">
        {{ t(connectionLoading ? 'mcp.connectionLoading' : 'mcp.creativeClosed') }}
      </section>
      <section v-if="endpoint || connectionError || connectionLoading" class="card p-5 sm:p-6" aria-labelledby="mcp-connection-title" :aria-busy="connectionLoading">
        <div class="flex items-start gap-3">
          <div class="rounded-xl bg-primary-50 p-3 text-primary-600 dark:bg-primary-900/20 dark:text-primary-400">
            <Icon name="mcp" size="lg" />
          </div>
          <div>
            <h2 id="mcp-connection-title" class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('mcp.connectionTitle') }}</h2>
            <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('mcp.connectionDescription') }}</p>
          </div>
        </div>
        <div class="mt-5">
          <label for="mcp-endpoint" class="input-label">{{ t('mcp.endpoint') }}</label>
          <div class="flex flex-col gap-2 sm:flex-row">
            <input id="mcp-endpoint" :value="endpoint" :placeholder="connectionLoading ? t('mcp.connectionLoading') : ''" class="input min-w-0 flex-1 font-mono text-sm" readonly />
            <button data-testid="copy-endpoint" class="btn btn-secondary shrink-0" type="button" :disabled="!endpoint || connectionLoading" @click="copyToClipboard(endpoint)">{{ t('mcp.copyEndpoint') }}</button>
          </div>
          <div v-if="connectionError" class="mt-3 flex flex-wrap items-center gap-3">
            <p role="alert" class="text-sm text-red-600 dark:text-red-400">{{ connectionError }}</p>
            <button data-testid="retry-connection" class="btn btn-secondary btn-sm" type="button" :disabled="connectionLoading" @click="loadConnection">{{ t('common.refresh') }}</button>
          </div>
          <ol class="mt-5 list-decimal space-y-2 pl-5 text-sm text-gray-600 dark:text-gray-300">
            <li>{{ t('mcp.connectStep1') }}</li>
            <li>{{ t('mcp.connectStep2') }}</li>
            <li>{{ t('mcp.connectStep3') }}</li>
          </ol>
        </div>
        <p class="mt-5 border-t border-gray-100 pt-4 text-sm text-gray-500 dark:border-dark-700 dark:text-gray-400">{{ t('mcp.capabilities') }}</p>
      </section>

      </div>
      <section v-show="tab==='grants'" class="card" aria-labelledby="mcp-grants-title">
        <div class="flex flex-wrap items-start justify-between gap-4 border-b border-gray-100 p-5 dark:border-dark-700 sm:p-6">
          <div class="max-w-xl">
            <h2 id="mcp-grants-title" class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('mcp.grantsTitle') }}</h2>
            <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('mcp.grantsDescription') }}</p>
          </div>
          <button data-testid="refresh-grants" type="button" class="btn btn-secondary" :disabled="loading || revoking" @click="loadGrants">{{ t('common.refresh') }}</button>
        </div>
        <div class="p-5 sm:p-6" :aria-busy="loading">
          <p v-if="loadError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ loadError }}</p>
          <p v-else-if="loading" role="status" class="py-8 text-center text-sm text-gray-500 dark:text-gray-400">{{ t('mcp.loading') }}</p>
          <p v-else-if="grants.length === 0" class="rounded-xl border border-dashed border-gray-200 px-4 py-10 text-center text-sm text-gray-500 dark:border-dark-700 dark:text-gray-400">{{ t('mcp.empty') }}</p>
          <ul v-else class="divide-y divide-gray-100 dark:divide-dark-700">
            <li v-for="grant in grants" :key="grant.id" class="flex items-start justify-between gap-4 py-5 first:pt-0 last:pb-0" :data-grant-id="grant.id">
              <div class="min-w-0 space-y-2">
                <div class="flex flex-wrap items-center gap-2">
                  <span class="break-all font-medium text-gray-900 dark:text-white">{{ grant.client_name }}</span>
                  <span class="rounded-md bg-gray-100 px-2 py-0.5 text-xs text-gray-600 dark:bg-dark-700 dark:text-gray-300">{{ grant.creative ? t('mcp.mediaTitle') : grant.scope === 'admin' ? t('mcp.adminScope') : t('mcp.userScope') }}</span>
                  <span class="rounded-md bg-primary-50 px-2 py-0.5 text-xs text-primary-700 dark:bg-primary-900/20 dark:text-primary-300">{{ grant.creative ? t('mcp.mediaAccess') : grant.read_only ? t('mcp.readOnly') : t('mcp.readWrite') }}</span>
                  <span class="text-xs" :class="isActive(grant) ? 'text-emerald-600 dark:text-emerald-400' : 'text-gray-500 dark:text-gray-400'">{{ grantStatus(grant) }}</span>
                </div>
                <p class="truncate font-mono text-xs text-gray-500 dark:text-gray-400" :title="grant.client_id">{{ grant.client_id }}</p>
                <div class="flex flex-wrap gap-x-4 gap-y-1 text-xs text-gray-500 dark:text-gray-400">
                  <span>{{ t('mcp.createdAt', { date: formatDate(grant.created_at) }) }}</span>
                  <span>{{ t('mcp.expiresAt', { date: formatDate(grant.expires_at) }) }}</span>
                  <span>{{ grant.last_used_at ? t('mcp.lastUsedAt', { date: formatDate(grant.last_used_at) }) : t('mcp.neverUsed') }}</span>
                </div>
              </div>
              <button v-if="!grant.revoked_at" type="button" class="btn btn-ghost btn-sm shrink-0 text-red-600 hover:bg-red-50 dark:text-red-400 dark:hover:bg-red-950/20" :aria-label="`${t('mcp.revoke')} ${grant.client_name}`" @click="revokeTarget = grant">{{ t('mcp.revoke') }}</button>
            </li>
          </ul>
        </div>
      </section>
    </div>

    <BaseDialog :show="!!revokeTarget" :title="t('mcp.revokeTitle')" width="narrow" :close-on-escape="!revoking" :show-close-button="!revoking" @close="closeRevoke">
      <p class="text-sm text-gray-600 dark:text-gray-300">{{ t('mcp.revokeConfirm', { name: revokeTarget?.client_name || '' }) }}</p>
      <p v-if="revokeError" role="alert" class="mt-3 text-sm text-red-600 dark:text-red-400">{{ revokeError }}</p>
      <template #footer>
        <div class="flex justify-end gap-3">
          <button type="button" class="btn btn-secondary" :disabled="revoking" @click="closeRevoke">{{ t('common.cancel') }}</button>
          <button data-testid="confirm-revoke" type="button" class="btn btn-danger" :disabled="revoking || loading" @click="revokeGrant">{{ revoking ? t('common.processing') : t('mcp.revoke') }}</button>
        </div>
      </template>
    </BaseDialog>
  </component>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { mcpAPI, type MCPGrant } from '@/api/mcp'
import CreativePreferences from '@/components/user/CreativePreferences.vue'
import CreativeUpload from '@/components/user/CreativeUpload.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { Icon } from '@/components/icons'
import AppLayout from '@/components/layout/AppLayout.vue'
import { useClipboard } from '@/composables/useClipboard'
import { useAppStore } from '@/stores/app'
import { formatDate } from '@/utils/format'
import { isMcpMenuPreview } from '@/utils/userMenu'

const { t } = useI18n()
const appStore = useAppStore()
const { copyToClipboard } = useClipboard()
const props = defineProps<{ preview?: boolean }>()
const dev = import.meta.env.DEV
const standalone = import.meta.env.DEV && props.preview === true
const tabs = [
  {id:'connect',label:'mcp.tabConnect',icon:'mcp'}, {id:'preferences',label:'mcp.tabPreferences',icon:'sparkles'},
  {id:'grants',label:'mcp.tabGrants',icon:'shield'}, {id:'history',label:'mcp.tabHistory',icon:'clock'}
] as const
type Tab = typeof tabs[number]['id']
const query = new URLSearchParams(window.location.search)
const uploadId = standalone ? null : query.get('upload')
const demo = standalone || (!uploadId && isMcpMenuPreview(appStore.cachedPublicSettings?.mcp_enabled))
const tab = ref<Tab>(uploadId ? 'connect' : tabs.find(t=>t.id===query.get('tab'))?.id ?? (demo?'preferences':'connect'))
const openedPrefs = ref(tab.value==='preferences')
const historyLoading = ref(false)
const historyError = ref('')
const records = ref<Awaited<ReturnType<typeof mcpAPI.getCreativeHistory>>>([])
function switchTab(next: Tab) {
  tab.value = next
  if (next==='preferences') openedPrefs.value = true
  if (next==='history' && !historyLoading.value) void loadHistory()
}
async function loadHistory() {
  historyLoading.value = true
  historyError.value = ''
  try { records.value = import.meta.env.DEV && demo ? (await import('./mcpPreview')).previewHistory : await mcpAPI.getCreativeHistory() }
  catch (e) { historyError.value = (e as { status?: number }).status === 404 ? t('mcp.creativeClosed') : errorMessage(e,t('mcp.fail')) }
  finally { historyLoading.value = false }
}
const mediaEndpoint = ref('')
const endpoint = ref('')
const connectionLoading = ref(false)
const connectionError = ref('')
const grants = ref<MCPGrant[]>([])
const loading = ref(false)
const loadError = ref('')
const revokeTarget = ref<MCPGrant | null>(null)
const revoking = ref(false)
const revokeError = ref('')
let unmounted = false

function errorMessage(error: unknown, fallback: string): string {
  const message = (error as { message?: unknown } | null)?.message
  return typeof message === 'string' && message ? message : fallback
}

async function loadConnection(): Promise<void> {
  if (demo) { endpoint.value='https://example.com/api/v1/mcp'; mediaEndpoint.value=endpoint.value+'/media'; return }
  if (connectionLoading.value) return
  connectionLoading.value = true
  connectionError.value = ''
  endpoint.value = ''
  mediaEndpoint.value = ''
  try {
    const result = await mcpAPI.getConnectionConfig()
    if (!unmounted) {
      endpoint.value = result.resource
      mediaEndpoint.value = result.media_resource || ''
    }
  } catch (error) {
    if (!unmounted) connectionError.value = errorMessage(error, t('mcp.connectionLoadFailed'))
  } finally {
    connectionLoading.value = false
  }
}

function isActive(grant: MCPGrant): boolean {
  return !grant.revoked_at && !grant.invalidated && new Date(grant.expires_at).getTime() > Date.now()
}

function grantStatus(grant: MCPGrant): string {
  if (grant.revoked_at) return t('mcp.revoked')
  if (grant.invalidated) return t('mcp.invalidated')
  return isActive(grant) ? t('mcp.active') : t('mcp.expired')
}

async function loadGrants(): Promise<void> {
  if (demo) { grants.value = [{id:'demo',creative:true,client_id:'example',client_name:'Codex',scope:'user',read_only:false,created_at:new Date().toISOString(),expires_at:new Date(Date.now()+86400000).toISOString(),last_used_at:null,revoked_at:null,invalidated:false}]; return }
  if (loading.value || revoking.value) return
  loading.value = true
  loadError.value = ''
  try {
    const result = await mcpAPI.listGrants()
    if (!unmounted) grants.value = result
  } catch (error) {
    if (!unmounted) loadError.value = errorMessage(error, t('mcp.loadFailed'))
  } finally {
    loading.value = false
  }
}

function closeRevoke(): void {
  if (revoking.value) return
  revokeTarget.value = null
  revokeError.value = ''
}

async function revokeGrant(): Promise<void> {
  if (!revokeTarget.value || revoking.value || loading.value) return
  revoking.value = true
  revokeError.value = ''
  const id = revokeTarget.value.id
  try {
    if (!demo) await mcpAPI.revokeGrant(id)
    if (unmounted) return
    grants.value = grants.value.map(grant => grant.id === id ? { ...grant, revoked_at: new Date().toISOString() } : grant)
    revokeTarget.value = null
    appStore.showSuccess(t('mcp.revokeSuccess'))
  } catch (error) {
    if (!unmounted) revokeError.value = errorMessage(error, t('mcp.revokeFailed'))
  } finally {
    revoking.value = false
  }
}

onMounted(() => {
  if (tab.value==='history') void loadHistory()
  void loadConnection()
  void loadGrants()
})
onBeforeUnmount(() => { unmounted = true })
</script>
