<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { paymentAPI } from '@/api/payment'
import type { MethodLimit } from '@/types/payment'
import { getVisibleMethods } from './paymentFlow'
import { METHOD_ORDER } from './providerConfig'
import { paymentMethodIcon } from './methodIcons'

const { t } = useI18n()
const methods = ref<Record<string, MethodLimit>>({})
const channels = computed(() => {
  const order: readonly string[] = METHOD_ORDER
  return Object.entries(getVisibleMethods(methods.value))
    .filter(([, method]) => method.available !== false)
    .sort(([a], [b]) => (order.indexOf(a) < 0 ? order.length : order.indexOf(a)) - (order.indexOf(b) < 0 ? order.length : order.indexOf(b)))
    .map(([type, method]) => ({
      type,
      label: type === 'bepusdt' ? 'Tether USDT' : method.display_name || t(`payment.methods.${type}`, type),
      icon: paymentMethodIcon(type),
    }))
})

onMounted(async () => {
  try { methods.value = (await paymentAPI.getLimits()).data.methods }
  catch { /* Leave logos hidden when payment availability cannot be loaded. */ }
})
</script>

<template>
  <span v-if="channels.length" class="ml-auto flex shrink-0 items-center gap-1" data-testid="payment-channel-logos">
    <img v-for="channel in channels" :key="channel.type" :src="channel.icon" :alt="channel.label" :title="channel.label" class="h-4 w-4 shrink-0 object-contain" />
  </span>
</template>
