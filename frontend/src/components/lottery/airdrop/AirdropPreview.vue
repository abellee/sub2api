<script setup lang="ts">
import { ref, watch } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import AirdropEffect from './AirdropEffect.vue'
import { getAirdropEffect } from './effects'
const props = defineProps<{ show: boolean; effect?: string; lidImageUrl?: string }>()
const emit = defineEmits<{ close: [] }>()
const replay = ref(0), ready = ref(false), result = ref<'won' | 'empty'>()
const fullscreen = ref(false)
function restart() { replay.value++; ready.value = false; result.value = undefined }
watch(() => [props.show, props.effect], restart)
watch(() => props.show, () => { fullscreen.value = false })
</script>
<template>
  <BaseDialog :show="show" title="空投特效预览" width="full" :fullscreen="fullscreen" :z-index="2400" @close="emit('close')">
    <div v-if="show" class="airdrop-preview-stage" :class="{ 'preview-fullscreen': fullscreen }" data-testid="airdrop-preview-stage"><AirdropEffect :key="replay" :effect="effect" :fullscreen="getAirdropEffect(effect).layout === 'fullscreen'" :result="result" :lid-image-url="lidImageUrl" @ready="ready = true" /></div>
    <template #footer><div class="flex flex-wrap items-center justify-between gap-3"><p class="text-xs text-gray-500">TokenFree 资源补给 · 仅预览，不投放资源</p><div class="flex flex-wrap gap-2"><button type="button" class="btn btn-secondary btn-sm" :aria-pressed="fullscreen" @click="fullscreen = !fullscreen">{{ fullscreen ? '退出全屏' : '全屏预览' }}</button><button type="button" class="btn btn-secondary btn-sm" @click="restart">重播降落</button><button type="button" class="btn btn-secondary btn-sm" :disabled="!ready" @click="result = 'won'">打开资源箱</button><button type="button" class="btn btn-secondary btn-sm" :disabled="!ready" @click="result = 'empty'">查看空箱</button><button type="button" class="btn btn-primary btn-sm" @click="emit('close')">关闭预览</button></div></div></template>
  </BaseDialog>
</template>
<style scoped>
.airdrop-preview-stage{position:relative;display:grid;place-items:center;height:min(65dvh,640px);min-height:280px;overflow:hidden;border-radius:12px;background:linear-gradient(145deg,#293a3522,#55634f0a)}
.airdrop-preview-stage.preview-fullscreen{height:100%;min-height:0;border-radius:0;background:transparent}
</style>
