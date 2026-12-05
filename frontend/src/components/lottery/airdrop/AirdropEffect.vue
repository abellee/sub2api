<script setup lang="ts">
import { getAirdropEffect } from './effects'
defineProps<{ effect?: string; result?: 'won' | 'empty'; fullscreen?: boolean; lidImageUrl?: string }>()
const emit = defineEmits<{ ready: [] }>()
</script>

<template>
  <component :is="getAirdropEffect(effect).component" :result="result" :fullscreen="fullscreen" :lid-image-url="lidImageUrl" @ready="emit('ready')" />
</template>
