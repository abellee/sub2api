<script setup lang="ts">
/**
 * 抽奖管理页（并入 Sub2API，管理员）：挂 LotteryAdminPanel。
 */
import { ref } from 'vue'
import { useRoute } from 'vue-router'
import AirdropAdminPanel from '@/components/lottery/AirdropAdminPanel.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import LotteryAdminPanel from '@/components/lottery/LotteryAdminPanel.vue'
import { createDefaultLotteryClient } from '@/api/lotteryClient'

const client = createDefaultLotteryClient()
const tab = ref<'lottery' | 'airdrop'>(useRoute().query.tab === 'airdrop' ? 'airdrop' : 'lottery')
</script>

<template>
  <AppLayout>
    <div class="mx-auto w-full max-w-4xl">
      <div role="tablist" aria-label="抽奖管理分类" class="mb-5 flex gap-2 border-b border-gray-200 pb-3 dark:border-dark-700"><button type="button" role="tab" :aria-selected="tab === 'lottery'" class="btn btn-sm" :class="tab === 'lottery' ? 'btn-primary' : 'btn-ghost'" @click="tab = 'lottery'">抽奖活动</button><button type="button" role="tab" :aria-selected="tab === 'airdrop'" class="btn btn-sm" :class="tab === 'airdrop' ? 'btn-primary' : 'btn-ghost'" @click="tab = 'airdrop'">空投</button></div>
      <LotteryAdminPanel v-if="tab === 'lottery'" :client="client" />
      <AirdropAdminPanel v-else :client="client" />
    </div>
  </AppLayout>
</template>
