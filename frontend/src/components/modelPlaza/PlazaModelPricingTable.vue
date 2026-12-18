<template>
  <div class="plaza-pricing-table" :class="{ 'stacked-pricing': stacked }" :style="accentStyle">
    <div v-if="rows.length">
      <table class="token-table w-full table-fixed border-collapse text-sm tabular-nums">
        <colgroup v-if="!stacked">
          <col class="w-[18%]" />
          <col class="w-[12%]" />
          <col class="w-[10%]" />
          <col class="w-[8%]" />
          <col class="w-[8%]" />
          <col class="w-[10%]" />
          <col class="w-[10%]" />
          <col class="w-[9%]" />
          <col class="w-[9%]" />
          <col class="w-[6%]" />
        </colgroup>
        <thead v-if="stacked">
          <tr>
            <th class="model-heading" scope="col">
              {{ t('modelPlaza.table.model') }}
              <span>{{ t('modelPlaza.table.unitPerMillion') }}</span>
            </th>
            <th class="line-heading" aria-hidden="true"></th>
            <th scope="col">{{ t('modelPlaza.table.input') }}</th>
            <th scope="col">{{ t('modelPlaza.table.output') }}</th>
            <th scope="col">{{ t('availableChannels.pricing.cacheWritePrice') }}</th>
            <th scope="col">{{ t('availableChannels.pricing.cacheReadPrice') }}</th>
          </tr>
        </thead>
        <thead v-else>
          <tr
            class="text-xs font-semibold uppercase tracking-wider text-gray-500 dark:text-dark-400"
          >
            <th
              rowspan="3"
              class="border-r border-gray-100 py-2.5 pl-5 pr-4 text-left align-middle dark:border-dark-700/60"
            >
              {{ t('modelPlaza.table.model') }}
            </th>
            <th
              colspan="4"
              class="border-l border-gray-100 pt-2 text-center dark:border-dark-700/60"
            >
              <div class="border-b border-gray-200 pb-2 text-gray-400 dark:border-dark-600 dark:text-dark-500">
                {{ t('modelPlaza.table.officialPrice') }}
                <span class="ml-1 normal-case font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.unitPerMillion') }}</span>
              </div>
            </th>
            <th colspan="4" class="pz-bg border-l border-gray-100 pt-2 text-center dark:border-dark-700/60">
              <div class="pz-title border-b pb-2 font-semibold">
                {{ t('modelPlaza.table.paidPrice') }}
                <span class="pz-unit ml-1 normal-case font-normal">{{ t('modelPlaza.table.unitPerMillion') }}</span>
              </div>
            </th>
            <th
              rowspan="3"
              class="border-l border-gray-100 py-2.5 pl-3 pr-5 text-right align-middle dark:border-dark-700/60"
            >
              {{ t('modelPlaza.table.rate') }}
            </th>
          </tr>
          <tr
            class="text-left text-[11px] font-medium uppercase leading-4 tracking-wide text-gray-400 dark:text-dark-500"
          >
            <th rowspan="2" class="border-l border-gray-100 px-3 py-2 font-medium dark:border-dark-700/60">
              {{ t('modelPlaza.table.input') }}
            </th>
            <th rowspan="2" class="px-3 py-2 font-medium">{{ t('modelPlaza.table.output') }}</th>
            <th colspan="2" class="px-3 py-2 text-center font-medium">{{ t('modelPlaza.table.cache') }}</th>
            <th rowspan="2" class="pz-bg border-l border-gray-100 px-3 py-2 font-medium dark:border-dark-700/60">{{ t('modelPlaza.table.input') }}</th>
            <th rowspan="2" class="pz-bg px-3 py-2 font-medium">{{ t('modelPlaza.table.output') }}</th>
            <th colspan="2" class="pz-bg px-3 py-2 text-center font-medium">{{ t('modelPlaza.table.cache') }}</th>
          </tr>
          <tr class="border-b border-gray-200 text-center text-[10px] font-medium normal-case tracking-wide text-gray-400 dark:border-dark-700 dark:text-dark-500">
            <th class="border-l border-gray-100 px-2 pb-2 font-medium dark:border-dark-700/60">{{ t('modelPlaza.table.cacheWrite') }}</th>
            <th class="px-2 pb-2 font-medium">{{ t('modelPlaza.table.cacheRead') }}</th>
            <th class="pz-bg border-l border-gray-100 px-2 pb-2 font-medium dark:border-dark-700/60">{{ t('modelPlaza.table.cacheWrite') }}</th>
            <th class="pz-bg px-2 pb-2 font-medium">{{ t('modelPlaza.table.cacheRead') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="{ model: m, period, key, line } in rows"
            :key="key"
            :class="stacked ? line : undefined"
            class="border-b border-gray-100 transition-colors last:border-b-0 hover:bg-gray-50/70 dark:border-dark-800 dark:hover:bg-dark-800/50"
          >
            <!-- 模型名 + 非 token 计费模式徽章;分时时段行额外标注时段 -->
            <td v-if="line !== 'paid'" :rowspan="stacked ? 2 : 1" class="model-plaza-table__model-cell border-r border-gray-100 py-2.5 pl-5 pr-4 align-middle dark:border-dark-700/60">
              <div class="flex flex-wrap items-center gap-1.5">
                <span v-if="!stacked" class="model-plaza-table__logo-wrap" aria-hidden="true">
                  <ModelIcon :model="m.platform" size="18px" />
                </span>
                <span class="inline-flex min-w-0 items-center gap-1">
                  <span class="model-plaza-table__name min-w-0 break-words font-medium text-gray-900 dark:text-white">{{ m.name }}</span>
                  <button
                    type="button"
                    class="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded text-gray-500 transition-colors hover:bg-gray-100 hover:text-primary-600 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary-500 dark:text-dark-300 dark:hover:bg-dark-700 dark:hover:text-primary-400"
                    :title="t('modelPlaza.table.copyModelId', { model: m.name })"
                    :aria-label="t('modelPlaza.table.copyModelId', { model: m.name })"
                    @click="copyToClipboard(m.name)"
                  >
                    <Icon name="copy" size="sm" aria-hidden="true" />
                  </button>
                </span>
                <button
                  v-if="hasLongContext(m)"
                  type="button"
                  class="model-plaza-table__long-context-toggle inline-flex items-center rounded-md border px-2 py-1 text-xs font-medium leading-tight transition"
                  :class="isLongContextExpanded(m)
                    ? 'border-primary-500 bg-primary-50 text-primary-700 dark:border-primary-400 dark:bg-primary-500/15 dark:text-primary-300'
                    : 'border-gray-200 text-gray-500 hover:border-gray-300 dark:border-dark-600 dark:text-dark-400 dark:hover:border-dark-500'"
                  :aria-pressed="isLongContextExpanded(m)"
                  @click="toggleLongContext(m)"
                >
                  {{ isLongContextExpanded(m) ? t('modelPlaza.table.closeLongContext') : t('modelPlaza.table.viewLongContext') }}
                </button>
                <div
                  v-if="!stacked && priceTabs(m).length > 1"
                  class="model-plaza-table__price-tabs mt-2 flex gap-1.5"
                  role="tablist"
                >
                  <button
                    v-for="tab in priceTabs(m)"
                    :key="tab.key"
                    type="button"
                    role="tab"
                    class="relative min-w-[88px] flex-none rounded-md border px-2 py-1 text-[10px] font-medium leading-tight whitespace-pre-line transition"
                    :class="activePriceTab(m).key === tab.key
                      ? 'border-primary-500 bg-primary-50 text-primary-700 dark:border-primary-400 dark:bg-primary-500/15 dark:text-primary-300'
                      : 'border-gray-200 text-gray-500 hover:border-gray-300 dark:border-dark-600 dark:text-dark-400 dark:hover:border-dark-500'"
                    :aria-selected="activePriceTab(m).key === tab.key"
                    @click="selectPriceTab(m, tab.key)"
                  >
                    {{ tab.label }}
                    <span
                      v-if="tab.current"
                      class="absolute -right-1.5 -top-2 rounded bg-emerald-500 px-1 py-0.5 text-[8px] leading-none text-white"
                    >
                      • {{ t('modelPlaza.table.current') }}
                    </span>
                  </button>
                </div>
                <div
                  v-if="priceTabs(m).length > 1"
                  class="model-plaza-table__price-select mt-2 w-full"
                  :class="{ 'model-plaza-table__price-select--many': priceTabs(m).length >= 3 }"
                >
                  <Select
                    :model-value="activePriceTab(m).key"
                    :options="priceSelectOptions(m)"
                    :aria-label="t('modelPlaza.table.standard')"
                    :searchable="false"
                    @update:model-value="selectPriceTab(m, String($event))"
                  />
                </div>
                <!-- 分时时段通过模型下方子 Tab 切换 -->
                <span
                  v-if="platform && m.platform !== platform"
                  :class="[
                    'inline-flex items-center rounded-md px-1.5 py-0.5 text-[10px] font-medium',
                    platformBadgeLightClass(m.platform)
                  ]"
                >
                  {{ platformLabel(m.platform) }}
                </span>
                <span
                  v-if="m.long_context_basis === 'marginal'"
                  class="rounded-md bg-gray-100 px-1.5 py-0.5 text-[10px] font-medium text-gray-500 dark:bg-dark-700/70 dark:text-dark-300"
                  :title="t('modelPlaza.table.tierHintMarginal')"
                >
                  {{ t('modelPlaza.table.marginalBadge') }}
                </span>
                <span
                  v-for="([effort, multiplier]) in reasoningEffortMultipliers(m)"
                  :key="effort"
                  class="rounded-md bg-amber-50 px-1.5 py-0.5 text-[10px] font-medium text-amber-700 dark:bg-amber-900/20 dark:text-amber-300"
                  :title="t('modelPlaza.table.reasoningMultiplierHint', { effort, multiplier })"
                  :data-reasoning-effort="effort"
                >
                  {{ t('modelPlaza.table.reasoningMultiplierBadge', { effort, multiplier }) }}
                </span>
              </div>
            </td>

            <th v-if="stacked" scope="row" class="line-label">
              {{ t(line === 'official' ? 'modelPlaza.table.officialShort' : 'modelPlaza.table.paidShort') }}
            </th>
            <!-- 官方参考价不乘倍率；国内模型优先渠道价，其余模型优先官方目录。
                 按视频/按次行量纲不同,官方四列固定显示 - -->
            <template v-if="line !== 'paid' && billingMode(m) === BILLING_MODE_TOKEN">
              <td
                class="border-l border-gray-100 px-3 py-2.5 text-center align-middle font-mono text-xs text-gray-500 dark:border-dark-700/60 dark:text-dark-400"
              >
                {{ officialDisplay(m, 'input_price') }}
              </td>
              <td class="px-3 py-2.5 text-center align-middle font-mono text-xs text-gray-500 dark:text-dark-400">
                {{ officialDisplay(m, 'output_price') }}
              </td>
              <!-- 官方缓存写入:支持有效时长分区，国内模型优先渠道档位价 -->
              <td class="px-3 py-2.5 text-center align-middle">
                <template v-if="hasTierCachePricing(officialIntervals(m)) && isLongContextExpanded(m)">
                  <div
                    v-for="(iv, idx) in (isLongContextExpanded(m) ? officialIntervals(m) : [])"
                    :key="idx"
                    class="py-0.5"
                    :title="t('modelPlaza.table.tierHint')"
                  >
                    <div class="font-sans text-[10px] font-normal text-gray-400 dark:text-dark-500">{{ tierLabel(iv) }}</div>
                    <div class="whitespace-nowrap font-mono text-xs leading-5 text-gray-500 dark:text-dark-400">
                      {{ officialDisplay(m, 'cache_write_price', iv) }}
                    </div>
                    <div
                      v-if="officialIntervalPrice(m, iv, 'cache_write_1h_price') != null"
                      class="whitespace-nowrap font-mono text-xs leading-5 text-gray-500 dark:text-dark-400"
                    >
                      <span class="pz-cache-tag">1h</span>
                    {{ officialDisplay(m, 'cache_write_1h_price', iv) }}
                    </div>
                    <div
                      v-if="officialIntervalPrice(m, iv, 'cache_write_12h_price') != null"
                      class="whitespace-nowrap font-mono text-xs leading-5 text-gray-500 dark:text-dark-400"
                    >
                      <span class="pz-cache-tag">12h</span>
                      {{ officialDisplay(m, 'cache_write_12h_price', iv) }}
                    </div>
                  </div>
                </template>
                <div
                  v-else-if="hasOfficialCache(m)"
                  class="whitespace-nowrap font-mono text-xs leading-5 text-gray-500 dark:text-dark-400"
                >
                  <div>{{ officialDisplay(m, 'cache_write_price') }}</div>
                  <div v-if="officialFor(m, 'cache_write_1h_price') != null">
                    <span class="pz-cache-tag">1h</span>
                    {{ officialDisplay(m, 'cache_write_1h_price') }}
                  </div>
                  <div v-if="officialFor(m, 'cache_write_12h_price') != null">
                    <span class="pz-cache-tag">12h</span>
                    {{ officialDisplay(m, 'cache_write_12h_price') }}
                  </div>
                </div>
                <span v-else class="text-gray-400 dark:text-dark-500">-</span>
              </td>
              <!-- 官方缓存读取 -->
              <td class="px-3 py-2.5 text-center align-middle">
                <template v-if="hasTierCachePricing(officialIntervals(m)) && isLongContextExpanded(m)">
                  <div
                    v-for="(iv, idx) in (isLongContextExpanded(m) ? officialIntervals(m) : [])"
                    :key="idx"
                    class="py-0.5"
                    :title="t('modelPlaza.table.tierHint')"
                  >
                    <div class="font-sans text-[10px] font-normal text-gray-400 dark:text-dark-500">{{ tierLabel(iv) }}</div>
                    <div class="whitespace-nowrap font-mono text-xs leading-5 text-gray-500 dark:text-dark-400">
                      {{ officialDisplay(m, 'cache_read_price', iv) }}
                    </div>
                  </div>
                </template>
                <div
                  v-else-if="hasOfficialCache(m)"
                  class="whitespace-nowrap font-mono text-xs leading-5 text-gray-500 dark:text-dark-400"
                >
                  {{ officialDisplay(m, 'cache_read_price') }}
                </div>
                <span v-else class="text-gray-400 dark:text-dark-500">-</span>
              </td>
            </template>
            <td
              v-else-if="line !== 'paid'"
              colspan="4"
              class="border-l border-gray-100 px-3 py-2.5 text-center align-middle font-mono text-xs text-gray-500 dark:border-dark-700/60 dark:text-dark-400"
            >
              -
            </td>

            <!-- token 计费:输入 / 输出 / 缓存(写入 | 读取) -->
            <template v-if="line !== 'official' && billingMode(m) === BILLING_MODE_TOKEN">
              <td class="pz-cell border-l border-gray-100 px-3 py-2.5 align-middle font-mono font-semibold text-gray-900 dark:border-dark-700/60 dark:text-gray-50">
                {{ paidPerMillion(priceFor(m, 'input_price'), period, currencyFor(m)) }}
                <div
                  v-for="(iv, idx) in (isLongContextExpanded(m) ? tokenIntervals(m) : [])"
                  :key="idx"
                  class="mt-1.5 border-t border-gray-200 pt-1.5 text-xs font-normal dark:border-dark-600"
                >
                  <span class="mr-1 font-sans text-xs text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.longContext') }} {{ tierLabel(iv) }}</span>
                  {{ paidPerMillion(intervalPrice(m, iv, 'input_price'), period, currencyFor(m)) }}
                </div>
              </td>
              <td class="pz-cell px-3 py-2.5 align-middle font-mono font-semibold text-gray-900 dark:text-gray-50">
                {{ paidPerMillion(priceFor(m, 'output_price'), period, currencyFor(m)) }}
                <div
                  v-for="(iv, idx) in (isLongContextExpanded(m) ? tokenIntervals(m) : [])"
                  :key="idx"
                  class="mt-1.5 border-t border-gray-200 pt-1.5 text-xs font-normal dark:border-dark-600"
                >
                  <span class="mr-1 font-sans text-xs text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.longContext') }} {{ tierLabel(iv) }}</span>
                  {{ paidPerMillion(intervalPrice(m, iv, 'output_price'), period, currencyFor(m)) }}
                </div>
              </td>
              <!-- 缓存写入:标准价在上,存在有效时长(如 1h)时在下方再分区展示 -->
              <td class="pz-cell px-3 py-2.5 text-center align-middle">
                <template v-if="hasTierCachePricingForModel(m) && isLongContextExpanded(m)">
                  <div
                    v-for="(iv, idx) in (isLongContextExpanded(m) ? tokenIntervals(m) : [])"
                    :key="idx"
                    class="py-0.5"
                    :title="tierHint(m)"
                  >
                    <div class="font-sans text-[10px] font-normal text-gray-400 dark:text-dark-500">{{ tierLabel(iv) }}</div>
                    <div class="whitespace-nowrap font-mono text-xs leading-5 text-gray-800 dark:text-gray-200">
                      {{ paidPerMillion(intervalPrice(m, iv, 'cache_write_price'), period, currencyFor(m)) }}
                    </div>
                    <div
                      v-if="intervalPrice(m, iv, 'cache_write_1h_price') != null"
                      class="whitespace-nowrap font-mono text-xs leading-5 text-gray-800 dark:text-gray-200"
                    >
                      <span class="pz-cache-tag">1h</span>
                      {{ paidPerMillion(intervalPrice(m, iv, 'cache_write_1h_price'), period, currencyFor(m)) }}
                    </div>
                    <div
                      v-if="intervalPrice(m, iv, 'cache_write_12h_price') != null"
                      class="whitespace-nowrap font-mono text-xs leading-5 text-gray-800 dark:text-gray-200"
                    >
                      <span class="pz-cache-tag">12h</span>
                      {{ paidPerMillion(intervalPrice(m, iv, 'cache_write_12h_price'), period, currencyFor(m)) }}
                    </div>
                  </div>
                </template>
                <div
                  v-else-if="hasCachePricing(m)"
                  class="whitespace-nowrap font-mono text-xs leading-5 text-gray-800 dark:text-gray-200"
                >
                  <div>{{ paidPerMillion(priceFor(m, 'cache_write_price'), period, currencyFor(m)) }}</div>
                  <div v-if="priceFor(m, 'cache_write_1h_price') != null">
                    <span class="pz-cache-tag">1h</span>
                    {{ paidPerMillion(priceFor(m, 'cache_write_1h_price'), period, currencyFor(m)) }}
                  </div>
                  <div v-if="priceFor(m, 'cache_write_12h_price') != null">
                    <span class="pz-cache-tag">12h</span>
                    {{ paidPerMillion(priceFor(m, 'cache_write_12h_price'), period, currencyFor(m)) }}
                  </div>
                </div>
                <span v-else class="text-gray-400 dark:text-dark-500">-</span>
              </td>
              <!-- 缓存读取 -->
              <td class="pz-cell px-3 py-2.5 text-center align-middle">
                <template v-if="hasTierCachePricingForModel(m) && isLongContextExpanded(m)">
                  <div
                    v-for="(iv, idx) in (isLongContextExpanded(m) ? tokenIntervals(m) : [])"
                    :key="idx"
                    class="py-0.5"
                    :title="tierHint(m)"
                  >
                    <div class="font-sans text-[10px] font-normal text-gray-400 dark:text-dark-500">{{ tierLabel(iv) }}</div>
                    <div class="whitespace-nowrap font-mono text-xs leading-5 text-gray-800 dark:text-gray-200">
                      {{ paidPerMillion(intervalPrice(m, iv, 'cache_read_price'), period, currencyFor(m)) }}
                    </div>
                  </div>
                </template>
                <div
                  v-else-if="hasCachePricing(m)"
                  class="whitespace-nowrap font-mono text-xs leading-5 text-gray-800 dark:text-gray-200"
                >
                  {{ paidPerMillion(priceFor(m, 'cache_read_price'), period, currencyFor(m)) }}
                </div>
                <span v-else class="text-gray-400 dark:text-dark-500">-</span>
              </td>
            </template>

            <!-- 按次 / 按视频计费:实付区整体合并,阶梯芯片或单一按次价 -->
            <template v-else-if="line !== 'official'">
              <td colspan="4" class="pz-cell border-l border-gray-100 px-3 py-2.5 align-middle dark:border-dark-700/60">
                <div
                  v-if="requestIntervals(m).length"
                  class="flex flex-wrap items-center justify-center gap-1.5"
                >
                  <span
                    v-for="(tier, idx) in requestTiers(m)"
                    :key="idx"
                    class="inline-flex items-center gap-1 rounded-md bg-gray-100 px-2 py-0.5 font-mono text-xs text-gray-800 dark:bg-dark-700/60 dark:text-gray-200"
                  >
                    <span class="font-sans text-gray-400 dark:text-dark-500">{{ tier.label }}</span>
                    {{ paidRequestPrice(m, tier.price, currencyFor(m), period)
                    }}<span class="font-sans text-gray-400 dark:text-dark-500">{{ perUnitSuffix(m) }}</span>
                  </span>
                </div>
                <template v-else-if="m.pricing?.per_request_price != null">
                  <span class="font-mono font-semibold text-gray-900 dark:text-gray-50">
                    {{ paidRequestPrice(m, m.pricing.per_request_price, currencyFor(m), period) }}
                  </span>
                  <span class="ml-1 text-xs text-gray-400 dark:text-dark-500">{{ perUnitSuffix(m) }}</span>
                </template>
                <span v-else class="text-gray-400 dark:text-dark-500">-</span>
              </td>
            </template>

            <!-- 折扣倍率(分时时段行展示 生效倍率×时段倍率;专属倍率划线展示原倍率) -->
            <td
              v-if="!stacked"
              class="border-l border-gray-100 py-2.5 pl-3 pr-5 text-right align-middle font-mono text-xs dark:border-dark-700/60"
            >
              <span
                v-if="period"
                class="font-bold text-primary-600 dark:text-primary-400"
                :title="t('modelPlaza.table.timePricingRateHint', { rate: effectiveRate, multiplier: period.multiplier })"
                >{{ periodRate(period) }}x</span
              >
              <span
                v-else-if="usesIndependentMediaRate(m)"
                class="font-bold text-gray-700 dark:text-gray-300"
                >{{ requestRate(m) }}x</span
              >
              <template v-else-if="hasCustomRate">
                <span class="mr-1 text-gray-400 line-through dark:text-dark-500">{{ rateMultiplier }}x</span>
                <span class="font-bold text-primary-600 dark:text-primary-400">{{ effectiveRate }}x</span>
              </template>
              <span v-else class="font-bold text-gray-700 dark:text-gray-300">{{ effectiveRate }}x</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- 图片和视频只有按分辨率的实付单价。 -->
    <div
      v-for="{ type, models: mediaModels, columns } in mediaTables"
      :key="type"
      class="media-pricing"
      :class="{ 'mt-2 border-t border-gray-100 pt-2 dark:border-dark-700/60': rows.length || type === 'video' }"
    >
      <table class="w-full table-fixed border-collapse text-sm tabular-nums" :style="stacked ? { '--resolution-count': columns.length } : undefined">
        <thead>
          <tr class="border-b border-gray-200 text-xs font-semibold uppercase tracking-wider text-gray-500 dark:border-dark-700 dark:text-dark-400">
            <th scope="col" class="py-2.5 pl-5 pr-4 text-left">{{ t('modelPlaza.table.model') }}</th>
            <th
              v-for="col in columns"
              :key="col"
              scope="col"
              class="pz-bg px-3 py-2.5 text-center font-medium"
            >
              {{ col }}
            </th>
            <th v-if="!stacked" class="border-l border-gray-100 py-2.5 pl-3 pr-5 text-right dark:border-dark-700/60">
              {{ t('modelPlaza.table.rate') }}
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="m in mediaModels"
            :key="`${m.platform}:${m.name}`"
            class="border-b border-gray-100 transition-colors last:border-b-0 hover:bg-gray-50/70 dark:border-dark-800 dark:hover:bg-dark-800/50"
          >
            <td class="py-2.5 pl-5 pr-4 align-middle">
              <div class="flex flex-wrap items-center gap-1.5">
                <span v-if="!stacked" class="model-plaza-table__logo-wrap" aria-hidden="true">
                  <ModelIcon :model="m.platform" size="18px" />
                </span>
                <span class="model-plaza-table__name font-medium text-gray-900 dark:text-white">{{ m.name }}</span>
                <span
                  v-if="platform && m.platform !== platform"
                  :class="[
                    'inline-flex items-center rounded-md px-1.5 py-0.5 text-[10px] font-medium',
                    platformBadgeLightClass(m.platform)
                  ]"
                >
                  {{ platformLabel(m.platform) }}
                </span>
              </div>
            </td>
            <td
              v-for="col in columns"
              :key="col"
              class="pz-cell px-3 py-2.5 text-center align-middle"
            >
              <span class="whitespace-nowrap font-mono text-xs text-gray-800 dark:text-gray-200">
                {{ mediaPriceFor(m, col) }}
              </span>
            </td>
            <td v-if="!stacked" class="border-l border-gray-100 py-2.5 pl-3 pr-5 text-right align-middle font-mono text-xs dark:border-dark-700/60">
              <span
                v-if="usesIndependentMediaRate(m)"
                class="font-bold text-gray-700 dark:text-gray-300"
                >{{ requestRate(m) }}x</span
              >
              <template v-else-if="hasCustomRate">
                <span class="mr-1 text-gray-400 line-through dark:text-dark-500">{{ rateMultiplier }}x</span>
                <span class="font-bold text-primary-600 dark:text-primary-400">{{ effectiveRate }}x</span>
              </template>
              <span v-else class="font-bold text-gray-700 dark:text-gray-300">{{ effectiveRate }}x</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import Decimal from 'decimal.js'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import { formatScaled } from '@/utils/pricing'
