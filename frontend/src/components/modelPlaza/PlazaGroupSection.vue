<template>
  <section
    :class="dialog ? 'pricing-dialog-group' : [
      'overflow-hidden rounded-2xl border bg-white shadow-card dark:bg-dark-800/50',
      platformBorderStrongClass(group.platform)
    ]"
  >
    <header :class="dialog ? 'pb-4' : 'border-b border-gray-100 px-5 py-4 dark:border-dark-700/60'">
      <div class="flex items-start gap-3">
        <PlatformIcon v-if="!dialog" :platform="group.platform as GroupPlatform" size="md" class="mt-0.5 shrink-0 text-gray-500 dark:text-gray-300" />
        <div class="min-w-0 flex-1">
          <div :class="dialog ? 'flex flex-wrap items-center gap-2' : 'flex flex-wrap items-baseline gap-x-3 gap-y-1'">
            <p v-if="dialog && group.description" class="pricing-description">{{ group.description }}</p>
            <span v-if="!dialog" class="text-base font-bold text-gray-900 dark:text-white">{{ group.name }}</span>
            <span
              v-if="group.is_exclusive"
              :class="{ 'order-1': !dialog }"
              class="inline-flex items-center gap-1 rounded-md bg-purple-50 px-2 py-0.5 text-xs font-medium text-purple-600 dark:bg-purple-900/20 dark:text-purple-400"
            >
              <Icon name="shield" size="xs" class="h-3 w-3" />
              {{ t('modelPlaza.badges.exclusive') }}
            </span>
            <span
              v-if="group.subscription_type === 'subscription'"
              :class="{ 'order-1': !dialog }"
              class="inline-flex items-center rounded-md bg-violet-50 px-2 py-0.5 text-xs font-medium text-violet-600 dark:bg-violet-900/20 dark:text-violet-400"
            >
              {{ t('modelPlaza.badges.subscription') }}
            </span>
            <div :class="dialog ? 'ml-auto flex items-center gap-2' : 'contents'">
              <span
                v-if="group.user_rate_multiplier != null && group.user_rate_multiplier !== group.rate_multiplier"
                class="text-xs text-gray-400 line-through dark:text-dark-500"
              >
                {{ group.rate_multiplier }}x
              </span>
              <span
                class="group-rate rounded-full bg-gray-100 px-2.5 py-0.5 text-xs font-semibold text-gray-700 dark:bg-dark-700 dark:text-dark-200"
              >
                {{ group.user_rate_multiplier ?? group.rate_multiplier }}x
              </span>
              <span
                :class="{ 'order-2 ml-auto': !dialog }"
                class="billing-type inline-flex shrink-0 items-center rounded-md bg-gray-100 px-2 py-0.5 text-xs font-medium text-gray-600 dark:bg-dark-700 dark:text-dark-300"
              >
                {{ billingTypeLabel }}
              </span>
            </div>
          </div>
          <p
            v-if="!dialog && group.description"
            class="mt-1.5 whitespace-pre-line text-sm leading-relaxed text-gray-500 [overflow-wrap:anywhere] dark:text-dark-400"
          >
            {{ group.description }}
          </p>
          <p
            v-if="peakNote"
            class="mt-1.5 inline-flex items-center gap-1 text-xs text-amber-600 dark:text-amber-400"
          >
            <Icon name="clock" size="xs" class="h-3 w-3" />
            {{ peakNote }}
          </p>
          <p
            v-if="longContextNote"
            class="mt-1.5 flex items-center gap-1 text-xs text-gray-500 dark:text-dark-400"
          >
            <Icon name="infoCircle" size="xs" class="h-3 w-3" />
            {{ longContextNote }}
          </p>
        </div>
      </div>
    </header>

    <!-- 模型价格表:整行(含 hover 底色/分区底色)顶到卡片边缘,左右留白由表格首列/末列的 padding 提供 -->
    <div v-for="section in sections" :key="section.name" class="model-series">
      <h3 v-if="hasSeries" class="series-title">
        {{ section.name || t('common.unassignedModels') }}
        <span>{{ section.models.length }}</span>
      </h3>
      <PlazaModelPricingTable
        :models="section.models"
        :platform="group.platform"
        :rate-multiplier="group.rate_multiplier"
        :user-rate-multiplier="group.user_rate_multiplier ?? null"
        :image-rate-independent="group.image_rate_independent"
        :image-rate-multiplier="group.image_rate_multiplier"
        :video-rate-independent="group.video_rate_independent"
        :video-rate-multiplier="group.video_rate_multiplier"
        :peak-window="peakWindow"
        :peak-rate-multiplier="group.peak_rate_multiplier"
        :stacked="dialog"
      />
    </div>
    <p v-if="!sections.length" class="px-5 py-4 text-center text-sm text-gray-400 dark:text-dark-500">
      {{ t('modelPlaza.detail.noModels') }}
    </p>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import PlazaModelPricingTable from './PlazaModelPricingTable.vue'
