<template>
  <div class="flex items-center justify-between gap-4">
    <div>
      <span class="input-label mb-0">{{ t('admin.accounts.excludeFromIsolation') }}</span>
      <p class="input-hint">{{ t('admin.accounts.excludeFromIsolationHint') }}</p>
    </div>
    <Toggle
      v-model="excluded"
      data-testid="exclude-from-isolation"
      :aria-label="t('admin.accounts.excludeFromIsolation')"
    />
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'

const { t } = useI18n()
const excluded = defineModel<boolean>({ required: true })
</script>
