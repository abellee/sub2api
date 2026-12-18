<template>
  <StudioLayout class="plaza-workspace">
    <template #filters>
      <span class="plaza-updated">{{ timestamp }}</span>
    </template>
    <ModelPlazaContent variant="console" @timestamp="timestamp = $event" />
  </StudioLayout>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import StudioLayout from '@/components/user/dashboard/studio/DashboardStudioLayout.vue'
import ModelPlazaContent from '@/components/model-plaza/ModelPlazaContent.vue'

const timestamp = ref('')
</script>

<style scoped>
.plaza-updated {
  margin-left: auto;
  font-size: 12px;
  color: var(--studio-muted);
  text-align: right;
  font-variant-numeric: tabular-nums;
}
@media (min-width: 860px) {
  .plaza-workspace :deep(.studio-navigation:has(.pinned-announcement) .studio-toolbar) {
    grid-column: 3;
  }
}
@media (min-width: 761px) {
  .plaza-workspace :deep(.studio-workspace) {
    display: grid;
    grid-template-rows: auto minmax(0, 1fr);
    grid-template-columns: minmax(0, 1fr);
    height: 100dvh;
    min-height: 0;
  }
  .plaza-workspace :deep(.studio-workspace > main) {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: minmax(0, 1fr);
    min-height: 0;
  }
}
</style>