import ModelIcon from '@/components/common/ModelIcon.vue'
import Select from '@/components/common/Select.vue'
import { platformAccentColor, platformBadgeLightClass, platformLabel } from '@/utils/platformColors'
import {
  BILLING_MODE_TOKEN,
  BILLING_MODE_IMAGE,
  BILLING_MODE_VIDEO,
  REASONING_EFFORT_LEVELS,
  type BillingMode
} from '@/constants/channel'
import type { PlazaModel, PlazaPrice, PlazaPricingInterval, PlazaTimePricingPeriod } from '@/api/modelPlaza'
function reasoningEffortMultipliers(model: PlazaModel): [string, number][] {
  const multipliers = model.pricing?.reasoning_effort_multipliers
  return REASONING_EFFORT_LEVELS.flatMap(effort => {
    const multiplier = multipliers?.[effort]
    return typeof multiplier === 'number' && Number.isFinite(multiplier) && multiplier > 0
      ? [[effort, multiplier] as [string, number]]
      : []
  })
}

const props = withDefaults(defineProps<{
  models: PlazaModel[]
  /** 分组平台;实付分区底色随平台着色,未知平台回退品牌青。 */
  platform?: string
  /** 分组默认倍率。 */
  rateMultiplier: number
  /** 用户专属倍率;与默认不同,实付价按此计算并划线展示原倍率。 */
  userRateMultiplier?: number | null
  /** 生图独立倍率:true 时图片计费模型的实付倍率取 imageRateMultiplier,不取分组/专属倍率。 */
  imageRateIndependent?: boolean
  imageRateMultiplier?: number | null
  /** 视频独立倍率开启时，覆盖分组/用户专属倍率，与后端视频计费保持一致。 */
  videoRateIndependent?: boolean
  videoRateMultiplier?: number | null
  /**
   * 高峰窗口描述(含倍率与服务器时区标注),空串/缺省 = 分组未启用高峰。
   * 表格所有价格均为不含高峰因子的口径,该窗口仅用于分时时段行的 tooltip 披露:
   * 与高峰重叠的部分实付还会再乘高峰倍率。
   */
  peakWindow?: string
  peakRateMultiplier?: number | null
  /** 密钥弹窗中每个模型共享一组价格列。 */
  stacked?: boolean
}>(), {
  platform: '',
  userRateMultiplier: null,
  imageRateIndependent: false,
  imageRateMultiplier: null,
  videoRateIndependent: false,
  videoRateMultiplier: null,
  peakWindow: '',
  peakRateMultiplier: null,
  stacked: false
})

