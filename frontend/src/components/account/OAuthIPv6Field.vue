<script setup lang="ts">
import { ref } from 'vue'
import { adminAPI } from '@/api/admin'
import type { OAuthIPv6PoolSettings } from '@/api/admin/settings'
import { useI18n } from 'vue-i18n'
import type { OAuthIPv6Form } from './oauthIPv6'

defineProps<{ proxy: boolean }>()
const form = defineModel<OAuthIPv6Form>({ required: true })
const { t } = useI18n()
const limits = ref<OAuthIPv6PoolSettings>()
const pending = ref(false)
const error = ref('')
const saved = ref(false)
const fields = ['initial_size', 'min_free', 'grow_by', 'idle_minutes', 'max_size'] as const

async function syncLimits(save: boolean) {
  pending.value = true
  error.value = ''
  saved.value = false
  try {
    limits.value = save && limits.value
      ? await adminAPI.settings.updateOAuthIPv6PoolSettings(limits.value)
      : await adminAPI.settings.getOAuthIPv6PoolSettings()
    saved.value = save
  } catch (e) {
    error.value = (e as { message?: string })?.message || t('admin.accounts.ipv6.error')
  } finally {
    pending.value = false
  }
}

function showLimits(event: Event) {
  if ((event.target as HTMLDetailsElement).open && !limits.value && !pending.value) {
    void syncLimits(false)
  }
}
</script>

<template>
  <div class="mt-3 space-y-3">
    <label class="flex items-center gap-2 text-sm">
      <input v-model="form.enabled" type="checkbox" data-testid="oauth-ipv6-enabled" :disabled="proxy && !form.enabled" />
      {{ t('admin.accounts.ipv6.enable') }}
    </label>
    <p v-if="proxy" class="input-hint">{{ t('admin.accounts.ipv6.proxy') }}</p>
    <div v-else-if="form.enabled" class="space-y-3 rounded-lg border border-gray-200 p-3 dark:border-dark-700">
      <div v-if="form.legacyAddress" class="space-y-2">
        <p class="text-sm">{{ t('admin.accounts.ipv6.legacy') }} <code>{{ form.legacyAddress }}</code></p>
        <button type="button" class="btn btn-secondary btn-sm" data-testid="oauth-ipv6-auto" @click="form.legacyAddress = ''">
          {{ t('admin.accounts.ipv6.switchAuto') }}
        </button>
      </div>
      <template v-else>
        <label class="block">
          <span class="input-label">{{ t('admin.accounts.ipv6.strategy') }}</span>
          <select v-model="form.strategy" class="input" data-testid="oauth-ipv6-strategy">
            <option value="session">{{ t('admin.accounts.ipv6.session') }}</option>
            <option value="shared">{{ t('admin.accounts.ipv6.shared') }}</option>
            <option value="key">{{ t('admin.accounts.ipv6.key') }}</option>
          </select>
        </label>
        <label class="block">
          <span class="input-label">{{ t('admin.accounts.ipv6.cidr') }}</span>
          <input v-model.trim="form.cidr" name="ipv6-cidr" class="input font-mono" placeholder="2001:db8:1234::/64" required spellcheck="false" />
        </label>
        <label v-if="form.strategy === 'shared'" class="block">
          <span class="input-label">{{ t('admin.accounts.ipv6.interval') }}</span>
          <input v-model.number="form.interval_minutes" name="ipv6-interval" class="input" type="number" min="1" max="43200" required />
        </label>
        <p class="input-hint">{{ t(`admin.accounts.ipv6.${form.strategy}Hint`) }}</p>
        <label class="block">
          <span class="input-label">{{ t('admin.accounts.ipv6.device') }}</span>
          <input v-model.trim="form.interface" name="ipv6-interface" class="input font-mono" maxlength="15" :placeholder="t('admin.accounts.ipv6.auto')" />
        </label>
        <p class="input-hint">{{ t('admin.accounts.ipv6.network') }}</p>
        <details class="space-y-2 border-t pt-3 dark:border-dark-700" data-testid="ipv6-pool" @toggle="showLimits">
          <summary class="cursor-pointer text-sm font-medium">{{ t('admin.accounts.ipv6.limits') }}</summary>
          <p class="input-hint">{{ t('admin.accounts.ipv6.limitsHint') }}</p>
          <fieldset v-if="limits" class="grid gap-3 sm:grid-cols-2" :disabled="pending">
            <label v-for="field in fields" :key="field" class="block">
              <span class="input-label">{{ t(`admin.accounts.ipv6.${field}`) }}</span>
              <input
                v-model.number="limits[field]" :name="`ipv6-${field}`" class="input" type="number"
                :min="field === 'max_size' ? 2 : 1" :max="field === 'idle_minutes' ? 43200 : 65535"
                @input="saved = false" @keydown.enter.prevent="syncLimits(true)"
              />
            </label>
          </fieldset>
          <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
          <button type="button" data-testid="ipv6-pool-save" class="btn btn-secondary btn-sm" :disabled="pending" @click="syncLimits(!!limits)">
            {{ t(pending ? 'common.loading' : limits ? 'admin.accounts.ipv6.save' : 'common.retry') }}
          </button>
          <span v-if="saved" role="status" class="ml-2 text-sm text-green-600">{{ t('admin.accounts.ipv6.saved') }}</span>
        </details>
      </template>
    </div>
  </div>
</template>
