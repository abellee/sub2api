<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import PointsAssetPreview from './PointsAssetPreview.vue'
import { fetchInventory, changeInventory, type InventoryPage, type InventoryItem, type InventoryChange } from '@/api/inventory'
import { fetchManagedItems, type ManagedItem } from '@/api/pointsShop'
import '@/styles/key-dialog.css'

const props = withDefaults(defineProps<{ show: boolean; userId: number; admin?: boolean; userLabel?: string }>(), { admin: false, userLabel: '' })
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const result = ref<InventoryPage | null>(null), catalog = ref<ManagedItem[]>([])
const loading = ref(false), loadError = ref(false), catalogError = ref(false), busy = ref(false), mutationError = ref(''), success = ref('')
const page = ref(1), grantItem = ref(0), grantQuantity = ref(1), deleteQuantity = ref(1)
const deleting = ref<InventoryItem | null>(null)
const pending = ref<(InventoryChange & { name: string }) | null>(null)
let revision = 0
const title = computed(() => props.admin ? t('common.inventory.manageTitle', { user: props.userLabel || `#${props.userId}` }) : t('common.inventory.title'))
const validQuantity = (value: number, max = 1_000_000) => Number.isInteger(value) && value >= 1 && value <= max
const canGrant = computed(() => catalog.value.some(item => item.id === grantItem.value) && validQuantity(grantQuantity.value))
const maxPage = computed(() => Math.max(1, Math.ceil((result.value?.total || 0) / 20)))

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
  revision++; result.value = null; catalog.value = []; pending.value = null; deleting.value = null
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
      <ul v-else class="space-y-3">
        <li v-for="item in result.items" :key="item.id" class="rounded-xl border border-gray-200 bg-gray-50/70 p-4 dark:border-dark-700 dark:bg-dark-800/70" :data-item-id="item.id">
          <div class="flex items-start gap-3"><div class="h-14 w-14 shrink-0"><PointsAssetPreview :asset="item.active_asset || item.cover_asset" /></div><div class="min-w-0 flex-1"><h4 class="break-words font-medium">{{ item.name }} <span class="ml-1 text-sm text-gray-500">×{{ item.quantity }}</span></h4><p v-if="item.description" class="mt-1 break-words text-sm text-gray-500">{{ item.description }}</p><p v-if="item.remaining_credit !== undefined" class="mt-2 text-xs text-gray-600 dark:text-gray-300">{{ t('common.inventory.credit', { remaining: item.remaining_credit, initial: item.initial_credit }) }}</p><p v-if="item.status !== 'active'" class="mt-1 text-xs text-amber-600">{{ t('common.disabled') }}</p></div><button v-if="admin" type="button" class="btn btn-secondary btn-sm shrink-0 text-red-600" :disabled="busy || !!pending" :aria-label="t('common.inventory.deleteItem', { name: item.name })" @click="deleting = item; deleteQuantity = 1">{{ t('common.delete') }}</button></div>
          <form v-if="admin && deleting?.id === item.id && !pending" class="mt-3 space-y-3 border-t border-gray-200 pt-3 dark:border-dark-700" @submit.prevent="prepareDelete"><p class="text-xs text-gray-500">{{ t('common.inventory.deleteHint') }}</p><div class="flex items-end gap-2"><label class="min-w-0 flex-1"><span class="input-label">{{ t('common.inventory.deleteQuantity') }}</span><input v-model.number="deleteQuantity" type="number" class="input" min="1" :max="Math.min(item.quantity, 1000000)" step="1" required data-testid="delete-quantity" /></label><button type="button" class="btn btn-secondary" @click="deleting = null">{{ t('common.cancel') }}</button><button type="submit" class="btn btn-danger" :disabled="!validQuantity(deleteQuantity, Math.min(item.quantity, 1000000))">{{ t('common.delete') }}</button></div></form>
        </li>
      </ul>
      <div v-if="!loadError && maxPage > 1" class="flex items-center justify-center gap-4"><button type="button" class="btn btn-secondary btn-sm" :disabled="page <= 1 || loading || busy || !!pending" @click="page--; load()">{{ t('common.events.previous') }}</button><span class="text-xs">{{ page }} / {{ maxPage }}</span><button type="button" class="btn btn-secondary btn-sm" :disabled="page >= maxPage || loading || busy || !!pending" @click="page++; load()">{{ t('common.next') }}</button></div>
    </div>
  </BaseDialog>
</template>