const { t } = useI18n()
const { copyToClipboard } = useClipboard()

/** 实付分区只从平台拿一个主色,浅底/标题/下划线全部由 scoped CSS 用 color-mix 派生。 */
const accentStyle = computed(() => ({ '--plaza-accent': platformAccentColor(props.platform ?? '') }))

const PER_MILLION = 1_000_000

/**
 * 展示顺序:
 * 1. token 计费的排在前,按图/按次计费的沉到末尾——它们的官方 token 价与实付的按张/按次价不同量纲,混排无意义;
 * 2. 组内按官方输出价从高到低,无官方价的排最后;
 * 3. 同价按名称降序(新版本号在前,如 gpt-5.6 先于 gpt-5.5)。
 */
const sortedModels = computed(() => {
  return [...props.models].sort((a, b) => {
    const ta = billingMode(a) === BILLING_MODE_TOKEN
    const tb = billingMode(b) === BILLING_MODE_TOKEN
    if (ta !== tb) return ta ? -1 : 1
    const pa = a.official_pricing?.output_price ?? null
    const pb = b.official_pricing?.output_price ?? null
    if (pa != null && pb != null && pa !== pb) {
      try {
        return Number(pb) - Number(pa)
      } catch {
        return 0
      }
    }
    if (pa != null && pb == null) return -1
    if (pa == null && pb != null) return 1
    return b.name.localeCompare(a.name)
  })
})

