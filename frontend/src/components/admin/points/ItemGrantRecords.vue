<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { fetchItemGrantRecords, type ItemGrantRecordPage } from '@/api/inventory'
import type { LotteryClient } from '@/api/lotteryClient'
import Pagination from '@/components/common/Pagination.vue'

const props = defineProps<{ airdropId?: number; client?: LotteryClient }>()
const page = ref(1), loading = ref(false), error = ref('')
const records = ref<ItemGrantRecordPage>({ items: [], total: 0, page: 1, page_size: 20 })
let version = 0
async function load() {
  const current = ++version
  loading.value = true; error.value = ''
  try {
    const result = await fetchItemGrantRecords(page.value, props.airdropId, props.client)
    if (current === version) records.value = result
  } catch (e) { if (current === version) error.value = e instanceof Error ? e.message : '加载失败' }
  finally { if (current === version) loading.value = false }
}
watch(() => props.airdropId, () => { page.value = 1 })
watch([page, () => props.airdropId], load, { immediate: true })
onBeforeUnmount(() => { version++ })
</script>

<template>
  <section class="space-y-4" aria-label="道具发放记录">
    <div class="flex items-center justify-between gap-3"><p class="text-sm text-gray-500">{{ airdropId ? '本期空投获得记录' : '全部道具发放记录' }} · 每页 20 条</p><button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="load">刷新记录</button></div>
    <p v-if="loading" role="status">加载中…</p>
    <p v-else-if="error" role="alert" class="text-sm text-red-600">{{ error }} <button type="button" class="underline" @click="load">重试</button></p>
    <template v-else>
      <p v-if="!records.total" class="py-6 text-center text-sm text-gray-500">暂无发放记录。</p>
      <div v-else class="overflow-x-auto">
        <table class="w-full text-left text-sm">
          <thead><tr class="border-b border-gray-200 text-gray-500 dark:border-dark-700"><th class="p-3">用户邮箱</th><th class="p-3">道具</th><th class="p-3">数量</th><th class="p-3">发放时间</th></tr></thead>
          <tbody><tr v-for="record in records.items" :key="record.id" class="border-b border-gray-100 dark:border-dark-700">
            <td class="p-3"><div>{{ record.email || `用户 ${record.user_id}` }}</div><p v-if="record.notes" class="mt-1 whitespace-pre-wrap break-words text-xs text-gray-500">{{ record.notes }}</p></td>
            <td class="p-3">{{ record.name }}</td><td class="p-3 tabular-nums">{{ record.quantity }}</td><td class="whitespace-nowrap p-3">{{ new Date(record.created_at).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false }) }}</td>
          </tr></tbody>
        </table>
      </div>
      <Pagination v-if="records.total > 20" :page="page" :total="records.total" :page-size="20" :show-page-size-selector="false" @update:page="page = $event" />
    </template>
  </section>
</template>
