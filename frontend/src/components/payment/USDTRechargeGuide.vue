<template>
  <section class="card min-w-0 space-y-4 p-5 sm:p-6" data-testid="usdt-api-guide">
    <div>
      <div class="flex flex-wrap items-center gap-2">
        <h2 class="text-base font-semibold text-gray-900 dark:text-gray-100">{{ t('payment.usdtApi.title') }}</h2>
        <span class="rounded-md bg-emerald-50 px-2 py-1 text-xs font-medium text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-300">BEP20</span>
      </div>
      <p class="mt-2 text-sm leading-6 text-gray-600 dark:text-gray-300">{{ t('payment.usdtApi.intro') }}</p>
    </div>
    <div class="grid grid-cols-3 gap-1 rounded-xl bg-gray-100 p-1 dark:bg-dark-800">
      <button v-for="(item, index) in steps" :key="item" type="button"
        :aria-pressed="step === item" class="rounded-lg px-1 py-2 text-xs font-medium transition sm:text-sm"
        :class="step === item ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white' : 'text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-white'"
        @click="step = item">
        {{ index + 1 }}. {{ t('payment.usdtApi.' + item) }}
      </button>
    </div>
    <p class="text-sm leading-6 text-gray-700 dark:text-gray-300">{{ t('payment.usdtApi.' + step + 'Hint') }}</p>
    <div v-for="block in examples" :key="block.label" class="overflow-hidden rounded-xl bg-slate-950 text-slate-100">
      <div class="flex items-center justify-between gap-2 border-b border-white/10 px-4 py-2.5">
        <span class="font-mono text-xs text-slate-300">{{ block.label }}</span>
        <button type="button" class="flex items-center gap-1.5 text-xs text-slate-200 hover:text-white"
          :aria-label="t('common.copy') + ' ' + block.label" @click="copyToClipboard(block.code)">
          <Icon name="copy" size="sm" />{{ t('common.copy') }}
        </button>
      </div>
      <pre class="whitespace-pre-wrap break-all p-4 font-mono text-xs leading-5 sm:text-sm"><code>{{ block.code }}</code></pre>
    </div>
    <p class="text-sm leading-6 text-gray-600 dark:text-gray-300">{{ t('payment.usdtApi.' + step + 'Result') }}</p>
    <div class="rounded-lg bg-amber-50 px-4 py-3 text-sm leading-6 text-amber-800 dark:bg-amber-500/10 dark:text-amber-200">
      {{ t('payment.usdtApi.caution') }}
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'

const props = defineProps<{ baseUrl?: string }>()
const { t } = useI18n()
const { copyToClipboard } = useClipboard()
const steps = ['balance', 'create', 'status'] as const
const step = ref<typeof steps[number]>('create')
const order = {
  order_id: 123456,
  pay_cny: 100,
  credit_usd: 100,
  expires_at: '2026-12-26T12:10:00Z',
}
const responses = {
  balance: {
    mode: 'unrestricted',
    isValid: true,
    planName: '钱包余额',
    remaining: 2.5,
    unit: 'USD',
    balance: 2.5,
  },
  create: {
    ...order,
    status: 'PENDING',
    network: 'BEP20',
    address: '0x...EXAMPLE_ONLY',
    amount_usdt: '14.2861',
  },
  status: { ...order, status: 'COMPLETED' },
}
const examples = computed(() => {
  const base = (props.baseUrl || window.location.origin).replace(/\/+$/, '').replace(/\/v1$/, '')
  const auth = '-H "Authorization: Bearer $API_KEY"'
  const lines = {
    balance: [`curl -sS "${base}/v1/usage"`, auth],
    create: [
      `curl -sS "${base}/v1/recharge/usdt"`,
      auth,
      '-H "Idempotency-Key: $REQUEST_ID"',
      "-H 'Content-Type: application/json'",
      `-d '{"amount": 100}'`,
    ],
    status: [`curl -sS "${base}/v1/recharge/orders/$ORDER_ID"`, auth],
  }
  return [
    { label: 'cURL · Bash', code: lines[step.value].join(' \\\n  ') },
    { label: t('payment.usdtApi.responseExample') + ' · JSON', code: JSON.stringify(responses[step.value], null, 2) },
  ]
})
</script>
