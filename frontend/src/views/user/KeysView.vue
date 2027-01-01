<template>
  <StudioLayout class="keys-studio">
    <template #filters>
      <div ref="headerControls" class="studio-filters keys-header-controls" data-test="keys-header-controls">
        <SearchInput
          v-model="filterSearch"
          :placeholder="t('keys.searchPlaceholder')"
          :aria-label="t('keys.searchPlaceholder')"
          class="keys-header-search"
          @search="onFilterChange"
        />
        <Select
          :model-value="filterGroupId"
          class="keys-header-select"
          :options="groupFilterOptions"
          :aria-label="t('keys.allGroups')"
          @update:model-value="onGroupFilterChange"
        ><template #option="{ option, selected }"><span class="studio-granularity-option">{{ option.label }}</span><Icon v-if="selected" name="check" size="sm" /></template></Select>
        <Select
          :model-value="filterStatus"
          class="keys-header-select"
          :options="statusFilterOptions"
          :aria-label="t('keys.allStatus')"
          @update:model-value="onStatusFilterChange"
        ><template #option="{ option, selected }"><span class="studio-granularity-option">{{ option.label }}</span><Icon v-if="selected" name="check" size="sm" /></template></Select>
        <button
          @click="loadApiKeys"
          :disabled="loading"
          class="refresh-button"
          :title="t('common.refresh')"
        >
          <Icon name="refresh" size="sm" :class="loading ? 'animate-spin' : ''" />
        </button>
        <div class="relative" ref="columnDropdownRef">
          <button
            @click="showColumnDropdown = !showColumnDropdown"
            class="studio-action"
            :title="t('keys.columnSettings')"
          >
            <svg class="h-4 w-4 md:mr-1.5" fill="none" stroke="currentColor" viewBox="0 0 24 24" stroke-width="1.5">
              <path stroke-linecap="round" stroke-linejoin="round" d="M9 4.5v15m6-15v15m-10.875 0h15.75c.621 0 1.125-.504 1.125-1.125V5.625c0-.621-.504-1.125-1.125-1.125H4.125C3.504 4.5 3 5.004 3 5.625v12.75c0 .621.504 1.125 1.125 1.125z" />
            </svg>
            <span class="hidden md:inline">{{ t('keys.columnSettings') }}</span>
          </button>
          <div
            v-if="showColumnDropdown"
            class="studio-column-menu absolute right-0 top-full z-50 mt-2 max-h-80 w-48 overflow-y-auto"
          >
            <button
              v-for="col in toggleableColumns"
              :key="col.key"
              @click="toggleColumn(col.key)"
              class="studio-column-option"
            >
              <span>{{ col.label }}</span>
              <Icon
                v-if="isColumnVisible(col.key)"
                name="check"
                size="sm"
                class="text-primary-500"
                :stroke-width="2"
              />
            </button>
          </div>
        </div>
      </div>
    </template>
    <div class="keys-page" :style="{ '--keys-nav-height': navigationHeight + 'px' }">
      <section
        v-if="recommendationsLoading"
        class="keys-recommendations"
        data-test="recommendations-skeleton"
        role="status"
        :aria-label="t('common.loading')"
      >
        <Skeleton :width="96" :height="24" />
        <div class="recommended-group-mini-list" aria-hidden="true">
          <div v-for="n in 3" :key="n" class="recommended-group-mini-card pointer-events-none">
            <Skeleton width="78%" :height="20" />
            <Skeleton :width="38" :height="14" />
            <Skeleton :height="16" />
            <Skeleton class="justify-self-end" :width="48" :height="14" />
          </div>
        </div>
      </section>
      <section v-else-if="recommendedGroupOptions.length" class="keys-recommendations">
        <h2 class="recommended-groups-heading">{{ t('keys.recommendedGroups') }}</h2>
        <div class="recommended-group-mini-list">
          <button
            v-for="option in recommendedGroupOptions"
            :key="`filter-recommended-${option.value}`"
            type="button"
            class="recommended-group-mini-card"
            :title="option.recommendationReason || option.description || option.label"
            @click="createKeyFromRecommendation(option.value)"
          >
            <span class="recommended-group-name font-medium text-primary-700 dark:text-primary-300" :title="option.label">
              <PlatformIcon :platform="option.platform" size="sm" />
              <span class="truncate">{{ option.label }}</span>
            </span>
            <span class="shrink-0 whitespace-nowrap text-xs text-gray-500 dark:text-gray-400">{{ formatGroupRate(option) }}x</span>
            <span class="line-clamp-1 text-left text-xs text-gray-500 dark:text-gray-400">
              {{ option.recommendationReason || option.description || t('keys.recommendationReasonEmpty') }}
            </span>
            <span class="justify-self-end whitespace-nowrap text-xs font-semibold text-amber-600 dark:text-amber-400">
              {{ formatRecommendationRating(option.recommendationRating) }}
            </span>
          </button>
        </div>
      </section>

      <div v-if="showEndpoints" ref="endpointAnchor" class="keys-endpoint-anchor" aria-hidden="true" />
      <div class="keys-endpoint-row" :class="{ 'is-stuck': endpointsStuck }" data-test="keys-filter-row">
        <div v-if="showEndpoints" class="keys-endpoint-pin">
          <div
            v-if="endpointsLoading"
            class="keys-endpoint-skeleton"
            data-test="endpoints-skeleton"
            role="status"
            :aria-label="t('common.loading')"
          >
            <Skeleton :width="64" :height="16" />
            <Skeleton class="min-w-0 flex-1" :height="14" />
            <Skeleton :width="40" :height="18" />
          </div>
          <EndpointPopover
            v-else
            class="keys-endpoints min-w-0"
            :api-base-url="publicSettings?.api_base_url || ''"
            :custom-endpoints="publicSettings?.custom_endpoints || []"
          />
        </div>
        <div class="keys-summary-actions" :class="{ 'is-bulk': bulkMode }">
          <span class="keys-total" data-test="keys-total" role="status">{{ t('keys.totalKeys', { count: pagination.total }) }}</span>
          <div class="keys-action-group">
            <button @click="openCreateModal" class="btn btn-primary btn-sm whitespace-nowrap" data-tour="keys-create-btn">
              <Icon name="plus" size="sm" />
              {{ t('keys.createKey') }}
            </button>
            <span class="keys-action-divider" aria-hidden="true" />
            <button
              type="button"
              class="btn btn-secondary btn-sm keys-bulk-toggle"
              :aria-pressed="bulkMode"
              @click="toggleBulkMode"
            >{{ t('keys.bulkActions') }}</button>
            <label v-if="bulkMode" class="keys-select-all">
              <input
                type="checkbox"
                class="key-checkbox"
                :checked="allSelected"
                :indeterminate="selectedIds.length > 0 && !allSelected"
                :disabled="!apiKeys.length"
                @change="selectedIds = allSelected ? [] : apiKeys.map(key => key.id)"
              />
              {{ t('common.selectAll') }}
            </label>
          </div>
        </div>
      </div>

      <div class="keys-list">
        <KeyCardGrid
          :columns="columns"
          :data="apiKeys"
          :loading="loading"
          :bulk-mode="bulkMode"
          :selected-keys="selectedIds"
          @update:selected-keys="handleSelectionChange"
        >
          <template #selection-actions>
            <div class="studio-filters keys-bulk-actions">
              <span>{{ t('keys.bulkEdit.selectedCount', { count: selectedIds.length }) }}</span>
              <button class="studio-action" :disabled="loading" data-test="bulk-edit-keys" @click="showBulkEditModal = true">
                {{ t('keys.bulkEdit.title') }}
              </button>
              <button class="studio-action" @click="selectedIds = []">
                {{ t('keys.bulkEdit.clearSelection') }}
              </button>
            </div>
          </template>
          <template #cell-id="{ row }">
            <span class="font-mono text-xs text-gray-500 dark:text-gray-400">#{{ row.id }}</span>
          </template>

          <template #cell-key="{ row }">
            <button
              type="button"
              class="key-copy"
              :class="{ 'key-copied': copiedKeyId === row.id }"
              :title="copiedKeyId === row.id ? t('keys.copied') : t('keys.copyToClipboard')"
              :aria-label="copiedKeyId === row.id ? t('keys.copied') : t('keys.copyToClipboard')"
              @click="copyToClipboard(row.key, row.id)"
            >
              <code class="code">{{ maskApiKey(row.key) }}</code>
              <Icon :name="copiedKeyId === row.id ? 'check' : 'clipboard'" size="sm" />
            </button>
          </template>

          <template #cell-name="{ row }">
            <div class="key-card-name">
              <PlatformIcon
                v-if="row.group"
                :platform="row.group.platform || 'composite'"
                size="md"
                class="key-card-model-icon"
              />
              <MiddleEllipsis :text="row.name" class="key-card-title font-medium text-gray-900 dark:text-white" />
              <Icon
                v-if="row.ip_whitelist?.length > 0 || row.ip_blacklist?.length > 0"
                name="shield"
                size="sm"
                class="text-blue-500"
                :title="t('keys.ipRestrictionEnabled')"
              />
            </div>
          </template>

          <template #card-tags="{ row }">
            <div v-if="row.aggregate" class="key-group-tags">
              <span class="key-group-protocol-tag">{{ t('keys.aggregateKeyMode') }} · {{ t('keys.aggregateTesting') }}</span>
              <span class="key-group-custom-tag">{{ t('keys.selectedGroups', { count: row.aggregate.group_ids.length }) }}</span>
            </div>
            <div v-else-if="row.group" class="key-group-tags">
              <span
                v-if="capFor(row.group.id) != null"
                class="keys-group-cap-tag"
                :title="t('keys.capRateHint')"
              >
                {{ t('keys.capRateTag', { rate: formatCapRate(capFor(row.group.id)!) }) }}
              </span>
              <span
                v-for="(tag, index) in groupTags[String(row.group.id)] ?? []"
                :key="index"
                class="key-group-custom-tag"
                :title="tag.description || undefined"
              >{{ tag.name }}</span>
              <span
                v-if="row.group.required_protocol"
                class="key-group-protocol-tag"
                :title="t('keys.requiredProtocolTagHint', { protocol: protocolNames[row.group.required_protocol] })"
              >{{ t('keys.requiredProtocolTag', { protocol: protocolNames[row.group.required_protocol] }) }}</span>
              <span
                v-for="client in blockedClientsFor(row.group)"
                :key="client"
                class="key-group-client-tag"
                :title="t('keys.blockedClientTagHint', { client })"
              >{{ t('keys.blockedClientTag', { client }) }}</span>
            </div>
          </template>

          <template #cell-group="{ row }">
            <div class="key-group">
              <button
                @click="openGroupSelector(row)"
                class="key-group-trigger"
                :title="row.group ? `${row.group.name} · ${t('keys.clickToChangeGroup')}` : t('keys.clickToChangeGroup')"
              >
                <span v-if="row.aggregate" class="truncate">
                  {{ t('keys.aggregateDefaultGroup') }} · {{ row.group?.name || t('keys.noGroup') }}
                </span>
                <GroupBadge
                  v-else-if="row.group"
                  class="key-group-badge"
                  :name="row.group.name"
                  :platform="row.group.platform || 'composite'"
                  :subscription-type="row.group.subscription_type"
                  :rate-multiplier="row.group.rate_multiplier"
                  :user-rate-multiplier="userGroupRates[row.group.id]"
                  :peak-rate-enabled="row.group.peak_rate_enabled"
                  :peak-start="row.group.peak_start"
                  :peak-end="row.group.peak_end"
                  :peak-rate-multiplier="row.group.peak_rate_multiplier"
                />
                <span v-else class="key-group-empty">{{ t('keys.noGroup') }}</span>
                <Icon name="chevronDown" size="xs" class="shrink-0 text-gray-400" />
              </button>
              <GroupUsageTierProgress v-if="row.group && !row.aggregate" :entries="usageTierProgress[row.group.id] ?? []" />
            </div>
          </template>

          <template #after-field-group="{ row }">
            <div v-if="inflationByGroup.has(row.group_id)" class="key-card-field" data-field="inflation">
              <dt>{{ t('inflationMonitor.degree') }}</dt>
              <dd>
                <KeyInflationStatusButton
                  :summary="inflationByGroup.get(row.group_id)!"
                  @open="inflationKeyId = row.id; channelStatusKeyId = null"
                />
              </dd>
            </div>
          </template>

          <template #cell-current_concurrency="{ row }">
            <span
              class="key-concurrency shrink-0"
              :title="t('keys.currentConcurrency')"
              :aria-label="t('keys.currentConcurrency') + ' ' + (row.current_concurrency ?? 0)"
              :class="[
                'inline-flex min-w-8 items-center justify-center rounded px-2 py-1 text-sm font-semibold tabular-nums',
                (row.current_concurrency ?? 0) > 0
                  ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200 dark:bg-emerald-900/25 dark:text-emerald-300 dark:ring-emerald-800'
                  : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-dark-400'
              ]"
            >
              {{ row.current_concurrency ?? 0 }}
            </span>
          </template>

          <template #cell-usage="{ row }">
            <div class="key-usage" :data-test="usageLoading && !usageStats[row.id] ? 'usage-pending' : undefined">
              <div
                v-for="period in usagePeriods(usageStats[row.id])"
                :key="period.label"
                class="key-usage-bar"
                :title="period.hint"
              >
                <span
                  v-if="period.max > 0 && period.amount != null"
                  class="key-usage-fill"
                  aria-hidden="true"
                  :style="{ width: Math.min(period.amount / period.max, 1) * 100 + '%' }"
                />
                <span>{{ period.label }}</span>
                <span v-if="period.amount != null" class="key-usage-amount">
                  ${{ period.amount.toFixed(4) }}
                </span>
                <span v-else-if="usageLoading" class="h-3 w-14 animate-pulse rounded bg-gray-200 dark:bg-dark-600" />
                <span v-else :title="t('usage.statsUnavailable')">—</span>
              </div>
              <div v-if="row.quota > 0" class="key-usage-quota">
                <span>{{ t('keys.quota') }}</span>
                <span
                  class="key-usage-amount"
                  :class="row.quota_used >= row.quota ? 'text-red-500' : row.quota_used >= row.quota * 0.8 ? 'text-yellow-500' : ''"
                >${{ row.quota_used.toFixed(2) }} / ${{ row.quota.toFixed(2) }}</span>
              </div>
            </div>
          </template>

          <template #cell-rate_limit="{ row }">
            <div v-if="row.rate_limit_5h > 0 || row.rate_limit_1d > 0 || row.rate_limit_7d > 0" class="space-y-1.5 min-w-[140px]">
              <!-- 5h window -->
              <div v-if="row.rate_limit_5h > 0">
                <div class="flex items-center justify-between text-xs">
                  <span class="text-gray-500 dark:text-gray-400">5h</span>
                  <span :class="[
                    'font-medium tabular-nums',
                    row.usage_5h >= row.rate_limit_5h ? 'text-red-500' :
                    row.usage_5h >= row.rate_limit_5h * 0.8 ? 'text-yellow-500' :
                    'text-gray-700 dark:text-gray-300'
                  ]">
                    ${{ row.usage_5h?.toFixed(2) || '0.00' }}/${{ row.rate_limit_5h?.toFixed(2) }}
                  </span>
                </div>
                <div class="h-1 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600">
                  <div
                    :class="[
                      'h-full rounded-full transition-all',
                      row.usage_5h >= row.rate_limit_5h ? 'bg-red-500' :
                      row.usage_5h >= row.rate_limit_5h * 0.8 ? 'bg-yellow-500' :
                      'bg-emerald-500'
                    ]"
                    :style="{ width: Math.min((row.usage_5h / row.rate_limit_5h) * 100, 100) + '%' }"
                  />
                </div>
                <div v-if="row.reset_5h_at && formatResetTime(row.reset_5h_at)" class="text-[10px] text-gray-400 dark:text-gray-500 tabular-nums">
                  ⟳ {{ formatResetTime(row.reset_5h_at) }}
                </div>
              </div>
              <!-- 1d window -->
              <div v-if="row.rate_limit_1d > 0">
                <div class="flex items-center justify-between text-xs">
                  <span class="text-gray-500 dark:text-gray-400">1d</span>
                  <span :class="[
                    'font-medium tabular-nums',
                    row.usage_1d >= row.rate_limit_1d ? 'text-red-500' :
                    row.usage_1d >= row.rate_limit_1d * 0.8 ? 'text-yellow-500' :
                    'text-gray-700 dark:text-gray-300'
                  ]">
                    ${{ row.usage_1d?.toFixed(2) || '0.00' }}/${{ row.rate_limit_1d?.toFixed(2) }}
                  </span>
                </div>
                <div class="h-1 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600">
                  <div
                    :class="[
                      'h-full rounded-full transition-all',
                      row.usage_1d >= row.rate_limit_1d ? 'bg-red-500' :
                      row.usage_1d >= row.rate_limit_1d * 0.8 ? 'bg-yellow-500' :
                      'bg-emerald-500'
                    ]"
                    :style="{ width: Math.min((row.usage_1d / row.rate_limit_1d) * 100, 100) + '%' }"
                  />
                </div>
                <div v-if="row.reset_1d_at && formatResetTime(row.reset_1d_at)" class="text-[10px] text-gray-400 dark:text-gray-500 tabular-nums">
                  ⟳ {{ formatResetTime(row.reset_1d_at) }}
                </div>
              </div>
              <!-- 7d window -->
              <div v-if="row.rate_limit_7d > 0">
                <div class="flex items-center justify-between text-xs">
                  <span class="text-gray-500 dark:text-gray-400">7d</span>
                  <span :class="[
                    'font-medium tabular-nums',
                    row.usage_7d >= row.rate_limit_7d ? 'text-red-500' :
                    row.usage_7d >= row.rate_limit_7d * 0.8 ? 'text-yellow-500' :
                    'text-gray-700 dark:text-gray-300'
                  ]">
                    ${{ row.usage_7d?.toFixed(2) || '0.00' }}/${{ row.rate_limit_7d?.toFixed(2) }}
                  </span>
                </div>
                <div class="h-1 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600">
                  <div
                    :class="[
                      'h-full rounded-full transition-all',
                      row.usage_7d >= row.rate_limit_7d ? 'bg-red-500' :
                      row.usage_7d >= row.rate_limit_7d * 0.8 ? 'bg-yellow-500' :
                      'bg-emerald-500'
                    ]"
                    :style="{ width: Math.min((row.usage_7d / row.rate_limit_7d) * 100, 100) + '%' }"
                  />
                </div>
                <div v-if="row.reset_7d_at && formatResetTime(row.reset_7d_at)" class="text-[10px] text-gray-400 dark:text-gray-500 tabular-nums">
                  ⟳ {{ formatResetTime(row.reset_7d_at) }}
                </div>
              </div>
              <!-- Reset button -->
              <button
                v-if="row.usage_5h > 0 || row.usage_1d > 0 || row.usage_7d > 0"
                @click.stop="confirmResetRateLimitFromTable(row)"
                class="mt-0.5 inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-xs text-gray-500 transition-colors hover:bg-gray-100 hover:text-primary-600 dark:hover:bg-dark-700 dark:hover:text-primary-400"
                :title="t('keys.resetRateLimitUsage')"
              >
                <Icon name="refresh" size="xs" />
                {{ t('keys.resetUsage') }}
              </button>
            </div>
            <span v-else class="text-sm text-gray-400 dark:text-dark-500">-</span>
          </template>

          <template #cell-expires_at="{ row }">
            <span
              v-if="row.expires_at"
              class="key-expiry shrink-0"
              :class="new Date(row.expires_at) < now ? 'text-red-500 dark:text-red-400' : 'text-gray-500 dark:text-dark-400'"
              :title="t('keys.expiresAt') + ' ' + formatDateTime(row.expires_at)"
              role="img"
              :aria-label="t('keys.expiresAt') + ' ' + formatDateTime(row.expires_at)"
            >
              <Icon name="clock" size="sm" />
            </span>
          </template>

          <template #cell-status="{ row }">
            <span
              class="key-status"
              :data-status="row.status"
              role="img"
              :title="t('keys.status.' + row.status)"
              :aria-label="t('keys.status.' + row.status)"
            />
          </template>

          <template #cell-last_used_at="{ row }">
            <span v-if="row.last_used_at" class="text-sm text-gray-500 dark:text-dark-400">
              {{ formatDateTime(row.last_used_at) }}
            </span>
            <span v-else class="text-sm text-gray-400 dark:text-dark-500">-</span>
          </template>

          <template #cell-last_used_ip="{ row }">
            <span v-if="row.last_used_ip" class="text-sm text-gray-500 dark:text-dark-400">
              {{ row.last_used_ip }}
            </span>
            <span v-else class="text-sm text-gray-400 dark:text-dark-500">-</span>
          </template>

          <template #cell-created_at="{ row }">
            <span class="text-sm text-gray-500 dark:text-dark-400">{{ formatDateTime(row.created_at) }}</span>
          </template>

          <template #cell-actions="{ row }">
            <div class="key-actions flex items-center gap-1">
              <template v-if="row.group?.group_type === 'image' || row.group?.group_type === 'video'">
                <button
                  type="button"
                  :title="t('nav.docs')"
                  @click="$router.push({ name: 'CreativeDocs' })"
                  class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-green-50 hover:text-green-600 dark:hover:bg-green-900/20 dark:hover:text-green-400"
                >
                  <Icon name="book" size="sm" />
                  <span class="text-xs">{{ t('nav.docs') }}</span>
                </button>
                <button
                  type="button"
                  title="MCP"
                  @click="$router.push({ name: 'MCP' })"
                  class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-blue-50 hover:text-blue-600 dark:hover:bg-blue-900/20 dark:hover:text-blue-400"
                >
                  <Icon name="mcp" size="sm" />
                  <span class="text-xs">MCP</span>
                </button>
              </template>
              <template v-else>
                <button
                  :title="t('keys.useKey')"
                  @click="openUseKeyModal(row)"
                  class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-green-50 hover:text-green-600 dark:hover:bg-green-900/20 dark:hover:text-green-400"
                >
                  <Icon name="terminal" size="sm" />
                  <span class="text-xs">{{ t('keys.useKey') }}</span>
                </button>
                <button
                  v-if="!endpointsLoading && !publicSettings?.hide_ccs_import_button"
                  :title="t('keys.importToCcSwitch')"
                  @click="importToCcswitch(row)"
                  class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-blue-50 hover:text-blue-600 dark:hover:bg-blue-900/20 dark:hover:text-blue-400"
                >
                  <Icon name="upload" size="sm" />
                  <span class="text-xs">{{ t('keys.importToCcSwitch') }}</span>
                </button>
              </template>
              <!-- Toggle Status Button -->
              <button
                :title="row.status === 'active' ? t('keys.disable') : t('keys.enable')"
                @click="toggleKeyStatus(row)"
                :class="[
                  'flex flex-col items-center gap-0.5 rounded-lg p-1.5 transition-colors',
                  row.status === 'active'
                    ? 'text-gray-500 hover:bg-yellow-50 hover:text-yellow-600 dark:hover:bg-yellow-900/20 dark:hover:text-yellow-400'
                    : 'text-gray-500 hover:bg-green-50 hover:text-green-600 dark:hover:bg-green-900/20 dark:hover:text-green-400'
                ]"
              >
                <Icon v-if="row.status === 'active'" name="ban" size="sm" />
                <Icon v-else name="checkCircle" size="sm" />
                <span class="text-xs">{{ row.status === 'active' ? t('keys.disable') : t('keys.enable') }}</span>
              </button>
              <!-- Edit Button -->
              <button
                :title="t('common.edit')"
                @click="editKey(row)"
                class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-gray-100 hover:text-primary-600 dark:hover:bg-dark-700 dark:hover:text-primary-400"
              >
                <Icon name="edit" size="sm" />
                <span class="text-xs">{{ t('common.edit') }}</span>
              </button>
              <!-- Delete Button -->
              <button
                :title="t('common.delete')"
                @click="confirmDelete(row)"
                class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/20 dark:hover:text-red-400"
              >
                <Icon name="trash" size="sm" />
                <span class="text-xs">{{ t('common.delete') }}</span>
              </button>
              <KeyChannelStatusButton
                v-if="channelStatusEnabled && channelCardsByGroup.has(row.group_id)"
                :card="channelCardsByGroup.get(row.group_id)!"
                @open="channelStatusKeyId = row.id; inflationKeyId = null"
              />
            </div>
          </template>

          <template #empty>
            <EmptyState
              :title="t('keys.noKeysYet')"
              :description="t('keys.createFirstKey')"
              :action-text="t('keys.createKey')"
              @action="openCreateModal"
            />
          </template>
          <template #card-overlay="{ row }">
            <Transition name="key-channel">
              <KeyChannelStatusOverlay
                v-if="channelStatusEnabled && channelStatusKeyId === row.id && channelCardsByGroup.has(row.group_id)"
                :card="channelCardsByGroup.get(row.group_id)!"
                :face-coverage="channelCoverage"
                :show-throughput="channelShowThroughput"
                :health-thresholds="channelHealthThresholds"
                @close="channelStatusKeyId = null"
              />
            </Transition>
            <Transition name="key-channel">
              <KeyCardOverlay v-if="inflationKeyId === row.id" :label="t('inflationMonitor.title')" show-close-button @close="inflationKeyId = null">
                <KeyInflationHistory :key-id="row.id" />
              </KeyCardOverlay>
            </Transition>
          </template>
        </KeyCardGrid>
      </div>

      <div ref="loadMoreSentinel" class="keys-load-more" data-test="keys-load-more" role="status">
        <span v-if="loadingMore">{{ t('common.loading') }}</span>
        <button v-else-if="loadMoreError" type="button" class="studio-retry" data-test="keys-retry-more" @click="loadMore">{{ t('common.tryAgain') }}</button>
        <span v-else-if="apiKeys.length && !hasMore">{{ t('keys.allLoaded') }}</span>
      </div>
    </div>

    <!-- Create/Edit Modal（新版，见 components/keys/KeyFormModal.vue） -->
    <KeyFormModal
      :show="showCreateModal || showEditModal"
      :is-edit="showEditModal"
      :title="showEditModal ? t('keys.editKey') : t('keys.createKey')"
      v-model:form-data="formData"
      :selected-key="selectedKey"
      :group-options="formGroupOptions"
      :group-categories="groupCategories"
      :group-category-assignments="groupCategoryAssignments"
      :group-recommendations="groupRecommendations"
      :group-caps="effectiveGroupCaps"
      :group-tags="groupTags"
      :submitting="submitting"
      @close="closeModals"
      @submit="handleSubmit"
      @reset-quota="confirmResetQuota"
      @reset-rate-limit="confirmResetRateLimit"
    />

    <!-- 旧版创建/编辑密钥弹窗：保留备查，已由 KeyFormModal 替代（show 恒为 false） -->
    <BaseDialog
      :show="false"
      :title="showEditModal ? t('keys.editKey') : t('keys.createKey')"
      width="normal"
      @close="closeModals"
    >
      <form id="key-form" @submit.prevent="handleSubmit()" class="space-y-5">
        <div>
          <label class="input-label">{{ t('keys.nameLabel') }}</label>
          <input
            v-model="formData.name"
            type="text"
            required
            class="input"
            :placeholder="t('keys.namePlaceholder')"
            data-tour="key-form-name"
          />
        </div>

        <div>
          <div class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
            <label class="input-label mb-0">{{ t('keys.groupLabel') }}</label>
            <button
              v-if="!showEditModal && groupPickerMode === 'native'"
              type="button"
              class="mb-1.5 text-xs font-medium text-primary-600 underline decoration-primary-300 underline-offset-4 transition-colors hover:text-primary-700 dark:text-primary-400 dark:hover:text-primary-300"
              @click="useCardGroupSelect"
            >
              {{ t('keys.useCardGroupSelect') }}
            </button>
          </div>
          <button
            v-if="!showEditModal && groupPickerMode === 'cards'"
            type="button"
            class="group-picker-trigger mt-1.5"
            data-tour="key-form-group"
            @click="openGroupPicker"
          >
            <GroupBadge
              v-if="selectedGroupOption"
              :name="selectedGroupOption.label"
              :platform="selectedGroupOption.platform"
              :subscription-type="selectedGroupOption.subscriptionType"
              :rate-multiplier="selectedGroupOption.rate"
              :user-rate-multiplier="selectedGroupOption.userRate"
              :peak-rate-enabled="selectedGroupOption.peakRateEnabled"
              :peak-start="selectedGroupOption.peakStart"
              :peak-end="selectedGroupOption.peakEnd"
              :peak-rate-multiplier="selectedGroupOption.peakRateMultiplier"
            />
            <span v-else class="text-gray-400">{{ t('keys.selectGroup') }}</span>
            <Icon name="chevronDown" size="md" class="shrink-0 text-gray-400" />
          </button>
          <Select
            v-else
            id="key-form-group"
            :aria-label="t('keys.groupLabel')"
            v-model="formData.group_id"
            class="mt-1.5"
            :options="formGroupOptions"
            :placeholder="t('keys.selectGroup')"
            :empty-text="t('common.noGroupsAvailable')"
            :searchable="true"
            :search-placeholder="t('keys.searchGroup')"
            data-tour="key-form-group"
          >
            <template #selected="{ option }">
              <GroupBadge
                v-if="option"
                :name="(option as unknown as GroupOption).label"
                :platform="(option as unknown as GroupOption).platform"
                :subscription-type="(option as unknown as GroupOption).subscriptionType"
                :rate-multiplier="(option as unknown as GroupOption).rate"
                :user-rate-multiplier="(option as unknown as GroupOption).userRate"
                :peak-rate-enabled="(option as unknown as GroupOption).peakRateEnabled"
                :peak-start="(option as unknown as GroupOption).peakStart"
                :peak-end="(option as unknown as GroupOption).peakEnd"
                :peak-rate-multiplier="(option as unknown as GroupOption).peakRateMultiplier"
              />
              <span v-else class="text-gray-400">{{ t('keys.selectGroup') }}</span>
            </template>
            <template #option="{ option, selected }">
              <GroupOptionItem
                :name="(option as unknown as GroupOption).label"
                :platform="(option as unknown as GroupOption).platform"
                :subscription-type="(option as unknown as GroupOption).subscriptionType"
                :rate-multiplier="(option as unknown as GroupOption).rate"
                :user-rate-multiplier="(option as unknown as GroupOption).userRate"
                :peak-rate-enabled="(option as unknown as GroupOption).peakRateEnabled"
                :peak-start="(option as unknown as GroupOption).peakStart"
                :peak-end="(option as unknown as GroupOption).peakEnd"
                :peak-rate-multiplier="(option as unknown as GroupOption).peakRateMultiplier"
                :description="(option as unknown as GroupOption).description"
                :selected="selected"
              />
            </template>
          </Select>
          <div v-if="!showEditModal && recommendedFormGroupOptions.length" class="mt-2.5 space-y-1.5">
            <div class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('keys.recommendedGroups') }}</div>
            <div class="flex flex-wrap items-center gap-x-4 gap-y-1.5">
              <button
                v-for="option in recommendedFormGroupOptions"
                :key="`quick-${option.value}`"
                type="button"
                class="inline-flex max-w-full items-center gap-1 text-left text-sm text-primary-600 underline decoration-primary-300 underline-offset-4 transition-colors hover:text-primary-700 dark:text-primary-400 dark:hover:text-primary-300"
                :title="option.recommendationReason || option.description || option.label"
                @click="selectRecommendedGroup(option.value)"
              >
                <span class="truncate">{{ option.label }}</span>
                <span class="shrink-0 text-xs no-underline">{{ formatRecommendationRating(option.recommendationRating) }}</span>
              </button>
            </div>
          </div>
        </div>

        <!-- Custom Key Section (only for create) -->
        <div v-if="!showEditModal" class="space-y-3">
          <div class="flex items-center justify-between">
            <label class="input-label mb-0">{{ t('keys.customKeyLabel') }}</label>
            <button
              type="button"
              @click="formData.use_custom_key = !formData.use_custom_key"
              :class="[
                'relative inline-flex h-5 w-9 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none',
                formData.use_custom_key ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
              ]"
            >
              <span
                :class="[
                  'pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                  formData.use_custom_key ? 'translate-x-4' : 'translate-x-0'
                ]"
              />
            </button>
          </div>
          <div v-if="formData.use_custom_key">
            <input
              v-model="formData.custom_key"
              type="text"
              class="input font-mono"
              :placeholder="t('keys.customKeyPlaceholder')"
              :class="{ 'border-red-500 dark:border-red-500': customKeyError }"
            />
            <p v-if="customKeyError" class="mt-1 text-sm text-red-500">{{ customKeyError }}</p>
            <p v-else class="input-hint">{{ t('keys.customKeyHint') }}</p>
          </div>
        </div>

        <div v-if="showEditModal">
          <label class="input-label">{{ t('keys.statusLabel') }}</label>
          <Select
            v-model="formData.status"
            :options="statusOptions"
            :placeholder="t('keys.selectStatus')"
          />
        </div>

        <!-- IP Restriction Section -->
        <div class="space-y-3">
          <div class="flex items-center justify-between">
            <label class="input-label mb-0">{{ t('keys.ipRestriction') }}</label>
            <button
              type="button"
              @click="formData.enable_ip_restriction = !formData.enable_ip_restriction"
              :class="[
                'relative inline-flex h-5 w-9 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none',
                formData.enable_ip_restriction ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
              ]"
            >
              <span
                :class="[
                  'pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                  formData.enable_ip_restriction ? 'translate-x-4' : 'translate-x-0'
                ]"
              />
            </button>
          </div>

          <div v-if="formData.enable_ip_restriction" class="space-y-4 pt-2">
            <div>
              <label class="input-label">{{ t('keys.ipWhitelist') }}</label>
              <textarea
                v-model="formData.ip_whitelist"
                rows="3"
                class="input font-mono text-sm"
                :placeholder="t('keys.ipWhitelistPlaceholder')"
              />
              <p class="input-hint">{{ t('keys.ipWhitelistHint') }}</p>
            </div>

            <div>
              <label class="input-label">{{ t('keys.ipBlacklist') }}</label>
              <textarea
                v-model="formData.ip_blacklist"
                rows="3"
                class="input font-mono text-sm"
                :placeholder="t('keys.ipBlacklistPlaceholder')"
              />
              <p class="input-hint">{{ t('keys.ipBlacklistHint') }}</p>
            </div>
          </div>
        </div>

        <!-- Quota Limit Section -->
        <div class="space-y-3">
          <label class="input-label">{{ t('keys.quotaLimit') }}</label>
          <!-- Switch commented out - always show input, 0 = unlimited
          <div class="flex items-center justify-between">
            <label class="input-label mb-0">{{ t('keys.quotaLimit') }}</label>
            <button
              type="button"
              @click="formData.enable_quota = !formData.enable_quota"
              :class="[
                'relative inline-flex h-5 w-9 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none',
                formData.enable_quota ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
              ]"
            >
              <span
                :class="[
                  'pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                  formData.enable_quota ? 'translate-x-4' : 'translate-x-0'
                ]"
              />
            </button>
          </div>
          -->

          <div class="space-y-4">
            <div>
              <div class="relative">
                <span class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-500">$</span>
                <input
                  v-model.number="formData.quota"
                  type="number"
                  step="0.01"
                  min="0"
                  class="input pl-7"
                  :placeholder="t('keys.quotaAmountPlaceholder')"
                />
              </div>
              <p class="input-hint">{{ t('keys.quotaAmountHint') }}</p>
            </div>

            <!-- Quota used display (only in edit mode) -->
            <div v-if="showEditModal && selectedKey && selectedKey.quota > 0">
              <label class="input-label">{{ t('keys.quotaUsed') }}</label>
              <div class="flex items-center gap-2">
                <div class="flex-1 rounded-lg bg-gray-100 px-3 py-2 dark:bg-dark-700">
                  <span class="font-medium text-gray-900 dark:text-white">
                    ${{ selectedKey.quota_used?.toFixed(4) || '0.0000' }}
                  </span>
                  <span class="mx-2 text-gray-400">/</span>
                  <span class="text-gray-500 dark:text-gray-400">
                    ${{ selectedKey.quota?.toFixed(2) || '0.00' }}
                  </span>
                </div>
                <button
                  type="button"
                  @click="confirmResetQuota"
                  class="btn btn-secondary text-sm"
                  :title="t('keys.resetQuotaUsed')"
                >
                  {{ t('keys.reset') }}
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- Rate Limit Section -->
        <div class="space-y-3">
          <div class="flex items-center justify-between">
            <label class="input-label mb-0">{{ t('keys.rateLimitSection') }}</label>
            <button
              type="button"
              @click="formData.enable_rate_limit = !formData.enable_rate_limit"
              :class="[
                'relative inline-flex h-5 w-9 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none',
                formData.enable_rate_limit ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
              ]"
            >
              <span
                :class="[
                  'pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                  formData.enable_rate_limit ? 'translate-x-4' : 'translate-x-0'
                ]"
              />
            </button>
          </div>

          <div v-if="formData.enable_rate_limit" class="space-y-4 pt-2">
            <p class="input-hint -mt-2">{{ t('keys.rateLimitHint') }}</p>
            <!-- 5-Hour Limit -->
            <div>
              <label class="input-label">{{ t('keys.rateLimit5h') }}</label>
              <div class="relative">
                <span class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-500">$</span>
                <input
                  v-model.number="formData.rate_limit_5h"
                  type="number"
                  step="0.01"
                  min="0"
                  class="input pl-7"
                  :placeholder="'0'"
                />
              </div>
              <!-- Usage info (edit mode only) -->
              <div v-if="showEditModal && selectedKey && selectedKey.rate_limit_5h > 0" class="mt-2">
                <div class="flex items-center gap-2">
                  <div class="flex-1 rounded-lg bg-gray-100 px-3 py-2 dark:bg-dark-700 text-sm">
                    <span :class="[
                      'font-medium',
                      selectedKey.usage_5h >= selectedKey.rate_limit_5h ? 'text-red-500' :
                      selectedKey.usage_5h >= selectedKey.rate_limit_5h * 0.8 ? 'text-yellow-500' :
                      'text-gray-900 dark:text-white'
                    ]">
                      ${{ selectedKey.usage_5h?.toFixed(4) || '0.0000' }}
                    </span>
                    <span class="mx-2 text-gray-400">/</span>
                    <span class="text-gray-500 dark:text-gray-400">
                      ${{ selectedKey.rate_limit_5h?.toFixed(2) || '0.00' }}
                    </span>
                  </div>
                </div>
                <div class="mt-1 h-1.5 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600">
                  <div
                    :class="[
                      'h-full rounded-full transition-all',
                      selectedKey.usage_5h >= selectedKey.rate_limit_5h ? 'bg-red-500' :
                      selectedKey.usage_5h >= selectedKey.rate_limit_5h * 0.8 ? 'bg-yellow-500' :
                      'bg-green-500'
                    ]"
                    :style="{ width: Math.min((selectedKey.usage_5h / selectedKey.rate_limit_5h) * 100, 100) + '%' }"
                  />
                </div>
              </div>
            </div>

            <!-- Daily Limit -->
            <div>
              <label class="input-label">{{ t('keys.rateLimit1d') }}</label>
              <div class="relative">
                <span class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-500">$</span>
                <input
                  v-model.number="formData.rate_limit_1d"
                  type="number"
                  step="0.01"
                  min="0"
                  class="input pl-7"
                  :placeholder="'0'"
                />
              </div>
              <!-- Usage info (edit mode only) -->
              <div v-if="showEditModal && selectedKey && selectedKey.rate_limit_1d > 0" class="mt-2">
                <div class="flex items-center gap-2">
                  <div class="flex-1 rounded-lg bg-gray-100 px-3 py-2 dark:bg-dark-700 text-sm">
                    <span :class="[
                      'font-medium',
                      selectedKey.usage_1d >= selectedKey.rate_limit_1d ? 'text-red-500' :
                      selectedKey.usage_1d >= selectedKey.rate_limit_1d * 0.8 ? 'text-yellow-500' :
                      'text-gray-900 dark:text-white'
                    ]">
                      ${{ selectedKey.usage_1d?.toFixed(4) || '0.0000' }}
                    </span>
                    <span class="mx-2 text-gray-400">/</span>
                    <span class="text-gray-500 dark:text-gray-400">
                      ${{ selectedKey.rate_limit_1d?.toFixed(2) || '0.00' }}
                    </span>
                  </div>
                </div>
                <div class="mt-1 h-1.5 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600">
                  <div
                    :class="[
                      'h-full rounded-full transition-all',
                      selectedKey.usage_1d >= selectedKey.rate_limit_1d ? 'bg-red-500' :
                      selectedKey.usage_1d >= selectedKey.rate_limit_1d * 0.8 ? 'bg-yellow-500' :
                      'bg-green-500'
                    ]"
                    :style="{ width: Math.min((selectedKey.usage_1d / selectedKey.rate_limit_1d) * 100, 100) + '%' }"
                  />
                </div>
              </div>
            </div>

            <!-- 7-Day Limit -->
            <div>
              <label class="input-label">{{ t('keys.rateLimit7d') }}</label>
              <div class="relative">
                <span class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-500">$</span>
                <input
                  v-model.number="formData.rate_limit_7d"
                  type="number"
                  step="0.01"
                  min="0"
                  class="input pl-7"
                  :placeholder="'0'"
                />
              </div>
              <!-- Usage info (edit mode only) -->
              <div v-if="showEditModal && selectedKey && selectedKey.rate_limit_7d > 0" class="mt-2">
                <div class="flex items-center gap-2">
                  <div class="flex-1 rounded-lg bg-gray-100 px-3 py-2 dark:bg-dark-700 text-sm">
                    <span :class="[
                      'font-medium',
                      selectedKey.usage_7d >= selectedKey.rate_limit_7d ? 'text-red-500' :
                      selectedKey.usage_7d >= selectedKey.rate_limit_7d * 0.8 ? 'text-yellow-500' :
                      'text-gray-900 dark:text-white'
                    ]">
                      ${{ selectedKey.usage_7d?.toFixed(4) || '0.0000' }}
                    </span>
                    <span class="mx-2 text-gray-400">/</span>
                    <span class="text-gray-500 dark:text-gray-400">
                      ${{ selectedKey.rate_limit_7d?.toFixed(2) || '0.00' }}
                    </span>
                  </div>
                </div>
                <div class="mt-1 h-1.5 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600">
                  <div
                    :class="[
                      'h-full rounded-full transition-all',
                      selectedKey.usage_7d >= selectedKey.rate_limit_7d ? 'bg-red-500' :
                      selectedKey.usage_7d >= selectedKey.rate_limit_7d * 0.8 ? 'bg-yellow-500' :
                      'bg-green-500'
                    ]"
                    :style="{ width: Math.min((selectedKey.usage_7d / selectedKey.rate_limit_7d) * 100, 100) + '%' }"
                  />
                </div>
              </div>
            </div>

            <!-- Reset Rate Limit button (edit mode only) -->
            <div v-if="showEditModal && selectedKey && (selectedKey.rate_limit_5h > 0 || selectedKey.rate_limit_1d > 0 || selectedKey.rate_limit_7d > 0)">
              <button
                type="button"
                @click="confirmResetRateLimit"
                class="btn btn-secondary text-sm"
              >
                {{ t('keys.resetRateLimitUsage') }}
              </button>
            </div>
          </div>
        </div>

        <!-- Expiration Section -->
        <div class="space-y-3">
          <div class="flex items-center justify-between">
            <label class="input-label mb-0">{{ t('keys.expiration') }}</label>
            <button
              type="button"
              @click="formData.enable_expiration = !formData.enable_expiration"
              :class="[
                'relative inline-flex h-5 w-9 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none',
                formData.enable_expiration ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
              ]"
            >
              <span
                :class="[
                  'pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                  formData.enable_expiration ? 'translate-x-4' : 'translate-x-0'
                ]"
              />
            </button>
          </div>

          <div v-if="formData.enable_expiration" class="space-y-4 pt-2">
            <!-- Quick select buttons (for both create and edit mode) -->
            <div class="flex flex-wrap gap-2">
              <button
                v-for="days in ['7', '30', '90']"
                :key="days"
                type="button"
                @click="setExpirationDays(parseInt(days))"
                :class="[
                  'rounded-lg px-3 py-1.5 text-sm transition-colors',
                  formData.expiration_preset === days
                    ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/30 dark:text-primary-400'
                    : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-700 dark:text-gray-400 dark:hover:bg-dark-600'
                ]"
              >
                {{ showEditModal ? t('keys.extendDays', { days }) : t('keys.expiresInDays', { days }) }}
              </button>
              <button
                type="button"
                @click="formData.expiration_preset = 'custom'"
                :class="[
                  'rounded-lg px-3 py-1.5 text-sm transition-colors',
                  formData.expiration_preset === 'custom'
                    ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/30 dark:text-primary-400'
                    : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-700 dark:text-gray-400 dark:hover:bg-dark-600'
                ]"
              >
                {{ t('keys.customDate') }}
              </button>
            </div>

            <!-- Date picker (always show for precise adjustment) -->
            <div>
              <label class="input-label">{{ t('keys.expirationDate') }}</label>
              <input
                v-model="formData.expiration_date"
                type="datetime-local"
                class="input"
              />
              <p class="input-hint">{{ t('keys.expirationDateHint') }}</p>
            </div>

            <!-- Current expiration display (only in edit mode) -->
            <div v-if="showEditModal && selectedKey?.expires_at" class="text-sm">
              <span class="text-gray-500 dark:text-gray-400">{{ t('keys.currentExpiration') }}: </span>
              <span class="font-medium text-gray-900 dark:text-white">
                {{ formatDateTime(selectedKey.expires_at) }}
              </span>
            </div>
          </div>
        </div>
      </form>
      <template #footer>
        <div class="flex justify-end gap-3">
          <button @click="closeModals" type="button" class="btn btn-secondary">
            {{ t('common.cancel') }}
          </button>
          <button
            form="key-form"
            type="submit"
            :disabled="submitting"
            class="btn btn-primary"
            data-tour="key-form-submit"
          >
            <svg
              v-if="submitting"
              class="-ml-1 mr-2 h-4 w-4 animate-spin"
              fill="none"
              viewBox="0 0 24 24"
            >
              <circle
                class="opacity-25"
                cx="12"
                cy="12"
                r="10"
                stroke="currentColor"
                stroke-width="4"
              ></circle>
              <path
                class="opacity-75"
                fill="currentColor"
                d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"
              ></path>
            </svg>
            {{
              submitting
                ? t('keys.saving')
                : showEditModal
                  ? t('common.update')
                  : t('common.create')
            }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <!-- Card-based group picker for new API keys -->
    <BaseDialog
      :show="showGroupPickerModal"
      :title="t('keys.selectGroup')"
      width="wide"
      @close="closeGroupPicker"
    >
      <div class="group-picker-shell">
        <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div class="relative min-w-0 flex-1">
            <Icon name="search" size="sm" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400" />
            <input
              v-model="groupCardSearch"
              type="search"
              class="input pl-9"
              :placeholder="t('keys.searchGroup')"
              :aria-label="t('keys.searchGroup')"
            />
          </div>
          <button
            type="button"
            class="self-end text-sm font-medium text-primary-600 underline decoration-primary-300 underline-offset-4 transition-colors hover:text-primary-700 dark:text-primary-400 dark:hover:text-primary-300 sm:self-auto"
            @click="useNativeGroupSelect"
          >
            {{ t('keys.useNativeGroupSelect') }}
          </button>
        </div>

        <nav
          v-if="groupCategoryTabs.length"
          class="group-picker-tabs"
          role="tablist"
          :aria-label="t('keys.selectGroup')"
        >
          <button
            v-for="tab in groupCategoryTabs"
            :key="tab.id"
            type="button"
            role="tab"
            class="group-picker-tab"
            :class="{
              'group-picker-tab-active': activeCategoryTab === tab.id,
              'group-picker-tab-recommended': tab.recommended
            }"
            :aria-selected="activeCategoryTab === tab.id"
            :title="tab.description || tab.name"
            @click="activeCategoryTab = tab.id"
          >
            <Icon
              v-if="tab.recommended"
              name="trophy"
              size="sm"
              class="text-amber-500"
            />
            <span class="truncate">{{ tab.name }}</span>
            <span class="text-[11px] font-normal text-gray-400 dark:text-gray-500">{{ tab.options.length }}</span>
          </button>
        </nav>

        <div ref="groupPickerContentRef" class="group-picker-scroll">
          <div v-if="activeCategoryBrandSections.length" class="space-y-5">
            <section
              v-for="section in activeCategoryBrandSections"
              :key="section.platform"
              class="space-y-2.5"
            >
              <div class="flex items-center gap-2 border-b border-gray-200 pb-2 dark:border-dark-700">
                <PlatformIcon :platform="section.platform" size="sm" class="text-gray-500 dark:text-gray-300" />
                <h4 class="text-sm font-semibold text-gray-800 dark:text-gray-100">{{ section.label }}</h4>
                <span class="text-xs text-gray-400 dark:text-gray-500">{{ section.options.length }}</span>
              </div>
              <div class="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
                <button
                  v-for="option in section.options"
                  :key="option.value"
                  type="button"
                  class="group-card"
                  :data-group-id="option.value"
                  :class="formData.group_id === option.value ? 'group-card-selected' : ''"
                  @click="selectGroupFromCard(option.value)"
                >
                  <div class="flex min-w-0 w-full flex-col">
                    <GroupOptionItem
                      :name="option.label"
                      :platform="option.platform"
                      :subscription-type="option.subscriptionType"
                      :rate-multiplier="option.rate"
                      :user-rate-multiplier="option.userRate"
                      :peak-rate-enabled="option.peakRateEnabled"
                      :peak-start="option.peakStart"
                      :peak-end="option.peakEnd"
                      :peak-rate-multiplier="option.peakRateMultiplier"
                      :description="option.description"
                      :selected="formData.group_id === option.value"
                      :show-rate-label="false"
                      :reserve-description="true"
                    />
                    <div
                      v-if="option.recommendationReason || option.recommendationRating != null"
                      class="recommendation-note"
                    >
                      <div class="flex w-full items-center justify-between gap-3">
                        <span class="recommendation-note-label">
                          {{ t('keys.recommendationReason') }}
                        </span>
                        <span
                          v-if="option.recommendationRating != null"
                          class="recommendation-note-stars"
                          :aria-label="t('keys.recommendationReason')"
                        >
                          <span
                            v-for="index in 5"
                            :key="index"
                            class="recommendation-note-star"
                          >{{ recommendationStarEmoji(option.recommendationRating, index) }}</span>
                        </span>
                      </div>
                      <p
                        v-if="option.recommendationReason"
                        class="recommendation-note-text"
                        :title="option.recommendationReason"
                      >
                        {{ option.recommendationReason }}
                      </p>
                    </div>
                  </div>
                </button>
              </div>
            </section>
          </div>
          <div v-else class="rounded-xl border border-dashed border-gray-300 px-4 py-8 text-center text-sm text-gray-500 dark:border-dark-600 dark:text-gray-400">
            {{ t('keys.noGroupFound') }}
          </div>
        </div>
      </div>
    </BaseDialog>

    <BulkEditKeysModal
      :show="showBulkEditModal"
      :selected-keys="selectedApiKeys"
      :groups="groups"
      @close="showBulkEditModal = false"
      @updated="handleBulkUpdated"
    />

    <!-- Delete Confirmation Dialog -->
    <ConfirmDialog
      studio
      :show="showDeleteDialog"
      :title="t('keys.deleteKey')"
      :message="t('keys.deleteConfirmMessage', { name: selectedKey?.name })"
      :confirm-text="t('common.delete')"
      :cancel-text="t('common.cancel')"
      :danger="true"
      @confirm="handleDelete"
      @cancel="showDeleteDialog = false"
    />

    <!-- Reset Quota Confirmation Dialog -->
    <ConfirmDialog
      studio
      :show="showResetQuotaDialog"
      :title="t('keys.resetQuotaTitle')"
      :message="t('keys.resetQuotaConfirmMessage', { name: selectedKey?.name, used: selectedKey?.quota_used?.toFixed(4) })"
      :confirm-text="t('keys.reset')"
      :cancel-text="t('common.cancel')"
      :danger="true"
      @confirm="resetQuotaUsed"
      @cancel="showResetQuotaDialog = false"
    />

    <!-- Reset Rate Limit Confirmation Dialog -->
    <ConfirmDialog
      studio
      :show="showResetRateLimitDialog"
      :title="t('keys.resetRateLimitTitle')"
      :message="t('keys.resetRateLimitConfirmMessage', { name: selectedKey?.name })"
      :confirm-text="t('keys.reset')"
      :cancel-text="t('common.cancel')"
      :danger="true"
      @confirm="resetRateLimitUsage"
      @cancel="showResetRateLimitDialog = false"
    />

    <!-- Use Key Modal -->
    <UseKeyModal
      :show="showUseKeyModal"
      :api-key="selectedKey?.key || ''"
      :base-url="publicSettings?.api_base_url || ''"
      :platform="selectedKey?.group?.platform || null"
      :claude-code-only="selectedKey?.group?.claude_code_only || false"
      :allow-messages-dispatch="selectedKey?.group?.allow_messages_dispatch || false"
      @close="closeUseKeyModal"
    />

    <!-- CC Switch import options -->
    <BaseDialog
      :show="pendingCcsRow !== null"
      :title="t(selectingCodexTransport ? 'keys.ccsClientSelect.transportTitle' : 'keys.ccsClientSelect.title')"
      width="narrow"
      @close="closeCcsClientSelect"
    >
      <div class="space-y-4">
        <p v-if="!selectingCodexTransport" class="text-sm text-gray-600 dark:text-gray-400">
          {{ t('keys.ccsClientSelect.description') }}
        </p>
        <div class="grid grid-cols-2 gap-3">
          <button
            v-for="option in ccsClientOptions"
            :key="option.clientType"
            type="button"
            @click="handleCcsClientSelect(option.clientType)"
            class="flex flex-col items-center gap-2 p-4 rounded-xl border-2 border-gray-200 dark:border-dark-600 hover:border-primary-500 dark:hover:border-primary-500 hover:bg-primary-50 dark:hover:bg-primary-900/20 transition-all"
          >
            <Icon :name="option.icon" size="xl" class="text-gray-600 dark:text-gray-400" />
            <span class="font-medium text-gray-900 dark:text-white">{{
              t(`keys.ccsClientSelect.${option.label}`)
            }}</span>
            <span class="text-xs text-gray-500 dark:text-gray-400">{{
              t(`keys.ccsClientSelect.${option.label}Desc`)
            }}</span>
          </button>
        </div>
      </div>
      <template #footer>
        <div class="flex justify-end">
          <button @click="closeCcsClientSelect" class="btn btn-secondary">
            {{ t('common.cancel') }}
          </button>
        </div>
      </template>
    </BaseDialog>

  </StudioLayout>
