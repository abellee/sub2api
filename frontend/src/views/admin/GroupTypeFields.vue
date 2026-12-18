<template>
  <div class="grid grid-cols-2 gap-3">
    <div>
      <label class="input-label">{{ t('admin.groups.classification.type') }}</label>
      <Select
        :model-value="kind"
        :options="typeOptions"
        :aria-label="t('admin.groups.classification.type')"
        @update:model-value="selectType($event as GroupType)"
      />
    </div>
    <div>
      <label class="input-label">{{ t('admin.groups.classification.unit') }}</label>
      <Select v-model="unit" :options="unitOptions" :aria-label="t('admin.groups.classification.unit')" />
    </div>
    <p class="input-hint col-span-2">{{ t('admin.groups.classification.hint') }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import type { GroupType, GroupBillingUnit } from '@/types'

const { t } = useI18n()
const kind = defineModel<GroupType>('kind', { required: true })
const unit = defineModel<GroupBillingUnit>('unit', { required: true })
const units: Record<GroupType, GroupBillingUnit[]> = {
  chat: ['usage', 'request'],
  image: ['image', 'token'],
  video: ['video', 'token', 'second'],
}
const typeOptions = computed(() => Object.keys(units).map(value => ({
  value, label: t('admin.groups.classification.types.' + value),
})))
const unitOptions = computed(() => units[kind.value].map(value => ({
  value, label: t('admin.groups.classification.units.' + value),
})))
function selectType(value: GroupType) {
  if (value === kind.value) return
  kind.value = value
  unit.value = units[value][0]
}
</script>
