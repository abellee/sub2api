<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { OAuthIPv6PoolSettings } from '@/api/admin/settings'
import AppLayout from '@/components/layout/AppLayout.vue'
import IPv6PoolPanel from './IPv6PoolPanel.vue'
import { platformDisplayName } from '@/constants/platformCatalog'

const { t } = useI18n()
const settings = ref<OAuthIPv6PoolSettings>()
const pending = ref(false)
const error = ref('')
const saved = ref(false)
const fields = ['initial_size', 'min_free', 'grow_by', 'idle_minutes', 'max_size'] as const

const brands = ['openai', 'anthropic', 'gemini', 'grok', 'kimi', 'zhipu', 'deepseek', 'minimax', 'typesafe', 'other']

function brandLabel(brand: string) {
  if (brand === 'other') return t('admin.accounts.ipv6.otherBrands')
  if (brand === 'anthropic') return 'Anthropic / Claude'
  return platformDisplayName(brand)
}

function selectAllBrands() {
  if (settings.value) settings.value.model_brands = []
  saved.value = false
}

async function syncSettings(save = false) {
  pending.value = true
  error.value = ''
  saved.value = false
  try {
    settings.value = save && settings.value
      ? await adminAPI.settings.updateOAuthIPv6PoolSettings(settings.value)
      : await adminAPI.settings.getOAuthIPv6PoolSettings()
    saved.value = save
  } catch (e) {
    error.value = (e as { message?: string })?.message || t('admin.accounts.ipv6.error')
  } finally {
    pending.value = false
  }
}

onMounted(() => syncSettings())
</script>

<template>
  <AppLayout>
    <div class="mx-auto max-w-7xl space-y-5">
      <IPv6PoolPanel v-if="settings" />
      <p v-if="pending && !settings" role="status">{{ t('common.loading') }}</p>
      <form v-if="settings" class="space-y-5" @submit.prevent="syncSettings(true)" @input="saved = false">
        <fieldset class="card space-y-4 p-5 sm:p-6" :disabled="pending">
          <h2 class="text-lg font-semibold">{{ t('admin.accounts.ipv6.description') }}</h2>
          <p v-if="settings.legacy_multiple" role="alert" class="rounded-lg bg-amber-50 p-3 text-sm text-amber-800 dark:bg-amber-900/30 dark:text-amber-200">
            {{ t('admin.accounts.ipv6.multiple') }}
          </p>
          <label class="block">
            <span class="input-label">{{ t('admin.accounts.ipv6.scope') }}</span>
            <select v-model="settings.scope" name="ipv6-scope" class="input">
              <option value="all">{{ t('admin.accounts.ipv6.all') }}</option>
              <option value="apikey">{{ t('admin.accounts.ipv6.apikey') }}</option>
              <option value="oauth">{{ t('admin.accounts.ipv6.oauth') }}</option>
            </select>
            <span class="input-hint">{{ t('admin.accounts.ipv6.scopeHint') }}</span>
          </label>
          <fieldset>
            <legend class="input-label">{{ t('admin.accounts.ipv6.brands') }}</legend>
            <div class="flex flex-wrap gap-2">
              <button
                type="button" name="ipv6-all-brands" class="btn btn-sm"
                :class="settings.model_brands.length ? 'btn-secondary' : 'btn-primary'"
                :aria-pressed="!settings.model_brands.length" @click="selectAllBrands"
              >
                {{ t('admin.accounts.ipv6.allBrands') }}
              </button>
              <label
                v-for="brand in brands" :key="brand"
                class="flex cursor-pointer items-center gap-2 rounded-lg border px-3 py-2 text-sm"
                :class="settings.model_brands.includes(brand)
                  ? 'border-primary-500 bg-primary-50 text-primary-700 dark:bg-primary-900/30 dark:text-primary-300'
                  : 'border-gray-200 dark:border-dark-700'"
              >
                <input v-model="settings.model_brands" type="checkbox" name="ipv6-brand" :value="brand" />
                {{ brandLabel(brand) }}
              </label>
            </div>
            <p class="input-hint">{{ t('admin.accounts.ipv6.brandsHint') }}</p>
          </fieldset>
          <div class="grid gap-4 sm:grid-cols-2">
            <label class="block">
              <span class="input-label">{{ t('admin.accounts.ipv6.cidr') }}</span>
              <input v-model.trim="settings.cidr" name="ipv6-cidr" class="input font-mono" placeholder="2001:db8:1234::/64" required spellcheck="false" />
            </label>
            <label class="block">
              <span class="input-label">{{ t('admin.accounts.ipv6.device') }}</span>
              <input v-model.trim="settings.interface" name="ipv6-interface" class="input" maxlength="15" :placeholder="t('admin.accounts.ipv6.auto')" />
            </label>
          </div>
          <p class="input-hint">{{ t('admin.accounts.ipv6.network') }}</p>
          <label class="block">
            <span class="input-label">{{ t('admin.accounts.ipv6.interval') }}</span>
            <input v-model.number="settings.interval_minutes" name="ipv6-interval" class="input" type="number" min="1" max="43200" required />
          </label>
        </fieldset>
        <fieldset class="card space-y-4 p-5 sm:p-6" :disabled="pending">
          <h2 class="text-lg font-semibold">{{ t('admin.accounts.ipv6.limits') }}</h2>
          <p class="input-hint">{{ t('admin.accounts.ipv6.limitsHint') }}</p>
          <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            <label v-for="field in fields" :key="field" class="block">
              <span class="input-label">{{ t(`admin.accounts.ipv6.${field}`) }}</span>
              <input
                v-model.number="settings[field]" :name="`ipv6-${field}`" class="input" type="number"
                :min="field === 'max_size' ? 2 : 1" :max="field === 'idle_minutes' ? 43200 : 65535" required
              />
            </label>
          </div>
        </fieldset>
        <div class="flex items-center justify-end gap-4">
          <span v-if="saved" role="status" class="text-sm text-green-600">{{ t('admin.accounts.ipv6.saved') }}</span>
          <button type="submit" class="btn btn-primary" :disabled="pending">
            {{ t(pending ? 'common.loading' : 'admin.accounts.ipv6.save') }}
          </button>
        </div>
      </form>
      <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
      <button v-if="error && !settings" type="button" class="btn btn-secondary" @click="syncSettings()">{{ t('common.refresh') }}</button>
    </div>
  </AppLayout>
</template>
