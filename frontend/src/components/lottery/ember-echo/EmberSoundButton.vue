<script setup lang="ts">
defineProps<{ enabled: boolean }>()
defineEmits<{ toggle: [] }>()
</script>
<template>
      <button
        type="button" class="sound-toggle" :aria-pressed="enabled"
        :aria-label="enabled ? '关闭背景音乐' : '开启背景音乐'"
        :title="enabled ? '关闭背景音乐和音效' : '开启背景音乐和音效（音量 50%）'"
        @click="$emit('toggle')"
      >
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
          <path d="M3 9h4l5-4v14l-5-4H3z" />
          <path v-if="enabled" d="M16 9a4.5 4.5 0 0 1 0 6m3-9a8.5 8.5 0 0 1 0 12" />
          <path v-else d="m16 10 5 5m0-5-5 5" />
        </svg>
      </button>
</template>
<style scoped>
button { cursor: pointer; color: #eddbbc; border: 1px solid #d5b67e70; background: #100c1ac9; }
button:hover, button:focus-visible { border-color: #ffe0a4; box-shadow: 0 0 18px #e9aa4730; }
button:focus-visible { outline: 1px solid #ffe0a4; outline-offset: 3px; }
.sound-toggle { position: absolute; top: 13px; right: 13px; width: 34px; height: 34px; padding: 7px; border-radius: 50%; }
.sound-toggle.scene { z-index: 2; top: max(20px, env(safe-area-inset-top)); right: max(22px, env(safe-area-inset-right)); width: 44px; height: 44px; padding: 10px; }
.sound-toggle[aria-pressed='true'] { color: #ffdc94; border-color: #e5bd77; background: radial-gradient(#5e4128, #1d1222); }
</style>
