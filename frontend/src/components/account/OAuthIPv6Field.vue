<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { OAuthIPv6Form } from './oauthIPv6'

defineProps<{ proxy: boolean }>()
const form = defineModel<OAuthIPv6Form>({ required: true })
const { t } = useI18n()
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
            <option value="rotation">{{ t('admin.accounts.ipv6.rotate') }}</option>
          </select>
        </label>
        <label class="block">
          <span class="input-label">{{ t('admin.accounts.ipv6.cidr') }}</span>
          <input v-model.trim="form.cidr" name="ipv6-cidr" class="input font-mono" placeholder="2001:db8:1234::/64" required spellcheck="false" />
        </label>
        <div class="grid gap-3" :class="{ 'grid-cols-2': form.strategy === 'rotation' }">
          <label v-if="form.strategy !== 'session'">
            <span class="input-label">{{ t('admin.accounts.ipv6.interval') }}</span>
            <input v-model.number="form.interval_minutes" name="ipv6-interval" class="input" type="number" min="1" max="43200" required />
          </label>
          <label v-if="form.strategy !== 'shared'">
            <span class="input-label">{{ t(form.strategy === 'rotation' ? 'admin.accounts.ipv6.size' : 'admin.accounts.ipv6.capacity') }}</span>
            <input v-model.number="form.batch_size" name="ipv6-size" class="input" type="number" :min="form.strategy === 'session' ? 2 : 1" max="1000" required />
          </label>
        </div>
        <p v-if="form.strategy === 'shared'" class="input-hint">{{ t('admin.accounts.ipv6.sharedHint') }}</p>
        <p v-else class="input-hint">{{ t(form.strategy === 'rotation' ? 'admin.accounts.ipv6.rotateHint' : 'admin.accounts.ipv6.sessionHint') }}</p>
        <label class="block">
          <span class="input-label">{{ t('admin.accounts.ipv6.device') }}</span>
          <input v-model.trim="form.interface" name="ipv6-interface" class="input font-mono" maxlength="15" :placeholder="t('admin.accounts.ipv6.auto')" />
        </label>
        <p class="input-hint">{{ t('admin.accounts.ipv6.network') }}</p>
      </template>
    </div>
  </div>
</template>
