<template>
  <StudioLayout>
    <template #filters>
      <div class="studio-filters">
        <div class="filter-field">
          <span>{{ t('admin.dashboard.timeRange') }}</span>
          <DateRangePicker
            v-model:start-date="startDate"
            v-model:end-date="endDate"
            @change="onDateRangeChange"
          />
        </div>
        <div class="filter-field granularity">
          <span>{{ t('admin.dashboard.granularity') }}</span>
          <Select v-model="granularity" :options="granularityOptions" :aria-label="t('admin.dashboard.granularity')" @change="loadChartData" />
        </div>
      </div>
    </template>
    <div class="usage-studio">
      <div v-if="endpointStatsLoading && !usageStats" class="usage-summary usage-summary-loading" role="status" :aria-label="t('common.loading')" aria-busy="true">
        <article v-for="label in ['usage.totalRequests', 'usage.totalTokens', 'usage.totalCost', 'usage.avgDuration']" :key="label" class="card">
          <Skeleton class="summary-icon" :width="36" :height="36" aria-hidden="true" />
          <div class="summary-placeholder"><p>{{ t(label) }}</p><Skeleton width="65%" :height="24" aria-hidden="true" /><Skeleton width="85%" :height="11" aria-hidden="true" /></div>
        </article>
      </div>
      <UsageStatsCards v-else-if="usageStats" class="usage-summary" :stats="usageStats" :show-account-cost="false" :strike-standard-cost="true" />

      <p v-else class="usage-stats-status" role="status">
        {{ t('usage.statsUnavailable') }}
      </p>

      <div class="usage-charts">
        <article class="usage-chart-card">
          <div class="distribution-tabs" role="tablist" :aria-label="t('dashboard.studio.overview')">
            <button v-for="(tab, index) in distributionTabs" :id="`usage-distribution-tab-${tab.value}`" :key="tab.value" type="button" role="tab"
              :aria-selected="distributionTab === tab.value" aria-controls="usage-distribution-panel" :tabindex="distributionTab === tab.value ? 0 : -1"
              @click="distributionTab = tab.value" @keydown="onDistributionTabKeydown($event, index)">{{ t(tab.label) }}</button>
          </div>
          <div class="distribution-metrics" role="group" :aria-label="t('usage.distributionMetric')">
            <button type="button" :aria-pressed="distributionMetric === 'tokens'" @click="distributionMetric = 'tokens'">{{ t('admin.dashboard.metricTokens') }}</button>
            <button type="button" :aria-pressed="distributionMetric === 'actual_cost'" @click="distributionMetric = 'actual_cost'">{{ t('admin.dashboard.metricActualCost') }}</button>
          </div>
          <div id="usage-distribution-panel" role="tabpanel" :aria-labelledby="`usage-distribution-tab-${distributionTab}`" class="distribution-panel">
            <StudioChartSkeleton v-if="distributionLoading" class="usage-distribution-skeleton" kind="model" />
            <ModelPieScene v-else :models="distributionModels" :metric="distributionMetric" :name-label="distributionNameLabel" :scene-label="`${t(distributionTabs.find(tab => tab.value === distributionTab)!.label)} · 3D`" />
          </div>
        </article>
        <article class="usage-chart-card usage-trend-card">
          <TokenTrendScene :trend-data="trendData" :loading="chartsLoading" />
        </article>
      </div>

      <section class="usage-records" :class="{ 'usage-list-loading': activeTab === 'errors' ? errorLoading : loading }" :aria-busy="activeTab === 'errors' ? errorLoading : loading" :aria-label="t('usage.tabs.usage')">
        <div class="usage-toolbar">
          <div class="usage-filter-row">
            <div v-if="filterOptionsLoading" class="usage-filter-fields usage-filter-loading" role="status" :aria-label="t('common.loading')" aria-busy="true">
              <div v-for="field in (activeTab === 'errors' ? 4 : subscriptionFeatureEnabled ? 7 : 6)" :key="field" aria-hidden="true"><Skeleton width="42%" :height="11" /><Skeleton :height="34" /></div>
            </div>
            <div v-else-if="activeTab === 'errors'" class="usage-filter-fields">
              <div>
                <label class="input-label">{{ t('usage.errors.keyName') }}</label>
                <Select v-model="errorFilter.api_key_id" :options="errorKeyOptions" @change="applyErrorFilters" />
              </div>
              <div>
                <label class="input-label">{{ t('usage.errors.model') }}</label>
                <Select
                  v-model="errorFilter.model"
                  :options="errorModelOptions"
                  searchable
                  creatable
                  clearable
                  :placeholder="t('usage.errors.modelPlaceholder')"
                  @change="applyErrorFilters"
                />
              </div>
              <div>
                <label class="input-label">{{ t('usage.errors.category') }}</label>
                <Select v-model="errorFilter.category" :options="errorCategoryOptions" @change="applyErrorFilters" />
              </div>
              <div>
                <label class="input-label">{{ t('usage.errors.status') }}</label>
                <Select v-model="errorFilter.status_code" :options="errorStatusOptions" @change="applyErrorFilters" />
              </div>
            </div>
            <div v-else class="usage-filter-fields">
              <div>
                <label class="input-label">{{ t('usage.apiKeyFilter') }}</label>
                <Select v-model="filters.api_key_id" :options="apiKeyOptions" @change="applyFilters" />
              </div>
              <div>
                <label class="input-label">{{ t('usage.model') }}</label>
                <Select v-model="filters.model" :options="modelOptions" searchable @change="applyFilters" />
              </div>
              <div>
                <label class="input-label">{{ t('admin.usage.group') }}</label>
                <Select v-model="filters.group_id" :options="groupOptions" searchable @change="applyFilters" />
              </div>
              <div>
                <label class="input-label">{{ t('usage.type') }}</label>
                <Select v-model="filters.request_type" :options="requestTypeOptions" @change="applyFilters" />
              </div>
              <div>
                <label class="input-label">{{ t('usage.compactionFilter') }}</label>
                <Select v-model="filters.native_compaction_v2" :options="compactionOptions" @change="applyFilters" />
              </div>
              <div v-if="subscriptionFeatureEnabled">
                <label class="input-label">{{ t('admin.usage.billingType') }}</label>
                <Select v-model="filters.billing_type" :options="billingTypeOptions" @change="applyFilters" />
              </div>
              <div>
                <label class="input-label">{{ t('admin.usage.billingMode') }}</label>
                <Select v-model="filters.billing_mode" :options="billingModeOptions" @change="applyFilters" />
              </div>
            </div>

            <div class="usage-actions">
              <button type="button" @click="refreshData" :disabled="activeTab === 'errors' ? errorLoading : loading" class="btn btn-secondary">
                {{ t('common.refresh') }}
              </button>
              <button type="button" @click="resetFilters" class="btn btn-secondary">
                {{ t('common.reset') }}
              </button>
              <div class="relative" ref="columnDropdownRef">
                <button
                  type="button"
                  data-testid="usage-column-settings"
                  @click="showColumnDropdown = !showColumnDropdown"
                  class="btn btn-secondary px-2 md:px-3"
                  :title="t('admin.users.columnSettings')"
                >
                  <Icon name="grid" size="sm" />
                  <span class="hidden md:inline">{{ t('admin.users.columnSettings') }}</span>
                </button>
                <div
                  v-if="showColumnDropdown"
                  class="usage-column-menu absolute right-0 top-full z-50 mt-1 max-h-80 w-48 overflow-y-auto rounded-lg border border-gray-200 bg-white py-1 shadow-lg dark:border-dark-600 dark:bg-dark-800"
                >
                  <button
                    v-for="col in currentToggleableColumns"
                    :key="col.key"
                    type="button"
                    :data-testid="`usage-column-toggle-${col.key}`"
                    @click="toggleCurrentColumn(col.key)"
                    class="flex w-full items-center justify-between px-4 py-2 text-left text-sm text-gray-700 hover:bg-gray-100 dark:text-gray-300 dark:hover:bg-dark-700"
                  >
                    <span>{{ col.label }}</span>
                    <Icon v-if="isCurrentColumnVisible(col.key)" name="check" size="sm" class="text-primary-500" />
                  </button>
                </div>
              </div>
              <button v-if="activeTab !== 'errors'" type="button" @click="exportToCSV" :disabled="exporting" class="btn btn-primary">
                {{ exporting ? t('usage.exporting') : t('usage.exportCsv') }}
              </button>
            </div>
          </div>
        </div>

        <div v-if="errorViewEnabled" class="usage-tabs">
          <button class="tab" :class="{ 'tab-active': activeTab === 'usage' }" @click="activeTab = 'usage'">
            {{ t('usage.tabs.usage') }}
          </button>
          <button class="tab" :class="{ 'tab-active': activeTab === 'errors' }" @click="switchToErrors">
            {{ t('usage.tabs.errors') }}
          </button>
        </div>

        <template v-if="activeTab === 'usage'">
          <div class="usage-data-table">
            <UsageTable
              flat
              :data="usageLogs"
              :loading="loading"
              :skeleton-rows="Math.min(pagination.page_size, 20)"
              :columns="visibleColumns"
              :server-side-sort="true"
              :show-account-billing="false"
              :show-upstream-endpoint="false"
              default-sort-key="created_at"
              default-sort-order="desc"
              @sort="handleSort"
              @ipGeoBatchFailed="handleIpGeoBatchFailed"
            />
          </div>

          <Pagination
            v-if="pagination.total > 0"
            class="usage-pagination"
            :page="pagination.page"
            :total="pagination.total"
            :page-size="pagination.page_size"
            @update:page="handlePageChange"
            @update:pageSize="handlePageSizeChange"
          />
        </template>

        <UserErrorRequestsTable
          v-else-if="errorViewEnabled"
          class="usage-error-table"
          :rows="errorRows"
          :total="errorTotal"
          :loading="errorLoading"
          :page="errorPage"
          :page-size="errorPageSize"
          :visible-column-keys="errVisibleColumnKeys"
          @sort="onErrorSort"
          @update:page="onErrorPage"
          @update:pageSize="onErrorPageSize"
          @ipGeoBatchFailed="handleIpGeoBatchFailed"
        />
      </section>
    </div>
  </StudioLayout>

