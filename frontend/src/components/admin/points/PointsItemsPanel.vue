<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores'
import { fetchItemAnimationSettings, saveItemAnimationSettings, fetchManagedItems, saveManagedItem, duplicateManagedItem, type ManagedItem, type AssetSlot, type ItemUsageScope } from '@/api/pointsShop'
import BaseDialog from '@/components/common/BaseDialog.vue'
import PointsAssetUpload from './PointsAssetUpload.vue'
import PointsAssetPreview from '@/components/user/PointsAssetPreview.vue'
import ItemUsageScopeFields from './ItemUsageScopeFields.vue'
import ItemGrantModal from '@/components/user/ItemGrantModal.vue'
import type { ItemGrant } from '@/api/inventory'
import { isItemUsageScopeValid } from '@/utils/itemTimeWindow'
import { itemAnimationTargets } from '@/utils/itemAnimation'
import ItemUseAnimationPreview from './ItemUseAnimationPreview.vue'
import '@/styles/key-dialog.css'

const { t } = useI18n()
const app = useAppStore()
const items = ref<ManagedItem[]>([])
const animationInterval = ref(0), animationSettingsLoaded = ref(false), animationSettingsSaving = ref(false)
const validAnimationInterval = computed(() => Number.isInteger(animationInterval.value) && animationInterval.value >= 0 && animationInterval.value <= 86400)
async function loadAnimationSettings() {
  try { animationInterval.value = (await fetchItemAnimationSettings()).interval_seconds; animationSettingsLoaded.value = true }
  catch (err) { app.showError(err instanceof Error ? err.message : t('common.error')) }
}
async function saveAnimationSettings() {
  if (!animationSettingsLoaded.value || !validAnimationInterval.value || animationSettingsSaving.value) return
  animationSettingsSaving.value = true
  try { animationInterval.value = (await saveItemAnimationSettings({ interval_seconds: animationInterval.value })).interval_seconds; app.showSuccess(t('common.saved')) }
  catch (err) { app.showError(err instanceof Error ? err.message : t('common.error')) }
  finally { animationSettingsSaving.value = false }
}
const previewUse = ref(false)
const previewGrant = ref<ItemGrant | null>(null)
function previewReceived(item: ManagedItem) {
  previewGrant.value = { id: item.id, user_id: 0, item_id: item.id, name: item.name, description: item.description, cover_asset: item.cover_asset, general_animation_asset: item.general_animation_asset || '', quantity: 1, created_at: new Date().toISOString(), usage_scope: item.usage_scope, use_mode: item.use_mode, requires_event: item.requires_event, effect: item.effect ? { ...item.effect, item_name: items.value.find(target => target.id === item.effect?.item_id)?.name } : undefined }
}
const loading = ref(false), failed = ref(false), saving = ref(false), open = ref(false)
const copyingID = ref<number | null>(null)
const revision = ref(0)
const busy = reactive<Record<string, boolean>>({})
const blank = (): ManagedItem & { general_animation_asset: string } => ({ id: 0, code: '', name: '', description: '', cover_asset: '', active_asset: '', expired_asset: '', animation_asset: '', general_animation_asset: '', use_mode: 'passive', requires_event: true, animation_target: 'auto' })
const form = reactive(blank())
const effectKind = ref<'none' | 'grant_balance' | 'grant_points' | 'grant_item' | 'usage_credit'>('none')
const effectPoints = ref(10), effectItemID = ref(0), effectQuantity = ref(1)
const balanceAmount = ref('1')
const credit = ref('1'), minPercent = ref(50), exhaustPercent = ref(10)
let originalEffect = ''
let originalScope = '{}'
const usageScope = ref<ItemUsageScope>({})
const slots: { slot: AssetSlot; field: 'cover_asset' | 'active_asset' | 'expired_asset' | 'animation_asset' | 'general_animation_asset'; label: string }[] = [
  { slot: 'cover', field: 'cover_asset', label: 'cover' }, { slot: 'active', field: 'active_asset', label: 'active' }, { slot: 'expired', field: 'expired_asset', label: 'expired' }, { slot: 'animation', field: 'animation_asset', label: 'animation' }, { slot: 'animation', field: 'general_animation_asset', label: 'generalAnimation' }
]
const uploading = computed(() => Object.values(busy).some(Boolean))
const immediateSupported = computed(() => form.use_mode === 'active' && ['grant_balance', 'grant_points', 'grant_item'].includes(effectKind.value))
watch(immediateSupported, supported => { if (!supported) form.requires_event = true })
const previewAsset = computed(() => form.animation_asset || form.cover_asset)
const creditValid = computed(() => /^(0|[1-9][0-9]{0,6})(\.[0-9]{1,8})?$/.test(credit.value) && Number(credit.value) > 0 && Number(credit.value) <= 1_000_000 && [minPercent.value, exhaustPercent.value].every(v => Number.isInteger(v) && v >= 1 && v <= 100))
const balanceValid = computed(() => /^(0|[1-9][0-9]{0,6})(\.[0-9]{1,8})?$/.test(balanceAmount.value) && Number(balanceAmount.value) > 0 && Number(balanceAmount.value) <= 1_000_000)
const valid = computed(() => isItemUsageScopeValid(usageScope.value) && (effectKind.value !== 'grant_balance' || balanceValid.value) && (effectKind.value !== 'usage_credit' || creditValid.value) && /^[a-zA-Z0-9][a-zA-Z0-9_-]{0,79}$/.test(form.code) && !!form.name.trim() && slots.every(slot => slot.field === 'general_animation_asset' || !!form[slot.field]) &&
  (effectKind.value !== 'grant_points' || (Number.isSafeInteger(effectPoints.value) && effectPoints.value >= 1 && effectPoints.value <= 1_000_000_000_000)) &&
  (effectKind.value !== 'grant_item' || (effectItemID.value > 0 && Number.isSafeInteger(effectQuantity.value) && effectQuantity.value >= 1 && effectQuantity.value <= 1_000_000)))
