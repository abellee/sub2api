<template>
  <component :is="standalone ? 'main' : StudioLayout" :class="standalone ? 'tokenfree-console min-h-screen bg-gray-50 p-4 text-gray-900 dark:bg-dark-950 dark:text-gray-100 sm:p-8' : ''">
    <div class="mcp-center mx-auto max-w-5xl space-y-5">
      <header v-if="standalone" class="flex flex-wrap items-center justify-between gap-4">
        <div class="flex items-center gap-3"><span class="rounded-2xl bg-primary-600 p-3 text-white"><Icon name="mcp" size="lg"/></span><div><h1 class="text-xl font-semibold">{{ t('mcp.title') }}</h1><p class="mt-1 text-xs text-gray-500">{{ t('mcp.description') }}</p></div></div>
        <div class="flex flex-wrap items-center gap-3 text-xs"><span class="rounded-lg bg-amber-50 px-3 py-2 text-amber-800">{{ t('mcp.demo') }}</span><a class="text-primary-600" href="/settings/mcp">{{ t('mcp.live') }} →</a></div>
      </header>
      <div v-else-if="demo" class="rounded-lg bg-amber-50 px-4 py-3 text-sm text-amber-800 dark:bg-amber-900/30 dark:text-amber-200">{{ t('mcp.demo') }}</div>
      <nav class="mcp-tabs" :aria-label="t('mcp.title')">
        <button v-for="item in tabs" :key="item.id" :data-testid="'tab-'+item.id" class="flex shrink-0 items-center justify-center gap-2 px-2 py-2.5 text-sm font-medium transition sm:px-4" :aria-current="tab===item.id ? 'page' : undefined" @click="switchTab(item.id)"><Icon class="hidden sm:block" :name="item.icon" size="sm"/>{{ t(item.label) }}</button>
      </nav>
      <div v-if="openedPrefs && (mediaEndpoint || tab === 'preferences')" v-show="tab==='preferences'">
        <CreativePreferences v-if="mediaEndpoint" :preview="demo" @settings="settings = $event" />
        <section v-else class="py-5 text-sm">
          <p>{{ connectionError || t(connectionLoading ? 'mcp.configLoading' : 'mcp.creativeClosed') }}</p>
          <button v-if="connectionError" class="btn btn-secondary mt-3" @click="loadConnection">{{ t('common.refresh') }}</button>
        </section>
      </div>
      <section v-if="tab==='history'" class="history-section">
        <div class="mb-4 flex items-center justify-between"><h2 class="font-semibold">{{ t('mcp.historyTitle') }}</h2><button class="btn btn-secondary btn-sm" :disabled="historyLoading" @click="loadHistory">{{ t('common.refresh') }}</button></div>
        <p v-if="historyError" class="text-sm text-red-500" role="alert">{{ historyError }}</p>
        <p v-else-if="historyLoading || !records.length" class="py-10 text-center text-sm text-gray-500">{{ t(historyLoading?'mcp.loadingCalls':'mcp.historyEmpty') }}</p>
        <div v-else class="mcp-list"><table class="w-full text-left text-sm">
          <thead class="text-xs text-gray-500"><tr><th v-for="key in ['historyApp','model','historyGroup','jobStatus','historyCost','historyOutput']" :key="key" class="p-3">{{ t('mcp.'+key) }}</th></tr></thead>
          <tbody class="table-body"><tr v-for="(row,i) in records" :key="i" class="history-row">
            <td class="p-3">{{ row.app }}<div class="mt-1 text-xs text-gray-500">{{ formatDate(row.created_at) }}</div></td>
            <td class="p-3">{{ row.model }}<div class="mt-1 text-xs text-gray-500">{{ t('mcp.'+row.kind) }} · {{ row.spec }}</div></td>
            <td class="p-3">{{ row.alias || row.group || '—' }}<div v-if="row.alias" class="mt-1 text-xs text-gray-500">{{ row.group }}</div></td>
            <td class="p-3"><span class="mcp-status" :class="{ 'is-active': row.status === 'completed', 'is-failed': row.status === 'failed' }">{{ t('mcp.jobs.'+row.status) }}</span></td>
            <td class="p-3 font-mono" :data-label="t('mcp.historyCost')">{{ row.cost == null ? '—' : '$'+row.cost }}</td>
            <td class="p-3"><a v-if="row.url" class="text-primary-600" :href="row.url" target="_blank" rel="noopener noreferrer">{{ t('mcp.historyOpen') }}</a><span v-else>—</span></td>
          </tr></tbody></table></div>
      </section>
      <div v-show="tab==='connect'" class="space-y-5">
        <CreativeMCPConnect v-if="mediaEndpoint" :endpoint="mediaEndpoint" :preview="demo" :settings="settings" />
        <p v-if="connectionLoading" role="status" class="py-5 text-sm">{{ t('mcp.connectionLoading') }}</p>
        <div v-else-if="connectionError" class="flex flex-wrap items-center gap-3 py-5">
          <p role="alert" class="text-sm text-red-600 dark:text-red-400">{{ connectionError }}</p>
          <button data-testid="retry-connection" class="btn btn-secondary btn-sm" type="button" @click="loadConnection">{{ t('common.refresh') }}</button>
        </div>
        <p v-else-if="!endpoint && !mediaEndpoint" class="py-5 text-sm">{{ t('mcp.creativeClosed') }}</p>
        <details
          v-if="endpoint"
          :open="!mediaEndpoint"
          class="group border-t border-gray-200 pt-5 dark:border-dark-700"
          data-testid="management-mcp"
        >
          <summary class="flex cursor-pointer list-none items-center gap-2 font-semibold">
            <Icon name="mcp" size="md" />
            {{ t('mcp.connectionTitle') }}
            <Icon name="chevronDown" size="sm" class="ml-auto transition-transform group-open:rotate-180" />
          </summary>
          <p class="mt-3 text-sm text-gray-500 dark:text-gray-400">{{ t('mcp.connectionDescription') }}</p>
          <label for="mcp-endpoint" class="input-label mt-4">{{ t('mcp.endpoint') }}</label>
          <div class="flex flex-col gap-2 sm:flex-row">
            <input id="mcp-endpoint" :value="endpoint" class="input min-w-0 flex-1 font-mono text-sm" readonly />
            <button data-testid="copy-endpoint" class="btn btn-secondary shrink-0" type="button" @click="copyToClipboard(endpoint)">{{ t('mcp.copyEndpoint') }}</button>
          </div>
          <ol class="mt-5 list-decimal space-y-2 pl-7 text-sm text-gray-600 dark:text-gray-300">
            <li>{{ t('mcp.connectStep1') }}</li>
            <li>{{ t('mcp.connectStep2') }}</li>
            <li>{{ t('mcp.connectStep3') }}</li>
          </ol>
          <p class="mt-4 text-sm text-gray-500 dark:text-gray-400">{{ t('mcp.capabilities') }}</p>
        </details>
      </div>
      <section v-show="tab==='grants'" class="grant-section" aria-labelledby="mcp-grants-title">
        <div class="flex flex-wrap items-start justify-between gap-4 pb-4">
          <div class="max-w-xl">
            <h2 id="mcp-grants-title" class="text-base font-semibold">{{ t('mcp.grantsTitle') }}</h2>
            <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('mcp.grantsDescription') }}</p>
          </div>
          <button data-testid="refresh-grants" type="button" class="btn btn-secondary" :disabled="loading || revoking" @click="loadGrants">{{ t('common.refresh') }}</button>
        </div>
        <div class="mcp-list" :aria-busy="loading">
          <p v-if="loadError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ loadError }}</p>
          <p v-else-if="loading" role="status" class="py-8 text-center text-sm text-gray-500 dark:text-gray-400">{{ t('mcp.loading') }}</p>
          <p v-else-if="grants.length === 0" class="px-4 py-10 text-center text-sm text-gray-500 dark:text-gray-400">{{ t('mcp.empty') }}</p>
          <ul v-else class="grant-list">
            <li v-for="grant in grants" :key="grant.id" class="grant-item" :data-grant-id="grant.id">
              <span class="grant-icon"><Icon name="mcp" size="lg" /></span>
              <div class="min-w-0 space-y-2">
                <div class="flex flex-wrap items-center gap-2">
                  <span class="break-all font-medium text-gray-900 dark:text-white">{{ grant.client_name }}</span>
                  <span class="grant-scope">{{ grant.monitor ? t('mcp.monitorTitle') : grant.creative ? t('mcp.mediaTitle') : grant.scope === 'admin' ? t('mcp.adminScope') : t('mcp.userScope') }}</span>
                  <span class="grant-scope">{{ grant.monitor && !grant.read_only ? t('mcp.syncGrant') : grant.creative ? t('mcp.mediaAccess') : grant.read_only ? t('mcp.readOnly') : t('mcp.readWrite') }}</span>
                  <span class="mcp-status" :class="{ 'is-active': isActive(grant) }">{{ grantStatus(grant) }}</span>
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
      <div class="key-dialog key-confirm">
        <span class="key-confirm-symbol"><Icon name="shield" size="md" /></span>
        <p class="key-confirm-message">{{ t('mcp.revokeConfirm', { name: revokeTarget?.client_name || '' }) }}</p>
      </div>
      <p v-if="revokeError" role="alert" class="mt-3 text-sm text-red-600 dark:text-red-400">{{ revokeError }}</p>
      <template #footer>
        <div class="key-dialog-actions">
          <button type="button" class="key-dialog-button key-dialog-cancel" :disabled="revoking" @click="closeRevoke">{{ t('common.cancel') }}</button>
          <button data-testid="confirm-revoke" type="button" class="key-dialog-button key-dialog-danger" :disabled="revoking || loading" @click="revokeGrant">{{ revoking ? t('common.processing') : t('mcp.revoke') }}</button>
        </div>
      </template>
    </BaseDialog>
  </component>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { mcpAPI, type CreativeSettings, type MCPGrant } from '@/api/mcp'