const effectiveRate = computed(() => props.userRateMultiplier ?? props.rateMultiplier)
const hasCustomRate = computed(
  () => props.userRateMultiplier != null && props.userRateMultiplier !== props.rateMultiplier
)

function billingMode(m: PlazaModel): BillingMode {
  return (m.pricing?.billing_mode || BILLING_MODE_TOKEN) as BillingMode
}

/** 价格统一保底 2 位小数,更长的有效小数原样保留。 */
const MIN_DECIMALS = 2

const selectedPriceTabs = ref<Record<string, string>>({})
const expandedLongContext = ref<Record<string, boolean>>({})

type PriceTab = { key: string; label: string; selectLabel: string; period: PlazaTimePricingPeriod | null; current: boolean }

/** 模型广场并排显示，密钥弹窗上下对照，两处共用定价和时段选择。 */
const rows = computed(() => {
  const lines = props.stacked ? ['official', 'paid'] : ['combined']
  return sortedModels.value.flatMap((model) => {
    const mode = billingMode(model)
    if (mode === BILLING_MODE_IMAGE || mode === BILLING_MODE_VIDEO) return []
    const period = activePriceTab(model).period
    return lines.map((line) => ({ model, period, line, key: `${modelKey(model)}:${line}` }))
  })
})

const mediaTables = computed(() =>
  [BILLING_MODE_IMAGE, BILLING_MODE_VIDEO].flatMap((type) => {
    const models = sortedModels.value.filter((model) => billingMode(model) === type)
    return models.length ? [{ type, models, columns: mediaColumnLabels(models) }] : []
  })
)

