<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { domains, type DomainApplication, type Decision } from '@/api/domains'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { extractI18nErrorMessage } from '@/utils/apiError'
import { formatDateTimeToMinute } from '@/utils/format'

const props = defineProps<{ admin?: boolean }>()
const { t } = useI18n()
const app = useAppStore()
const rows = ref<DomainApplication[]>([])
const page = ref(1), total = ref(0)
const status = ref(props.admin ? 'pending' : '')
const loading = ref(false), failed = ref(false), saving = ref(false)
const target = ref<DomainApplication | null>(null)
const decision = ref<Decision>('purchased')
const note = ref('')
let revision = 0

async function load(next = 1): Promise<void> {
  const current = ++revision
  loading.value = true
  failed.value = false
  try {
    const data = await domains.list(!!props.admin, next, status.value)
    if (current !== revision) return
    if (next > 1 && !data.items.length) return load(next - 1)
    rows.value = data.items
    page.value = next
    total.value = data.total
  } catch {
    if (current === revision) failed.value = true
  } finally {
    if (current === revision) loading.value = false
  }
}

function open(row: DomainApplication, action: Decision) {
  target.value = row
  decision.value = action
  note.value = ''
}

async function review() {
  if (!target.value || saving.value) return
  saving.value = true
  try {
    await domains.review(target.value.id, decision.value, note.value.trim())
    app.showSuccess(t(decision.value === 'purchased' ? 'domains.debited' : 'domains.declined'))
    target.value = null
  } catch (err) {
    app.showError(extractI18nErrorMessage(err, t, 'domains.errors', t('common.error')))
    target.value = null
  } finally {
    saving.value = false
    await load(page.value)
  }
}
function reset() {
  status.value = ''
  return load()
}
defineExpose({ reset })
onMounted(() => load())
</script>

<template>
  <section class="card p-4 sm:p-6">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 class="text-base font-semibold">{{ t(admin ? 'domains.queue' : 'domains.history') }}</h2>
      <div class="flex items-center gap-2">
        <select v-model="status" class="input w-auto text-sm" :aria-label="t('domains.filter')" @change="load()">
          <option value="">{{ t('domains.allStates') }}</option>
          <option v-for="key in ['pending', 'purchased', 'rejected']" :key="key" :value="key">{{ t('domains.' + key) }}</option>
        </select>
        <button class="btn btn-secondary" :aria-label="t('common.refresh')" :disabled="loading" @click="load(page)">
          <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />
        </button>
      </div>
    </div>
    <p v-if="admin" class="mt-2 text-sm text-gray-500 dark:text-gray-400">{{ t('domains.manual') }}</p>
    <p v-if="failed" class="py-8 text-center text-sm text-red-500" role="alert">{{ t('domains.loadError') }}</p>
    <p v-else-if="loading || !rows.length" class="py-10 text-center text-sm text-gray-500 dark:text-gray-400">
      {{ t(loading ? 'common.loading' : 'domains.empty') }}
    </p>
    <div v-else class="mt-4 divide-y divide-gray-100 dark:divide-dark-700">
      <article v-for="row in rows" :key="row.id" class="flex flex-wrap items-center gap-4 py-4">
        <div class="min-w-0 flex-1 basis-52 space-y-1">
          <div class="flex flex-wrap items-center gap-2">
            <strong class="break-all text-sm">{{ row.domain }}</strong>
            <span class="rounded-full px-2 py-0.5 text-xs font-medium"
              :class="row.status === 'pending' ? 'bg-amber-500/10 text-amber-700 dark:text-amber-400' : row.status === 'purchased' ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-400' : 'bg-gray-500/10 text-gray-500'">
              {{ t('domains.' + row.status) }}
            </span>
          </div>
          <p v-if="admin" class="break-all text-sm">{{ row.email }} · #{{ row.user_id }}</p>
          <p class="text-xs text-gray-500 dark:text-gray-400">#{{ row.id }} · {{ formatDateTimeToMinute(row.created_at) }}</p>
          <p v-if="row.reviewed_at" class="text-xs text-gray-500 dark:text-gray-400">
            {{ t('domains.reviewed') }} {{ formatDateTimeToMinute(row.reviewed_at) }}
            <span v-if="admin"> · {{ t('domains.reviewer') }} #{{ row.reviewed_by }}</span>
          </p>
          <p v-if="row.note" class="break-words text-sm">{{ row.note }}</p>
        </div>
        <div class="space-y-1 text-sm tabular-nums">
          <p>{{ t(row.status === 'purchased' ? 'domains.charged' : 'domains.first') }} <strong>${{ row.registration }}</strong></p>
          <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('domains.annual') }} ${{ row.renewal }}</p>
          <p v-if="row.balance_after" class="text-xs text-gray-500 dark:text-gray-400">{{ t('domains.after') }} ${{ row.balance_after }}</p>
          <p v-if="row.status === 'pending' && !row.can_pay" class="text-xs text-red-500">{{ t('domains.low') }}</p>
        </div>
        <div v-if="admin && row.status === 'pending'" class="flex gap-2">
          <button class="btn btn-secondary btn-sm" @click="open(row, 'rejected')">{{ t('domains.reject') }}</button>
          <button class="btn btn-primary btn-sm" :disabled="!row.can_pay" @click="open(row, 'purchased')">{{ t('domains.purchase') }}</button>
        </div>
      </article>
    </div>
    <Pagination v-if="!failed && total > 20" :total="total" :page="page" :page-size="20" :show-page-size-selector="false" @update:page="load" />
    <BaseDialog v-if="admin" :show="!!target" :title="t(decision === 'purchased' ? 'domains.purchase' : 'domains.reject')" width="narrow" @close="!saving && (target = null)">
      <div v-if="target" class="space-y-4 text-sm">
        <p class="break-all font-medium">{{ target.domain }} · {{ target.email }} (#{{ target.user_id }})</p>
        <p>{{ decision === 'purchased' ? t('domains.confirmCharge', { amount: target.registration }) : t('domains.noCharge') }}</p>
        <label class="block">{{ t(decision === 'purchased' ? 'domains.note' : 'domains.reason') }}
          <textarea v-model="note" maxlength="500" class="input mt-2 w-full" rows="3"></textarea>
        </label>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button class="btn btn-secondary" :disabled="saving" @click="target = null">{{ t('common.cancel') }}</button>
          <button :class="decision === 'purchased' ? 'btn btn-primary' : 'btn btn-danger'" :disabled="saving || (decision === 'rejected' && !note.trim())" @click="review">
            {{ t(saving ? 'common.submitting' : decision === 'purchased' ? 'domains.charge' : 'domains.reject') }}
          </button>
        </div>
      </template>
    </BaseDialog>
  </section>
</template>