</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { FeatureFlags, resolveFeatureFlag } from '@/utils/featureFlags'
import { keysAPI, usageAPI, userGroupsAPI } from '@/api'
import StudioLayout from '@/components/user/dashboard/studio/DashboardStudioLayout.vue'
import Pagination from '@/components/common/Pagination.vue'
import Select, { type SelectOption } from '@/components/common/Select.vue'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import UsageStatsCards from '@/components/admin/usage/UsageStatsCards.vue'
import UsageTable from '@/components/admin/usage/UsageTable.vue'
import ModelPieScene from '@/components/user/dashboard/studio/ModelPieScene.vue'
import TokenTrendScene from '@/components/user/dashboard/studio/TokenTrendScene.vue'
import Skeleton from '@/components/common/Skeleton.vue'
import StudioChartSkeleton from '@/components/user/dashboard/studio/StudioChartSkeleton.vue'
import Icon from '@/components/icons/Icon.vue'
import UserErrorRequestsTable from '@/components/user/UserErrorRequestsTable.vue'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import { formatReasoningEffort } from '@/utils/format'
import { getBillingModeLabel, getDisplayBillingMode as resolveDisplayBillingMode, isContentSafetyUsage, usageModelLabel } from '@/utils/billingMode'
import { resolveUsageRequestType, requestTypeToLegacyStream } from '@/utils/usageRequestType'
import type {
  ApiKey,
  EndpointStat,
  Group,
  GroupStat,
  ModelStat,
  TrendDataPoint,
  UsageLog,
  UsageQueryParams,
  UsageStatsResponse,
  UserErrorRequest,
} from '@/types'
import type { Column } from '@/components/common/types'
import { COMMON_ERROR_STATUS_CODES } from '@/utils/errorBadges'

const { t } = useI18n()
const appStore = useAppStore()

type DistributionMetric = 'tokens' | 'actual_cost'
const usageStats = ref<UsageStatsResponse | null>(null)
const usageLogs = ref<UsageLog[]>([])
const trendData = ref<TrendDataPoint[]>([])
const requestedModelStats = ref<ModelStat[]>([])
const groupStats = ref<GroupStat[]>([])
const inboundEndpointStats = ref<EndpointStat[]>([])

const loading = ref(false)
const chartsLoading = ref(false)
const modelStatsLoading = ref(false)
const endpointStatsLoading = ref(false)
const filterOptionsLoading = ref(true)
const exporting = ref(false)
const errorRows = ref<UserErrorRequest[]>([])
const errorLoading = ref(false)
const errorPage = ref(1)
const errorPageSize = ref(20)
const errorSortBy = ref('created_at')
const errorSortOrder = ref<'asc' | 'desc'>('desc')
const errorTotal = ref(0)
const errorFilter = ref<{ model: string | null; category: string; api_key_id: number | null; status_code: number | null }>({
  model: '',
  category: '',
  api_key_id: null,
  status_code: null,
})

const errorKeyOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('usage.errors.allKeys') },
  ...apiKeys.value.map((k) => ({ value: k.id, label: k.name })),
])

// 模型候选取自当前已加载错误中出现过的模型；creatable 允许输入任意片段做后端模糊。
const errorModelOptions = computed<SelectOption[]>(() => {
  const seen = new Set<string>()
  const opts: SelectOption[] = []
  for (const r of errorRows.value) {
    if (r.model && !seen.has(r.model)) {
      seen.add(r.model)
      opts.push({ value: r.model, label: r.model })
    }
  }
  return opts
})

const errorCategoryCodes = ['auth', 'rate_limit', 'quota', 'invalid_request', 'service_unavailable', 'upstream', 'internal', 'cyber']

const errorCategoryOptions = computed<SelectOption[]>(() => [
  { value: '', label: t('usage.errors.allCategories') },
  ...errorCategoryCodes.map((c) => ({ value: c, label: t('usage.errors.categories.' + c) })),
])

// 状态码候选用固定常用列表(与管理端 UsageFilters 共用常量),不受当前页数据限制:
// 后端 status_code 过滤对全量生效,若只列当前页出现过的码,用户就选不到仅在后续页的码。
const errorStatusOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('usage.errors.allStatuses') },
  ...COMMON_ERROR_STATUS_CODES.map((c) => ({ value: c, label: String(c) })),
])

const applyErrorFilters = () => {
  errorPage.value = 1
  void loadErrors()
}

let abortController: AbortController | null = null
let chartReqSeq = 0
let statsReqSeq = 0
let errorReqSeq = 0
let modelStatsReqSeq = 0

const formatLocalDate = (date: Date): string =>
  `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`

const getTodayRangeDates = () => {
  const today = formatLocalDate(new Date())
  return { start: today, end: today }
}

const getGranularityForRange = (start: string, end: string): 'day' | 'hour' => {
  const startTime = new Date(`${start}T00:00:00`).getTime()
  const endTime = new Date(`${end}T00:00:00`).getTime()
  return Math.ceil((endTime - startTime) / (1000 * 60 * 60 * 24)) <= 1 ? 'hour' : 'day'
}

const defaultRange = getTodayRangeDates()
const startDate = ref(defaultRange.start)
const endDate = ref(defaultRange.end)
const granularity = ref<'day' | 'hour'>(getGranularityForRange(startDate.value, endDate.value))

const distributionMetric = ref<DistributionMetric>('tokens')
const distributionTabs = [
  { value: 'models', label: 'admin.dashboard.modelDistribution' },
  { value: 'groups', label: 'admin.dashboard.groupDistribution' },
  { value: 'endpoints', label: 'usage.endpointDistribution' },
] as const
const distributionTab = ref<typeof distributionTabs[number]['value']>('models')
const distributionLoading = computed(() => distributionTab.value === 'models' ? modelStatsLoading.value : distributionTab.value === 'groups' ? chartsLoading.value : endpointStatsLoading.value)
const distributionNameLabel = computed(() => t(distributionTab.value === 'models' ? 'dashboard.model' : distributionTab.value === 'groups' ? 'admin.usage.group' : 'usage.endpoint'))
const distributionModels = computed(() => {
  if (distributionTab.value === 'groups') return groupStats.value.map(group => ({ ...group, id: group.group_id, model: group.group_name || t('admin.dashboard.noGroup') }))
  if (distributionTab.value === 'endpoints') return inboundEndpointStats.value.map(endpoint => ({ ...endpoint, model: endpoint.endpoint }))
  return requestedModelStats.value
})
function onDistributionTabKeydown(event: KeyboardEvent, index: number) {
  if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return
  event.preventDefault()
  const next = event.key === 'Home' ? 0 : event.key === 'End' ? 2 : (index + (event.key === 'ArrowRight' ? 1 : 2)) % 3
  distributionTab.value = distributionTabs[next].value
  ;(event.currentTarget as HTMLElement).parentElement?.querySelectorAll('button')[next]?.focus()
}
const activeTab = ref<'usage' | 'errors'>('usage')
const errorViewEnabled = computed(() => appStore.cachedPublicSettings?.allow_user_view_error_requests ?? false)

const filters = ref<UsageQueryParams>({
  start_date: startDate.value,
  end_date: endDate.value,
  request_type: undefined,
  native_compaction_v2: null,
  billing_type: null,
  billing_mode: null,
})

const pagination = reactive({
  page: 1,
  page_size: getPersistedPageSize(),
  total: 0,
})
const sortState = reactive({
  sort_by: 'created_at',
  sort_order: 'desc' as 'asc' | 'desc',
})

const granularityOptions = computed<SelectOption[]>(() => [
  { value: 'day', label: t('admin.dashboard.day') },
  { value: 'hour', label: t('admin.dashboard.hour') },
])
const requestTypeOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('admin.usage.allTypes') },
  { value: 'ws_v2', label: t('usage.ws') },
  { value: 'live', label: t('usage.live') },
  { value: 'stream', label: t('usage.stream') },
  { value: 'sync', label: t('usage.sync') },
])
const compactionOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('usage.allCompactionTypes') },
  { value: true, label: t('usage.compactionOnly') },
])
// 订阅功能关闭后只剩余额计费，「计费类型」筛选（余额/订阅）失去意义，整块隐藏。
const subscriptionFeatureEnabled = computed(() => resolveFeatureFlag(appStore.cachedPublicSettings, FeatureFlags.subscription))
const billingTypeOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('admin.usage.allBillingTypes') },
  { value: 0, label: t('admin.usage.billingTypeBalance') },
  { value: 1, label: t('admin.usage.billingTypeSubscription') },
])
const billingModeOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('admin.usage.allBillingModes') },
  { value: 'token', label: t('admin.usage.billingModeToken') },
  { value: 'per_request', label: t('admin.usage.billingModePerRequest') },
  { value: 'image', label: t('admin.usage.billingModeImage') },
  { value: 'video', label: t('admin.usage.billingModeVideo') },
  { value: 'content_safety', label: t('admin.usage.billingModeContentSafety') },
])

const apiKeys = ref<ApiKey[]>([])
const groups = ref<Group[]>([])
const modelOptionValues = ref<string[]>([])

const apiKeyOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('usage.allApiKeys') },
  ...apiKeys.value.map((key) => ({ value: key.id, label: key.name })),
])
const groupOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('admin.usage.allGroups') },
  ...groups.value.map((group) => ({ value: group.id, label: group.name })),
])
const modelOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('admin.usage.allModels') },
  ...modelOptionValues.value.map((model) => ({ value: model, label: usageModelLabel(model, t) })),
])

const normalizedFilters = computed<UsageQueryParams>(() => {
  const requestType = filters.value.request_type
  const legacyStream = requestType ? requestTypeToLegacyStream(requestType) : filters.value.stream
  return {
    ...filters.value,
    start_date: startDate.value,
    end_date: endDate.value,
    stream: legacyStream === null ? undefined : legacyStream,
  }
})

const buildUsageListParams = (page: number, pageSize: number): UsageQueryParams => ({
  page,
  page_size: pageSize,
  ...normalizedFilters.value,
  sort_by: sortState.sort_by,
  sort_order: sortState.sort_order,
})

const loadLogs = async () => {
  abortController?.abort()
  const controller = new AbortController()
  abortController = controller
  loading.value = true
  try {
    const res = await usageAPI.query(buildUsageListParams(pagination.page, pagination.page_size), {
      signal: controller.signal,
    })
    if (!controller.signal.aborted) {
      usageLogs.value = res.items
      pagination.total = res.total
    }
  } catch (error: any) {
    if (error?.name !== 'AbortError' && error?.code !== 'ERR_CANCELED') {
      appStore.showError(t('usage.failedToLoad'))
    }
  } finally {
    if (abortController === controller) loading.value = false
  }
}

const loadStats = async () => {
  const seq = ++statsReqSeq
  usageStats.value = null
  endpointStatsLoading.value = true
  try {
    const stats = await usageAPI.getStats(normalizedFilters.value)
    if (seq !== statsReqSeq) return
    usageStats.value = stats
    inboundEndpointStats.value = stats.endpoints || []
  } catch (error) {
    if (seq !== statsReqSeq) return
    console.error('Failed to load usage stats:', error)
    inboundEndpointStats.value = []
  } finally {
    if (seq === statsReqSeq) endpointStatsLoading.value = false
  }
}

const loadModelStats = async () => {
  const seq = ++modelStatsReqSeq
  modelStatsLoading.value = true
  try {
    const response = await usageAPI.getDashboardModels({
      ...normalizedFilters.value,
      model_source: 'requested',
    })
    if (seq !== modelStatsReqSeq) return
    requestedModelStats.value = response.models || []
    refreshModelOptions(response.models || [])
  } catch (error) {
    if (seq !== modelStatsReqSeq) return
    console.error('Failed to load model stats:', error)
    requestedModelStats.value = []
  } finally {
    if (seq === modelStatsReqSeq) modelStatsLoading.value = false
  }
}

const loadChartData = async () => {
  const seq = ++chartReqSeq
  chartsLoading.value = true
  try {
    const snapshot = await usageAPI.getDashboardSnapshotV2({
      ...normalizedFilters.value,
      granularity: granularity.value,
      include_trend: true,
      include_model_stats: false,
      include_group_stats: true,
    })
    if (seq !== chartReqSeq) return
    trendData.value = snapshot.trend || []
    groupStats.value = snapshot.groups || []
  } catch (error) {
    if (seq !== chartReqSeq) return
    console.error('Failed to load chart data:', error)
    trendData.value = []
    groupStats.value = []
  } finally {
    if (seq === chartReqSeq) chartsLoading.value = false
  }
}

const refreshModelOptions = (models: ModelStat[]) => {
  const current = filters.value.model
  const set = new Set(modelOptionValues.value)
  models.forEach((item) => {
    if (item.model) set.add(item.model)
  })
  if (current) set.add(current)
  modelOptionValues.value = Array.from(set).sort()
}

const applyFilters = () => {
  pagination.page = 1
  void loadLogs()
  void loadStats()
  void loadModelStats()
  void loadChartData()
  resetErrorRows()
}

const refreshData = () => {
  void loadLogs()
  void loadStats()
  void loadModelStats()
  void loadChartData()
  if (activeTab.value === 'errors') void loadErrors()
}

const resetFilters = () => {
  const range = getTodayRangeDates()
  startDate.value = range.start
  endDate.value = range.end
  filters.value = {
    start_date: range.start,
    end_date: range.end,
    request_type: undefined,
    native_compaction_v2: null,
    billing_type: null,
    billing_mode: null,
  }
  granularity.value = getGranularityForRange(range.start, range.end)
  applyFilters()
  if (activeTab.value === 'errors') {
    errorFilter.value = { model: '', category: '', api_key_id: null, status_code: null }
    applyErrorFilters()
  }
}

const onDateRangeChange = (range: { startDate: string; endDate: string; preset: string | null }) => {
  startDate.value = range.startDate
  endDate.value = range.endDate
  filters.value.start_date = range.startDate
  filters.value.end_date = range.endDate
  granularity.value = getGranularityForRange(range.startDate, range.endDate)
  applyFilters()
}

const handlePageChange = (page: number) => {
  pagination.page = page
  void loadLogs()
}

const handlePageSizeChange = (pageSize: number) => {
  pagination.page_size = pageSize
  pagination.page = 1
  void loadLogs()
}

const handleSort = (key: string, order: 'asc' | 'desc') => {
  sortState.sort_by = key
  sortState.sort_order = order
  pagination.page = 1
  void loadLogs()
}

const handleIpGeoBatchFailed = () => {
  appStore.showError(t('usage.ipGeo.batchFailed'))
}

const getRequestTypeExportText = (log: UsageLog): string => {
  if (isContentSafetyUsage(log)) return t('usage.cyber')
  const requestType = resolveUsageRequestType(log)
  if (requestType === 'cyber') return 'Cyber'
  if (requestType === 'live') return 'Live'
  if (requestType === 'ws_v2') return 'WS'
  if (requestType === 'stream') return 'Stream'
  if (requestType === 'sync') return 'Sync'
  return 'Unknown'
}

const getDisplayBillingMode = (
  row: Pick<UsageLog, 'billing_mode' | 'image_count'> | null | undefined
): string | null | undefined => resolveDisplayBillingMode(row)