function mediaColumnLabels(models: PlazaModel[]): string[] {
  const labels: string[] = []
  for (const m of models) {
    for (const iv of requestIntervals(m)) {
      const label = tierLabel(iv)
      if (!labels.includes(label)) labels.push(label)
    }
  }
  // 渠道定价未设置分辨率档位时,表头显示"所有分辨率",整列展示单价
  if (labels.length === 0) return [t('modelPlaza.table.allResolutions')]
  return labels
}

/** 指定分辨率列的单价:找到该档位的按次价并乘生效倍率;未设档位时整列展示单价。 */
function mediaPriceFor(m: PlazaModel, column: string): string {
  const intervals = requestIntervals(m)
  if (intervals.length === 0) {
    if (m.pricing?.per_request_price == null) return '-'
    return `${paidRequestPrice(m, m.pricing.per_request_price, currencyFor(m))}${perUnitSuffix(m)}`
  }
  const interval = intervals.find((iv) => tierLabel(iv) === column)
  if (!interval || interval.per_request_price == null) return '-'
  return `${paidRequestPrice(m, interval.per_request_price, currencyFor(m))}${perUnitSuffix(m)}`
}

/** 时段行的生效倍率 = 生效倍率 × 时段倍率(去掉浮点噪声)。 */
function periodRate(period: PlazaTimePricingPeriod): string {
  return new Decimal(effectiveRate.value).mul(period.multiplier).toString()
}

function modelKey(m: PlazaModel): string {
  return `${m.platform}:${m.name}`
}

function priceTabs(m: PlazaModel): PriceTab[] {
  const schedule = m.time_pricing
  const periods = schedule?.periods ?? []
  if (periods.length === 0) return [{ key: 'standard', label: t('modelPlaza.table.standard'), selectLabel: t('modelPlaza.table.standard'), period: null, current: true }]
  const current = periods.find((period) => isCurrentPeriod(period.start_time, period.end_time, schedule?.weekdays_only))
  return [
    { key: 'standard', label: t('modelPlaza.table.standard'), selectLabel: t('modelPlaza.table.standard'), period: null, current: !current },
    ...periods.map((period, index) => ({
      key: `period-${index}`,
      label: `${schedule?.weekdays_only ? `${t('modelPlaza.table.timePricingWeekdays')} ` : ''}${formatPeriodLabel(period.start_time, period.end_time)}`,
      selectLabel: `${schedule?.weekdays_only ? `${t('modelPlaza.table.timePricingWeekdays')} ` : ''}${formatPeriodLabel(period.start_time, period.end_time).replace(/\n/g, ' ')}`,
      period,
      current: period === current,
    })),
  ]
}

function activePriceTab(m: PlazaModel): PriceTab {
  const tabs = priceTabs(m)
  const selected = selectedPriceTabs.value[modelKey(m)]
  return tabs.find((tab) => tab.key === selected) ?? tabs.find((tab) => tab.current) ?? tabs[0]
}

function selectPriceTab(m: PlazaModel, key: string): void {
  selectedPriceTabs.value[modelKey(m)] = key
}

function hasLongContext(m: PlazaModel): boolean {
  return tokenIntervals(m).length > 0 || officialIntervals(m).length > 0
}

