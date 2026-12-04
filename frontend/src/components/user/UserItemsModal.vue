<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Decimal from 'decimal.js'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import PointsAssetPreview from './PointsAssetPreview.vue'
import ItemProperties from './ItemProperties.vue'
import ItemUsageScopeSummary from './ItemUsageScopeSummary.vue'
import { fetchInventory, changeInventory, discardInventory, activateInventory, type InventoryActivation, type InventoryPage, type InventoryItem, type InventoryChange } from '@/api/inventory'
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
const hovered = ref<string | null>(null), focused = ref<string | null>(null)
const itemKey = (item: InventoryItem) => `${item.id}:${!!item.expired}:${item.batch_id || 0}`
const itemCover = (item: InventoryItem) => item.expired ? item.expired_asset || item.cover_asset : item.cover_asset
const itemAnimation = (item: InventoryItem) => item.expired ? item.animation_asset : item.general_animation_asset
const playing = (item: InventoryItem) => !!itemAnimation(item) && (hovered.value === itemKey(item) || focused.value === itemKey(item))
const pending = ref<(Omit<InventoryChange, 'operation'> & { operation: InventoryChange['operation'] | 'discard'; name: string }) | null>(null)
const detailKey = ref<string | null>(null)
const activationRequests = new Map<string, InventoryActivation>()
const activationError = ref('')
const detailItem = computed(() => result.value?.items.find(item => itemKey(item) === detailKey.value) ?? null)
watch(result, () => { if (!detailItem.value) detailKey.value = null })
function cancelPending() { if (!busy.value) { pending.value = null; mutationError.value = '' } }
const confirmKeys = { grant: 'common.inventory.confirmGrant', delete: 'common.inventory.confirmDelete', discard: 'common.inventory.confirmDiscard' }
const successKeys = { grant: 'common.inventory.granted', delete: 'common.inventory.deleted', discard: 'common.inventory.discarded' }
let revision = 0
let expiryTimer: ReturnType<typeof setTimeout> | undefined
watch([() => props.show, result], () => {
  clearTimeout(expiryTimer)
  if (!props.show || !result.value) return
  const expiries = result.value.items.filter(item => !item.expired && item.expires_at).map(item => Date.parse(item.expires_at!)).filter(Number.isFinite)
  if (expiries.length) expiryTimer = setTimeout(() => { void load() }, Math.min(2147483647, Math.max(1000, Math.min(...expiries) - Date.now() + 100)))
})
onBeforeUnmount(() => clearTimeout(expiryTimer))
const expiryLabel = (value: string) => t('common.inventory.expiresAt', { time: new Date(value).toLocaleString() })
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
  hovered.value = null; focused.value = null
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
  revision++; result.value = null; catalog.value = []; pending.value = null; deleting.value = null; detailKey.value = null
  hovered.value = null; focused.value = null
  mutationError.value = ''; success.value = ''; grantItem.value = 0; grantQuantity.value = 1; page.value = 1
  activationError.value = ''
  if (show && props.userId > 0) void load(true)
}, { immediate: true })

async function activate(item: InventoryItem) {
  if (props.admin || item.expired || item.using || item.use_mode !== 'active' || item.status !== 'active' || busy.value || pending.value) return
  const key = `${props.userId}:${itemKey(item)}`
  const request = activationRequests.get(key) || { request_id: crypto.randomUUID(), item_id: item.id, batch_id: item.batch_id || 0 }
  activationRequests.set(key, request)
  busy.value = true; activationError.value = ''; success.value = ''
  const current = revision
  try {
    await activateInventory(request)
    activationRequests.delete(key)
    if (current === revision) { success.value = t('common.inventory.activated'); await load() }
  } catch (error) {
    if (current === revision) activationError.value = error instanceof Error ? error.message : t('common.error')
  } finally { busy.value = false }
}

