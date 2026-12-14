<script setup lang="ts">
/**
 * 抽奖管理页（并入 Sub2API，管理员）：挂 LotteryAdminPanel。
 */
import { ref } from 'vue'
import { useRoute } from 'vue-router'
import AirdropAdminPanel from '@/components/lottery/AirdropAdminPanel.vue'
import EmberAdminPanel from '@/components/lottery/ember-echo/EmberAdminPanel.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import LotteryAdminPanel from '@/components/lottery/LotteryAdminPanel.vue'
import { createDefaultLotteryClient } from '@/api/lotteryClient'

const client = createDefaultLotteryClient()
const initial = useRoute().query.tab
const tab = ref(initial === 'airdrop' || initial === 'ember-echo' ? initial : 'lottery')
</script>

<template>
  <AppLayout>
    <div class="mx-auto w-full max-w-4xl">
      <div role="tablist" aria-label="抽奖管理分类" class="mb-5 flex gap-2 border-b border-gray-200 pb-3 dark:border-dark-700">
        <button v-for="(label, key) in { lottery: '抽奖活动', airdrop: '空投', 'ember-echo': '余烬回响' }" :key="key"
          type="button" role="tab" :aria-selected="tab === key" class="btn btn-sm"
          :class="tab === key ? 'btn-primary' : 'btn-ghost'" @click="tab = key">{{ label }}</button>
      </div>
      <LotteryAdminPanel v-if="tab === 'lottery'" :client="client" />
      <AirdropAdminPanel v-else-if="tab === 'airdrop'" :client="client" />
      <EmberAdminPanel v-else :client="client" />
    </div>
  </AppLayout>
</template>