import type { ModelPlazaGroup, PlazaModel } from '@/api/modelPlaza'
import type { GroupPlatform } from '@/types'
import { platformBorderStrongClass } from '@/utils/platformColors'
import { hasPeakRate, formatPeakRateWindow, serverTimezoneLabel } from '@/utils/peak-rate'
import { useAppStore } from '@/stores/app'

const props = defineProps<{
  group: ModelPlazaGroup
  dialog?: boolean
}>()

const { t } = useI18n()
const appStore = useAppStore()

// 接口按后台系列顺序返回，分区内沿用价格表自己的排序。
const sections = computed(() => {
  const buckets = new Map<string, PlazaModel[]>()
  for (const model of props.group.models) {
    const name = model.series ?? ''
    const models = buckets.get(name)
    if (models) models.push(model)
    else buckets.set(name, [model])
  }
  return Array.from(buckets, ([name, models]) => ({ name, models }))
})
const hasSeries = computed(() => sections.value.some(section => section.name))

/** 计费方式标签:组内存在按图/视频/按次模型 → 按次计费,否则按量计费。 */
const billingTypeLabel = computed(() => {
  const hasByRequest = props.group.models.some(
    (m) => m.pricing?.billing_mode && m.pricing.billing_mode !== 'token'
  )
  return hasByRequest ? t('modelPlaza.table.perRequest') : t('modelPlaza.group.billingByToken')
})

/** 高峰窗口描述(含倍率与服务器时区标注);分组未启用高峰为空串。 */
const peakWindow = computed(() => {
  if (!hasPeakRate(props.group)) return ''
  return formatPeakRateWindow(
    props.group,
    serverTimezoneLabel(appStore.cachedPublicSettings?.server_utc_offset)
  )
})

const peakNote = computed(() => {
  if (!peakWindow.value) return ''
  return t('modelPlaza.detail.peakNote', {
    window: peakWindow.value,
    multiplier: props.group.peak_rate_multiplier
  })
})

/**
 * 分组关闭了长上下文阶梯、但组内有模型官方带阶梯时提示:实付列只展示基础档,
 * 官方阶梯仅供参考。字段缺失(旧后端)不提示。
 */
const longContextNote = computed(() => {
  if (props.group.long_context_pricing_enabled !== false) return ''
  const hasOfficialLadder = props.group.models.some(
    (m) => (m.official_pricing?.intervals?.length ?? 0) > 1
  )
  return hasOfficialLadder ? t('modelPlaza.detail.longContextDisabledNote') : ''
})

</script>

<style scoped>
.model-series + .model-series { margin-top: 16px; }
.series-title {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 14px;
  font-size: 14px;
  font-weight: 650;
  overflow-wrap: anywhere;
  color: var(--key-form-ink, inherit);
}
.series-title::before {
  content: '';
  width: 3px;
  height: 14px;
  flex: none;
  border-radius: 2px;
  background: var(--mp-accent, currentColor);
}
.series-title span {
  padding: 1px 7px;
  border-radius: 12px;
  font-size: 12px;
  font-weight: 500;
  color: var(--key-form-muted, inherit);
  background: var(--key-form-haze, rgb(128 128 128 / 12%));
}
.pricing-description {
  flex: 1 1 18rem;
  white-space: pre-line;
  overflow-wrap: anywhere;
  font-size: 13px;
  line-height: 1.65;
  color: var(--key-form-muted);
}
.pricing-dialog-group .billing-type { background: var(--key-form-field); color: var(--key-form-muted); }
.pricing-dialog-group .group-rate { background: var(--key-form-haze); color: var(--tf-console-active-ink); }
</style>