function prepareGrant() {
  if (!canGrant.value || busy.value || pending.value) return
  const item = catalog.value.find(item => item.id === grantItem.value)!
  pending.value = { operation: 'grant', item_id: item.id, quantity: grantQuantity.value, name: item.name, request_id: crypto.randomUUID() }
  deleting.value = null; mutationError.value = ''; success.value = ''
}
function prepareDelete() {
  if (!deleting.value || !validQuantity(deleteQuantity.value, Math.min(deleting.value.quantity, 1_000_000)) || busy.value || pending.value) return
  pending.value = { operation: 'delete', item_id: deleting.value.id, quantity: deleteQuantity.value, ...(deleting.value.batch_id !== undefined ? { batch_id: deleting.value.batch_id } : {}), name: deleting.value.name, request_id: crypto.randomUUID() }
  mutationError.value = ''; success.value = ''
}
function prepareDiscard(item: InventoryItem) {
  if (props.admin || !item.expired || !Number.isSafeInteger(item.quantity) || item.quantity < 1 || busy.value || pending.value) return
  pending.value = { operation: 'discard', item_id: item.id, quantity: item.quantity, name: item.name, request_id: crypto.randomUUID() }
  deleting.value = null; mutationError.value = ''; success.value = ''
}
async function confirm() {
  if (!pending.value || busy.value) return
  busy.value = true; mutationError.value = ''
  const change = pending.value, current = revision
  try {
    const body = { request_id: change.request_id, item_id: change.item_id, quantity: change.quantity, ...(change.batch_id !== undefined ? { batch_id: change.batch_id } : {}) }
    if (change.operation === 'discard') await discardInventory(body)
    else await changeInventory(props.userId, { ...body, operation: change.operation })
    if (current !== revision) return
    pending.value = null; deleting.value = null
    success.value = t(successKeys[change.operation])
    await load(false)
  } catch (error) {
    if (current === revision) mutationError.value = error instanceof Error ? error.message : t('common.error')
  } finally { busy.value = false }
}
function close() { if (!busy.value && !detailItem.value && pending.value?.operation !== 'discard') emit('close') }
</script>

