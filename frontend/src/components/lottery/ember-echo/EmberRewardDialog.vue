<script setup lang="ts">
import { computed, inject, onMounted, ref } from 'vue'
import { fetchMyWinnings, formatValue } from '@/api/lottery'
import { createDefaultLotteryClient } from '@/api/lotteryClient'
import { useAuthStore } from '@/stores/auth'
import { emberReceiptKey, previewDrawKey } from './rewards'

const props = defineProps<{ runId: string; canRetry?: boolean; retryCost?: string }>()
defineEmits<{ exit: []; close: []; retry: [] }>()
const auth = useAuthStore()
const receipt = inject(emberReceiptKey, null)
const retryBlocked = computed(() => receipt?.value?.search_blocked_reason?.replace('搜寻', '开启'))
const drawPreview = inject(previewDrawKey, null)
const amount = ref<number>()
const message = ref('正在核对本场奖励…')
const busy = ref(true)

onMounted(async () => {
  const { runId } = props
  if (!runId || runId === 'preview-01') {
    amount.value = drawPreview?.()
    message.value = amount.value ? '演示奖励 · 仅供预览，不会入账' : '这缕余烬尚未回应 · 仅供预览'
    busy.value = false
    return
  }
  if (receipt?.value) {
    amount.value = receipt.value.amount_cents / 100
    message.value = !amount.value ? '余烬尚未回应，下一缕光仍在星域深处。' : receipt.value.paid ? '本场余额奖励已到账' : '奖励记录已生成，余额仍在处理中'
    busy.value = false
    return
  }
  const activityId = Number(runId)
  if (!Number.isSafeInteger(activityId) || activityId <= 0) {
    message.value = '本场奖励记录暂不可用。'
    busy.value = false
    return
  }
  if (!auth.user?.id || !localStorage.getItem('auth_token')) {
    message.value = '登录后可查看本场中奖结果。'
    busy.value = false
    return
  }
  try {
    const winnings = await fetchMyWinnings(createDefaultLotteryClient())
    const reward = winnings.find((win) => win.activity_id === activityId && (win.prize_type === 'ember_balance' || (win.activity_name === '余烬回响' && win.prize_type === 'balance')))
    amount.value = reward?.value
    message.value = reward ? (reward.fulfillment === 'done' ? '本场抽中的余额奖励' : '奖励记录已生成，余额仍在处理中') : '尚未查询到本场余额奖励记录。'
  } catch (error) {
    console.error('余烬回响奖励查询失败', error)
    message.value = '暂时无法查询本场奖励，请稍后重试。'
  } finally {
    busy.value = false
  }
})
</script>

<template>
  <div class="reward-backdrop" @keydown.stop @keydown.esc="$emit('close')">
    <section class="reward-panel" role="dialog" aria-modal="true" aria-labelledby="reward-title">
      <span class="reward-sigil" aria-hidden="true">✧</span>
      <p class="reward-kicker">THE ECHO OF EMBERS</p>
      <h2 id="reward-title">余烬已归</h2>
      <p class="reward-message" aria-live="polite">{{ message }}</p>
      <div v-if="amount" class="reward-amount"><strong>+{{ formatValue(amount) }}</strong><span>余额</span></div>
      <div class="reward-actions">
        <button v-if="canRetry" type="button" class="retry" :disabled="busy || !!retryBlocked" @click="$emit('retry')">
          <span>再唤醒一次</span>
          <small v-if="retryCost">{{ retryCost }}</small>
        </button>
        <p v-if="canRetry && retryBlocked" class="retry-blocked" role="status">{{ retryBlocked }}</p>
        <button type="button" class="continue" @click="$emit('exit')">完成并退出</button>
        <button type="button" class="stay" :disabled="busy" @click="$emit('close')">留在星域</button>
      </div>
    </section>
  </div>
</template>

<style scoped>
.reward-backdrop { position: fixed; z-index: 10; inset: 0; display: grid; place-items: center; padding: 20px; background: #05030fc2; backdrop-filter: blur(7px); animation: reveal .65s ease both; }
.reward-panel { position: relative; width: min(410px, 100%); padding: 34px 32px 28px; overflow: hidden; text-align: center; color: #f3e4c9; border: 1px solid #c8a4679c; border-radius: 5px; background: radial-gradient(ellipse at 50% 0%, #59402c66, transparent 58%), linear-gradient(145deg, #1e1627, #100d18 74%); box-shadow: 0 22px 90px #020108d9, inset 0 1px #ffdf9e30; }
.reward-panel::before, .reward-panel::after { content: ''; position: absolute; width: 20px; height: 20px; border: solid #d7b476; }
.reward-panel::before { top: 8px; left: 8px; border-width: 1px 0 0 1px; }.reward-panel::after { right: 8px; bottom: 8px; border-width: 0 1px 1px 0; }
.reward-sigil { display: block; color: #f2cb7d; font-size: 34px; text-shadow: 0 0 23px #ffc65b; }.reward-kicker { margin: 7px 0 10px; color: #bb9c6b; font-size: 9px; letter-spacing: .3em; }
h2 { margin: 0; font: 600 27px/1.5 'Ember Ritual', 'Noto Serif SC', serif; letter-spacing: .12em; }.reward-message { min-height: 24px; margin: 9px 0 0; color: #cabda9; font-size: 13px; line-height: 1.7; }
.reward-amount { display: grid; gap: 3px; margin: 21px 0 24px; color: #f4d18d; }.reward-amount strong { font: 500 42px/1.2 'Ember Ritual', 'Noto Serif SC', serif; text-shadow: 0 0 25px #da9f3e55; }.reward-amount span { color: #c6ae86; font-size: 12px; letter-spacing: .16em; }
.reward-actions { display: flex; flex-wrap: wrap; gap: 11px; }.reward-actions .retry { flex: 1 0 100%; display: grid; gap: 3px; color: #2a1b0d; border: 1px solid #efcf91; background: linear-gradient(108deg, #e8c27a, #c5934d); }.reward-actions button { flex: 1; padding: 11px 6px; border-radius: 3px; cursor: pointer; font-size: 13px; letter-spacing: .06em; }.continue { color: #24190f; border: 1px solid #efcf91; background: linear-gradient(108deg, #e5c58b, #f0d9a8 49%, #d5b479); }.stay { color: #e2d1b5; border: 1px solid #bc986470; background: #211929; }.reward-actions button:disabled { opacity: .55; cursor: wait; }
.retry small { font-size: 12px; letter-spacing: .02em; overflow-wrap: anywhere; }
.reward-actions .retry:disabled { cursor: not-allowed; }
.retry-blocked { flex-basis: 100%; margin: 0; color: #f4d18d; font-size: 12px; }
@keyframes reveal { from { opacity: 0; } }
@media (prefers-reduced-motion: reduce) { .reward-backdrop { animation-duration: .01ms; } }
</style>
