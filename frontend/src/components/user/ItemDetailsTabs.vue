<script setup lang="ts">
import { ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import type { InventoryItem } from '@/api/inventory'
import ItemProperties from './ItemProperties.vue'
import ItemUsageScopeSummary from './ItemUsageScopeSummary.vue'

defineProps<{ item: Pick<InventoryItem, 'description' | 'effect' | 'initial_credit' | 'remaining_credit' | 'expires_at' | 'expired' | 'use_mode' | 'requires_event' | 'using' | 'usage_scope'> }>()
const { t } = useI18n()
const active = ref<'properties' | 'scope'>('properties')
const id = useId()
const tabs = ['properties', 'scope'] as const
function select(index: number) { active.value = tabs[(index + tabs.length) % tabs.length]! }
</script>

<template>
  <section class="overflow-hidden rounded-xl border border-gray-200 text-left dark:border-dark-700" data-testid="item-details-tabs">
    <div role="tablist" :aria-label="t('common.inventory.detailsTitle')" class="flex border-b border-gray-200 dark:border-dark-700">
      <button v-for="(tab, index) in tabs" :id="`${id}-${tab}-tab`" :key="tab" type="button" role="tab" :aria-selected="active === tab" :tabindex="active === tab ? 0 : -1" :aria-controls="`${id}-panel`" class="flex-1 px-4 py-3 text-sm font-medium" :class="active === tab ? 'bg-primary-50 text-primary-600 dark:bg-primary-900/20 dark:text-primary-300' : 'text-gray-500'" @click="active = tab" @keydown.right.prevent="select(index + 1); ($event.currentTarget as HTMLElement).parentElement?.querySelectorAll('button')[(index + 1) % tabs.length]?.focus()" @keydown.left.prevent="select(index - 1); ($event.currentTarget as HTMLElement).parentElement?.querySelectorAll('button')[(index + tabs.length - 1) % tabs.length]?.focus()">{{ t(tab === 'properties' ? 'common.inventory.attributes' : 'common.inventory.usageScope') }}</button>
    </div>
    <div :id="`${id}-panel`" role="tabpanel" :aria-labelledby="`${id}-${active}-tab`" tabindex="0" class="max-h-[min(40dvh,20rem)] overflow-y-auto overscroll-contain p-4" data-testid="item-tab-content">
      <div v-if="active === 'properties'" class="space-y-4">
        <p v-if="item.description" class="whitespace-pre-wrap break-words text-sm text-gray-500">{{ item.description }}</p>
        <ItemProperties class="!rounded-none !border-0 !p-0" :item="item" />
      </div>
      <ItemUsageScopeSummary v-else :scope="item.usage_scope" />
    </div>
  </section>
</template>
