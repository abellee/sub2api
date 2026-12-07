<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { listAirdropParticipants, type AirdropParticipantPage } from '@/api/airdrop'
import type { LotteryClient } from '@/api/lotteryClient'
import Pagination from '@/components/common/Pagination.vue'
import '@/styles/key-dialog.css'

const props = defineProps<{ airdropId: number; client: LotteryClient }>()
const page = ref(1), loading = ref(false), error = ref('')
const result = ref<AirdropParticipantPage>({ items: [], total: 0, page: 1, page_size: 20 })
let version = 0
async function load() {
  const current = ++version
  loading.value = true; error.value = ''
  try {
    const data = await listAirdropParticipants(props.client, props.airdropId, page.value)
    if (current === version) result.value = data
  } catch (e) { if (current === version) error.value = e instanceof Error ? e.message : '参与用户加载失败' }
  finally { if (current === version) loading.value = false }
}
watch(() => props.airdropId, () => { page.value = 1 })
watch([page, () => props.airdropId], load, { immediate: true })
onBeforeUnmount(() => { version++ })
</script>

<template>
  <section class="key-dialog airdrop-participants" aria-label="空投参与用户" :aria-busy="loading">
    <div class="participants-toolbar"><p>本期完成过搜寻的用户 · 含空箱 · 共 {{ result.total }} 人</p><button type="button" class="btn key-dialog-button key-dialog-cancel" :disabled="loading" @click="load">刷新</button></div>
    <p v-if="loading" role="status" class="participants-state">加载中…</p>
    <p v-else-if="error" role="alert" class="participants-state">{{ error }} <button type="button" class="underline" @click="load">重试</button></p>
    <template v-else>
      <p v-if="!result.total" class="participants-state">暂无用户完成搜寻。</p>
      <div v-else class="participants-table">
        <table>
          <thead><tr><th>用户邮箱 / 备注</th><th>搜寻次数</th><th>中奖次数</th></tr></thead>
          <tbody><tr v-for="user in result.items" :key="user.user_id">
            <td><div class="participants-identity"><span>{{ user.email || `用户 ${user.user_id}` }}</span><span v-if="user.notes" class="participants-note">{{ user.notes }}</span></div></td>
            <td class="participants-count">{{ user.search_count.toLocaleString() }}</td><td class="participants-count">{{ user.win_count.toLocaleString() }}</td>
          </tr></tbody>
        </table>
      </div>
      <Pagination v-if="result.total > 20" :page="page" :total="result.total" :page-size="20" :show-page-size-selector="false" @update:page="page = $event" />
    </template>
  </section>
</template>

<style scoped>
.airdrop-participants{color:var(--key-form-ink);font-size:13px}.participants-toolbar{display:flex;align-items:center;justify-content:space-between;gap:12px;margin-bottom:16px}.participants-toolbar p{color:var(--key-form-muted);font-size:12px;line-height:1.8}.participants-state{padding:28px 0;text-align:center;color:var(--key-form-muted)}.participants-state[role=alert]{color:#e5484d}.participants-table{overflow-x:auto;margin-bottom:16px}table{width:100%;text-align:left}th{padding:12px;color:var(--key-form-muted);font-size:12px;font-weight:500;border-bottom:1px solid var(--key-form-line);white-space:nowrap}td{padding:14px 12px;border-bottom:1px solid var(--key-form-line)}.participants-identity{display:flex;align-items:baseline;flex-wrap:wrap;gap:6px 10px;min-width:180px;overflow-wrap:anywhere}.participants-note{color:var(--key-form-muted);font-size:12px;white-space:pre-wrap}.participants-count{font-variant-numeric:tabular-nums;white-space:nowrap}th:not(:first-child),.participants-count{text-align:right}
</style>
