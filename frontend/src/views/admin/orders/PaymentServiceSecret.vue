<template>
  <label>
    <span class="input-label">{{ t('paymentService.' + name) }}</span>
    <textarea v-if="pem" v-model="value" :name="name" rows="3" class="input font-mono text-xs" spellcheck="false" autocomplete="off" :required="!configured" :placeholder="hint" />
    <input v-else v-model="value" :name="name" class="input" type="password" autocomplete="new-password" :required="!configured" :placeholder="hint" />
  </label>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ServiceSecret } from '@/api/admin/payment'

const props = defineProps<{ name: ServiceSecret, configured?: boolean }>()
const value = defineModel<string>()
const { t } = useI18n()
const pem = computed(() => /_(private|public)_key$/.test(props.name))
const hint = computed(() => props.configured ? t('paymentService.keep') : pem.value ? 'PEM' : '')
</script>
