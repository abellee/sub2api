<template>
  <div class="card space-y-5 p-6" data-testid="bepusdt-checkout">
    <h2 class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('payment.crypto.title') }}</h2>
    <p v-if="loading" class="text-sm text-gray-500">{{ t('common.loading') }}</p>
    <div v-if="error" role="alert" class="space-y-3">
      <p class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
      <button type="button" class="btn btn-secondary" :disabled="loading" @click="load">{{ t('payment.crypto.retry') }}</button>
    </div>
    <template v-if="checkout && !error">
      <template v-if="!checkout.address">
        <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('payment.crypto.selectNetwork') }}</p>
        <p v-if="!checkout.methods.length" class="text-sm text-amber-600 dark:text-amber-400">{{ t('payment.crypto.noNetworks') }}</p>
        <div v-else class="grid gap-3 sm:grid-cols-2">
          <button v-for="method in checkout.methods" :key="method.network" type="button"
            class="rounded-xl border border-gray-200 p-4 text-left hover:border-primary-500 disabled:opacity-50 dark:border-dark-600"
            :disabled="selecting" @click="selectNetwork(method.network)">
            <span class="block font-semibold text-gray-900 dark:text-white">USDT · {{ method.token_net_name || method.network }}</span>
            <span class="mt-1 block text-sm text-gray-500 dark:text-gray-400">≈ {{ method.actual_amount }} USDT</span>
          </button>
        </div>
      </template>
      <template v-else>
        <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('payment.crypto.network') }}: <strong class="text-gray-900 dark:text-white">USDT · {{ checkout.network.name || checkout.network.network }}</strong></p>
        <div class="rounded-xl bg-gray-50 p-4 dark:bg-dark-800">
          <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('payment.crypto.exactAmount') }}</p>
          <div class="mt-1 flex flex-wrap items-center justify-between gap-3">
            <span class="text-2xl font-bold tabular-nums text-gray-900 dark:text-white">{{ checkout.actual_amount }} USDT</span>
            <button type="button" class="btn btn-secondary btn-sm" @click="copy(checkout.actual_amount)">{{ t('common.copy') }}</button>
          </div>
        </div>
        <canvas ref="canvas" class="mx-auto max-w-full rounded-lg bg-white"></canvas>
        <div>
          <label class="mb-2 block text-sm text-gray-500 dark:text-gray-400">{{ t('payment.crypto.address') }}</label>
          <div class="flex items-center gap-2">
            <input :value="checkout.address" readonly class="input min-w-0 flex-1 font-mono text-xs" :aria-label="t('payment.crypto.address')" />
            <button type="button" class="btn btn-secondary shrink-0" @click="copy(checkout.address)">{{ t('common.copy') }}</button>
          </div>
        </div>
        <p class="rounded-lg bg-amber-50 p-3 text-sm leading-6 text-amber-800 dark:bg-amber-900/20 dark:text-amber-200">{{ t('payment.crypto.transferHint') }}</p>
      </template>
    </template>
  </div>
</template>

<script setup lang="ts">
import { ref, nextTick, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import QRCode from 'qrcode'
import { paymentAPI } from '@/api/payment'
import { useAppStore } from '@/stores'
import { extractI18nErrorMessage } from '@/utils/apiError'
import type { BEpusdtCheckout } from '@/types/payment'

const props = defineProps<{ orderId: number }>()
const { t } = useI18n()
const appStore = useAppStore()
const checkout = ref<BEpusdtCheckout | null>(null)
const canvas = ref<HTMLCanvasElement | null>(null)
const loading = ref(false)
const selecting = ref(false)
const error = ref('')

async function render(info: BEpusdtCheckout) {
  checkout.value = info
  await nextTick()
  if (canvas.value && info.address) {
    await QRCode.toCanvas(canvas.value, info.address, { width: 240, margin: 2 })
  }
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    await render((await paymentAPI.getBEpusdtCheckout(props.orderId)).data)
  } catch (err) {
    error.value = extractI18nErrorMessage(err, t, 'payment.errors', t('common.error'))
  } finally {
    loading.value = false
  }
}

async function selectNetwork(network: string) {
  if (selecting.value) return
  selecting.value = true
  error.value = ''
  try {
    await render((await paymentAPI.selectBEpusdtNetwork(props.orderId, network)).data)
  } catch (err) {
    error.value = extractI18nErrorMessage(err, t, 'payment.errors', t('common.error'))
  } finally {
    selecting.value = false
  }
}

async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    appStore.showSuccess(t('common.copied'))
  } catch {
    appStore.showError(t('common.error'))
  }
}

onMounted(load)
</script>
