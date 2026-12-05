<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import AirdropEffect from './AirdropEffect.vue'
import { getAirdropEffect } from './effects'
import { useAirdropPageLock } from './useAirdropPageLock'
import AirdropRewardModal from './AirdropRewardModal.vue'
import type { ManagedItem } from '@/api/pointsShop'
const props = defineProps<{ show: boolean; effect?: string; lidImageUrl?: string; rewardItem?: ManagedItem; rewardQuantity?: number }>()
const emit = defineEmits<{ close: [] }>()
const replay = ref(0), ready = ref(false), result = ref<'won' | 'empty'>()
const fullscreen = ref(false)
const reward = ref<{ name: string; quantity: number; item_id?: number; item?: ManagedItem } | null>(null)
useAirdropPageLock(computed(() => props.show || !!reward.value))
function leave() {
  reward.value = null
  emit('close')
}
function opened() {
  if (result.value === 'won') reward.value = { name: props.rewardItem?.name || '示例空投物资', quantity: props.rewardQuantity || 1, item_id: props.rewardItem?.id, item: props.rewardItem }
}
function restart() { replay.value++; ready.value = false; result.value = undefined }
watch(() => [props.show, props.effect], restart)
watch(() => props.show, show => { fullscreen.value = false; if (show) reward.value = null })
</script>
<template>
  <BaseDialog :show="show" title="空投特效预览" width="full" :fullscreen="fullscreen" :z-index="2400" @close="leave">
    <div v-if="show" class="airdrop-preview-stage" :class="{ 'preview-fullscreen': fullscreen }" data-testid="airdrop-preview-stage">
      <AirdropEffect :key="replay" :effect="effect" :fullscreen="getAirdropEffect(effect).layout === 'fullscreen'" :result="result" :lid-image-url="lidImageUrl" @ready="ready = true" @opened="opened" />
      <div class="airdrop-preview-tools" data-testid="airdrop-preview-tools">
        <span>仅预览，不投放资源</span>
        <button type="button" :aria-pressed="fullscreen" @click="fullscreen = !fullscreen">{{ fullscreen ? '退出全屏' : '全屏预览' }}</button>
        <button type="button" @click="restart">重播降落</button>
        <button type="button" :disabled="!ready" @click="result = 'empty'">查看空箱</button>
        <button type="button" @click="leave">关闭预览</button>
      </div>
    </div>
    <template #footer>
      <div class="airdrop-panel" data-testid="airdrop-preview-controls">
        <strong class="airdrop-panel-title">{{ effect === 'military' ? '军用补给空投' : 'TokenFree 资源空投' }}</strong>
        <span class="airdrop-panel-provider">资源由 TokenFree 提供</span>
        <p role="status" class="airdrop-panel-status">{{ !ready ? '补给正在降落…' : result ? '资源箱已打开' : '补给已落地，等待开启' }}</p>
        <div class="airdrop-panel-actions">
          <button type="button" class="airdrop-panel-open" aria-label="打开资源箱" data-testid="airdrop-preview-open" :disabled="!ready || !!result" @click="result = 'won'">{{ result ? '资源箱已打开' : ready ? '打开补给箱' : '等待落地' }}</button>
          <button type="button" class="airdrop-panel-dismiss" @click="leave">离开空投区域</button>
        </div>
      </div>
    </template>
  </BaseDialog>
  <Teleport to="body"><AirdropRewardModal :reward="reward" preview @close="reward = null" /></Teleport>
</template>
<style src="./airdropControls.css"></style>
<style scoped>
.airdrop-preview-stage{position:relative;display:grid;place-items:center;height:min(65dvh,640px);min-height:280px;overflow:hidden;border-radius:12px;background:linear-gradient(145deg,#293a3522,#55634f0a)}
.airdrop-preview-stage.preview-fullscreen{height:100%;min-height:0;border-radius:0;background:transparent}
.airdrop-preview-tools{position:absolute;right:16px;bottom:16px;z-index:2;display:grid;grid-template-columns:repeat(2,1fr);gap:8px;width:208px;padding:12px;border:1px solid #d5c6a726;border-radius:10px;background:#22291de8;color:#deddd2;pointer-events:auto}
.airdrop-preview-tools span{grid-column:1/-1;text-align:center;font-size:11px;color:#bab9ad}
.airdrop-preview-tools button{padding:6px 8px;border:1px solid #d5c6a740;border-radius:5px;background:#3d4432;font-size:12px}
.airdrop-preview-tools button:disabled{opacity:.45}
.airdrop-preview-tools button:focus-visible{outline:2px solid #fef3c7;outline-offset:2px}
@media(max-width:960px){.preview-fullscreen .airdrop-preview-tools{bottom:calc(max(4vh,24px) + 182px)}}
</style>