import CreativeMCPConnect from '@/components/user/CreativeMCPConnect.vue'
import CreativePreferences from '@/components/user/CreativePreferences.vue'
import '@/styles/key-dialog.css'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { Icon } from '@/components/icons'
import StudioLayout from '@/components/user/dashboard/studio/DashboardStudioLayout.vue'
import { useClipboard } from '@/composables/useClipboard'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import { formatDate } from '@/utils/format'
import { isMcpMenuPreview } from '@/utils/userMenu'

const { t } = useI18n()
const appStore = useAppStore()
const authStore = useAuthStore()
const { copyToClipboard } = useClipboard()
const props = defineProps<{ preview?: boolean }>()
const standalone = import.meta.env.DEV && props.preview === true
const tabs = [
  {id:'connect',label:'mcp.tabConnect',icon:'mcp'}, {id:'preferences',label:'mcp.tabPreferences',icon:'sparkles'},
  {id:'grants',label:'mcp.tabGrants',icon:'shield'}, {id:'history',label:'mcp.tabHistory',icon:'clock'}
] as const
type Tab = typeof tabs[number]['id']
const query = new URLSearchParams(window.location.search)
const demo = standalone || isMcpMenuPreview(appStore.cachedPublicSettings?.mcp_enabled)
const tab = ref<Tab>(tabs.find(t=>t.id===query.get('tab'))?.id ?? (demo?'preferences':'connect'))
const settings = ref<CreativeSettings>()
const openedPrefs = ref(tab.value === 'preferences' || tab.value === 'connect')
const historyLoading = ref(false)
const historyError = ref('')
const records = ref<Awaited<ReturnType<typeof mcpAPI.getCreativeHistory>>>([])
function switchTab(next: Tab) {
  tab.value = next
  if (next === 'preferences' || next === 'connect') openedPrefs.value = true
  if (next==='history' && !historyLoading.value) void loadHistory()
}
async function loadHistory() {
  historyLoading.value = true
  historyError.value = ''
  try {
    const history = import.meta.env.DEV && demo ? (await import('./mcpPreview')).previewHistory : await mcpAPI.getCreativeHistory()
    records.value = history.slice(0, 10)
  }
  catch (e) { historyError.value = (e as { status?: number }).status === 404 ? t('mcp.creativeClosed') : errorMessage(e,t('mcp.fail')) }
  finally { historyLoading.value = false }
}
const mediaEndpoint = ref('')
const managementResource = ref('')
const endpoint = computed(() => (authStore.isAdmin && !authStore.isDeveloper) ? managementResource.value : '')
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
  if (demo) { managementResource.value='https://example.com/api/v1/mcp'; mediaEndpoint.value=managementResource.value+'/media'; return }
  if (connectionLoading.value) return
  connectionLoading.value = true
  connectionError.value = ''
  managementResource.value = ''
  mediaEndpoint.value = ''
  try {
    const result = await mcpAPI.getConnectionConfig()
    if (!unmounted) {
      managementResource.value = result.resource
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

<style scoped>
main.tokenfree-console { --studio-muted: #69748d; }
:global(.dark main.tokenfree-console) { --studio-muted: #a0abc4; }
.mcp-center { font-size: 14px; }
.mcp-center :deep(.btn) { border-radius: 10px; font-size: 13px; font-weight: 500; box-shadow: none; }
.mcp-center :deep(.btn-secondary) { color: var(--studio-ink, inherit); border: 1px solid var(--tf-console-line); background: var(--tf-console-surface); }
.mcp-center :deep(.btn-secondary:hover) { color: var(--tf-console-active-ink); background: var(--tf-console-hover); }
.mcp-center :deep(.input) { border: 1px solid var(--tf-console-line); border-radius: 10px; background: var(--tf-console-surface); color: inherit; box-shadow: none; }
.mcp-center :deep(.input:focus) { border-color: var(--tf-console-active-ink); }
.mcp-list { border-radius: 16px; background: var(--tf-console-surface); box-shadow: var(--tf-console-card-shadow); overflow: hidden; overflow-wrap: anywhere; }
.mcp-status { display: inline-flex; align-items: center; gap: 6px; font-size: 12px; color: var(--studio-muted); }
.mcp-status::before { content: ''; width: 6px; height: 6px; border-radius: 50%; background: currentColor; }
.mcp-status.is-active { color: #119773; }
.mcp-status.is-failed { color: #e5484d; }
.grant-item { display: grid; grid-template-columns: auto 1fr auto; gap: 16px; padding: 20px; align-items: start; }
.grant-item + .grant-item, .history-row + .history-row { border-top: 1px solid var(--tf-console-line); }
.grant-icon, .grant-scope { display: inline-grid; place-items: center; background: var(--tf-console-active-bg); color: var(--tf-console-active-ink); }
.grant-icon { width: 42px; height: 42px; border-radius: 13px; }
.grant-scope { border-radius: 6px; padding: 3px 7px; font-size: 12px; }
.history-section th { font-weight: 500; color: var(--studio-muted); }
.history-section :is(td,th) { padding: 15px 16px; font-size: 13px; }
@media (max-width: 767px) {
  .grant-item { grid-template-columns: minmax(0,1fr) auto; gap: 4px; padding: 16px 10px 16px 16px; }
  .grant-icon, .history-section thead { display: none; }
  .history-section table, .history-section tbody { display: block; }
  .history-row { display: grid; grid-template-columns: minmax(0,1fr) auto; gap: 10px 16px; padding: 16px; }
  .history-section td { padding: 0; }
  .history-section td:nth-child(4) { grid-area: 1 / 2; }
  .history-section td[data-label]::before { content: attr(data-label); color: var(--studio-muted); margin-right: 8px; }
  .history-section td:nth-child(5) { grid-area: 2 / 2; }
  .history-section td:nth-child(n+4) { text-align: right; }
}
.mcp-tabs {
  display: flex;
  gap: 4px;
  overflow-x: auto;
  border-bottom: 1px solid var(--tf-console-line);
}
.mcp-tabs button {
  color: var(--studio-muted, #69748d);
  border-bottom: 2px solid transparent;
}
.mcp-tabs button:hover, .mcp-tabs button[aria-current] {
  color: var(--tf-console-active-ink);
}
.mcp-tabs button[aria-current] { border-color: currentColor; }
@media (max-width: 640px) {
  .mcp-tabs button { flex: 1 0 auto; padding-inline: 4px; font-size: 13px; }
}
</style>
