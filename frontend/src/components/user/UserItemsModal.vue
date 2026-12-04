<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Decimal from 'decimal.js'
import BaseDialog from '@/components/common/BaseDialog.vue'
import PointsAssetPreview from './PointsAssetPreview.vue'
import { fetchInventory, changeInventory, type InventoryPage, type InventoryItem, type InventoryChange } from '@/api/inventory'
import { fetchManagedItems, type ManagedItem } from '@/api/pointsShop'
import { updateUserItems } from '@/composables/useUserItems'
import '@/styles/key-dialog.css'

const props = withDefaults(defineProps<{ show: boolean; userId: number; admin?: boolean; userLabel?: string }>(), { admin: false, userLabel: '' })
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const result = ref<InventoryPage | null>(null), catalog = ref<ManagedItem[]>([])
const loading = ref(false), loadError = ref(false), catalogError = ref(false), busy = ref(false), mutationError = ref(''), success = ref('')
const page = ref(1), grantItem = ref(0), grantQuantity = ref(1), deleteQuantity = ref(1)
const deleting = ref<InventoryItem | null>(null)
const selectedId = ref<number | null>(null)
const selectedItem = computed(() => result.value?.items.find(item => item.id === selectedId.value) ?? null)
const pending = ref<(InventoryChange & { name: string }) | null>(null)
let revision = 0
const title = computed(() => props.admin ? t('common.inventory.manageTitle', { user: props.userLabel || `#${props.userId}` }) : t('common.inventory.title'))
const validQuantity = (value: number, max = 1_000_000) => Number.isInteger(value) && value >= 1 && value <= max
const canGrant = computed(() => catalog.value.some(item => item.id === grantItem.value) && validQuantity(grantQuantity.value))
const maxPage = computed(() => Math.max(1, Math.ceil((result.value?.total || 0) / 20)))
function formatCredit(value?: string) {
  if (!value) return '—'
  try { return new Decimal(value).toFixed(2) } catch { return '—' }
}

async function load(withCatalog = false) {
  const current = ++revision
  loading.value = true; loadError.value = false
  const userID = props.userId, admin = props.admin
  const results = await Promise.allSettled([
    fetchInventory(userID, admin, page.value),
    withCatalog && admin ? fetchManagedItems(true) : Promise.resolve(null)
  ])
  if (current !== revision) return
  const inventory = results[0], available = results[1]
  if (inventory.status === 'fulfilled') {
    result.value = inventory.value
    updateUserItems(inventory.value.total_quantity, userID)
    if (!inventory.value.items.some(item => item.id === selectedId.value)) selectedId.value = inventory.value.items[0]?.id ?? null
    if (!inventory.value.items.length && page.value > 1) { page.value = Math.max(1, Math.ceil(inventory.value.total / 20)); await load(false); return }
  } else { result.value = null; loadError.value = true }
  if (withCatalog && admin) {
    catalogError.value = available.status === 'rejected'
    catalog.value = available.status === 'fulfilled' ? (available.value || []).filter(item => item.status === 'active') : []
    if (!catalog.value.some(item => item.id === grantItem.value)) grantItem.value = 0
  }
  loading.value = false
}
watch(() => [props.show, props.userId, props.admin] as const, ([show]) => {
  revision++; result.value = null; catalog.value = []; pending.value = null; deleting.value = null; selectedId.value = null
  mutationError.value = ''; success.value = ''; grantItem.value = 0; grantQuantity.value = 1; page.value = 1
  if (show && props.userId > 0) void load(true)
}, { immediate: true })

function prepareGrant() {
  if (!canGrant.value || busy.value || pending.value) return
  const item = catalog.value.find(item => item.id === grantItem.value)!
  pending.value = { operation: 'grant', item_id: item.id, quantity: grantQuantity.value, name: item.name, request_id: crypto.randomUUID() }
  deleting.value = null; mutationError.value = ''; success.value = ''
}
function prepareDelete() {
  if (!deleting.value || !validQuantity(deleteQuantity.value, Math.min(deleting.value.quantity, 1_000_000)) || busy.value || pending.value) return
  pending.value = { operation: 'delete', item_id: deleting.value.id, quantity: deleteQuantity.value, name: deleting.value.name, request_id: crypto.randomUUID() }
  mutationError.value = ''; success.value = ''
}
async function confirm() {
  if (!pending.value || busy.value) return
  busy.value = true; mutationError.value = ''
  const change = pending.value, current = revision
  try {
    const body: InventoryChange = { request_id: change.request_id, item_id: change.item_id, quantity: change.quantity, operation: change.operation }
    await changeInventory(props.userId, body)
    if (current !== revision) return
    pending.value = null; deleting.value = null
    success.value = t(change.operation === 'grant' ? 'common.inventory.granted' : 'common.inventory.deleted')
    await load(false)
  } catch (error) {
    if (current === revision) mutationError.value = error instanceof Error ? error.message : t('common.error')
  } finally { busy.value = false }
}
function close() { if (!busy.value) emit('close') }
</script>

