<script setup lang="ts">
import { onMounted, watch } from 'vue'
const props = defineProps<{ result?: 'won' | 'empty' }>()
const emit = defineEmits<{ ready: []; opened: [] }>()
onMounted(() => emit('ready'))
watch(() => props.result, result => { if (result) emit('opened') }, { flush: 'post' })
</script>
<template>
  <svg class="airdrop-parachute mx-auto h-28 w-28" viewBox="0 0 120 132" fill="none" aria-hidden="true"><path d="M12 43a48 38 0 0 1 96 0H12Z" fill="#fbbf24" /><path d="M36 43a24 38 0 0 1 48 0" fill="#fb923c" /><path d="m12 43 35 44m61-44L73 87M36 43l17 44m31-44L67 87" stroke="#f59e0b" stroke-width="2"/><rect x="37" y="84" width="46" height="37" rx="5" fill="#8b5cf6"/><path d="M60 84v37M37 96h46" stroke="#fef3c7" stroke-width="6"/><path d="M60 84c-23-21-25 8 0 0Zm0 0c23-21 25 8 0 0Z" stroke="#fef3c7" stroke-width="4"/></svg>
</template>
<style scoped>
.airdrop-parachute{animation:airdrop-sway 3s ease-in-out infinite;transform-origin:50% 15%}
@keyframes airdrop-sway{0%,100%{transform:translateY(0) rotate(-5deg)}50%{transform:translateY(5px) rotate(5deg)}}
@media(prefers-reduced-motion:reduce){.airdrop-parachute{animation:none}}
</style>