<template>
  <BaseDialog :show="show" :title="title" width="medium-wide" :close-on-escape="!busy && !detailItem && pending?.operation !== 'discard'" :close-on-click-outside="!busy && !detailItem && pending?.operation !== 'discard'" :show-close-button="!busy" @close="close">
    <div class="key-dialog space-y-5" data-testid="inventory-modal">
      <p v-if="success" role="status" class="text-sm text-green-600 dark:text-green-400">{{ success }}</p>
      <p v-if="activationError" role="alert" class="text-sm text-red-600">{{ activationError }}</p>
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
      <section v-if="pending && pending.operation !== 'discard'" class="space-y-3 rounded-xl border p-4" :class="pending.operation !== 'grant' ? 'border-red-300 dark:border-red-900' : 'border-primary-200 dark:border-primary-900'" data-testid="inventory-confirm">
        <p class="text-sm">{{ t(confirmKeys[pending.operation], { name: pending.name, quantity: pending.quantity }) }}</p>
        <p v-if="mutationError" role="alert" class="break-words text-sm text-red-600">{{ mutationError }} · {{ t('common.inventory.retryHint') }}</p>
        <div class="flex justify-end gap-2"><button type="button" class="btn btn-secondary" :disabled="busy" @click="pending = null; mutationError = ''">{{ t('common.cancel') }}</button><button type="button" class="btn" :class="pending.operation !== 'grant' ? 'btn-danger' : 'btn-primary'" data-testid="confirm-inventory" :disabled="busy" @click="confirm">{{ busy ? t('common.saving') : t('common.confirm') }}</button></div>
      </section>
      <div class="flex items-center justify-between gap-3"><p class="text-sm text-gray-500">{{ t('common.inventory.total', { count: result?.total_quantity ?? '—' }) }}</p><button type="button" class="btn btn-secondary btn-sm" :disabled="busy || loading || !!pending" @click="load(admin)">{{ t('common.events.refresh') }}</button></div>
      <p v-if="loading" role="status" class="py-10 text-center text-sm text-gray-500">{{ t('common.loading') }}</p>
      <div v-else-if="loadError" role="alert" class="space-y-3 py-8 text-center"><p>{{ t('common.pointsCatalog.loadError') }}</p><button type="button" class="btn btn-secondary" :disabled="busy || !!pending" @click="load()">{{ t('common.tryAgain') }}</button></div>
      <p v-else-if="!result?.items.length" class="py-10 text-center text-sm text-gray-500">{{ t('common.inventory.empty') }}</p>
      <div v-else class="inventory-backpack">
        <div class="inventory-grid" role="group" :aria-label="t('common.inventory.title')">
          <article v-for="item in result!.items" :key="itemKey(item)" :data-item-id="item.id" :data-expired="!!item.expired" class="inventory-slot" :class="{ 'is-disabled': item.status !== 'active' && !item.expired }" :title="item.description">
            <div class="inventory-art" tabindex="0" role="img" :aria-label="item.name + (item.expired ? ` · ${t('common.inventory.expired')}` : '')" @mouseenter="hovered = itemKey(item)" @mouseleave="hovered = null" @focus="focused = itemKey(item)" @blur="focused = null">
              <PointsAssetPreview :asset="playing(item) ? itemAnimation(item)! : itemCover(item)" :animation="playing(item)" :fallback-asset="itemCover(item)" />
              <strong class="inventory-quantity">×{{ item.quantity }}</strong>
            </div>
            <div class="inventory-caption">
              <h4 class="inventory-name">{{ item.name }}</h4>
              <p v-if="item.remaining_credit !== undefined" class="inventory-credit" :aria-label="t('common.inventory.credit', { remaining: formatCredit(item.remaining_credit), initial: formatCredit(item.initial_credit) })">${{ formatCredit(item.remaining_credit) }} / ${{ formatCredit(item.initial_credit) }}</p>
              <p v-if="item.expires_at" class="inventory-credit" data-testid="item-expires-at">{{ expiryLabel(item.expires_at) }}</p>
              <div v-if="item.expired" class="inventory-expired"><span>{{ t('common.inventory.expired') }}</span><button v-if="!admin" type="button" class="inventory-discard" :disabled="busy || !!pending" :aria-label="t('common.inventory.discardItem', { name: item.name })" :title="t('common.inventory.discardItem', { name: item.name })" data-testid="discard-item" @click="prepareDiscard(item)"><Icon name="trash" size="sm" /></button></div>
              <p v-else-if="item.status !== 'active'" class="mt-1 text-xs text-amber-600">{{ t('common.disabled') }}</p>
              <button type="button" class="text-xs text-primary-600 hover:underline dark:text-primary-300" data-testid="item-details" :disabled="busy || !!pending" :aria-label="t('common.inventory.viewItemDetails', { name: item.name })" @click="detailKey = itemKey(item)">{{ t('common.inventory.details') }}</button>
              <button v-if="!admin && !item.expired && item.use_mode === 'active'" type="button" class="btn btn-primary btn-sm mt-2" data-testid="activate-item" :disabled="busy || !!pending || item.using || item.status !== 'active' || !item.effect || item.effect.kind === 'none'" @click="activate(item)">{{ t(item.using ? 'common.inventory.using' : 'common.inventory.use') }}</button>
              <button v-if="admin && !item.expired" type="button" class="btn btn-secondary btn-sm mt-3 text-red-600" data-testid="admin-delete-item" :disabled="busy || !!pending" :aria-label="t('common.inventory.deleteItem', { name: item.name })" @click="deleting = item; deleteQuantity = 1">{{ t('common.delete') }}</button>
              <form v-if="admin && !item.expired && deleting && itemKey(deleting) === itemKey(item) && !pending" class="mt-3 space-y-3 border-t border-gray-200 pt-3 dark:border-dark-700" @submit.prevent="prepareDelete">
                <p class="text-xs text-gray-500">{{ t('common.inventory.deleteHint') }}</p>
                <label class="block"><span class="input-label">{{ t('common.inventory.deleteQuantity') }}</span><input v-model.number="deleteQuantity" type="number" class="input" min="1" :max="Math.min(item.quantity, 1000000)" step="1" required data-testid="delete-quantity" /></label>
                <div class="flex flex-wrap gap-2"><button type="button" class="btn btn-secondary btn-sm" @click="deleting = null">{{ t('common.cancel') }}</button><button type="submit" class="btn btn-danger btn-sm" :disabled="!validQuantity(deleteQuantity, Math.min(item.quantity, 1000000))">{{ t('common.delete') }}</button></div>
              </form>
            </div>
          </article>
        </div>
      </div>
      <div v-if="!loadError && maxPage > 1" class="flex items-center justify-center gap-4"><button type="button" class="btn btn-secondary btn-sm" :disabled="page <= 1 || loading || busy || !!pending" @click="page--; load()">{{ t('common.events.previous') }}</button><span class="text-xs">{{ page }} / {{ maxPage }}</span><button type="button" class="btn btn-secondary btn-sm" :disabled="page >= maxPage || loading || busy || !!pending" @click="page++; load()">{{ t('common.next') }}</button></div>
    </div>
  </BaseDialog>
  <BaseDialog :show="show && !!detailItem" :title="t('common.inventory.detailsTitle')" width="normal" :z-index="2150" :show-close-button="false" @close="detailKey = null">
    <div v-if="detailItem" class="space-y-4" data-testid="item-details-dialog">
      <div class="flex items-center gap-4"><div class="h-20 w-20 shrink-0"><PointsAssetPreview :asset="itemCover(detailItem)" /></div><div class="min-w-0"><h4 class="break-words font-semibold">{{ detailItem.name }} ×{{ detailItem.quantity }}</h4><p class="mt-1 text-sm text-gray-500">{{ t(detailItem.expired ? 'common.inventory.expired' : detailItem.status !== 'active' ? 'common.disabled' : 'common.inventory.usable') }}</p></div></div>
      <div class="max-h-[min(40dvh,20rem)] space-y-4 overflow-y-auto overscroll-contain pr-2" tabindex="0" role="region" :aria-label="t('common.inventory.detailsTitle')" data-testid="item-details-attributes">
        <p v-if="detailItem.description" class="whitespace-pre-wrap break-words text-sm text-gray-500">{{ detailItem.description }}</p>
        <ItemProperties :item="detailItem" />
        <section class="space-y-2"><h4 class="text-sm font-medium">{{ t('common.inventory.usageScope') }}</h4><ItemUsageScopeSummary :scope="detailItem.usage_scope" /></section>
      </div>
    </div>
    <template #footer><button type="button" class="btn btn-primary" data-testid="close-item-details" @click="detailKey = null">{{ t('common.close') }}</button></template>
  </BaseDialog>
  <BaseDialog :show="show && pending?.operation === 'discard'" :title="t('common.inventory.discardTitle')" width="narrow" :z-index="2200" :close-on-escape="!busy" :close-on-click-outside="!busy" :show-close-button="false" @close="cancelPending">
    <div v-if="pending?.operation === 'discard'" class="space-y-3" data-testid="inventory-confirm">
      <p class="text-sm">{{ t(confirmKeys.discard, { name: pending.name, quantity: pending.quantity }) }}</p>
      <p v-if="mutationError" role="alert" class="break-words text-sm text-red-600">{{ mutationError }} · {{ t('common.inventory.retryHint') }}</p>
      <div class="flex justify-end gap-2"><button type="button" class="btn btn-secondary" :disabled="busy" @click="cancelPending">{{ t('common.cancel') }}</button><button type="button" class="btn btn-danger" data-testid="confirm-inventory" :disabled="busy" @click="confirm">{{ busy ? t('common.saving') : t('common.confirm') }}</button></div>
    </div>
  </BaseDialog>