function isLongContextExpanded(m: PlazaModel): boolean {
  return expandedLongContext.value[modelKey(m)] === true
}

function toggleLongContext(m: PlazaModel): void {
  const key = modelKey(m)
  expandedLongContext.value[key] = !expandedLongContext.value[key]
}

function formatPeriodLabel(start: string, end: string): string {
  const startDate = periodDatePart(start)
  const endDate = periodDatePart(end)
  const startTime = periodTimePart(start)
  const endTime = periodTimePart(end)
  if (startDate && endDate && startDate === endDate) return `${startDate}\n${startTime}–${endTime}`
  if (startDate || endDate) return `${periodDisplayPart(start)}\n–\n${periodDisplayPart(end)}`
  return `${startTime}\n${t('modelPlaza.table.to')}\n${endTime}`
}

function periodDisplayPart(value: string): string {
  const date = periodDatePart(value)
  const time = periodTimePart(value)
  return date ? `${date} ${time}` : time
}

function periodDatePart(value: string): string {
  const match = value.trim().match(/^(\d{4})[-/](\d{1,2})[-/](\d{1,2})/)
  return match ? `${match[2].padStart(2, '0')}-${match[3].padStart(2, '0')}` : ''
}

function periodTimePart(value: string): string {
  const match = value.trim().match(/(?:T|\s|^)(\d{1,2}:\d{2})/)
  return match ? match[1].padStart(5, '0') : value.trim()
}

function priceSelectOptions(m: PlazaModel) {
  return priceTabs(m).map((tab) => ({
    value: tab.key,
    label: `${tab.selectLabel}${tab.current ? ` · ${t('modelPlaza.table.current')}` : ''}`,
  }))
}

function isCurrentPeriod(start: string, end: string, weekdaysOnly = false): boolean {
  const parts = new Intl.DateTimeFormat('en-US', {
    timeZone: 'Asia/Shanghai', weekday: 'short', hour: '2-digit', minute: '2-digit', hour12: false,
  }).formatToParts(new Date())
  const weekday = parts.find((part) => part.type === 'weekday')?.value
  if (weekdaysOnly && (weekday === 'Sat' || weekday === 'Sun')) return false
  const current = Number(parts.find((part) => part.type === 'hour')?.value ?? 0) % 24 * 60
    + Number(parts.find((part) => part.type === 'minute')?.value ?? 0)
  const from = timeToMinutes(start)
  const to = timeToMinutes(end)
  if (from == null || to == null || from === to) return false
  return from < to ? current >= from && current < to : current >= from || current < to
}

function timeToMinutes(value: string): number | null {
  const match = value.trim().match(/^(\d{1,2}):(\d{2})/)
  if (!match) return null
  const hour = Number(match[1]); const minute = Number(match[2])
  return hour < 24 && minute < 60 ? hour * 60 + minute : null
}

/** 实付价 = 渠道单价 × 生效倍率(时段行再乘时段倍率),按 $/1M token 展示。 */
type PricingField = 'input_price' | 'output_price' | 'cache_write_price' | 'cache_write_1h_price' | 'cache_write_12h_price' | 'cache_read_price'

function priceFor(m: PlazaModel, field: PricingField): PlazaPrice | null {
  return m.pricing?.[field] ?? m.official_pricing?.[field] ?? null
}

function intervalPrice(m: PlazaModel, interval: PlazaPricingInterval, field: PricingField): PlazaPrice | null {
  if (interval[field] != null) return interval[field]
  const official = officialIntervals(m).find((candidate) => candidate.tier_label === interval.tier_label)
  return official?.[field] ?? null
}

function sameInterval(a: PlazaPricingInterval, b: PlazaPricingInterval): boolean {
  return (Boolean(a.tier_label) && a.tier_label === b.tier_label)
    || (a.min_tokens === b.min_tokens && a.max_tokens === b.max_tokens)
}

/** 国内模型的参考价优先取渠道配置；目录回退价保留 USD，避免将目录美元价标为人民币。 */
function officialReference(m: PlazaModel, field: PricingField, interval?: PlazaPricingInterval): {
  value: PlazaPrice | null
  currency: 'USD' | 'CNY'
} {
  const channel = interval
    ? tokenIntervals(m).find((candidate) => sameInterval(candidate, interval))?.[field]
    : m.pricing?.[field]
  const catalog = interval
    ? m.official_pricing?.intervals?.find((candidate) => sameInterval(candidate, interval))?.[field]
    : m.official_pricing?.[field]
  const currency = currencyFor(m)
  if (channel != null && (currency === 'CNY' || catalog == null)) {
    return { value: channel, currency }
  }
  return { value: catalog ?? null, currency: 'USD' }
}

function officialFor(m: PlazaModel, field: PricingField): PlazaPrice | null {
  return officialReference(m, field).value
}

function officialIntervalPrice(m: PlazaModel, interval: PlazaPricingInterval, field: PricingField): PlazaPrice | null {
  return officialReference(m, field, interval).value
}

function officialDisplay(m: PlazaModel, field: PricingField, interval?: PlazaPricingInterval): string {
  const { value, currency } = officialReference(m, field, interval)
  return official(value, currency)
}

function currencyFor(m: PlazaModel): 'USD' | 'CNY' {
  const identity = `${m.platform} ${m.name}`.toLowerCase()
  return /deepseek|glm|kimi|moonshot|minimax|doubao|zhipu|qwen|qwq|dashscope|hunyuan|ernie|baidu/.test(identity) ? 'CNY' : 'USD'
}

function currencySymbol(currency: 'USD' | 'CNY'): string {
  return currency === 'CNY' ? '¥' : '$'
}

function paidPerMillion(value: PlazaPrice | null | undefined, period: PlazaTimePricingPeriod | null = null, currency: 'USD' | 'CNY' = 'USD'): string {
  if (value == null) return '-'
  const rate = period ? periodRate(period) : effectiveRate.value
  return `${currencySymbol(currency)}${formatScaled(value, PER_MILLION, MIN_DECIMALS, rate).replace(/^\$/, '')}`
}

/** 图片和视频分别使用对应的独立倍率开关。 */
function usesIndependentMediaRate(m: PlazaModel): boolean {
  return (billingMode(m) === BILLING_MODE_IMAGE && props.imageRateIndependent === true) ||
    (billingMode(m) === BILLING_MODE_VIDEO && props.videoRateIndependent === true)
}

/** 非 token 行的生效倍率。图片和视频可分别覆盖通用倍率；视频倍率不为负。 */
function requestRate(m: PlazaModel): number {
  if (billingMode(m) === BILLING_MODE_VIDEO && props.videoRateIndependent === true) {
    return Math.max(0, props.videoRateMultiplier ?? 1)
  }
  return billingMode(m) === BILLING_MODE_IMAGE && props.imageRateIndependent === true
    ? (props.imageRateMultiplier ?? 1)
    : effectiveRate.value
}

