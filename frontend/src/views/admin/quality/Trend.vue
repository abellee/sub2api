<script setup lang="ts">
import { computed } from 'vue'
import { fmt } from './analysis'
const props = defineProps<{ label: string; unit: string; values: (number | undefined)[]; labels: string[] }>()
const max = computed(() => Math.max(0.0001, ...props.values.map((v) => v ?? 0)))
</script>
<template>
  <article class="card min-w-0 p-4">
    <div class="q-between">
      <b>{{ label }}</b
      ><small>{{ fmt(values[values.length - 1], unit, unit === ' USD' ? 4 : 1) }}</small>
    </div>
    <div class="q-chart" :aria-label="label">
      <span
        v-for="(v, i) in values"
        :key="i"
        :title="labels[i] + ' · ' + fmt(v, unit, unit === ' USD' ? 4 : 1)"
        :style="{ height: v == null ? '100%' : Math.max(3, (100 * v) / max) + '%' }"
        :class="{ missing: v == null }"
      ></span>
    </div>
    <div class="q-between">
      <small>{{ labels[0] }}</small
      ><small>{{ labels[labels.length - 1] }}</small>
    </div>
  </article>
</template>
