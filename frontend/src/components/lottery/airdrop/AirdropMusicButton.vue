<script setup lang="ts">
defineProps<{ playing: boolean }>()
defineEmits<{ toggle: [] }>()
</script>
<template>
  <button type="button" class="airdrop-music-button" :aria-label="playing ? '关闭背景音乐' : '开启背景音乐'" :aria-pressed="playing" :title="playing ? '关闭背景音乐' : '开启背景音乐（音量 50%）'" @click="$emit('toggle')">
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><path d="M11 4L5 9H2V15H5L11 20Z" /><path v-if="playing" d="M15 8Q19 12 15 16M18 4Q25 12 18 20" /><path v-else d="M16 9L22 15M22 9L16 15" /></svg>
  </button>
</template>
<style scoped>
.airdrop-music-button{display:grid;place-items:center;width:38px;height:34px;flex-shrink:0;border:1px solid #94a46a66;background:#111a11;color:#b9c795;cursor:pointer}.airdrop-music-button svg{width:21px;height:21px}.airdrop-music-button[aria-pressed=true]{color:#e8ebaf;border-color:#d1dc97}.airdrop-music-button:focus-visible{outline:2px solid #e1e8ad;outline-offset:3px}
</style>
