<template>
  <StudioLayout class="plaza-workspace">
    <template #filters>
      <PlazaPricingInfo :timestamp="timestamp" />
    </template>
    <ModelPlazaContent variant="console" @timestamp="timestamp = $event" />
  </StudioLayout>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import StudioLayout from '@/components/user/dashboard/studio/DashboardStudioLayout.vue'
import PlazaPricingInfo from '@/components/model-plaza/PlazaPricingInfo.vue'
import ModelPlazaContent from '@/components/model-plaza/ModelPlazaContent.vue'

const timestamp = ref('')
</script>

<style scoped>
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