</template>

<script setup lang="ts">
	import { ref, reactive, computed, watch, onMounted, onUnmounted, nextTick } from 'vue'
	import { useI18n } from 'vue-i18n'
	import { useAppStore } from '@/stores/app'
	import { useOnboardingStore } from '@/stores/onboarding'
	import { useClipboard } from '@/composables/useClipboard'
	import { useNewGroupIds } from '@/composables/useNewGroupIds'

const { t } = useI18n()
import { keysAPI, authAPI, usageAPI, userGroupsAPI } from '@/api'
import { useElementSize, useIntersectionObserver } from '@vueuse/core'
import { backgroundRequest } from '@/api/networkWorker'
import type { GroupCategory, GroupRecommendation, GroupTag } from '@/api/groups'
import StudioLayout from '@/components/user/dashboard/studio/DashboardStudioLayout.vue'
import BulkEditKeysModal from '@/components/keys/BulkEditKeysModal.vue'
import Skeleton from '@/components/common/Skeleton.vue'
import MiddleEllipsis from '@/components/common/MiddleEllipsis.vue'
import KeyCardGrid from '@/components/keys/KeyCardGrid.vue'
import KeyCardOverlay from '@/components/keys/KeyCardOverlay.vue'
import KeyInflationStatusButton from '@/components/keys/KeyInflationStatusButton.vue'
import KeyInflationHistory from '@/components/keys/KeyInflationHistory.vue'
import { inflationMonitorAPI, type InflationSummary } from '@/api/inflationMonitor'
import KeyChannelStatusButton from '@/components/keys/KeyChannelStatusButton.vue'
import KeyChannelStatusOverlay from '@/components/keys/KeyChannelStatusOverlay.vue'
import { useStudioGroupCards } from '@/features/channel-monitor-v2-studio/useStudioGroupCards'
import { isChannelMonitorV2Mode, isChannelMonitorVisibleToUser } from '@/utils/featureFlags'
import type { MonitorRange } from '@/api/channelMonitorV2'
	import BaseDialog from '@/components/common/BaseDialog.vue'
	import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
	import EmptyState from '@/components/common/EmptyState.vue'
	import Select from '@/components/common/Select.vue'
	import SearchInput from '@/components/common/SearchInput.vue'
	import Icon from '@/components/icons/Icon.vue'
	import UseKeyModal from '@/components/keys/UseKeyModal.vue'
	import KeyFormModal from '@/components/keys/KeyFormModal.vue'