/** 按次 / 按图片 / 按视频单价（乘该行生效倍率，不换算 1M）。国内模型用人民币符号。 */
function paidRequestPrice(m: PlazaModel, value: PlazaPrice | null | undefined, currency: 'USD' | 'CNY' = 'USD', period?: PlazaTimePricingPeriod | null): string {
  if (value == null) return '-'
  const rate = period ? periodRate(period) : requestRate(m)
  return `${currencySymbol(currency)}${formatScaled(value, 1, MIN_DECIMALS, rate).replace(/^\$/, '')}`
}

/** 官方参考价不乘倍率。 */
function official(value: PlazaPrice | null | undefined, currency: 'USD' | 'CNY' = 'USD'): string {
  if (value == null) return '-'
  return `${currencySymbol(currency)}${formatScaled(value, PER_MILLION, MIN_DECIMALS).replace(/^\$/, '')}`
}

/** 非 token 计费的单位后缀:按图片 → “/ 张”,视频 → “/ 秒”,按次 → “/ 次”。 */
function perUnitSuffix(m: PlazaModel): string {
  const mode = billingMode(m)
  if (mode === BILLING_MODE_IMAGE) return t('modelPlaza.table.perUnitImage')
  if (mode === BILLING_MODE_VIDEO) return t('modelPlaza.table.perUnitVideo')
  return t('modelPlaza.table.perUnitRequest')
}

function hasCachePricing(m: PlazaModel): boolean {
  return priceFor(m, 'cache_write_price') != null
    || priceFor(m, 'cache_write_1h_price') != null
    || priceFor(m, 'cache_write_12h_price') != null
    || priceFor(m, 'cache_read_price') != null
    || tokenIntervals(m).some((iv) => iv.cache_write_price != null || iv.cache_write_1h_price != null || iv.cache_write_12h_price != null || iv.cache_read_price != null)
}

function hasOfficialCache(m: PlazaModel): boolean {
  return officialFor(m, 'cache_write_price') != null
    || officialFor(m, 'cache_write_1h_price') != null
    || officialFor(m, 'cache_write_12h_price') != null
    || officialFor(m, 'cache_read_price') != null
}

/** 上下文档位按下限升序展示(后端已升序,此处兜底)。 */
function sortByContext(intervals: PlazaPricingInterval[]): PlazaPricingInterval[] {
  return [...intervals].sort((a, b) => a.min_tokens - b.min_tokens)
}

/** 只展示渠道配置的档位；国内模型优先渠道阶梯，其他模型优先匹配的目录阶梯。 */
function officialIntervals(m: PlazaModel): PlazaPricingInterval[] {
  const channel = tokenIntervals(m)
  if (channel.length === 0) return []
  if (currencyFor(m) === 'CNY') return channel
  const official = sortByContext(m.official_pricing?.intervals ?? [])
  if (official.length === 0) return channel
  return official.filter((officialInterval) => channel.some((configured) => sameInterval(configured, officialInterval)))
}

/** 任一档带缓存价才按档渲染缓存列;否则沿用平价的写入/读取两行。 */
function hasTierCachePricing(intervals: PlazaPricingInterval[]): boolean {
  return intervals.some((iv) =>
    iv.cache_write_price != null || iv.cache_write_1h_price != null || iv.cache_write_12h_price != null || iv.cache_read_price != null ||
    iv.cache_write_multiplier != null || iv.cache_read_multiplier != null
  )
}

function hasTierCachePricingForModel(m: PlazaModel): boolean {
  return tokenIntervals(m).some((iv) => intervalPrice(m, iv, 'cache_write_price') != null
    || intervalPrice(m, iv, 'cache_write_1h_price') != null
    || intervalPrice(m, iv, 'cache_write_12h_price') != null
    || intervalPrice(m, iv, 'cache_read_price') != null)
}

/** 档位说明:整单按档计价,或(平台旧规则)仅超出部分按档计价。 */
function tierHint(m: PlazaModel): string {
  return m.long_context_basis === 'marginal'
    ? t('modelPlaza.table.tierHintMarginal')
    : t('modelPlaza.table.tierHint')
}
/** 按次/按图模式的阶梯定价(仅保留配了按次价的档位)。 */
function requestIntervals(m: PlazaModel): PlazaPricingInterval[] {
  return (m.pricing?.intervals ?? []).filter((iv) => iv.per_request_price != null)
}

function requestTiers(m: PlazaModel) {
  const tiers = requestIntervals(m).map(iv => ({ label: tierLabel(iv), price: iv.per_request_price }))
  if (m.pricing?.per_request_price != null) {
    tiers.unshift({ label: t('modelPlaza.table.defaultPrice'), price: m.pricing.per_request_price })
  }
  return tiers
}

/** token 模式的整单上下文档位；后端不会在此契约中输出边际计价规则。 */
function tokenIntervals(m: PlazaModel): PlazaPricingInterval[] {
  if (billingMode(m) !== BILLING_MODE_TOKEN || !m.pricing) return []
  const intervals = m.pricing.intervals ?? []
  return sortByContext(intervals)
    .map((iv) => resolvePlazaIntervalPrices(iv, m.pricing!))
    .filter((iv) =>
      iv.input_price != null
      || iv.output_price != null
      || iv.cache_write_price != null
      || iv.cache_write_1h_price != null
      || iv.cache_write_12h_price != null
      || iv.cache_read_price != null
    )
}

/** Resolve tier multipliers using decimal arithmetic to preserve the price digits received from the API. */
function resolvePlazaIntervalPrices(
  interval: PlazaPricingInterval,
  base: NonNullable<PlazaModel['pricing']>,
): PlazaPricingInterval {
  const resolve = (absolute: PlazaPrice | null | undefined, multiplier: number | null | undefined, fallback: PlazaPrice | null | undefined) => {
    if (absolute != null) return absolute
    if (fallback == null) return null
    try {
      return new Decimal(fallback).mul(multiplier ?? 1).toString()
    } catch {
      return null
    }
  }
  return {
    ...interval,
    input_price: resolve(interval.input_price, interval.input_multiplier, base.input_price),
    output_price: resolve(interval.output_price, interval.output_multiplier, base.output_price),
    cache_write_price: resolve(interval.cache_write_price, interval.cache_write_multiplier, base.cache_write_price),
    cache_write_1h_price: interval.cache_write_1h_price ?? interval.cache_write_price
      ?? resolve(null, interval.cache_write_multiplier, base.cache_write_1h_price),
    cache_write_12h_price: interval.cache_write_12h_price ?? (base.cache_write_12h_price == null
      ? null
      : interval.cache_write_price ?? resolve(null, interval.cache_write_multiplier, base.cache_write_12h_price)),
    cache_read_price: resolve(interval.cache_read_price, interval.cache_read_multiplier, base.cache_read_price),
  }
}

/**
 * 档位标签:优先后端/管理员给出的 tier_label,否则按区间生成统一形态——
 * 有上限为「≤上限」,末档为「>下限」;档位升序排列,相邻的 ≤100K / ≤200K 即表示 (100K,200K]。
 */
function tierLabel(iv: PlazaPricingInterval): string {
  if (iv.tier_label) return iv.tier_label
  const { min_tokens: min, max_tokens: max } = iv
  return max == null ? `>${formatTokenCount(min)}` : `≤${formatTokenCount(max)}`
}