const escapeCSVValue = (value: unknown): string => {
  if (value == null) return ''
  const str = String(value)
  const escaped = str.replace(/"/g, '""')
  if (str === '-') return str
  if (/^[=+\-@\t\r]/.test(str)) return `"\'${escaped}"`
  if (/[,"\n\r]/.test(str)) return `"${escaped}"`
  return str
}

const EXPORT_PAGE_SIZE = 1000
const EXPORT_RATE_LIMIT_MAX_RETRIES = 3
const EXPORT_RATE_LIMIT_MAX_WAIT_SECONDS = 60

// 导出逐页请求计入按用户的重查询限流；429 时按 Retry-After 等待后重试同一页。
const queryExportPage = async (params: UsageQueryParams) => {
  for (let attempt = 0; ; attempt++) {
    try {
      return await usageAPI.query(params)
    } catch (error: any) {
      if (error?.status !== 429 || attempt >= EXPORT_RATE_LIMIT_MAX_RETRIES) throw error
      const waitSeconds = Math.min(
        Math.max(error.retry_after_seconds ?? EXPORT_RATE_LIMIT_MAX_WAIT_SECONDS, 1),
        EXPORT_RATE_LIMIT_MAX_WAIT_SECONDS
      )
      appStore.showInfo(t('usage.exportRateLimited', { seconds: waitSeconds }))
      await new Promise((resolve) => setTimeout(resolve, waitSeconds * 1000))
    }
  }
}

const exportToCSV = async () => {
  if (pagination.total === 0) {
    appStore.showWarning(t('usage.noDataToExport'))
    return
  }
  exporting.value = true
  appStore.showInfo(t('usage.preparingExport'))
  try {
    const allLogs: UsageLog[] = []
    const exportParams = buildUsageListParams(1, EXPORT_PAGE_SIZE)
    const totalPages = Math.ceil(pagination.total / EXPORT_PAGE_SIZE)
    for (let page = 1; page <= totalPages; page++) {
      const response = await queryExportPage({ ...exportParams, page })
      allLogs.push(...response.items)
    }
    if (allLogs.length === 0) {
      appStore.showWarning(t('usage.noDataToExport'))
      return
    }
    const headers = [
      'Time',
      'API Key Name',
      'Model',
      'Reasoning Effort',
      'Inbound Endpoint',
      'IP Address',
      'Type',
      'Billing Mode',
      'Input Tokens',
      'Output Tokens',
      'Cache Read Tokens',
      'Cache Creation Tokens',
      'Rate Multiplier',
      'Billed Cost',
      'Original Cost',
      'First Token (ms)',
      'Duration (ms)',
    ]
    const rows = allLogs.map((log) => [
      log.created_at,
      log.api_key?.name || '',
      usageModelLabel(log.model, t),
      formatReasoningEffort(log.reasoning_effort),
      log.inbound_endpoint || '',
      log.ip_address || '',
      getRequestTypeExportText(log),
      getBillingModeLabel(getDisplayBillingMode(log), t),
      log.input_tokens,
      log.output_tokens,
      log.cache_read_tokens,
      log.cache_creation_tokens,
      log.rate_multiplier,
      log.actual_cost.toFixed(8),
      log.total_cost.toFixed(8),
      log.first_token_ms ?? '',
      log.duration_ms ?? '',
    ].map(escapeCSVValue))
    const csvContent = [
      headers.map(escapeCSVValue).join(','),
      ...rows.map((row) => row.join(',')),
    ].join('\n')
    const blob = new Blob(['\uFEFF' + csvContent], { type: 'text/csv;charset=utf-8;' })
    const url = window.URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = `usage_${exportParams.start_date}_to_${exportParams.end_date}.csv`
    link.click()
    window.URL.revokeObjectURL(url)
    appStore.showSuccess(t('usage.exportSuccess'))
  } catch (error) {
    console.error('CSV Export failed:', error)
    appStore.showError(t('usage.exportFailed'))
  } finally {
    exporting.value = false
  }
}

const ALWAYS_VISIBLE = ['created_at']
const DEFAULT_HIDDEN_COLUMNS = ['user_agent']
const HIDDEN_COLUMNS_KEY = 'user-usage-hidden-columns'

const allColumns = computed<Column[]>(() => [
  { key: 'api_key', label: t('usage.apiKeyFilter'), sortable: false },
  { key: 'model', label: t('usage.model'), sortable: true },
  { key: 'reasoning_effort', label: t('usage.reasoningEffort'), sortable: false },
  { key: 'endpoint', label: t('usage.endpoint'), sortable: false },
  { key: 'ip_address', label: 'IP', sortable: false },
  { key: 'group', label: t('admin.usage.group'), sortable: false },
  { key: 'stream', label: t('usage.type'), sortable: false },
  { key: 'billing_mode', label: t('admin.usage.billingMode'), sortable: false },
  { key: 'tokens', label: t('usage.tokens'), sortable: false },
  { key: 'cost', label: t('usage.cost'), sortable: false },
  { key: 'latency', label: t('usage.latency'), sortable: false },
  { key: 'created_at', label: t('usage.time'), sortable: true },
  { key: 'user_agent', label: t('usage.userAgent'), sortable: false },
])

const hiddenColumns = reactive<Set<string>>(new Set())
const toggleableColumns = computed(() => allColumns.value.filter((col) => !ALWAYS_VISIBLE.includes(col.key)))
const visibleColumns = computed(() =>
  allColumns.value.filter((col) => ALWAYS_VISIBLE.includes(col.key) || !hiddenColumns.has(col.key))
)
const isColumnVisible = (key: string) => !hiddenColumns.has(key)
const toggleColumn = (key: string) => {
  if (hiddenColumns.has(key)) hiddenColumns.delete(key)
  else hiddenColumns.add(key)
  localStorage.setItem(HIDDEN_COLUMNS_KEY, JSON.stringify([...hiddenColumns]))
}
const loadSavedColumns = () => {
  try {
    const saved = localStorage.getItem(HIDDEN_COLUMNS_KEY)
    const values = saved ? JSON.parse(saved) as string[] : DEFAULT_HIDDEN_COLUMNS
    values.forEach((key) => hiddenColumns.add(key))
  } catch {
    DEFAULT_HIDDEN_COLUMNS.forEach((key) => hiddenColumns.add(key))
  }
}

// 错误请求 tab 独立列设置(机制同用量列设置,存储互不影响)
const ERR_ALWAYS_VISIBLE = ['status', 'created_at']
const ERR_DEFAULT_HIDDEN_COLUMNS = ['user_agent']
const ERR_HIDDEN_COLUMNS_KEY = 'user-usage-error-hidden-columns'

// key 须与 UserErrorRequestsTable 的 allColumns 一致
const errAllColumns = computed<Column[]>(() => [
  { key: 'key_name', label: t('usage.errors.keyName') },
  { key: 'model', label: t('usage.errors.model') },
  { key: 'endpoint', label: t('usage.errors.endpoint') },
  { key: 'client_ip', label: 'IP' },
  { key: 'group', label: t('admin.usage.group') },
  { key: 'type', label: t('usage.type') },
  { key: 'platform', label: t('usage.errors.platform') },
  { key: 'category', label: t('usage.errors.category') },
  { key: 'status', label: t('usage.errors.status') },
  { key: 'message', label: t('usage.errors.message') },
  { key: 'created_at', label: t('usage.errors.time') },
  { key: 'user_agent', label: t('usage.userAgent') },
])

const errHiddenColumns = reactive<Set<string>>(new Set())
const errToggleableColumns = computed(() =>
  errAllColumns.value.filter((col) => !ERR_ALWAYS_VISIBLE.includes(col.key))
)
const errVisibleColumnKeys = computed(() =>
  errAllColumns.value
    .filter((col) => ERR_ALWAYS_VISIBLE.includes(col.key) || !errHiddenColumns.has(col.key))
    .map((col) => col.key)
)
const isErrColumnVisible = (key: string) => !errHiddenColumns.has(key)
const toggleErrColumn = (key: string) => {
  if (errHiddenColumns.has(key)) errHiddenColumns.delete(key)
  else errHiddenColumns.add(key)
  localStorage.setItem(ERR_HIDDEN_COLUMNS_KEY, JSON.stringify([...errHiddenColumns]))
}
const loadSavedErrColumns = () => {
  try {
    const saved = localStorage.getItem(ERR_HIDDEN_COLUMNS_KEY)
    const values = saved ? (JSON.parse(saved) as string[]) : ERR_DEFAULT_HIDDEN_COLUMNS
    values.forEach((key) => errHiddenColumns.add(key))
  } catch {
    ERR_DEFAULT_HIDDEN_COLUMNS.forEach((key) => errHiddenColumns.add(key))
  }
}

// 列设置下拉按当前 tab 分发
const currentToggleableColumns = computed(() =>
  activeTab.value === 'errors' ? errToggleableColumns.value : toggleableColumns.value
)
const isCurrentColumnVisible = (key: string) =>
  activeTab.value === 'errors' ? isErrColumnVisible(key) : isColumnVisible(key)
const toggleCurrentColumn = (key: string) => {
  if (activeTab.value === 'errors') toggleErrColumn(key)
  else toggleColumn(key)
}

const showColumnDropdown = ref(false)
const columnDropdownRef = ref<HTMLElement | null>(null)
const handleColumnClickOutside = (event: MouseEvent) => {
  if (columnDropdownRef.value && !columnDropdownRef.value.contains(event.target as HTMLElement)) {
    showColumnDropdown.value = false
  }
}

const loadApiKeys = async () => {
  const firstPage = await keysAPI.list(1, 100)
  const keys = [...firstPage.items]
  for (let page = 2; page <= firstPage.pages && keys.length > 0; page++) {
    const response = await keysAPI.list(page, 100)
    if (response.items.length === 0) break
    keys.push(...response.items)
  }
  return keys
}

const loadFilterOptions = async () => {
  try {
    const [keys, availableGroups] = await Promise.all([
      loadApiKeys(),
      userGroupsAPI.getAvailable(),
    ])
    apiKeys.value = keys
    groups.value = availableGroups
  } catch (error) {
    console.error('Failed to load usage filter options:', error)
  } finally {
    filterOptionsLoading.value = false
  }
}

const resetErrorRows = () => {
  errorPage.value = 1
  if (activeTab.value === 'errors') {
    void loadErrors()
  } else {
    ++errorReqSeq
    errorLoading.value = false
    errorRows.value = []
    errorTotal.value = 0
  }
}

const loadErrors = async () => {
  const seq = ++errorReqSeq
  errorLoading.value = true
  try {
    const resp = await usageAPI.listMyErrorRequests({
      page: errorPage.value,
      page_size: errorPageSize.value,
      start_date: startDate.value,
      end_date: endDate.value,
      model: (errorFilter.value.model ?? '').trim() || undefined,
      category: errorFilter.value.category || undefined,
      api_key_id: errorFilter.value.api_key_id ?? undefined,
      status_code: errorFilter.value.status_code ?? undefined,
      sort_by: errorSortBy.value,
      sort_order: errorSortOrder.value,
    })
    if (seq !== errorReqSeq) return
    errorRows.value = resp.items
    errorTotal.value = resp.total
  } catch (error) {
    if (seq !== errorReqSeq) return
    errorRows.value = []
    errorTotal.value = 0
    console.error('[UsageView] loadErrors failed:', error)
    appStore.showError(t('usage.errors.failedToLoad'))
  } finally {
    if (seq === errorReqSeq) errorLoading.value = false
  }
}

const onErrorSort = (sortBy: string, sortOrder: 'asc' | 'desc') => {
  errorSortBy.value = sortBy
  errorSortOrder.value = sortOrder
  errorPage.value = 1
  void loadErrors()
}

const onErrorPage = (page: number) => {
  errorPage.value = page
  void loadErrors()
}

const onErrorPageSize = (pageSize: number) => {
  errorPageSize.value = pageSize
  errorPage.value = 1
  void loadErrors()
}

const switchToErrors = () => {
  activeTab.value = 'errors'
  if (errorRows.value.length === 0) void loadErrors()
}

onMounted(() => {
  loadSavedColumns()
  loadSavedErrColumns()
  document.addEventListener('click', handleColumnClickOutside)
  void loadFilterOptions()
  refreshData()
})

onUnmounted(() => {
  ++errorReqSeq
  abortController?.abort()
  document.removeEventListener('click', handleColumnClickOutside)
})

</script>

<style scoped src="../../components/user/dashboard/studio/studioFilters.css"></style>
<style scoped>
.usage-studio { --usage-surface: #fff; display: flex; flex-direction: column; gap: 12px; min-width: 0; color: var(--studio-ink); }
.usage-studio :deep(.card), .usage-records { border: 0; border-radius: 18px; background: var(--usage-surface, var(--tf-console-surface)); box-shadow: 0 6px 28px #26385d05; }
:global(.dark .usage-studio) { --usage-surface: var(--studio-menu-surface); }
.usage-summary { gap: 12px; }
.usage-summary-loading { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); }
.usage-summary-loading > .card { display: flex; align-items: center; gap: 10px; min-height: 100px; padding: 12px 16px; }
.summary-icon { flex-shrink: 0; }
.summary-placeholder { display: flex; flex: 1; min-width: 0; flex-direction: column; gap: 7px; }
.summary-placeholder p { color: var(--studio-muted); font-size: 11px; line-height: 16px; }
.usage-filter-loading > div { display: flex; flex-direction: column; gap: 4px; }
.usage-summary-loading :deep(.animate-pulse), .usage-filter-loading :deep(.animate-pulse),
.usage-list-loading :deep(.animate-pulse > .bg-gray-200), .usage-list-loading :deep(.animate-pulse.bg-gray-200) { background: linear-gradient(90deg, transparent 30%, color-mix(in srgb, var(--studio-muted) 8%, transparent) 50%, transparent 70%) 200% 0 / 200% 100% no-repeat var(--studio-haze); animation: usage-skeleton-shimmer 3.6s ease-in-out infinite; }
.usage-list-loading :deep(.animate-pulse:has(> .bg-gray-200)) { animation: none; }
.usage-list-loading :deep(tbody td) { height: 72px; }
.usage-summary :deep(> .card) { min-width: 0; padding: 12px 16px; gap: 10px; }
.usage-summary :deep(.text-xl) { font-size: 22px; font-weight: 600; letter-spacing: -.6px; color: var(--studio-ink); font-variant-numeric: tabular-nums; }
.usage-summary :deep(.text-gray-500), .usage-summary :deep(.text-gray-400) { color: var(--studio-muted); }
.usage-summary :deep(.text-xs) { font-size: 11px; line-height: 16px; }
.usage-summary :deep(.card > div:first-child) { flex-shrink: 0; background: var(--studio-haze); border-radius: 10px; }
.usage-stats-status { padding: 12px 16px; font-size: 13px; color: var(--studio-muted); }
.usage-charts { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 16px; }
.usage-chart-card { min-width: 0; height: 320px; padding: 14px 16px; border-radius: 18px; background: var(--usage-surface); box-shadow: 0 6px 28px #26385d05; }
.distribution-tabs { display: flex; align-items: center; gap: 18px; height: 28px; border-bottom: 1px solid var(--tf-console-line); }
.distribution-tabs button { height: 29px; padding: 0 0 8px; border-bottom: 2px solid transparent; font-size: 12px; color: var(--studio-muted); white-space: nowrap; }
.distribution-tabs button[aria-selected="true"] { color: var(--tf-console-active-ink); border-color: currentColor; }
.distribution-metrics { display: flex; justify-content: center; align-items: center; gap: 2px; margin: 8px auto 0; width: max-content; padding: 2px; border-radius: 8px; background: var(--studio-haze); }
.distribution-metrics button { padding: 4px 10px; border-radius: 6px; font-size: 11px; color: var(--studio-muted); }
.distribution-metrics button[aria-pressed="true"] { color: var(--tf-console-active-ink); background: var(--usage-surface); box-shadow: 0 1px 5px #17234b0a; }
.distribution-panel { min-width: 0; }
.usage-distribution-skeleton :deep(.model-placeholder) { grid-template-columns: minmax(0, 1.15fr) minmax(140px, 1fr); gap: 8px; min-height: 224px; }
.usage-distribution-skeleton :deep(.orbit-placeholder) { height: 224px; }
.usage-distribution-skeleton :deep(.legend-placeholder) { padding-top: 24px; }
.usage-distribution-skeleton :deep(.legend-row) { height: 28px; gap: 6px; }
.usage-distribution-skeleton :deep(.legend-totals) { gap: 6px; margin-top: 6px; padding-top: 8px; }
.distribution-panel :deep(.model-distribution) { min-height: 224px; grid-template-columns: minmax(0, 1.15fr) minmax(140px, 1fr); gap: 8px; }
.distribution-panel :deep(.model-stage) { height: 224px; }
.distribution-panel :deep(.three-host) { inset: 18px 0 0; }
.distribution-panel :deep(.stage-toolbar), .distribution-panel :deep(.legend-heading) { height: 24px; font-size: 10px; }
.distribution-panel :deep(.reset-view), .distribution-panel :deep(.scene-hint) { font-size: 10px; }
.distribution-panel :deep(.model-legend) { height: 144px; }
.distribution-panel :deep(.model-row) { padding: 7px 6px; gap: 6px; }
.distribution-panel :deep(.model-name), .distribution-panel :deep(.model-amount), .distribution-panel :deep(.model-amount small) { font-size: 11px; }
.distribution-panel :deep(.model-facts) { height: 48px; min-height: 48px; margin-top: 6px; padding: 8px 6px 0; }
.distribution-panel :deep(.model-facts span) { font-size: 10px; }
.distribution-panel :deep(.scene-caption) { left: 10px; bottom: 30px; }
.distribution-panel :deep(.scene-caption strong) { font-size: 18px; }
.distribution-panel :deep(.scene-caption span), .distribution-panel :deep(.scene-caption small) { font-size: 10px; }
.usage-records { --tf-console-surface: var(--usage-surface); --tf-console-table-head: color-mix(in srgb, var(--usage-surface) 86%, #8297f5); --tf-console-table-hover: color-mix(in srgb, var(--usage-surface) 86%, #8297f5); min-width: 0; border: 1px solid var(--tf-console-line); box-shadow: 0 8px 28px color-mix(in srgb, var(--studio-ink) 8%, transparent); }
.usage-data-table { overflow: hidden; }
.usage-records :deep(.card) { border-radius: 0; background: var(--usage-surface); box-shadow: none; }
.usage-records :deep(.table-wrapper), .usage-records :deep(.data-table-card) { font-size: 12px; border-color: var(--tf-console-line); }
.usage-records :deep(th) { text-transform: none; letter-spacing: 0; font-size: 11px; font-weight: 500; color: var(--studio-ink); }
.usage-records :deep(td .text-sm) { font-size: 12px; }
.usage-records :deep(tbody tr:nth-child(even)) { --tf-console-table-row: color-mix(in srgb, var(--usage-surface) 96%, var(--studio-ink)); background-color: var(--tf-console-table-row); }
.usage-records :deep(tbody tr:hover) { --tf-console-table-row: var(--tf-console-table-hover); background-color: var(--tf-console-table-row); }
.usage-records :deep(tbody tr:hover > td) { background: var(--tf-console-table-hover); }
.usage-records :deep(.data-table-card) { border-radius: 12px; margin: 8px 12px; padding: 12px; box-shadow: 0 2px 8px color-mix(in srgb, var(--studio-ink) 5%, transparent); }
.usage-toolbar { padding: 12px 16px; }
.usage-filter-row { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 10px 16px; }
.usage-filter-fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(90px, 1fr)); flex: 1 1 600px; gap: 10px; min-width: 0; }
.usage-filter-fields > div { min-width: 0; }
.usage-toolbar :deep(.input-label) { margin-bottom: 4px; font-size: 11px; font-weight: 400; color: var(--studio-muted); }
.usage-toolbar :deep(.select-trigger) { min-height: 34px; padding: 6px 9px; border-color: transparent; border-radius: 8px; background: var(--studio-haze); box-shadow: none; font-size: 12px; color: var(--studio-ink); }
.usage-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin-left: auto; }
.usage-actions .btn { min-height: 32px; padding: 6px 10px; border-radius: 8px; font-size: 12px; font-weight: 500; }
.usage-actions .btn-secondary { border-color: transparent; background: var(--studio-haze); box-shadow: none; color: var(--studio-muted); }
.usage-tabs { display: flex; gap: 20px; padding: 0 16px; border-bottom: 1px solid var(--tf-console-line); }
.usage-tabs .tab { padding: 8px 0; font-size: 12px; color: var(--studio-muted); }
.usage-tabs .tab-active { color: var(--tf-console-active-ink); }
.usage-data-table :deep(.table-wrapper) { border: 0; border-top: 1px solid var(--tf-console-line); border-radius: 0; box-shadow: none; }
.usage-data-table :deep(th), .usage-data-table :deep(td) { padding-top: 10px; padding-bottom: 10px; }
.usage-pagination { border-color: var(--tf-console-line); background: transparent; font-size: 12px; }
.usage-studio button:focus-visible, .usage-charts:focus-visible { outline: 2px solid var(--tf-console-active-ink); outline-offset: 2px; }
@keyframes usage-skeleton-shimmer { from { background-position: 200% 0; } to { background-position: -200% 0; } }
@media (prefers-reduced-motion: reduce) {
  .usage-summary-loading :deep(.animate-pulse), .usage-filter-loading :deep(.animate-pulse),
  .usage-list-loading :deep(.animate-pulse > .bg-gray-200), .usage-list-loading :deep(.animate-pulse.bg-gray-200) { animation: none; }
}
@media (max-width: 1023px) { .usage-summary-loading { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
@media (max-width: 640px) {
  .usage-summary { gap: 8px; }
  .usage-summary :deep(> .card) { padding: 12px; align-items: flex-start; }
  .usage-summary :deep(.card > div:first-child) { display: none; }
  .usage-summary :deep(.text-xl) { font-size: 20px; }
  .usage-charts { grid-template-columns: minmax(0, 1fr); gap: 12px; }
  .usage-chart-card { padding: 12px; }
  .distribution-tabs { gap: 14px; }
  .distribution-tabs button { font-size: 11px; }
  .usage-toolbar { padding: 12px; }
  .usage-filter-fields { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
</style>

<style>
body:has(.usage-studio) .select-dropdown-portal, .usage-column-menu {
  --usage-menu-surface: #fff; --usage-menu-ink: #20273e; --usage-menu-muted: #69748d; --usage-menu-line: #bdc8df;
  background: var(--usage-menu-surface); color: var(--usage-menu-ink); border: 1px solid var(--usage-menu-line); border-radius: 16px;
  padding: 6px; box-shadow: 0 16px 40px -8px #17234b33, 0 4px 12px #17234b14;
}
html.dark body:has(.usage-studio) .select-dropdown-portal, .dark .usage-column-menu {
  --usage-menu-surface: #1b1e32; --usage-menu-ink: #e9edfa; --usage-menu-muted: #a0abc4; --usage-menu-line: #505773;
  color-scheme: dark; box-shadow: 0 20px 48px -8px #0009, 0 4px 14px #0006;
}
body:has(.usage-studio) .select-dropdown-portal .select-options { padding: 0; }
body:has(.usage-studio) .select-dropdown-portal .select-options, .usage-column-menu { scrollbar-width: thin; scrollbar-color: #a7b3d1 transparent; scrollbar-gutter: stable; }
@supports selector(::-webkit-scrollbar) {
  body:has(.usage-studio) .select-dropdown-portal .select-options, .usage-column-menu { scrollbar-width: auto; scrollbar-color: auto; }
  body:has(.usage-studio) .select-dropdown-portal .select-options::-webkit-scrollbar, .usage-column-menu::-webkit-scrollbar { width: 5px; height: 5px; }
  body:has(.usage-studio) .select-dropdown-portal .select-options::-webkit-scrollbar-track, .usage-column-menu::-webkit-scrollbar-track { background: transparent; }
  body:has(.usage-studio) .select-dropdown-portal .select-options::-webkit-scrollbar-thumb, .usage-column-menu::-webkit-scrollbar-thumb { background: #a7b3d188; border-radius: 8px; }
  body:has(.usage-studio) .select-dropdown-portal .select-options::-webkit-scrollbar-thumb:hover, .usage-column-menu::-webkit-scrollbar-thumb:hover { background: #899bc6; }
  body:has(.usage-studio) .select-dropdown-portal .select-options::-webkit-scrollbar-button, .usage-column-menu::-webkit-scrollbar-button { display: none; width: 0; height: 0; }
  body:has(.usage-studio) .select-dropdown-portal .select-options::-webkit-scrollbar-corner, .usage-column-menu::-webkit-scrollbar-corner { background: transparent; }
}
body:has(.usage-studio) .select-dropdown-portal .select-option, .usage-column-menu > button { padding: 9px 12px; border-radius: 10px; font-size: 12px; font-weight: 400; color: var(--usage-menu-muted); }
body:has(.usage-studio) .select-dropdown-portal .select-option:hover,
body:has(.usage-studio) .select-dropdown-portal .select-option-focused,
body:has(.usage-studio) .select-dropdown-portal .select-option-selected,
.usage-column-menu > button:hover { color: var(--tf-console-active-ink); background: var(--tf-console-hover); }
body:has(.usage-studio) .select-dropdown-portal .select-search { border-color: color-mix(in srgb, var(--usage-menu-line) 35%, transparent); padding: 7px 9px; margin-bottom: 4px; }
body:has(.usage-studio) .select-dropdown-portal .select-search-input { color: var(--usage-menu-ink); font-size: 12px; }
body:has(.usage-studio) .select-dropdown-portal .select-empty { padding: 20px 12px; color: var(--usage-menu-muted); font-size: 12px; }
</style>