<template>
  <BaseDialog :show="show" :title="title" width="medium-wide" :close-on-escape="!busy" :close-on-click-outside="!busy" :show-close-button="!busy" @close="close">
    <div class="key-dialog space-y-5" data-testid="inventory-modal">
      <p v-if="success" role="status" class="text-sm text-green-600 dark:text-green-400">{{ success }}</p>
      <section v-if="admin" class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700" data-testid="inventory-grant">
        <h4 class="font-medium">{{ t('common.inventory.grant') }}</h4>
        <div v-if="catalogError" role="alert" class="text-sm"><p>{{ t('common.inventory.catalogError') }}</p><button type="button" class="btn btn-secondary btn-sm mt-2" :disabled="busy || loading || !!pending" @click="load(true)">{{ t('common.tryAgain') }}</button></div>
        <form v-else class="grid items-end gap-3 sm:grid-cols-[1fr_110px_auto]" @submit.prevent="prepareGrant">
          <label><span class="input-label">{{ t('common.items') }}</span><select v-model.number="grantItem" class="input" data-testid="grant-item" :disabled="loading || busy || !!pending" required><option :value="0" disabled>{{ t('common.pointsCatalog.selectItem') }}</option><option v-for="item in catalog" :key="item.id" :value="item.id">{{ item.name }}</option></select></label>
          <label><span class="input-label">{{ t('common.inventory.quantity') }}</span><input v-model.number="grantQuantity" class="input" type="number" min="1" max="1000000" step="1" required data-testid="grant-quantity" :disabled="busy || !!pending" /></label>
          <button class="btn btn-primary" type="submit" :disabled="!canGrant || busy || loading || !!pending">{{ t('common.inventory.grant') }}</button>
        </form>
        <p v-if="!loading && !catalogError && !catalog.length" class="text-sm text-gray-500">{{ t('common.inventory.noEnabledItems') }}</p>
      </section>
      <section v-if="pending" class="space-y-3 rounded-xl border p-4" :class="pending.operation === 'delete' ? 'border-red-300 dark:border-red-900' : 'border-primary-200 dark:border-primary-900'" data-testid="inventory-confirm">
        <p class="text-sm">{{ t(pending.operation === 'grant' ? 'common.inventory.confirmGrant' : 'common.inventory.confirmDelete', { name: pending.name, quantity: pending.quantity }) }}</p>
        <p v-if="mutationError" role="alert" class="break-words text-sm text-red-600">{{ mutationError }} · {{ t('common.inventory.retryHint') }}</p>
        <div class="flex justify-end gap-2"><button type="button" class="btn btn-secondary" :disabled="busy" @click="pending = null; mutationError = ''">{{ t('common.cancel') }}</button><button type="button" class="btn" :class="pending.operation === 'delete' ? 'btn-danger' : 'btn-primary'" data-testid="confirm-inventory" :disabled="busy" @click="confirm">{{ busy ? t('common.saving') : t('common.confirm') }}</button></div>
      </section>
      <div class="flex items-center justify-between gap-3"><p class="text-sm text-gray-500">{{ t('common.inventory.total', { count: result?.total_quantity ?? '—' }) }}</p><button type="button" class="btn btn-secondary btn-sm" :disabled="busy || loading || !!pending" @click="load(admin)">{{ t('common.events.refresh') }}</button></div>
      <p v-if="loading" role="status" class="py-10 text-center text-sm text-gray-500">{{ t('common.loading') }}</p>
      <div v-else-if="loadError" role="alert" class="space-y-3 py-8 text-center"><p>{{ t('common.pointsCatalog.loadError') }}</p><button type="button" class="btn btn-secondary" :disabled="busy || !!pending" @click="load()">{{ t('common.tryAgain') }}</button></div>
      <p v-else-if="!result?.items.length" class="py-10 text-center text-sm text-gray-500">{{ t('common.inventory.empty') }}</p>
      <div v-else class="inventory-backpack">
        <div class="inventory-grid" role="group" :aria-label="t('common.inventory.title')">
          <article v-for="item in result!.items" :key="item.id" :data-item-id="item.id" class="inventory-slot" :class="{ 'is-selected': selectedId === item.id, 'is-disabled': item.status !== 'active' }">
            <button type="button" class="inventory-slot-button" :aria-pressed="selectedId === item.id" :aria-label="`${item.name} ×${item.quantity}`" :disabled="busy || !!pending" @click="selectedId = item.id; deleting = null">
              <div class="inventory-art"><PointsAssetPreview :asset="item.cover_asset" /><strong class="inventory-quantity">×{{ item.quantity }}</strong></div>
              <span class="inventory-name">{{ item.name }}</span>
            </button>
          </article>
        </div>
        <section v-if="selectedItem" class="inventory-details" :aria-label="selectedItem.name" data-testid="inventory-item-details">
          <div class="flex items-start justify-between gap-3"><div class="min-w-0"><h4 class="break-words font-semibold">{{ selectedItem.name }}</h4><p v-if="selectedItem.description" class="mt-2 whitespace-pre-wrap break-words text-sm text-gray-500">{{ selectedItem.description }}</p><p v-if="selectedItem.remaining_credit !== undefined" class="mt-3 text-sm">{{ t('common.inventory.credit', { remaining: formatCredit(selectedItem.remaining_credit), initial: formatCredit(selectedItem.initial_credit) }) }}</p><p v-if="selectedItem.status !== 'active'" class="mt-2 text-xs text-amber-600">{{ t('common.disabled') }}</p></div><button v-if="admin" type="button" class="btn btn-secondary btn-sm shrink-0 text-red-600" :disabled="busy || !!pending" :aria-label="t('common.inventory.deleteItem', { name: selectedItem.name })" @click="deleting = selectedItem; deleteQuantity = 1">{{ t('common.delete') }}</button></div>
          <form v-if="admin && deleting?.id === selectedItem.id && !pending" class="mt-4 space-y-3 border-t border-gray-200 pt-3 dark:border-dark-700" @submit.prevent="prepareDelete"><p class="text-xs text-gray-500">{{ t('common.inventory.deleteHint') }}</p><div class="flex items-end gap-2"><label class="min-w-0 flex-1"><span class="input-label">{{ t('common.inventory.deleteQuantity') }}</span><input v-model.number="deleteQuantity" type="number" class="input" min="1" :max="Math.min(selectedItem.quantity, 1000000)" step="1" required data-testid="delete-quantity" /></label><button type="button" class="btn btn-secondary" @click="deleting = null">{{ t('common.cancel') }}</button><button type="submit" class="btn btn-danger" :disabled="!validQuantity(deleteQuantity, Math.min(selectedItem.quantity, 1000000))">{{ t('common.delete') }}</button></div></form>
        </section>
      </div>
      <div v-if="!loadError && maxPage > 1" class="flex items-center justify-center gap-4"><button type="button" class="btn btn-secondary btn-sm" :disabled="page <= 1 || loading || busy || !!pending" @click="page--; load()">{{ t('common.events.previous') }}</button><span class="text-xs">{{ page }} / {{ maxPage }}</span><button type="button" class="btn btn-secondary btn-sm" :disabled="page >= maxPage || loading || busy || !!pending" @click="page++; load()">{{ t('common.next') }}</button></div>
    </div>
  </BaseDialog>
