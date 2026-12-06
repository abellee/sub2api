<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ItemUseAnimation from '@/components/user/ItemUseAnimation.vue'
import { itemAnchorPoint, type ItemAnimationTarget, type AnimationPoint } from '@/utils/itemAnimation'

defineProps<{ cover: string; asset: string; target: ItemAnimationTarget; kind: string }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const revision = ref(0), playing = ref(false)
const origin = ref<AnimationPoint>()
const regions = computed(() => [
  { name: 'sidebar', targets: ['balance', 'points_sidebar', 'items_sidebar'] },
  { name: 'overview', targets: ['points_overview', 'items_overview'] }
])
function play(event: Event) {
  if (event.currentTarget instanceof Element) origin.value = itemAnchorPoint(event.currentTarget)
  revision.value++; playing.value = true
}
</script>

<template>
  <BaseDialog :show="true" :title="t('common.pointsCatalog.previewUse')" width="wide" :z-index="60" @close="emit('close')">
    <p class="mb-4 text-sm text-gray-500">{{ t('common.pointsCatalog.usePreviewHint') }}</p>
    <div class="use-preview-stage" data-item-animation-preview>
      <section v-for="region in regions" :key="region.name" :class="'use-preview-' + region.name">
        <h4>{{ t('common.pointsCatalog.targetRegions.' + region.name) }}</h4>
        <div v-for="anchor in region.targets" :key="anchor" :data-item-animation-target="anchor" class="use-preview-anchor">{{ t('common.pointsCatalog.animationTargets.' + anchor) }}</div>
      </section>
    </div>
    <button type="button" class="btn btn-primary mt-4" data-testid="play-use-preview" :disabled="playing" @click="play">{{ t('common.pointsCatalog.previewUse') }}</button>
    <ItemUseAnimation v-if="playing" :key="revision" :cover="cover" :asset="asset" :target="target" :kind="kind" :label="t('common.pointsCatalog.previewOnly')" :origin="origin" preview @complete="playing = false" />
  </BaseDialog>
</template>

<style scoped>
.use-preview-stage{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,2fr);gap:12px;padding:12px;border-radius:16px;background:#f2f4fa}.use-preview-stage section{display:grid;align-content:start;gap:14px}.use-preview-stage h4{font-size:12px;color:#77809b;margin:0}.use-preview-anchor{overflow-wrap:anywhere;padding:12px;border-radius:10px;background:white;color:#46527c;font-size:13px;box-shadow:0 2px 8px #0001}.dark .use-preview-stage{background:#171d2c}.dark .use-preview-anchor{background:#2a3246;color:#d0d8ef}
</style>