</template>

<style scoped>
.inventory-backpack { display: grid; gap: 16px; }
.inventory-grid { display: grid; grid-template-columns: repeat(auto-fill, 104px); gap: 18px 14px; align-items: start; }
.inventory-slot { display: flex; flex-direction: column; width: 104px; min-width: 0; background: transparent; }
.inventory-art { position: relative; width: 104px; height: 104px; overflow: hidden; border: 1px solid var(--key-form-line, var(--tf-console-line, #dbe1f1)); border-radius: 10px; background: transparent; transition: border-color .15s; }
.inventory-slot:hover .inventory-art { border-color: var(--tf-console-active-ink, #536eff); }
.inventory-art:focus-visible { outline: 2px solid var(--tf-console-active-ink, #536eff); outline-offset: 2px; }
.inventory-expired { display: flex; align-items: center; justify-content: center; gap: 4px; color: var(--key-form-muted, #6c7a97); font-size: 10px; line-height: 16px; }
.inventory-discard { display: inline-flex; align-items: center; justify-content: center; width: 28px; height: 28px; border-radius: 6px; color: inherit; }
.inventory-discard:hover:not(:disabled) { color: #dc2626; }
.inventory-discard:focus-visible { outline: 2px solid var(--tf-console-active-ink, #536eff); outline-offset: 1px; }
.inventory-discard:disabled { opacity: .45; cursor: not-allowed; }
.inventory-art :deep(.points-asset-preview) { width: 100%; height: 100%; }
.inventory-art :deep(img) { display: block; width: 100%; height: 100%; object-fit: contain; }
.inventory-quantity { position: absolute; right: 4px; bottom: 4px; padding: 0 5px; border-radius: 4px; background: var(--key-form-field, #eef1fc); color: var(--key-form-ink, #29334b); font-size: 11px; line-height: 18px; font-weight: 500; font-variant-numeric: tabular-nums; }
.inventory-caption { display: grid; gap: 3px; width: 100%; min-width: 0; padding-top: 7px; text-align: center; }
.inventory-credit { color: var(--key-form-muted, #6c7a97); font-size: 10px; line-height: 16px; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
.inventory-name { margin: 0; color: var(--key-form-ink, #29334b); font-size: 12px; line-height: 18px; font-weight: 500; overflow-wrap: anywhere; }
.is-disabled .inventory-art { opacity: .55; }
@media (max-width: 540px) {
  .inventory-grid { grid-template-columns: repeat(auto-fill, 88px); gap: 16px 12px; }
  .inventory-slot, .inventory-art { width: 88px; }
  .inventory-art { height: 88px; }
}
</style>
