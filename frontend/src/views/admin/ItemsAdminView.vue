<script setup lang="ts">
import { ref } from 'vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import PointsItemsPanel from '@/components/admin/points/PointsItemsPanel.vue'
import ItemGrantRecords from '@/components/admin/points/ItemGrantRecords.vue'
const tab = ref('items')
</script>

<template>
  <AppLayout>
    <div class="mx-auto w-full max-w-4xl">
      <div role="tablist" aria-label="道具管理" class="mb-5 flex gap-2">
        <button id="items-tab" type="button" role="tab" :aria-selected="tab === 'items'" aria-controls="items-panel" class="btn" :class="tab === 'items' ? 'btn-primary' : 'btn-secondary'" @click="tab = 'items'">道具列表</button>
        <button id="grants-tab" type="button" role="tab" :aria-selected="tab === 'grants'" aria-controls="grants-panel" class="btn" :class="tab === 'grants' ? 'btn-primary' : 'btn-secondary'" @click="tab = 'grants'">发放记录</button>
      </div>
      <div v-show="tab === 'items'" id="items-panel" role="tabpanel" aria-labelledby="items-tab"><PointsItemsPanel /></div>
      <div v-if="tab === 'grants'" id="grants-panel" role="tabpanel" aria-labelledby="grants-tab"><ItemGrantRecords /></div>
    </div>
  </AppLayout>
</template>
