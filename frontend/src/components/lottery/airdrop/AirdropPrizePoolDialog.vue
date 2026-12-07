<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { activeAirdrops, type AirdropPoolPrize, type AirdropRun } from '@/api/airdrop'
import type { LotteryClient } from '@/api/lotteryClient'

const props = defineProps<{ run: AirdropRun; client: LotteryClient; preview?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const panel = ref<HTMLElement>()
const previous = document.activeElement as HTMLElement | null
const prizes = ref<AirdropPoolPrize[] | undefined>(props.run.prize_pool)
const loading = ref(false), error = ref('')
let stopped = false
async function refresh() {
  if (props.preview || loading.value) return
  loading.value = true; error.value = ''
  try {
    const state = await activeAirdrops(props.client)
    if (stopped) return
    const run = state.airdrops.find(run => run.id === props.run.id)
    if (!run) { prizes.value = undefined; error.value = '本场空投已结束或暂不可查看'; return }
    prizes.value = run.prize_pool
  } catch {
    if (!stopped) error.value = '奖池刷新失败，下面可能是上次的数量，请重试'
  } finally { if (!stopped) loading.value = false }
}
function trapTab(event: KeyboardEvent) {
  const buttons = panel.value?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)')
  if (!buttons?.length) return
  const first = buttons[0]!, last = buttons[buttons.length - 1]!
  if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last.focus() }
  else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus() }
}
onMounted(async () => { void refresh(); await nextTick(); panel.value?.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus() })
onBeforeUnmount(() => { stopped = true; previous?.focus() })
</script>

<template>
  <BaseDialog show title="本场奖池" :show-close-button="false" :z-index="2700" @close="emit('close')">
    <div ref="panel" data-testid="airdrop-prize-pool" @keydown.tab="trapTab">
      <p class="mb-3 break-words text-sm text-gray-500 dark:text-gray-400">{{ run.name }}{{ preview ? ' · 预览' : '' }}</p>
      <p v-if="loading" role="status" class="mb-3 text-sm text-gray-500">正在更新剩余数量…</p>
      <p v-if="error" role="alert" class="mb-3 text-sm text-red-600">{{ error }}</p>
      <ul v-if="prizes?.length" class="space-y-3">
        <li v-for="prize in prizes" :key="prize.item_id" class="flex items-center justify-between gap-4 rounded-lg border border-gray-200 p-3 dark:border-dark-700" data-testid="airdrop-pool-prize">
          <div class="min-w-0"><div class="break-words font-medium">{{ prize.name }}</div><div class="mt-1 text-xs text-gray-500">每次中奖获得 {{ prize.quantity }} 件</div></div>
          <div class="shrink-0 text-right text-sm"><div>{{ prize.remaining_quantity == null ? '数量不限' : prize.remaining_quantity === 0 ? '已发完' : `剩余 ${prize.remaining_quantity.toLocaleString()} 件` }}</div><div v-if="prize.total_quantity != null" class="mt-1 text-xs text-gray-500">本场共 {{ prize.total_quantity.toLocaleString() }} 件</div></div>
        </li>
      </ul>
      <p v-else-if="!loading && !error" class="text-sm text-gray-500">奖池信息暂不可用</p>
      <p class="mt-3 text-xs text-gray-500">{{ preview ? '仅预览，不会搜寻或发放奖品。' : '剩余数量为本场共用，其他用户中奖后也会减少。' }}</p>
      <div class="mt-5 flex justify-end gap-3"><button v-if="!preview" type="button" class="btn btn-secondary" :disabled="loading" @click="refresh">刷新数量</button><button type="button" class="btn btn-primary" @click="emit('close')">返回</button></div>
    </div>
  </BaseDialog>
</template>