</template>

<style scoped>
.inventory-backpack { display: grid; gap: 20px; }
.inventory-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 14px; align-content: start; }
.inventory-slot { min-width: 0; }
.inventory-slot-button { display: flex; flex-direction: column; width: 100%; height: 100%; overflow: hidden; border: 1px solid var(--tf-console-line, #e5e7eb); border-radius: 14px; background: var(--tf-console-surface, #fff); text-align: left; transition: border-color .15s, box-shadow .15s; }
.inventory-art { position: relative; width: 100%; aspect-ratio: 4 / 3; background: var(--studio-haze, #f6f7f9); }
.inventory-art :deep(.points-asset-preview) { position: absolute; inset: 0; }
.inventory-art :deep(img) { object-fit: contain; }
.inventory-slot-button:hover { border-color: var(--tf-console-active-ink, #6366f1); }
.is-selected .inventory-slot-button { border-color: var(--tf-console-active-ink, #6366f1); box-shadow: 0 0 0 2px color-mix(in srgb, var(--tf-console-active-ink, #6366f1) 16%, transparent); }
.inventory-slot-button:focus-visible { outline: 2px solid var(--tf-console-active-ink, #6366f1); outline-offset: 3px; }
.inventory-quantity { position: absolute; right: 9px; bottom: 9px; padding: 2px 8px; border-radius: 6px; background: #111827bf; color: white; font-size: 12px; line-height: 20px; font-weight: 500; font-variant-numeric: tabular-nums; }
.inventory-name { display: -webkit-box; overflow: hidden; -webkit-line-clamp: 2; -webkit-box-orient: vertical; margin: 11px 12px 13px; font-size: 13px; line-height: 20px; font-weight: 500; overflow-wrap: anywhere; }
.is-disabled .inventory-art { opacity: .55; }
.inventory-details { padding: 18px 0 0; border-top: 1px solid var(--tf-console-line, #e5e7eb); }
@media (max-width: 540px) {
  .inventory-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
}
</style>