async function load() {
  loading.value = true; failed.value = false
  try { items.value = await fetchManagedItems() } catch { failed.value = true } finally { loading.value = false }
}
async function copy(item: ManagedItem) {
  if (copyingID.value !== null) return
  copyingID.value = item.id
  try {
    await duplicateManagedItem(item.id)
    app.showSuccess(t('common.pointsCatalog.itemCopied'))
    await load()
  } catch (err) { app.showError(err instanceof Error ? err.message : t('common.error')) }
  finally { copyingID.value = null }
}
function edit(item?: ManagedItem) {
  Object.assign(form, blank(), item); Object.keys(busy).forEach(key => delete busy[key]); revision.value++; open.value = true
  usageScope.value = JSON.parse(JSON.stringify(item?.usage_scope || {}))
  originalScope = JSON.stringify(usageScope.value)
  form.usage_scope = item?.usage_scope
  form.effect = item?.effect ? { ...item.effect } : undefined
  effectKind.value = item?.effect?.kind || 'none'; effectPoints.value = item?.effect?.points || 10
  effectItemID.value = item?.effect?.item_id || 0; effectQuantity.value = item?.effect?.quantity || 1
  balanceAmount.value = item?.effect?.amount || '1'
  credit.value = item?.effect?.credit || '1'; minPercent.value = item?.effect?.min_percent ?? 50; exhaustPercent.value = item?.effect?.exhaust_percent ?? 10
  originalEffect = JSON.stringify(effectValue())
}
function effectValue(): NonNullable<ManagedItem['effect']> {
  if (effectKind.value === 'grant_balance') return { kind: 'grant_balance', amount: balanceAmount.value }
  if (effectKind.value === 'usage_credit') return { kind: 'usage_credit', credit: credit.value, min_percent: minPercent.value, exhaust_percent: exhaustPercent.value }
  if (effectKind.value === 'grant_points') return { kind: 'grant_points', points: effectPoints.value }
  if (effectKind.value === 'grant_item') return { kind: 'grant_item', item_id: effectItemID.value, quantity: effectQuantity.value }
  return { kind: 'none' }
}
async function save() {
  if (!valid.value || uploading.value || saving.value) return
  saving.value = true
  try {
    const value = { ...form, name: form.name.trim(), description: form.description.trim() }
    if (originalScope !== JSON.stringify(usageScope.value)) value.usage_scope = usageScope.value
    if (originalEffect !== JSON.stringify(effectValue())) value.effect = effectValue()
    await saveManagedItem(value); open.value = false; app.showSuccess(t('common.saved')); await load()
  }
  catch (err) { app.showError(err instanceof Error ? err.message : t('common.error')) }
  finally { saving.value = false }
}
onMounted(load)
onMounted(loadAnimationSettings)
</script>

