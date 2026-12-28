<script setup lang="ts">
import { useI18n } from 'vue-i18n'

defineProps<{ proxy: boolean }>()
const address = defineModel<string>({ required: true })
const { t } = useI18n()
</script>

<template>
  <label class="mt-3 block">
    <span class="input-label">{{ t('admin.accounts.ipv6.title') }}</span>
    <input
      v-model="address"
      data-testid="oauth-ipv6"
      class="input font-mono"
      :disabled="proxy && !address"
      autocomplete="off"
      spellcheck="false"
      maxlength="45"
    />
    <span class="input-hint">{{ t(proxy ? 'admin.accounts.ipv6.proxy' : 'admin.accounts.ipv6.hint') }}</span>
  </label>
</template>