function formatTokenCount(n: number): string {
  if (n >= 1_000_000) return `${trimZero(n / 1_000_000)}M`
  if (n >= 1_000) return `${trimZero(n / 1_000)}K`
  return String(n)
}

function trimZero(n: number): string {
  return String(Math.round(n * 100) / 100)
}
</script>

<style scoped>
/* 实付分区配色统一从 --plaza-accent(平台主色)派生,新增平台无需扩展样式 */
.plaza-pricing-table {
  --pz-title: color-mix(in srgb, var(--plaza-accent) 88%, black);
  --pz-bg: color-mix(in srgb, var(--plaza-accent) 7%, transparent);
  --pz-bg-hover: color-mix(in srgb, var(--plaza-accent) 13%, transparent);
}

.model-plaza-table__name {
  display: block;
  min-width: 0;
  max-width: 100%;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  /* 名称过长时隐藏开头、保留尾部(版本号/日期在尾部更有关别价值) */
  direction: rtl;
  text-align: left;
}

.model-plaza-table__logo-wrap {
  display: inline-grid;
  width: 30px;
  height: 30px;
  flex: none;
  place-items: center;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  background: #fff;
  box-shadow: 0 1px 2px rgb(0 0 0 / 8%);
}

.model-plaza-table__price-tabs {
  max-width: 100%;
  overflow: hidden;
}

.model-plaza-table__model-cell {
  container-type: inline-size;
}

.model-plaza-table__price-select {
  display: none;
}

@media (max-width: 640px) {
  .model-plaza-table__price-tabs {
    display: none;
  }

  .model-plaza-table__price-select {
    display: block;
  }
}

@container (max-width: 300px) {
  .model-plaza-table__price-tabs--many {
    display: none;
  }

  .model-plaza-table__price-select--many {
    display: block;
  }
}

.dark .plaza-pricing-table {
  --pz-title: color-mix(in srgb, var(--plaza-accent) 70%, white);
  --pz-bg: color-mix(in srgb, var(--plaza-accent) 6%, transparent);
  --pz-bg-hover: color-mix(in srgb, var(--plaza-accent) 10%, transparent);
}

.pz-bg,
.pz-cell {
  background-color: var(--pz-bg);
}

.pz-cell {
  transition: background-color 150ms cubic-bezier(0.4, 0, 0.2, 1);
}

tbody tr:hover .pz-cell {
  background-color: var(--pz-bg-hover);
}

.pz-title {
  /* color-mix 不可用的老浏览器回退为平台原色 */
  color: var(--plaza-accent);
  color: var(--pz-title);
  border-color: color-mix(in srgb, var(--pz-title) 30%, transparent);
}

.pz-unit {
  color: color-mix(in srgb, var(--pz-title) 62%, transparent);
}

/* 缓存写入列的有效时长(如 1h)小标签 */
.pz-cache-tag {
  @apply mr-1 inline-block rounded bg-gray-100 px-1 font-sans text-[10px] font-medium leading-4 text-gray-500 dark:bg-dark-700 dark:text-dark-300;
}

/* 弹窗只有正文滚动，表头跟随正文固定。 */
.plaza-pricing-table.stacked-pricing {
  --pz-bg: color-mix(in srgb, var(--key-form-ink) 3.5%, transparent);
  --pz-bg-hover: var(--pz-bg);
  overflow-wrap: anywhere;
}
.stacked-pricing thead {
  position: sticky;
  top: 0;
  z-index: 1;
  background: var(--key-form-field);
  color: var(--key-form-muted);
}
.stacked-pricing thead th {
  padding: 10px 4px;
  font-size: 12px;
  font-weight: 500;
  text-align: center;
}
.stacked-pricing thead .model-heading {
  width: 34%;
  text-align: left;
  padding-left: 12px;
  border-radius: 10px 0 0 10px;
}
.model-heading span { margin-left: 6px; font-size: 11px; font-weight: 400; }
.line-heading { width: 48px; }
.stacked-pricing thead th:last-child { border-radius: 0 10px 10px 0; }
.stacked-pricing tbody tr { background: transparent; border-color: var(--key-form-line); }
.stacked-pricing tr.official { border-bottom: 0; }
.stacked-pricing td, .line-label {
  padding: 7px 4px;
  border: 0;
  text-align: center;
}
.line-label { font-size: 11px; font-weight: 500; color: var(--key-form-muted); }
.paid .line-label { background: var(--pz-bg); color: var(--key-form-ink); }
.stacked-pricing td.model-plaza-table__model-cell {
  padding: 12px;
  text-align: left;
  border-right: 1px solid var(--key-form-line);
}
.stacked-pricing .model-plaza-table__name {
  white-space: normal;
  overflow: visible;
  direction: ltr;
  color: var(--key-form-ink);
}
.stacked-pricing .whitespace-nowrap { white-space: normal; }
.stacked-pricing .model-plaza-table__price-select { display: block; min-width: 0; }
.stacked-pricing .media-pricing { overflow-x: auto; scrollbar-width: thin; }
.stacked-pricing .media-pricing table {
  min-width: calc(132px + var(--resolution-count) * 100px);
}
.stacked-pricing .media-pricing :is(th,td):first-child {
  width: max(132px, min(34%, 100% - var(--resolution-count) * 100px));
  text-align: left;
  padding: 12px;
}
.stacked-pricing .media-pricing td:first-child { border-right: 1px solid var(--key-form-line); }
.stacked-pricing .media-pricing .pz-cell { overflow-wrap: normal; }
@media (max-width: 760px) {
  .stacked-pricing .token-table, .stacked-pricing .token-table :is(thead,tbody) { display: block; }
  .stacked-pricing .token-table tr {
    display: grid;
    grid-template-columns: 36px repeat(4, minmax(0, 1fr));
    align-items: center;
  }
  .stacked-pricing thead .model-heading, .stacked-pricing td.model-plaza-table__model-cell {
    width: auto;
    grid-column: 1 / -1;
    padding: 10px 6px 4px;
    border: 0;
  }
  .stacked-pricing thead .model-heading { padding: 6px 6px 0; border-radius: 8px 8px 0 0; }
  .stacked-pricing thead th, .stacked-pricing td, .line-label { padding: 6px 1px; }
  .stacked-pricing thead th { font-size: 11px; }
  .stacked-pricing .line-heading { width: auto; }
  .stacked-pricing td[colspan] { grid-column: 2 / -1; }
  .stacked-pricing tr.paid { background: var(--pz-bg); }
  .stacked-pricing .paid > *, .stacked-pricing .paid:hover .pz-cell { background: transparent; }
  .stacked-pricing .media-pricing :is(th,td):first-child { padding-inline: 8px; }
  .stacked-pricing .media-pricing td:first-child {
    position: sticky;
    left: 0;
    background: var(--key-form-surface);
  }
  .stacked-pricing .media-pricing th:first-child {
    position: sticky;
    left: 0;
    background: var(--key-form-field);
  }
}
</style>
