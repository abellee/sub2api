<script setup lang="ts">
withDefaults(defineProps<{ progress: number; failed?: boolean }>(), { failed: false })
defineEmits<{ retry: [] }>()
</script>
<template>
  <div class="airdrop-load" role="status">
    <span>{{ failed ? '场景加载失败' : progress >= 100 ? '空投区准备就绪' : '正在加载空投区' }} · {{ Math.round(progress) }}%</span>
    <div role="progressbar" aria-label="空投区加载进度" :aria-valuenow="Math.round(progress)" :aria-valuemin="0" :aria-valuemax="100"><i :style="{ width: progress + '%' }" /></div>
    <button v-if="failed" type="button" @click="$emit('retry')">重新加载场景</button>
  </div>
</template>
<style scoped>
.airdrop-load{width:100%;margin:12px 0;color:#a8b78b;font-size:11px;letter-spacing:1px}.airdrop-load [role=progressbar]{height:3px;margin-top:8px;background:#8a9a5033}.airdrop-load i{display:block;height:100%;background:#c5d29a;transition:width .2s}.airdrop-load button{margin-top:9px;text-decoration:underline;color:#e0bd98}
</style>