<template>
  <section class="space-y-5">
    <ItemUseAnimationPreview v-if="previewUse" :cover="form.cover_asset || previewAsset" :asset="previewAsset" :target="form.animation_target || 'auto'" :kind="effectKind" @close="previewUse = false" />
    <ItemGrantModal :grant="previewGrant" preview @close="previewGrant = null" />
    <div class="flex flex-wrap items-center justify-between gap-3"><div><h2 class="text-base font-semibold">{{ t('common.pointsCatalog.items') }}</h2><p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('common.pointsCatalog.itemHint') }}</p></div><button type="button" class="btn btn-primary" @click="edit()">{{ t('common.pointsCatalog.addItem') }}</button></div>
    <section class="card space-y-3 p-4" data-testid="item-animation-settings">
      <label for="item-animation-interval" class="input-label">{{ t('common.pointsCatalog.animationInterval') }}</label>
      <div class="flex items-center gap-3"><input id="item-animation-interval" v-model.number="animationInterval" class="input w-40" type="number" min="0" max="86400" step="1" :disabled="!animationSettingsLoaded || animationSettingsSaving" /><button class="btn btn-secondary" type="button" :disabled="!animationSettingsLoaded || animationSettingsSaving || !validAnimationInterval" @click="saveAnimationSettings">{{ t('common.save') }}</button><button v-if="!animationSettingsLoaded" class="btn btn-secondary" type="button" @click="loadAnimationSettings">{{ t('common.tryAgain') }}</button></div>
      <p class="text-xs text-gray-500">{{ t('common.pointsCatalog.animationIntervalHint') }}</p>
    </section>
    <div v-if="loading" role="status">{{ t('common.loading') }}</div>
    <div v-else-if="failed" class="card space-y-3 p-5" role="alert"><p>{{ t('common.pointsCatalog.loadError') }}</p><button class="btn btn-secondary" type="button" @click="load">{{ t('common.tryAgain') }}</button></div>
    <p v-else-if="!items.length" class="card p-6 text-sm text-gray-500">{{ t('common.pointsCatalog.noItems') }}</p>
    <div v-else class="grid gap-4 sm:grid-cols-2">
      <article v-for="item in items" :key="item.id" class="card flex items-start gap-4 p-5"><div class="h-16 w-16 flex-shrink-0"><PointsAssetPreview :asset="item.cover_asset" /></div><div class="min-w-0 flex-1"><h3 class="break-words font-medium">{{ item.name }}</h3><p class="mt-1 break-all text-xs text-gray-500">{{ item.code }}</p><p class="mt-2 break-words text-sm text-gray-500 dark:text-gray-400">{{ item.description }}</p><div class="mt-3 flex flex-wrap gap-2"><button type="button" class="btn btn-secondary btn-sm" @click="edit(item)">{{ t('common.edit') }}</button><button type="button" class="btn btn-secondary btn-sm" data-testid="copy-item" :disabled="copyingID !== null" @click="copy(item)">{{ copyingID === item.id ? t('common.saving') : t('common.copy') }}</button><button type="button" class="btn btn-secondary btn-sm" data-testid="preview-item-received" @click="previewReceived(item)">{{ t('common.inventory.previewReceived') }}</button></div></div></article>
    </div>
    <BaseDialog :show="open" :title="form.id ? t('common.pointsCatalog.editItem') : t('common.pointsCatalog.addItem')" width="medium-wide" @close="!saving && !uploading && (open = false)">
      <form :key="revision" class="key-dialog space-y-5" @submit.prevent="save">
        <div><label for="item-code" class="input-label">{{ t('common.pointsCatalog.code') }}</label><input id="item-code" v-model="form.code" class="input" maxlength="80" pattern="[a-zA-Z0-9][a-zA-Z0-9_-]{0,79}" required :disabled="!!form.id || saving" /><p class="mt-1 text-xs text-gray-500">{{ t('common.pointsCatalog.codeHint') }}</p></div>
        <div><label for="item-name" class="input-label">{{ t('common.name') }}</label><input id="item-name" v-model="form.name" class="input" maxlength="100" required :disabled="saving" /></div>
        <div><label for="item-description" class="input-label">{{ t('common.pointsCatalog.description') }}</label><textarea id="item-description" v-model="form.description" class="input" rows="2" maxlength="2000" :disabled="saving"></textarea></div>
        <div class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
          <div><label for="item-effect" class="input-label">{{ t('common.events.itemEffect') }}</label><select id="item-effect" v-model="effectKind" class="input" :disabled="saving"><option value="none">{{ t('common.events.noEffect') }}</option><option value="grant_points">{{ t('common.events.actions.grant_points') }}</option><option value="grant_item">{{ t('common.events.actions.grant_item') }}</option><option value="grant_balance">{{ t('common.events.actions.grant_balance') }}</option><option value="usage_credit">{{ t('common.events.usageCredit') }}</option></select><p class="mt-1 text-xs text-gray-500">{{ t('common.events.effectHint') }}</p></div>
          <div v-if="effectKind === 'grant_balance'"><label for="item-balance" class="input-label">{{ t('common.events.effectBalance') }}</label><input id="item-balance" v-model="balanceAmount" class="input" type="text" inputmode="decimal" required :disabled="saving" /></div>
          <div v-if="effectKind === 'usage_credit'" class="space-y-3">
            <div><label for="item-credit" class="input-label">{{ t('common.events.creditAmount') }}</label><input id="item-credit" v-model="credit" class="input" type="text" inputmode="decimal" required :disabled="saving" /></div>
            <div class="grid gap-3 sm:grid-cols-2"><div><label for="item-credit-min" class="input-label">{{ t('common.events.creditMinPercent') }}</label><input id="item-credit-min" v-model.number="minPercent" class="input" type="number" min="1" max="100" step="1" required :disabled="saving" /></div><div><label for="item-credit-tail" class="input-label">{{ t('common.events.creditExhaustPercent') }}</label><input id="item-credit-tail" v-model.number="exhaustPercent" class="input" type="number" min="1" max="100" step="1" required :disabled="saving" /></div></div>
            <p class="text-xs text-gray-500">{{ t('common.events.creditHint') }}</p>
          </div>
          <div v-if="effectKind === 'grant_points'"><label for="item-effect-points" class="input-label">{{ t('common.events.effectPoints') }}</label><input id="item-effect-points" v-model.number="effectPoints" class="input" type="number" min="1" max="1000000000000" step="1" required :disabled="saving" /></div>
          <div v-if="effectKind === 'grant_item'" class="grid gap-3 sm:grid-cols-2"><div><label for="item-effect-target" class="input-label">{{ t('common.events.effectItem') }}</label><select id="item-effect-target" v-model.number="effectItemID" class="input" required :disabled="saving"><option :value="0" disabled>{{ t('common.pointsCatalog.selectItem') }}</option><option v-for="target in items" :key="target.id" :value="target.id">{{ target.name }}</option></select></div><div><label for="item-effect-quantity" class="input-label">{{ t('common.events.effectQuantity') }}</label><input id="item-effect-quantity" v-model.number="effectQuantity" class="input" type="number" min="1" max="1000000" step="1" required :disabled="saving" /></div></div>
        </div>
        <ItemUsageScopeFields v-if="open" v-model="usageScope" :disabled="saving" :credit="effectKind === 'usage_credit'" />
        <div><label for="item-use-mode" class="input-label">{{ t('common.inventory.useMode') }}</label><select id="item-use-mode" v-model="form.use_mode" class="input" :disabled="saving"><option value="passive">{{ t('common.inventory.passiveMode') }}</option><option value="active">{{ t('common.inventory.activeMode') }}</option></select><p class="mt-1 text-xs text-gray-500">{{ t('common.inventory.activationHint') }}</p></div>
        <div v-if="form.use_mode === 'active'"><label class="flex items-center gap-2"><input v-model="form.requires_event" data-testid="item-requires-event" type="checkbox" :disabled="saving || !immediateSupported" />{{ t('common.inventory.requiresEvent') }}</label><p class="mt-1 text-xs text-gray-500">{{ t('common.inventory.requiresEventHint') }}</p></div>
        <div class="grid gap-4 sm:grid-cols-2"><PointsAssetUpload v-for="slot in slots" :key="slot.field" :model-value="form[slot.field] || ''" @update:model-value="form[slot.field] = $event" :data-field="slot.field" :asset-slot="slot.slot" :label="t('common.pointsCatalog.' + slot.label)" :disabled="saving" @busy="busy[slot.field] = $event" /></div>
        <div class="space-y-2"><label for="item-animation-target" class="input-label">{{ t('common.pointsCatalog.animationTarget') }}</label><select id="item-animation-target" v-model="form.animation_target" class="input" :disabled="saving"><option v-for="target in itemAnimationTargets" :key="target" :value="target">{{ t('common.pointsCatalog.animationTargets.' + target) }}</option></select><p class="text-xs text-gray-500">{{ t('common.pointsCatalog.animationTargetHint') }}</p><button type="button" class="btn btn-secondary btn-sm" data-testid="preview-item-use" :disabled="saving || uploading || !previewAsset" @click="previewUse = true">{{ t('common.pointsCatalog.previewUse') }}</button></div>
        <div class="flex justify-end gap-3"><button class="btn btn-secondary" type="button" :disabled="saving || uploading" @click="open = false">{{ t('common.cancel') }}</button><button class="btn btn-primary" type="submit" :disabled="!valid || saving || uploading">{{ saving ? t('common.saving') : t('common.save') }}</button></div>
      </form>
    </BaseDialog>
  </section>
</template>
