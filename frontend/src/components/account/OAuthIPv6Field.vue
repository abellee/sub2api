<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { OAuthIPv6PoolSettings } from '@/api/admin/settings'
import type { OAuthIPv6Form } from './oauthIPv6'

const props = defineProps<{ proxy: boolean, accountType: string }>()
const form = defineModel<OAuthIPv6Form>({ required: true })
const { t } = useI18n()
const settings = ref<OAuthIPv6PoolSettings>()
const failed = ref(false)
const inScope = computed(() => settings.value?.scope === 'all' || settings.value?.scope === props.accountType)
const available = computed(() => inScope.value && !!settings.value?.cidr && !props.proxy)

onMounted(async () => {
  try {
    settings.value = await adminAPI.settings.getOAuthIPv6PoolSettings()
  } catch {
    failed.value = true
  }
})
</script>

<template>
  <div v-if="inScope || form.strategy || failed" class="mt-3">
    <label class="block">
      <span class="input-label">{{ t('admin.accounts.ipv6.strategy') }}</span>
      <select
        v-model="form.strategy" class="input" data-testid="oauth-ipv6-strategy"
        :disabled="!available && !form.strategy"
      >
        <option value="">{{ t('admin.accounts.ipv6.off') }}</option>
        <option v-if="form.legacyAddress" value="fixed">{{ t('admin.accounts.ipv6.legacy') }} {{ form.legacyAddress }}</option>
        <option v-for="strategy in ['session', 'shared', 'key']" :key="strategy" :value="strategy" :disabled="!available">
          {{ t(`admin.accounts.ipv6.${strategy}`) }}
        </option>
      </select>
    </label>
    <p v-if="failed" class="input-hint text-red-600">{{ t('admin.accounts.ipv6.error') }}</p>
    <p v-else-if="proxy" class="input-hint">{{ t('admin.accounts.ipv6.proxy') }}</p>
    <template v-else-if="settings && form.strategy !== 'fixed'">
      <p v-if="!inScope" class="input-hint">{{ t('admin.accounts.ipv6.paused') }}</p>
      <p v-else-if="!settings.cidr" class="input-hint">{{ t('admin.accounts.ipv6.configure') }}</p>
      <p v-else-if="form.strategy" class="input-hint">{{ t(`admin.accounts.ipv6.${form.strategy}Hint`) }}</p>
    </template>
  </div>
</template>
