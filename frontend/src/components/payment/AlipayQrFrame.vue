<template>
  <div class="relative aspect-square w-full max-w-[320px] overflow-hidden rounded-lg bg-white">
    <div ref="viewport" class="absolute inset-4">
      <iframe
        :src="src"
        :title="title"
        :width="qrSize"
        :height="qrSize"
        class="origin-top-left border-0"
        :style="{ transform: `scale(${width / qrSize})` }"
        scrolling="no"
        sandbox="allow-forms allow-scripts allow-same-origin"
        referrerpolicy="no-referrer"
        @load="loading = false"
      ></iframe>
    </div>
    <div v-if="loading" role="status" class="absolute inset-0 grid place-items-center bg-white">
      <span class="h-10 w-10 animate-spin rounded-full border-4 border-[#00AEEF] border-t-transparent"></span>
      <span class="sr-only">{{ t('common.loading') }}</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useElementSize } from '@vueuse/core'
import { useI18n } from 'vue-i18n'

defineProps<{ src: string; title: string }>()

const { t } = useI18n()
// 支付宝按 payd/alipay.go 的 QRCodeWidth 固定出码，缩放整个页面以保留原码和 Logo。
const qrSize = 220
const viewport = ref<HTMLElement | null>(null)
const { width } = useElementSize(viewport)
const loading = ref(true)
</script>