import GroupUsageTierProgress from '@/components/keys/GroupUsageTierProgress.vue'
import type { GroupUsageTierProgress as UsageTierProgress } from '@/types/usageTiers'
	import EndpointPopover from '@/components/keys/EndpointPopover.vue'
	import GroupBadge from '@/components/common/GroupBadge.vue'
	import GroupOptionItem from '@/components/common/GroupOptionItem.vue'
	import type { AggregateKeyConfig, ApiKey, Group, PublicSettings, SubscriptionType, GroupPlatform, UpdateApiKeyRequest } from '@/types'
import { GROUP_PLATFORM_OPTIONS } from '@/constants/platforms'
import type { Column } from '@/components/common/types'
import type { BatchApiKeyUsageStats } from '@/api/usage'
import { formatDateTime } from '@/utils/format'
import { maskApiKey } from '@/utils/maskApiKey'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import {
  CC_SWITCH_USAGE_SCRIPT,
  buildCcSwitchImportDeeplink,
  type CcSwitchClientType
} from '@/utils/ccswitchImport'

// Helper to format date for datetime-local input
const formatDateTimeLocal = (isoDate: string): string => {
  const date = new Date(isoDate)
  const pad = (n: number) => n.toString().padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

interface GroupOption {
  value: number
  label: string
  description: string | null
  rate: number
  userRate: number | null
  peakRateEnabled: boolean
  peakStart: string
  peakEnd: string
  peakRateMultiplier: number
  subscriptionType: SubscriptionType
  platform: GroupPlatform
  requiredProtocol?: string
  blockedClients?: string[]
  recommendationReason?: string
  recommendationRating?: number
}

const appStore = useAppStore()
const onboardingStore = useOnboardingStore()
const { copyToClipboard: clipboardCopy } = useClipboard()

const allColumns = computed<Column[]>(() => [
  { key: 'name', label: t('common.name') },
  { key: 'id', label: t('keys.id') },
  { key: 'key', label: t('keys.apiKey') },
  { key: 'group', label: t('keys.group') },
  { key: 'current_concurrency', label: t('keys.currentConcurrency') },
  { key: 'usage', label: t('keys.usage') },
  { key: 'rate_limit', label: t('keys.rateLimitColumn') },
  { key: 'expires_at', label: t('keys.expiresAt') },
  { key: 'status', label: t('common.status') },
  { key: 'last_used_at', label: t('keys.lastUsedAt') },
  { key: 'last_used_ip', label: t('keys.lastUsedIP') },
  { key: 'created_at', label: t('keys.created') },
  { key: 'actions', label: t('common.actions') }
])

const ALWAYS_VISIBLE_COLUMNS = new Set(['name', 'actions'])
const DEFAULT_HIDDEN_COLUMNS = ['id', 'rate_limit', 'last_used_at', 'last_used_ip']
const HIDDEN_COLUMNS_KEY = 'api-key-hidden-columns'
const COLUMN_SETTINGS_VERSION_KEY = 'api-key-column-settings-version'
const COLUMN_SETTINGS_VERSION = 3
const GROUP_PICKER_MODE_KEY = 'api-key-group-picker-mode'
const VERSION_NEW_HIDDEN_COLUMNS: Record<number, string[]> = {
  2: ['last_used_ip'],
  3: ['id']
}

const toggleableColumns = computed(() =>
  allColumns.value.filter((col) => !ALWAYS_VISIBLE_COLUMNS.has(col.key))
)

const hiddenColumns = reactive<Set<string>>(new Set())

const getInitialGroupPickerMode = (): 'cards' | 'native' => {
  try {
    if (typeof window !== 'undefined' && window.localStorage.getItem(GROUP_PICKER_MODE_KEY) === 'native') {
      return 'native'
    }
  } catch (error) {
    console.warn('Failed to load API key group picker preference:', error)
  }
  return 'cards'
}

const saveColumnsToStorage = () => {
  try {
    localStorage.setItem(HIDDEN_COLUMNS_KEY, JSON.stringify([...hiddenColumns]))
    localStorage.setItem(COLUMN_SETTINGS_VERSION_KEY, String(COLUMN_SETTINGS_VERSION))
  } catch (error) {
    console.error('Failed to save API key table columns:', error)
  }
}

const loadSavedColumns = () => {
  hiddenColumns.clear()
  try {
    const saved = localStorage.getItem(HIDDEN_COLUMNS_KEY)
    if (saved) {
      const parsed = JSON.parse(saved) as string[]
      const validColumnKeys = new Set(allColumns.value.map((col) => col.key))
      parsed
        .filter((key) =>
          typeof key === 'string' &&
          validColumnKeys.has(key) &&
          !ALWAYS_VISIBLE_COLUMNS.has(key)
        )
        .forEach((key) => hiddenColumns.add(key))
      const storedVersion = Number(localStorage.getItem(COLUMN_SETTINGS_VERSION_KEY) ?? '1')
      if (storedVersion < COLUMN_SETTINGS_VERSION) {
        for (let v = storedVersion + 1; v <= COLUMN_SETTINGS_VERSION; v++) {
          for (const key of VERSION_NEW_HIDDEN_COLUMNS[v] ?? []) {
            if (validColumnKeys.has(key) && !ALWAYS_VISIBLE_COLUMNS.has(key)) {
              hiddenColumns.add(key)
            }
          }
        }
        saveColumnsToStorage()
      } else {
        localStorage.setItem(COLUMN_SETTINGS_VERSION_KEY, String(COLUMN_SETTINGS_VERSION))
      }
    } else {
      DEFAULT_HIDDEN_COLUMNS.forEach((key) => hiddenColumns.add(key))
      localStorage.setItem(COLUMN_SETTINGS_VERSION_KEY, String(COLUMN_SETTINGS_VERSION))
    }
  } catch (error) {
    console.error('Failed to load API key table columns:', error)
    DEFAULT_HIDDEN_COLUMNS.forEach((key) => hiddenColumns.add(key))
  }
}

const toggleColumn = (key: string) => {
  if (ALWAYS_VISIBLE_COLUMNS.has(key)) return
  if (hiddenColumns.has(key)) {
    hiddenColumns.delete(key)
  } else {
    hiddenColumns.add(key)
  }
  saveColumnsToStorage()
}

const isColumnVisible = (key: string) => !hiddenColumns.has(key)

const columns = computed<Column[]>(() =>
  allColumns.value.filter((col) => ALWAYS_VISIBLE_COLUMNS.has(col.key) || !hiddenColumns.has(col.key))
)

const apiKeys = ref<ApiKey[]>([])
const groups = ref<Group[]>([])
const newGroupIds = useNewGroupIds(groups)
const userGroupRates = ref<Record<number, number>>({})
const backgroundStarted = ref(false)
const channelStatusEnabled = computed(() =>
  backgroundStarted.value && isChannelMonitorV2Mode() && isChannelMonitorVisibleToUser() && apiKeys.value.some(key => key.group_id != null)
)
const channelStatusRange = ref<MonitorRange>('90m')
const channelStatusKeyId = ref<number | null>(null)
const inflationKeyId = ref<number | null>(null)
const inflationSummaries = ref<InflationSummary[]>([])
const inflationByGroup = computed(() => new Map(inflationSummaries.value.map(item => [item.group_id as number | null, item])))
const pageController = new AbortController()
const pageRequest = backgroundRequest(pageController.signal)
async function loadInflationSummaries() {
  try {
    const items = await inflationMonitorAPI.summaries(pageController.signal)
    if (!pageController.signal.aborted) inflationSummaries.value = items
  } catch { /* keep the last summary if monitoring is temporarily unavailable */ }
}
const {
  groupCards: channelCards,
  coverage: channelCoverage,
  healthThresholds: channelHealthThresholds,
  showThroughput: channelShowThroughput,
} = useStudioGroupCards({
  range: channelStatusRange,
  enabled: channelStatusEnabled,
  groupData: { groups, rates: userGroupRates },
  reportError: false,
})
const channelCardsByGroup = computed(() => new Map(channelCards.value.map(card => [card.groupId, card])))
const bulkMode = ref(false)
const selectedIds = ref<number[]>([])
const allSelected = computed(() => apiKeys.value.length > 0 && selectedIds.value.length === apiKeys.value.length)
function toggleBulkMode() {
  bulkMode.value = !bulkMode.value
  if (!bulkMode.value) selectedIds.value = []
}
const showBulkEditModal = ref(false)
const selectedApiKeys = computed(() => apiKeys.value.filter((key) => selectedIds.value.includes(key.id)))

const handleSelectionChange = (ids: Array<string | number>) => {
  const visibleIds = new Set(apiKeys.value.map((key) => key.id))
  selectedIds.value = [...new Set(ids.map(Number))].filter((id) => visibleIds.has(id))
}

const handleBulkUpdated = (succeededIds: number[]) => {
  const succeeded = new Set(succeededIds)
  selectedIds.value = selectedIds.value.filter((id) => !succeeded.has(id))
  loadApiKeys()
}

const loading = ref(false)
const loadingMore = ref(false)
const recommendationsLoading = ref(true)
const endpointsLoading = ref(true)
const loadMoreError = ref(false)
const loadMoreSentinel = ref<HTMLElement | null>(null)
const hasMore = computed(() => pagination.value.page < pagination.value.pages)
let loadMoreObserver: IntersectionObserver | null = null
let usageController = new AbortController()
const submitting = ref(false)
const now = ref(new Date())
let resetTimer: ReturnType<typeof setInterval> | null = null
const usageStats = ref<Record<string, BatchApiKeyUsageStats>>({})
const maxMonthlyUsage = computed(() => Object.values(usageStats.value).reduce(
  (max, stats) => Math.max(max, stats.total_actual_cost), 0
))
function usagePeriods(stats?: BatchApiKeyUsageStats) {
  return [
    {
      label: t('keys.today'),
      amount: stats?.today_actual_cost,
      max: stats?.total_actual_cost ?? 0,
      hint: stats && t('keys.todayUsageScale', { amount: stats.total_actual_cost.toFixed(4) })
    },
    {
      label: t('keys.total'),
      amount: stats?.total_actual_cost,
      max: maxMonthlyUsage.value,
      hint: stats && t('keys.usageScale', { period: t('keys.total'), amount: maxMonthlyUsage.value.toFixed(4) })
    }
  ]
}
const pendingUsageRequests = ref(0)
const usageLoading = computed(() => pendingUsageRequests.value > 0)
const usageTierProgress = ref<Record<number, UsageTierProgress[]>>({})
const groupRecommendations = ref<GroupRecommendation[]>([])
const groupCategories = ref<GroupCategory[]>([])
const groupCategoryAssignments = ref<Record<string, string>>({})
const groupCaps = ref<Record<string, number>>({})
const groupTags = ref<Record<string, GroupTag[]>>({})
// 展示用的上限倍率：真实数据优先；开发模式下无真实数据时给第一个分组挂 0.8x 测试数据
const effectiveGroupCaps = computed<Record<string, number>>(() => {
  if (Object.keys(groupCaps.value).length > 0) return groupCaps.value
  if (import.meta.env.DEV) {
    const first = groups.value[0]
    if (first) return { [String(first.id)]: 0.8 }
  }
  return {}
})
const activeCategoryTab = ref('')
const UNCATEGORIZED_TAB = '__uncategorized__'
const RECOMMENDED_TAB = '__recommended__'
const pendingScrollToSelected = ref(false)

const pagination = ref({
  page: 1,
  page_size: 20,
  total: 0,
  pages: 0
})

// Filter state
const filterSearch = ref('')
const filterStatus = ref('')
const filterGroupId = ref<string | number>('')

const showCreateModal = ref(false)
const showEditModal = ref(false)
const showDeleteDialog = ref(false)
const showResetQuotaDialog = ref(false)
const showResetRateLimitDialog = ref(false)
const showUseKeyModal = ref(false)
const showColumnDropdown = ref(false)
const showGroupPickerModal = ref(false)
const groupPickerMode = ref<'cards' | 'native'>(getInitialGroupPickerMode())
const groupCardSearch = ref('')
const groupPickerContentRef = ref<HTMLElement | null>(null)
const capFor = (groupId: number): number | null => {
  const cap = groupCaps.value[String(groupId)]
  if (typeof cap === 'number' && Number.isFinite(cap)) return cap
  // 测试数据（仅开发模式）：无真实上限倍率时，给第一个分组临时显示 0.8x
  if (import.meta.env.DEV) {
    const firstId = groups.value[0]?.id
    if (firstId != null && groupId === firstId) return 0.8
  }
  return null
}

const formatCapRate = (value: number): string => String(Math.round(value * 1000) / 1000)
const pendingCcsRow = ref<ApiKey | null>(null)
const selectingCodexTransport = computed(() => pendingCcsRow.value?.group?.platform === 'openai')
const ccsClientOptions = computed(() => {
  if (selectingCodexTransport.value) {
    return [
      { clientType: 'codex-http', icon: 'terminal', label: 'codexHttp' },
      { clientType: 'codex-websocket', icon: 'terminal', label: 'codexWebSocket' }
    ] as const
  }
  if (pendingCcsRow.value?.group?.platform === 'composite') {
    // Composite Responses WebSocket only reaches OpenAI/Grok targets, so Codex
    // is imported over HTTP (same as the composite Codex config in UseKeyModal).
    return [
      { clientType: 'claude', icon: 'terminal', label: 'claudeCode' },
      { clientType: 'codex-http', icon: 'terminal', label: 'codexHttp' },
      { clientType: 'gemini', icon: 'sparkles', label: 'geminiCli' }
    ] as const
  }
  return [
    { clientType: 'claude', icon: 'terminal', label: 'claudeCode' },
    { clientType: 'gemini', icon: 'sparkles', label: 'geminiCli' }
  ] as const
})
const selectedKey = ref<ApiKey | null>(null)
const copiedKeyId = ref<number | null>(null)
const publicSettings = ref<PublicSettings | null>(null)
const showEndpoints = computed(() => endpointsLoading.value || !!publicSettings.value?.api_base_url || !!publicSettings.value?.custom_endpoints?.length)
const headerControls = ref<HTMLElement | null>(null)
const navigation = computed(() => headerControls.value?.closest('header'))
const { height: navigationHeight } = useElementSize(navigation, undefined, { box: 'border-box' })
const endpointAnchor = ref<HTMLElement | null>(null)
const endpointsStuck = ref(false)
useIntersectionObserver(endpointAnchor, ([entry]) => {
  endpointsStuck.value = entry.boundingClientRect.bottom < 0
}, { rootMargin: '0px 0px 100% 0px' })

const columnDropdownRef = ref<HTMLElement | null>(null)
let abortController: AbortController | null = null

const formData = ref({
  name: '',
  group_id: null as number | null,
  status: 'active' as 'active' | 'inactive',
  use_custom_key: false,
  custom_key: '',
  enable_ip_restriction: false,
  ip_whitelist: '',
  ip_blacklist: '',
  // Quota settings (empty = unlimited)
  enable_quota: false,
  quota: null as number | null,
  // Rate limit settings
  enable_rate_limit: false,
  rate_limit_5h: null as number | null,
  rate_limit_1d: null as number | null,
  rate_limit_7d: null as number | null,
  enable_expiration: false,
  expiration_preset: '30' as '7' | '30' | '90' | 'custom',
  expiration_date: ''
})

// 自定义Key验证
const customKeyError = computed(() => {
  if (!formData.value.use_custom_key || !formData.value.custom_key) {
    return ''
  }
  const key = formData.value.custom_key
  if (key.length < 16) {
    return t('keys.customKeyTooShort')
  }
  // 检查字符：只允许字母、数字、下划线、连字符
  if (!/^[a-zA-Z0-9_-]+$/.test(key)) {
    return t('keys.customKeyInvalidChars')
  }
  return ''
})

const statusOptions = computed(() => [
  { value: 'active', label: t('common.active') },
  { value: 'inactive', label: t('common.inactive') }
])

const shouldSubmitEditStatus = (key: ApiKey, status: 'active' | 'inactive') => {
  if (key.status === 'quota_exhausted' || key.status === 'expired') {
    return status === 'active'
  }
  return true
}

// Filter dropdown options
const groupFilterOptions = computed(() => [
  { value: '', label: t('keys.allGroups') },
  { value: 0, label: t('keys.noGroup') },
  ...groups.value.map((g) => ({ value: g.id, label: g.name }))
])

const statusFilterOptions = computed(() => [
  { value: '', label: t('keys.allStatus') },
  { value: 'active', label: t('keys.status.active') },
  { value: 'inactive', label: t('keys.status.inactive') },
  { value: 'quota_exhausted', label: t('keys.status.quota_exhausted') },
  { value: 'expired', label: t('keys.status.expired') }
])

const onFilterChange = () => {
  selectedIds.value = []
  pagination.value.page = 1
  loadApiKeys()
}

const onGroupFilterChange = (value: string | number | boolean | null) => {
  filterGroupId.value = value as string | number
  onFilterChange()
}

const onStatusFilterChange = (value: string | number | boolean | null) => {
  filterStatus.value = value as string
  onFilterChange()
}

// Convert groups to Select options format with rate multiplier and subscription type
const protocolNames: Record<string, string> = { anthropic: 'Anthropic', openai: 'OpenAI', google: 'Google' }
const blockedClientsFor = (group: Group): string[] =>
  [...new Set((group.blocked_user_agents ?? '').split(',').map((client) => client.trim().toLowerCase()).filter(Boolean))]

const groupOptions = computed(() =>
  groups.value.map((group) => ({
    value: group.id,
    isNew: newGroupIds.value.has(group.id),
    label: group.name,
    description: group.description,
    rate: group.rate_multiplier,
    userRate: userGroupRates.value[group.id] ?? null,
    usageTiers: usageTierProgress.value[group.id] ?? [],
    peakRateEnabled: group.peak_rate_enabled,
    peakStart: group.peak_start,
    peakEnd: group.peak_end,
    peakRateMultiplier: group.peak_rate_multiplier,
    subscriptionType: group.subscription_type,
    platform: group.platform,
    requiredProtocol: group.required_protocol,
    blockedClients: blockedClientsFor(group)
  }))
)

const formGroupOptions = computed(() => groupOptions.value.map(option => ({
  ...option,
  inflationSummary: inflationByGroup.value.get(option.value)
})))

const recommendedGroupOptions = computed<GroupOption[]>(() => {
  const optionsByID = new Map(groupOptions.value.map((option) => [option.value, option]))
  const options: GroupOption[] = []
  for (const recommendation of groupRecommendations.value) {
    const option = optionsByID.get(recommendation.group_id)
    if (option) {
      options.push({
        ...option,
        recommendationReason: recommendation.reason,
        recommendationRating: recommendation.rating
      })
    }
  }
  return options
})

const recommendedFormGroupOptions = computed(() => {
  const allowedIDs = new Set(formGroupOptions.value.map((option) => option.value))
  return recommendedGroupOptions.value.filter((option) => allowedIDs.has(option.value))
})

const formatGroupRate = (option: GroupOption) => option.userRate ?? option.rate

const formatRecommendationRating = (rating?: number) => {
  if (rating === undefined || rating === null || Number.isNaN(Number(rating))) return ''
  const value = Number(rating)
  return `${Number.isInteger(value) ? value : value.toFixed(1)}⭐`
}

const recommendationStarEmoji = (rating: number | undefined, index: number) => {
  const value = Number(rating)
  if (Number.isNaN(value) || value < index - 0.5) return '☆'
  return '⭐'
}

const selectedGroupOption = computed(() =>
  groupOptions.value.find((option) => option.value === formData.value.group_id) ?? null
)

const sortGroupOptions = (options: GroupOption[]) =>
  [...options].sort((a, b) => {
    const rateA = a.userRate ?? a.rate
    const rateB = b.userRate ?? b.rate
    return rateA - rateB || a.label.localeCompare(b.label)
  })

const groupCategoryTabs = computed(() => {
  const query = groupCardSearch.value.trim().toLowerCase()
  const filtered = formGroupOptions.value.filter((option) => {
    if (!query) return true
    return option.label.toLowerCase().includes(query) ||
      Boolean(option.description && option.description.toLowerCase().includes(query))
  })

  const categoryById = new Map(groupCategories.value.map((category) => [category.id, category]))
  const groupsByCategory = new Map<string, GroupOption[]>()
  const uncategorized: GroupOption[] = []

  for (const option of filtered) {
    const categoryId = groupCategoryAssignments.value[String(option.value)]
    if (categoryId && categoryById.has(categoryId)) {
      const list = groupsByCategory.get(categoryId) ?? []
      list.push(option)
      groupsByCategory.set(categoryId, list)
    } else {
      uncategorized.push(option)
    }
  }

  const toTab = (category: GroupCategory) => ({
    id: category.id,
    name: category.name,
    description: category.description || '',
    recommended: false,
    options: sortGroupOptions(groupsByCategory.get(category.id) ?? [])
  })

  const tabs: Array<{
    id: string
    name: string
    description: string
    recommended: boolean
    options: GroupOption[]
  }> = []

  if (recommendedFormGroupOptions.value.length) {
    tabs.push({
      id: RECOMMENDED_TAB,
      name: t('keys.recommendedGroups'),
      description: '',
      recommended: true,
      options: sortGroupOptions(recommendedFormGroupOptions.value.filter((option) => {
        if (!query) return true
        return option.label.toLowerCase().includes(query) ||
          Boolean(option.description && option.description.toLowerCase().includes(query)) ||
          Boolean(option.recommendationReason && option.recommendationReason.toLowerCase().includes(query))
      }))
    })
  }

  if (!groupCategories.value.length && !tabs.length) {
    return [{
      id: 'all',
      name: t('keys.allGroups'),
      description: '',
      recommended: false,
      options: sortGroupOptions(filtered)
    }]
  }

  tabs.push(
    ...[...groupCategories.value]
      .sort((a, b) => (b.sort_order ?? 0) - (a.sort_order ?? 0))
      .map(toTab)
  )

  if (uncategorized.length) {
    tabs.push({
      id: UNCATEGORIZED_TAB,
      name: t('keys.uncategorizedGroups'),
      description: '',
      recommended: false,
      options: sortGroupOptions(uncategorized)
    })
  }

  return tabs
})

const defaultCategoryTabId = computed(() => {
  const groupId = formData.value.group_id
  if (groupId != null) {
    const categoryId = groupCategoryAssignments.value[String(groupId)]
    if (categoryId && groupCategoryTabs.value.some((tab) => tab.id === categoryId)) {
      return categoryId
    }
    const otherTab = groupCategoryTabs.value.find((tab) => tab.id === UNCATEGORIZED_TAB)
    if (otherTab?.options.some((option) => option.value === groupId)) {
      return UNCATEGORIZED_TAB
    }
    const recommendedTab = groupCategoryTabs.value.find((tab) => tab.recommended)
    if (recommendedTab?.options.some((option) => option.value === groupId)) {
      return recommendedTab.id
    }
  }
  const recommended = groupCategoryTabs.value.find((tab) => tab.recommended)
  return recommended?.id || groupCategoryTabs.value[0]?.id || ''
})

const activeCategoryGroups = computed(() => {
  const current = groupCategoryTabs.value.find((tab) => tab.id === activeCategoryTab.value)
  return current?.options ?? []
})

const activeCategoryBrandSections = computed(() => {
  const groupsByPlatform = new Map<GroupPlatform, GroupOption[]>()
  for (const option of activeCategoryGroups.value) {
    const list = groupsByPlatform.get(option.platform) ?? []
    list.push(option)
    groupsByPlatform.set(option.platform, list)
  }
  return GROUP_PLATFORM_OPTIONS
    .filter((platform) => groupsByPlatform.has(platform.value))
    .map((platform) => ({
      platform: platform.value,
      label: platform.label,
      options: sortGroupOptions(groupsByPlatform.get(platform.value) ?? [])
    }))
})

watch(
  [groupCategoryTabs, () => showGroupPickerModal.value],
  () => {
    if (!showGroupPickerModal.value) return
    if (!groupCategoryTabs.value.some((tab) => tab.id === activeCategoryTab.value)) {
      activeCategoryTab.value = defaultCategoryTabId.value
    }
  }
)

const scrollSelectedGroupIntoView = () => {
  const groupId = formData.value.group_id
  const container = groupPickerContentRef.value
  if (groupId == null || !container) return false
  const el = container.querySelector<HTMLElement>(`[data-group-id="${groupId}"]`)
  if (!el) return false
  const containerRect = container.getBoundingClientRect()
  const elRect = el.getBoundingClientRect()
  const nextTop = container.scrollTop + (elRect.top - containerRect.top) - (container.clientHeight - elRect.height) / 2
  container.scrollTo({ top: Math.max(0, nextTop), behavior: 'smooth' })
  return true
}

watch(
  [() => showGroupPickerModal.value, activeCategoryBrandSections],
  async ([show]) => {
    if (!show || !pendingScrollToSelected.value) return
    await nextTick()
    requestAnimationFrame(() => {
      if (scrollSelectedGroupIntoView()) {
        pendingScrollToSelected.value = false
      }
    })
  }
)
const copyToClipboard = async (text: string, keyId: number) => {
  const success = await clipboardCopy(text, t('keys.copied'))
  if (success) {
    copiedKeyId.value = keyId
    setTimeout(() => {
      copiedKeyId.value = null
    }, 800)
  }
}

const isAbortError = (error: unknown) => {
  if (!error || typeof error !== 'object') return false
  const { name, code } = error as { name?: string; code?: string }
  return name === 'AbortError' || code === 'ERR_CANCELED'
}

const loadApiKeys = () => loadKeyPage(false)
const loadMore = () => {
  if (loading.value || loadingMore.value || !hasMore.value) return
  return loadKeyPage(true)
}

const loadKeyPage = async (append: boolean) => {
  abortController?.abort()
  const controller = new AbortController()
  abortController = controller
  const { signal } = controller
  loadMoreError.value = false
  let pageIds: number[] = []
  const page = append ? pagination.value.page + 1 : 1
  loading.value = !append
  loadingMore.value = append
  if (!append) {
    usageController.abort()
    usageController = new AbortController()
    usageStats.value = {}
    pendingUsageRequests.value = 0
  }
  try {
    // Build filters
    const filters: {
      search?: string
      status?: string
      group_id?: number | string
      sort_by?: string
      sort_order?: 'asc' | 'desc'
    } = {}
    if (filterSearch.value) filters.search = filterSearch.value
    if (filterStatus.value) filters.status = filterStatus.value
    if (filterGroupId.value !== '') filters.group_id = filterGroupId.value
    filters.sort_by = 'created_at'
    filters.sort_order = 'desc'

    const response = await keysAPI.list(page, pagination.value.page_size, filters, {
      signal
    })
    if (signal.aborted) return
    apiKeys.value = append
      ? [...new Map([...apiKeys.value, ...response.items].map(key => [key.id, key])).values()]
      : response.items
    pagination.value.page = page
    handleSelectionChange(selectedIds.value)
    pagination.value.total = response.total
    pagination.value.pages = response.items.length ? response.pages : page

    pageIds = response.items.map(key => key.id)
  } catch (error) {
    if (isAbortError(error)) {
      return
    }
    loadMoreError.value = append
    appStore.showError(t('keys.failedToLoad'))
  } finally {
    if (abortController === controller) {
      loading.value = false
      loadingMore.value = false
    }
  }

  // Commit the cards before starting auxiliary requests, even on a slow connection.
  await nextTick()
  if (signal.aborted) return
  if (!backgroundStarted.value) startBackgroundLoads()
  if (pageIds.length) void loadUsageStats(pageIds, usageController.signal)
}

watch([loadMoreSentinel, loading, loadingMore, hasMore, loadMoreError], () => {
  loadMoreObserver?.disconnect()
  if (loadMoreSentinel.value && !loading.value && !loadingMore.value && hasMore.value && !loadMoreError.value) {
    loadMoreObserver?.observe(loadMoreSentinel.value)
  }
}, { flush: 'post' })

// Development-only fixtures keep the card layout inspectable when the local API is unavailable.
const devGroupFixtures = [
  {
    id: 901,
    name: 'GPT 标准池',
    description: 'OpenAI 通用模型，适合日常对话与代码任务',
    platform: 'openai',
    rate_multiplier: 0.06,
    subscription_type: 'standard',
    peak_rate_enabled: false,
    peak_start: '',
    peak_end: '',
    peak_rate_multiplier: 0.06
  },
  {
    id: 902,
    name: 'GPT 高速池',
    description: 'OpenAI 高速线路，优先保障响应速度',
    platform: 'openai',
    rate_multiplier: 0.08,
    subscription_type: 'standard',
    peak_rate_enabled: true,
    peak_start: '18:00',
    peak_end: '23:00',
    peak_rate_multiplier: 0.1
  },
  {
    id: 903,
    name: 'GPT 专属池',
    description: '面向长任务的稳定线路',
    platform: 'openai',
    rate_multiplier: 0.16,
    subscription_type: 'subscription',
    peak_rate_enabled: false,
    peak_start: '',
    peak_end: '',
    peak_rate_multiplier: 0.16
  },
  {
    id: 904,
    name: 'Claude 轻量池',
    description: 'Anthropic 轻量模型线路',
    platform: 'anthropic',
    rate_multiplier: 0.12,
    subscription_type: 'standard',
    peak_rate_enabled: false,
    peak_start: '',
    peak_end: '',
    peak_rate_multiplier: 0.12
  },
  {
    id: 905,
    name: 'Claude 深度池',
    description: '适合复杂分析和长文本处理',
    platform: 'anthropic',
    rate_multiplier: 0.35,
    subscription_type: 'subscription',
    peak_rate_enabled: false,
    peak_start: '',
    peak_end: '',
    peak_rate_multiplier: 0.35
  },
  {
    id: 906,
    name: 'Gemini 多模态池',
    description: '支持文本、图片等多模态请求',
    platform: 'gemini',
    rate_multiplier: 0.08,
    subscription_type: 'standard',
    peak_rate_enabled: false,
    peak_start: '',
    peak_end: '',
    peak_rate_multiplier: 0.08
  },
  {
    id: 907,
    name: 'DeepSeek 低价池',
    description: 'DeepSeek 高性价比线路',
    platform: 'deepseek',
    rate_multiplier: 0.03,
    subscription_type: 'standard',
    peak_rate_enabled: false,
    peak_start: '',
    peak_end: '',
    peak_rate_multiplier: 0.03
  },
  {
    id: 908,
    name: 'Grok 实时池',
    description: '适合需要实时信息的请求',
    platform: 'grok',
    rate_multiplier: 0.11,
    subscription_type: 'standard',
    peak_rate_enabled: false,
    peak_start: '',
    peak_end: '',
    peak_rate_multiplier: 0.11
  },
  {
    id: 909,
    name: 'Kimi 长文本池',
    description: '长上下文任务专用线路',
    platform: 'kimi',
    rate_multiplier: 0.09,
    subscription_type: 'subscription',
    peak_rate_enabled: false,
    peak_start: '',
    peak_end: '',
    peak_rate_multiplier: 0.09
  }
] as unknown as Group[]

const devGroupRecommendationFixtures: GroupRecommendation[] = [
  {
    group_id: 901,
    name: 'GPT 标准池',
    rate_multiplier: 0.06,
    reason: '日常使用稳定，适合大多数请求',
    rating: 4.5
  },
  {
    group_id: 904,
    name: 'Claude 轻量池',
    rate_multiplier: 0.12,
    reason: '响应速度快，适合日常对话',
    rating: 4
  },
  {
    group_id: 907,
    name: 'DeepSeek 低价池',
    rate_multiplier: 0.03,
    reason: '代码任务性价比高',
    rating: 4.5
  }
]

const loadUsageStats = async (keyIds: number[], signal: AbortSignal) => {
  pendingUsageRequests.value++
  try {
    const usageResponse = await usageAPI.getDashboardApiKeysUsage(keyIds, { signal })
    if (signal.aborted) return
    usageStats.value = { ...usageStats.value, ...usageResponse.stats }
  } catch (e) {
    if (!isAbortError(e)) {
      console.error('Failed to load usage stats:', e)
    }
  } finally {
    if (!signal.aborted) {
      pendingUsageRequests.value--
    }
  }
}

const loadGroups = async () => {
  try {
    groups.value = await userGroupsAPI.getAvailable({ request: pageRequest })
  } catch (error) {
    if (isAbortError(error)) return
    console.error('Failed to load groups:', error)
    if (import.meta.env.DEV && import.meta.env.VITE_ENABLE_ADMIN_MOCK === 'true') {
      groups.value = devGroupFixtures
    }
  }
}

const loadGroupCategories = async () => {
  try {
    const snap = await userGroupsAPI.getCategories(pageRequest)
    groupCategories.value = snap.categories
    groupCategoryAssignments.value = snap.assignments
    groupCaps.value = snap.group_caps ?? {}
    groupTags.value = snap.group_tags ?? {}
  } catch (error) {
    if (isAbortError(error)) return
    console.error('Failed to load group categories:', error)
    groupCategories.value = []
    groupCategoryAssignments.value = {}
    groupCaps.value = {}
    groupTags.value = {}
  }
}

const loadGroupRecommendations = async () => {
  try {
    const recommendations = await userGroupsAPI.getRecommendations(pageRequest)
    if (recommendations.length > 0) {
      groupRecommendations.value = recommendations
    } else if (import.meta.env.DEV && import.meta.env.VITE_ENABLE_ADMIN_MOCK === 'true') {
      groupRecommendations.value = devGroupRecommendationFixtures
    } else {
      groupRecommendations.value = []
    }
  } catch (error) {
    if (isAbortError(error)) return
    console.error('Failed to load group recommendations:', error)
    groupRecommendations.value = import.meta.env.DEV && import.meta.env.VITE_ENABLE_ADMIN_MOCK === 'true'
      ? devGroupRecommendationFixtures
      : []
  }
}

const loadUserGroupRates = async () => {
  try {
    userGroupRates.value = await userGroupsAPI.getUserGroupRates(pageRequest)
  } catch (error) {
    if (isAbortError(error)) return
    console.error('Failed to load user group rates:', error)
  }
}

const loadUsageTierProgress = async () => {
  try {
    usageTierProgress.value = await userGroupsAPI.getUsageTierProgress(pageRequest)
  } catch (error) {
    if (isAbortError(error)) return
    console.error('Failed to load usage tiers:', error)
  }
}

const loadPublicSettings = async () => {
  try {
    publicSettings.value = await authAPI.getPublicSettings(pageRequest)
  } catch (error) {
    if (isAbortError(error)) return
    console.error('Failed to load public settings:', error)
  } finally {
    endpointsLoading.value = false
  }
}

const openUseKeyModal = (key: ApiKey) => {
  selectedKey.value = key
  showUseKeyModal.value = true
}

const closeUseKeyModal = () => {
  showUseKeyModal.value = false
  selectedKey.value = null
}

const editKey = (key: ApiKey) => {
  selectedKey.value = key
  const hasIPRestriction = (key.ip_whitelist?.length > 0) || (key.ip_blacklist?.length > 0)
  const hasExpiration = !!key.expires_at
  formData.value = {
    name: key.name,
    group_id: key.group_id,
    status: key.status === 'quota_exhausted' || key.status === 'expired' ? 'inactive' : key.status,
    use_custom_key: false,
    custom_key: '',
    enable_ip_restriction: hasIPRestriction,
    ip_whitelist: (key.ip_whitelist || []).join('\n'),
    ip_blacklist: (key.ip_blacklist || []).join('\n'),
    enable_quota: key.quota > 0,
    quota: key.quota > 0 ? key.quota : null,
    enable_rate_limit: (key.rate_limit_5h > 0) || (key.rate_limit_1d > 0) || (key.rate_limit_7d > 0),
    rate_limit_5h: key.rate_limit_5h || null,
    rate_limit_1d: key.rate_limit_1d || null,
    rate_limit_7d: key.rate_limit_7d || null,
    enable_expiration: hasExpiration,
    expiration_preset: 'custom',
    expiration_date: key.expires_at ? formatDateTimeLocal(key.expires_at) : ''
  }
  showEditModal.value = true
}

const openCreateModal = () => {
  groupCardSearch.value = ''
  showCreateModal.value = true
}

const openGroupPicker = () => {
  groupCardSearch.value = ''
  activeCategoryTab.value = defaultCategoryTabId.value
  pendingScrollToSelected.value = formData.value.group_id != null
  showGroupPickerModal.value = true
}

const closeGroupPicker = () => {
  showGroupPickerModal.value = false
  groupCardSearch.value = ''
  pendingScrollToSelected.value = false
}

const useNativeGroupSelect = () => {
  groupPickerMode.value = 'native'
  try {
    window.localStorage.setItem(GROUP_PICKER_MODE_KEY, 'native')
  } catch (error) {
    console.warn('Failed to save API key group picker preference:', error)
  }
  closeGroupPicker()
}

const useCardGroupSelect = () => {
  groupPickerMode.value = 'cards'
  try {
    window.localStorage.setItem(GROUP_PICKER_MODE_KEY, 'cards')
  } catch (error) {
    console.warn('Failed to save API key group picker preference:', error)
  }
}

const selectGroupFromCard = (groupId: number) => {
  formData.value.group_id = groupId
  closeGroupPicker()
}

const selectRecommendedGroup = (groupId: number) => {
  formData.value.group_id = groupId
}

const createKeyFromRecommendation = (groupId: number) => {
  formData.value.group_id = groupId
  openCreateModal()
}

const toggleKeyStatus = async (key: ApiKey) => {
  const newStatus = key.status === 'active' ? 'inactive' : 'active'
  try {
    await keysAPI.toggleStatus(key.id, newStatus)
    appStore.showSuccess(
      newStatus === 'active' ? t('keys.keyEnabledSuccess') : t('keys.keyDisabledSuccess')
    )
    loadApiKeys()
  } catch (error) {
    appStore.showError(t('keys.failedToUpdateStatus'))
  }
}

const openGroupSelector = (key: ApiKey) => {
  // 与点击编辑一致：打开该密钥的编辑界面（分组已选中，保存即更新分组）
  editKey(key)
}

const closeGroupSelector = (event: MouseEvent) => {
  const target = event.target as HTMLElement
  if (columnDropdownRef.value && !columnDropdownRef.value.contains(target)) {
    showColumnDropdown.value = false
  }
}

const confirmDelete = (key: ApiKey) => {
  selectedKey.value = key
  showDeleteDialog.value = true
}

const handleSubmit = async (selection?: { group_id: number; aggregate: AggregateKeyConfig }) => {
  const groupId = selection?.group_id ?? formData.value.group_id
  if (groupId === null) {
    appStore.showError(t('keys.groupRequired'))
    return
  }

  // Validate custom key if enabled
  if (!showEditModal.value && formData.value.use_custom_key) {
    if (!formData.value.custom_key) {
      appStore.showError(t('keys.customKeyRequired'))
      return
    }
    if (customKeyError.value) {
      appStore.showError(customKeyError.value)
      return
    }
  }

  // Parse IP lists only if IP restriction is enabled
  const parseIPList = (text: string): string[] =>
    text.split('\n').map(ip => ip.trim()).filter(ip => ip.length > 0)
  const ipWhitelist = formData.value.enable_ip_restriction ? parseIPList(formData.value.ip_whitelist) : []
  const ipBlacklist = formData.value.enable_ip_restriction ? parseIPList(formData.value.ip_blacklist) : []

  // Calculate quota value (null/empty/0 = unlimited, stored as 0)
  const quota = formData.value.quota && formData.value.quota > 0 ? formData.value.quota : 0

  // Calculate expiration
  let expiresInDays: number | undefined
  let expiresAt: string | null | undefined
  if (formData.value.enable_expiration && formData.value.expiration_date) {
    if (!showEditModal.value) {
      // Create mode: calculate days from date
      const expDate = new Date(formData.value.expiration_date)
      const now = new Date()
      const diffDays = Math.ceil((expDate.getTime() - now.getTime()) / (1000 * 60 * 60 * 24))
      expiresInDays = diffDays > 0 ? diffDays : 1
    } else {
      // Edit mode: use custom date directly
      expiresAt = new Date(formData.value.expiration_date).toISOString()
    }
  } else if (showEditModal.value) {
    // Edit mode: if expiration disabled or date cleared, send empty string to clear
    expiresAt = ''
  }

  // Calculate rate limit values (send 0 when toggle is off)
  const rateLimitData = formData.value.enable_rate_limit ? {
    rate_limit_5h: formData.value.rate_limit_5h && formData.value.rate_limit_5h > 0 ? formData.value.rate_limit_5h : 0,
    rate_limit_1d: formData.value.rate_limit_1d && formData.value.rate_limit_1d > 0 ? formData.value.rate_limit_1d : 0,
    rate_limit_7d: formData.value.rate_limit_7d && formData.value.rate_limit_7d > 0 ? formData.value.rate_limit_7d : 0,
  } : { rate_limit_5h: 0, rate_limit_1d: 0, rate_limit_7d: 0 }

  submitting.value = true
  try {
    if (showEditModal.value && selectedKey.value) {
      const updates: UpdateApiKeyRequest = {
        name: formData.value.name,
        group_id: groupId,
        ...selection,
        ip_whitelist: ipWhitelist,
        ip_blacklist: ipBlacklist,
        quota: quota,
        expires_at: expiresAt,
        rate_limit_5h: rateLimitData.rate_limit_5h,
        rate_limit_1d: rateLimitData.rate_limit_1d,
        rate_limit_7d: rateLimitData.rate_limit_7d,
      }
      if (shouldSubmitEditStatus(selectedKey.value, formData.value.status)) {
        updates.status = formData.value.status
      }
      await keysAPI.update(selectedKey.value.id, updates)
      appStore.showSuccess(t('keys.keyUpdatedSuccess'))
    } else {
      const customKey = formData.value.use_custom_key ? formData.value.custom_key : undefined
      await keysAPI.create(
        formData.value.name,
        groupId,
        customKey,
        ipWhitelist,
        ipBlacklist,
        quota,
        expiresInDays,
        rateLimitData,
        selection?.aggregate
      )
      appStore.showSuccess(t('keys.keyCreatedSuccess'))
      // Only advance tour if active, on submit step, and creation succeeded
      if (onboardingStore.isCurrentStep('[data-tour="key-form-submit"]')) {
        onboardingStore.nextStep(500)
      }
    }
    closeModals()
    loadApiKeys()
  } catch (error: any) {
    let errorMsg = error.response?.data?.detail || error.message || t('keys.failedToSave')
    if (selection) {
      if (error.reason === 'AGGREGATE_NO_MODELS') {
        errorMsg = t('keys.aggregateAllowlistRequired')
      } else if (['AGGREGATE_ROUTE', 'GROUP_NOT_ALLOWED', 'AGGREGATE_CONFIG'].includes(error.reason)) {
        errorMsg = t('keys.aggregateSettingsChanged')
      } else if ((error.status ?? error.response?.status) === 404 && !error.reason) {
        errorMsg = t('keys.aggregateServerUnavailable')
      }
    }
    appStore.showError(errorMsg)
    // Don't advance tour on error
  } finally {
    submitting.value = false
  }
}

/**
 * 处理删除 API Key 的操作
 * 优化：错误处理改进，优先显示后端返回的具体错误消息（如权限不足等），
 * 若后端未返回消息则显示默认的国际化文本
 */
const handleDelete = async () => {
  if (!selectedKey.value) return

  try {
    await keysAPI.delete(selectedKey.value.id)
    appStore.showSuccess(t('keys.keyDeletedSuccess'))
    showDeleteDialog.value = false
    loadApiKeys()
  } catch (error: any) {
    // 优先使用后端返回的错误消息，提供更具体的错误信息给用户
    const errorMsg = error?.message || t('keys.failedToDelete')
    appStore.showError(errorMsg)
  }
}

const closeModals = () => {
  showCreateModal.value = false
  showEditModal.value = false
  closeGroupPicker()
  selectedKey.value = null
  formData.value = {
    name: '',
    group_id: null,
    status: 'active',
    use_custom_key: false,
    custom_key: '',
    enable_ip_restriction: false,
    ip_whitelist: '',
    ip_blacklist: '',
    enable_quota: false,
    quota: null,
    enable_rate_limit: false,
    rate_limit_5h: null,
    rate_limit_1d: null,
    rate_limit_7d: null,
    enable_expiration: false,
    expiration_preset: '30',
    expiration_date: ''
  }
}

// Show reset quota confirmation dialog
const confirmResetQuota = () => {
  showResetQuotaDialog.value = true
}

// Set expiration date based on quick select days
const setExpirationDays = (days: number) => {
  formData.value.expiration_preset = days.toString() as '7' | '30' | '90'
  const expDate = new Date()
  expDate.setDate(expDate.getDate() + days)
  formData.value.expiration_date = formatDateTimeLocal(expDate.toISOString())
}

// Reset quota used for an API key
const resetQuotaUsed = async () => {
  const key = selectedKey.value
  if (!key) return
  showResetQuotaDialog.value = false
  try {
    const updatedKey = await keysAPI.update(key.id, { reset_quota: true })
    appStore.showSuccess(t('keys.quotaResetSuccess'))
    key.quota_used = updatedKey.quota_used
    if (key.status !== updatedKey.status) {
      key.status = updatedKey.status
      if (selectedKey.value?.id === key.id) {
        formData.value.status = updatedKey.status === 'active' ? 'active' : 'inactive'
      }
    }
  } catch (error: any) {
    const errorMsg = error.response?.data?.detail || t('keys.failedToResetQuota')
    appStore.showError(errorMsg)
  }
}

// Show reset rate limit confirmation dialog (from edit modal)
const confirmResetRateLimit = () => {
  showResetRateLimitDialog.value = true
}

// Show reset rate limit confirmation dialog (from table row)
const confirmResetRateLimitFromTable = (row: ApiKey) => {
  selectedKey.value = row
  showResetRateLimitDialog.value = true
}

// Reset rate limit usage for an API key
const resetRateLimitUsage = async () => {
  if (!selectedKey.value) return
  showResetRateLimitDialog.value = false
  try {
    await keysAPI.update(selectedKey.value.id, { reset_rate_limit_usage: true })
    appStore.showSuccess(t('keys.rateLimitResetSuccess'))
    // Refresh key data
    await loadApiKeys()
    // Update the editing key with fresh data
    const refreshedKey = apiKeys.value.find(k => k.id === selectedKey.value!.id)
    if (refreshedKey) {
      selectedKey.value = refreshedKey
    }
  } catch (error: any) {
    const errorMsg = error.response?.data?.detail || t('keys.failedToResetRateLimit')
    appStore.showError(errorMsg)
  }
}

const importToCcswitch = (row: ApiKey) => {
  const platform = row.group?.platform || 'anthropic'

  if (platform === 'antigravity' || platform === 'openai' || platform === 'composite') {
    pendingCcsRow.value = row
    return
  }

  executeCcsImport(row, platform === 'gemini' ? 'gemini' : 'claude')
}

const executeCcsImport = (row: ApiKey, clientType: CcSwitchClientType) => {
  const baseUrl = publicSettings.value?.api_base_url || window.location.origin
  const platform = row.group?.platform || 'anthropic'

  const usageScript = CC_SWITCH_USAGE_SCRIPT
  const providerName = (publicSettings.value?.site_name || 'sub2api').trim() || 'sub2api'
  const deeplink = buildCcSwitchImportDeeplink({
    baseUrl,
    platform,
    clientType,
    providerName,
    apiKey: row.key,
    usageScript
  })

  try {
    window.open(deeplink, '_self')

    // Check if the protocol handler worked by detecting if we're still focused
    setTimeout(() => {
      if (document.hasFocus()) {
        // Still focused means the protocol handler likely failed
        appStore.showError(t('keys.ccSwitchNotInstalled'))
      }
    }, 100)
  } catch (error) {
    appStore.showError(t('keys.ccSwitchNotInstalled'))
  }
}

const handleCcsClientSelect = (clientType: CcSwitchClientType) => {
  const row = pendingCcsRow.value
  closeCcsClientSelect()
  if (row) executeCcsImport(row, clientType)
}

const closeCcsClientSelect = () => {
  pendingCcsRow.value = null
}

function formatResetTime(resetAt: string | null): string {
  if (!resetAt) return ''
  const diff = new Date(resetAt).getTime() - now.value.getTime()
  if (diff <= 0) return t('keys.resetNow')
  const days = Math.floor(diff / 86400000)
  const hours = Math.floor((diff % 86400000) / 3600000)
  const mins = Math.floor((diff % 3600000) / 60000)
  if (days > 0) return `${days}d ${hours}h`
  if (hours > 0) return `${hours}h ${mins}m`
  return `${mins}m`
}

function startBackgroundLoads() {
  backgroundStarted.value = true
  void Promise.all([loadGroups(), loadGroupRecommendations(), loadUserGroupRates()]).finally(() => {
    recommendationsLoading.value = false
  })
  void loadGroupCategories()
  void loadUsageTierProgress()
  void loadPublicSettings()
  void loadInflationSummaries()
  resetTimer = setInterval(() => {
    now.value = new Date()
    void loadInflationSummaries()
    void loadUsageTierProgress()
    void loadUserGroupRates()
  }, 60000)
}

onMounted(() => {
  if (typeof IntersectionObserver !== 'undefined') {
    loadMoreObserver = new IntersectionObserver(entries => {
      if (!loadMoreError.value && entries.some(entry => entry.isIntersecting)) void loadMore()
    }, { rootMargin: '320px' })
  }
  loadSavedColumns()
  loadApiKeys()
  document.addEventListener('click', closeGroupSelector)
})

onUnmounted(() => {
  pageController.abort()
  abortController?.abort()
  usageController.abort()
  loadMoreObserver?.disconnect()
  document.removeEventListener('click', closeGroupSelector)
  if (resetTimer) clearInterval(resetTimer)
})
</script>

<style scoped src="../../components/user/dashboard/studio/studioFilters.css"></style>

<style scoped>

/* Keep the card grid at the same width while the dialog locks page scrolling. */
:global(html:has(.keys-studio)) { scrollbar-gutter: stable; }
.keys-studio{--keys-card-surface:var(--tf-console-surface)}
.key-channel-enter-active, .key-channel-leave-active { transition: background-color .25s ease; }
.key-channel-enter-active :deep(.key-channel-panel), .key-channel-leave-active :deep(.key-channel-panel) { transition: transform .25s ease; }
.key-channel-enter-from, .key-channel-leave-to { background-color: transparent; }
.key-channel-enter-from :deep(.key-channel-panel), .key-channel-leave-to :deep(.key-channel-panel) { transform: translateY(100%); }
@media (prefers-reduced-motion: reduce) {
  .key-channel-enter-active, .key-channel-leave-active, .key-channel-enter-active :deep(.key-channel-panel), .key-channel-leave-active :deep(.key-channel-panel) { transition: none; }
}
.keys-studio :deep(.key-actions:has(.key-channel-status)) { column-gap: 0; }
.dark .keys-studio{--keys-card-surface:var(--studio-menu-surface)}
.keys-studio :deep(.studio-navigation){flex-wrap:wrap}
.keys-header-controls{flex:1;min-width:0;flex-wrap:wrap;justify-content:flex-end;gap:12px}
.keys-header-search{width:190px}.keys-header-search :deep(.input){padding-left:36px}.keys-header-select{width:126px}
.keys-header-controls :deep(.input::placeholder){color:var(--studio-muted)}
.keys-page {
  --keys-gap: 24px;
  --endpoint-padding: 8px;
  display: flex;
  flex-direction: column;
  gap: var(--keys-gap);
  min-width: 0;
}
.keys-summary-actions { display:flex; align-items:center; flex-wrap:wrap; justify-content:flex-end; gap:10px; margin-left:auto; }
.keys-action-group { display:flex; align-items:center; gap:inherit; }
.keys-action-divider { height:16px; width:1px; background:color-mix(in srgb,var(--studio-muted) 38%,transparent); }
.keys-bulk-toggle { white-space:nowrap; }
.keys-bulk-toggle[aria-pressed="true"] {
  color:var(--tf-console-active-ink);
  background:color-mix(in srgb,var(--tf-console-active-ink) 10%,var(--keys-card-surface));
  box-shadow:inset 0 0 0 1px var(--tf-console-active-ink);
}
.keys-select-all { display:flex; align-items:center; gap:6px; cursor:pointer; font-size:13px; white-space:nowrap; color:var(--studio-ink); }
.keys-bulk-actions { flex-wrap:wrap; gap:8px; font-size:12px; }
.keys-bulk-actions .studio-action:disabled { opacity:.4; cursor:default; }
.keys-page :deep(.key-checkbox){appearance:none;width:16px;height:16px;flex-shrink:0;margin:0;border:1px solid color-mix(in srgb,var(--studio-muted) 45%,transparent);border-radius:5px;background:transparent;cursor:pointer;transition:background-color .15s,border-color .15s}
.keys-page :deep(.key-checkbox):hover{border-color:var(--tf-console-active-ink)}
.keys-page :deep(.key-checkbox):checked,.keys-page :deep(.key-checkbox):indeterminate{border-color:var(--tf-console-active-ink);background-color:var(--tf-console-active-ink);background-position:center;background-repeat:no-repeat;background-size:12px}
.keys-page :deep(.key-checkbox):checked{background-image:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 16 16' fill='none' stroke='white' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='m3 8 3 3 7-7'/%3E%3C/svg%3E")}
.keys-page :deep(.key-checkbox):indeterminate{background-image:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 16 16' stroke='white' stroke-width='2' stroke-linecap='round'%3E%3Cpath d='M4 8h8'/%3E%3C/svg%3E")}
.keys-page :deep(.key-checkbox):focus-visible{outline:2px solid var(--tf-console-active-ink);outline-offset:3px}
/* The anchor crosses the viewport top as the endpoints reach the navigation bar. */
.keys-endpoint-anchor {
  position: relative;
  bottom: calc(var(--keys-nav-height) + var(--endpoint-padding));
  margin-bottom: calc(-1 * var(--keys-gap));
}
.keys-endpoint-row { display:flex; align-items:center; gap:16px; min-width:0; }
.keys-endpoint-pin { min-width: 0; }
.keys-endpoint-row.is-stuck {
  --endpoint-gutter: var(--studio-main-gutter);
  --endpoint-background: var(--studio-nav-bg);
  --endpoint-filter: blur(24px);
}
@media (min-width: 1024px) {
  .keys-endpoint-pin { flex: 1 1 0; }
  .keys-summary-actions { flex: none; }
  .keys-endpoint-row:has(.keys-endpoint-pin) {
    position: sticky;
    top: var(--keys-nav-height);
    z-index: 20;
    margin: calc(-1 * var(--endpoint-padding)) calc(-1 * var(--endpoint-gutter, 0px));
    padding: var(--endpoint-padding) var(--endpoint-gutter, 0px);
    background-color: var(--endpoint-background, transparent);
    backdrop-filter: var(--endpoint-filter, none);
  }
}
@media (max-width: 1023px) {
  .keys-page { --endpoint-padding: 6px; }
  .keys-endpoint-row { display: contents; }
  .keys-endpoint-pin {
    position: sticky;
    top: var(--keys-nav-height);
    z-index: 20;
    margin: calc(-1 * var(--endpoint-padding)) calc(-1 * var(--endpoint-gutter, 0px));
    padding: var(--endpoint-padding) var(--endpoint-gutter, 0px);
    background-color: var(--endpoint-background, transparent);
    backdrop-filter: var(--endpoint-filter, none);
  }
}
@media (prefers-reduced-motion: no-preference) {
  .keys-endpoint-row, .keys-endpoint-pin {
    transition: background-color .2s ease, backdrop-filter .2s ease;
  }
}
.keys-endpoint-skeleton {
  display: flex;
  align-items: center;
  width: 340px;
  max-width: 100%;
  min-width: 0;
  padding: 9px 10px;
  gap: 12px;
  border-radius: 8px;
}
.keys-endpoints :deep(.pointer-events-none){max-width:min(24rem,calc(100vw - 80px))}
.keys-total{flex-shrink:0;font-size:12px;color:var(--studio-muted);white-space:nowrap;font-variant-numeric:tabular-nums}
.keys-load-more{display:flex;justify-content:center;align-items:center;min-height:32px;color:var(--studio-muted);font-size:12px}.studio-retry{color:var(--tf-console-active-ink);text-decoration:underline;text-underline-offset:3px}
@media(max-width:1400px){.keys-header-controls{flex-basis:100%}}
@media (max-width: 640px) {
  .keys-header-controls { gap: 8px; justify-content: flex-end; }
  .keys-header-search { width: 100%; }
  .keys-header-select { flex: 1; min-width: 0; width: auto; }
  .keys-header-select :deep(.select-trigger) { padding-inline: 5px; }
  .keys-page { --keys-gap: 18px; }
  .keys-summary-actions { gap: 8px; width: 100%; }
  .keys-summary-actions .btn { padding-inline: 9px; }
  .keys-total { margin-right: auto; }
  .keys-summary-actions.is-bulk { gap: 6px; }
  .keys-summary-actions.is-bulk .btn { font-size: 12px; padding-inline: 7px; }
  .keys-select-all { font-size: 12px; }
  .keys-bulk-actions { width: auto; justify-content: flex-start; }
  .keys-endpoints, .keys-endpoint-skeleton { width: 100%; }
  .keys-endpoints :deep(.pointer-events-none) { max-width: 100%; }
}

@media (max-width: 380px) {
  .keys-action-group { font-family: system-ui, sans-serif; }
  .keys-summary-actions.is-bulk .keys-action-group { gap: 5px; }
  .keys-summary-actions.is-bulk .btn { padding-inline: 5px; }
  .keys-summary-actions.is-bulk .btn :deep(svg) { display:none; }
  .key-actions > button { padding-inline: 3px; }
}

.group-picker-trigger {
  @apply flex w-full cursor-pointer items-center justify-between gap-2 rounded-xl border border-gray-200 bg-white px-4 py-2.5 text-left text-sm text-gray-900 transition-all duration-200 hover:border-gray-300 focus:border-primary-500 focus:outline-none focus:ring-2 focus:ring-primary-500/30 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-100 dark:hover:border-dark-500;
}

.keys-recommendations { display: flex; flex-direction: column; gap: 18px; }

.recommended-groups-heading {
  color: var(--studio-ink);
  font-size: 17px;
  font-weight: 600;
  letter-spacing: -.3px;
}

@media(max-width:700px){.recommended-groups-heading{font-size:16px}}

.key-group{min-width:0}
.key-group-trigger{display:flex;align-items:center;gap:6px;width:100%;height:44px;min-width:0;padding:2px 8px;border-radius:8px;background:var(--studio-haze);text-align:left}
.key-group-trigger:hover{background:var(--tf-console-hover)}
.key-group-trigger:focus-visible{outline:2px solid var(--tf-console-active-ink);outline-offset:3px}
.key-card-name{display:flex;align-items:center;gap:8px;min-width:0}
.key-card-name > :deep(svg) { flex-shrink: 0; }
.key-status { flex: none; width: 4px; height: 20px; border-radius: 4px; background: #9ca3af; }
.key-status[data-status="active"] { background: #10b981; }
.key-status[data-status="quota_exhausted"] { background: #f59e0b; }
.key-status[data-status="expired"] { background: #ef4444; }
.key-status, .key-expiry, .key-concurrency { cursor: help; }
.key-expiry { display: inline-flex; }
.key-copy { display:flex; align-items:center; width:min(100%, 196px); gap:8px; color:var(--studio-muted); }
.key-copy .code { flex:1; padding:4px 8px; text-align:center; white-space:nowrap; font-size:13px; letter-spacing:.04em; }
.key-copy:hover, .key-copy:hover .code { color:var(--tf-console-active-ink); }
.key-copy:hover .code { background:var(--tf-console-hover); }
.key-copy.key-copied { color:#10b981; }
@media(max-width:380px) {
  .key-copy { gap:5px; }
  .key-copy .code { padding-inline:3px; letter-spacing:normal; font-size:12px; }
}
.key-group-badge{display:grid;grid-template-columns:14px minmax(0,1fr) auto;align-items:center;flex:1;min-width:0;max-width:100%;column-gap:6px;row-gap:2px;padding:0;background:transparent}
.key-group-badge :deep(>svg){grid-column:1;grid-row:1}
.key-group-badge :deep(.group-badge-name){grid-column:2;grid-row:1;min-width:0}
.key-group-badge :deep(.group-badge-rate){grid-column:3;grid-row:1;white-space:nowrap}
.key-group-badge :deep(.group-badge-peak){grid-column:2 / -1;justify-self:start;max-width:100%;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.key-usage { display: grid; gap: 6px; min-width: 0; font-size: 12px; }
.key-usage-bar, .key-usage-quota {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  column-gap: 6px;
  min-width: 0;
  padding-inline: 8px;
}
.key-usage-bar {
  position: relative;
  isolation: isolate;
  min-height: 26px;
  padding-block: 4px;
  overflow: hidden;
  border-radius: 6px;
  background: var(--studio-haze);
  color: var(--studio-ink);
}
.key-usage-fill {
  position: absolute;
  inset: 0 auto 0 0;
  z-index: -1;
  background: color-mix(in srgb, var(--tf-console-active-ink) 17%, transparent);
}
.key-usage-bar:first-child .key-usage-fill { background: rgb(16 185 129 / 18%); }
.key-usage-amount { margin-left: auto; text-align: right; font-weight: 600; font-variant-numeric: tabular-nums; }
.key-usage-quota { color: var(--studio-muted); }
.key-group-tags{display:flex;flex-wrap:wrap;gap:4px}
.key-group-tags>span{line-height:15px;max-width:100%;white-space:normal;overflow-wrap:anywhere}
.key-group-custom-tag,.key-group-protocol-tag,.key-group-client-tag{display:inline-flex;align-items:center;padding:2px 7px;border-radius:6px;font-size:10px;font-weight:500;cursor:help}
.key-group-custom-tag{background:var(--studio-haze);color:var(--studio-muted)}
.key-group-protocol-tag{@apply bg-blue-50 text-blue-700 dark:bg-blue-900/30 dark:text-blue-300}
.key-group-client-tag{@apply bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300}
.key-group-empty{flex:1;min-width:0;color:var(--studio-muted);font-size:12px}
.recommended-group-name{display:flex;align-items:center;gap:6px;min-width:0}

.keys-group-cap-tag {
  @apply inline-flex flex-none items-center whitespace-nowrap rounded-full bg-purple-100 px-2 py-0.5 text-[10px] font-medium text-purple-700 dark:bg-purple-900/30 dark:text-purple-300;
}

.keys-pricing-link {
  @apply inline-flex flex-none items-center gap-1 rounded-md px-1.5 py-0.5 text-xs font-medium text-gray-400 transition-colors hover:text-primary-600 dark:text-dark-400 dark:hover:text-primary-400;
}

.recommended-group-mini-list {
  display: grid;
  width: 100%;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 220px), 1fr));
  gap: 12px;
}

.recommended-group-mini-card {
  @apply grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-2 text-left text-sm transition-colors;
  padding: 16px;
  border-radius: 12px;
  background: var(--studio-haze);
}

.recommended-group-mini-card:hover {
  background: var(--tf-console-hover);
}

.recommended-group-mini-card:focus-visible {
  outline: 2px solid #8297f5;
  outline-offset: 2px;
}

.group-picker-shell {
  display: flex;
  height: min(76vh, 720px, calc(90vh - 7rem));
  min-height: min(400px, calc(90vh - 7rem));
  min-width: 0;
  flex-direction: column;
  gap: 1rem;
}

.group-picker-tabs {
  display: flex;
  min-width: 0;
  flex-shrink: 0;
  gap: 0.25rem;
  overflow-x: auto;
  border-bottom: 1px solid rgb(229 231 235);
  scrollbar-width: thin;
}

.dark .group-picker-tabs {
  border-bottom-color: rgb(55 65 81);
}

.group-picker-tab {
  @apply inline-flex shrink-0 items-center gap-1.5 border-b-2 border-transparent bg-transparent px-3 py-2 text-sm font-medium text-gray-500 shadow-none transition-colors hover:bg-transparent hover:text-gray-800 dark:bg-transparent dark:text-gray-400 dark:hover:bg-transparent dark:hover:text-gray-200;
}

.group-picker-tab-active {
  @apply border-primary-500 text-primary-700 dark:border-primary-400 dark:text-primary-300;
}

.group-picker-tab-recommended {
  @apply text-amber-700 dark:text-amber-300;
}

.group-picker-tab-recommended.group-picker-tab-active {
  @apply border-amber-500 dark:border-amber-400;
}

.group-picker-scroll {
  min-height: 0;
  flex: 1 1 0%;
  overflow-y: auto;
  overscroll-behavior: contain;
  padding-top: 0.5rem;
  padding-right: 0.85rem;
  padding-bottom: 0.5rem;
  scrollbar-gutter: stable;
  scroll-behavior: smooth;
}

.group-card {
  @apply relative z-0 flex min-h-[92px] w-full items-start rounded-xl border border-gray-200 bg-white p-3 text-left transition-all hover:z-10 hover:-translate-y-0.5 hover:border-primary-400 hover:shadow-md focus:outline-none focus-visible:ring-2 focus-visible:ring-primary-500/40 dark:border-dark-600 dark:bg-dark-800 dark:hover:border-primary-500;
}

.recommendation-note {
  @apply mt-2.5 w-full rounded-lg bg-primary-50/80 px-2.5 py-2 text-left dark:bg-primary-900/20;
}

.recommendation-note-label {
  @apply text-[11px] font-semibold tracking-wide text-amber-800 dark:text-amber-200;
}

.recommendation-note-stars {
  @apply flex shrink-0 items-center gap-px;
}

.recommendation-note-star {
  @apply text-[13px] leading-none;
}

.recommendation-note-text {
  @apply mt-1.5 w-full overflow-hidden text-left text-xs leading-relaxed text-amber-900/80 dark:text-amber-100/80 line-clamp-1;
}

.group-card-selected {
  @apply border-primary-500 bg-primary-50/70 ring-2 ring-primary-500/20 dark:border-primary-400 dark:bg-primary-900/20;
}
</style>
