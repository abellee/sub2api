<script setup lang="ts">
import { getAirdropEffect } from './effects'
withDefaults(defineProps<{ effect?: string; result?: 'won' | 'empty'; fullscreen?: boolean; lidImageUrl?: string; active?: boolean }>(), { active: true })
const emit = defineEmits<{ ready: []; opened: []; loaded: []; progress: [value: number]; loadError: [] }>()
</script>

<template>
  <component :is="getAirdropEffect(effect).component" :result="result" :fullscreen="fullscreen" :lid-image-url="lidImageUrl" :active="active" @loaded="emit('loaded')" @progress="emit('progress', $event)" @load-error="emit('loadError')" @ready="emit('ready')" @opened="emit('opened')" />
</template>
