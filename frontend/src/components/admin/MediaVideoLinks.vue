<template>
  <div class="min-w-0 space-y-1 text-xs" data-testid="video-links">
    <div v-for="link in links" :key="link.label" class="flex min-w-0 items-center gap-2">
      <span class="shrink-0 font-medium">{{ link.label }}</span>
      <template v-if="link.url && /^https?:\/\//i.test(link.url)">
        <a class="min-w-0 max-w-64 truncate text-primary-500 underline" :href="link.url" :title="link.url" target="_blank" rel="noreferrer noopener">{{ link.url }}</a>
        <button type="button" class="shrink-0 text-primary-500" @click="copy(link.url)">{{ t('mediaService.upstreamLinks.copy') }}</button>
      </template>
      <span v-else class="text-gray-500">{{ t('mediaService.issues.notSaved') }}</span>
    </div>
    <p v-if="notice" role="status">{{ notice }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'

const props = defineProps<{ source: string; r2?: string }>()
const { t } = useI18n()
const links = computed(() => [
  { label: t('mediaService.issues.provider'), url: props.source },
  { label: 'R2', url: props.r2 }
])
const notice = ref('')
async function copy(value: string) {
  try {
    await navigator.clipboard.writeText(value)
    notice.value = t('mediaService.upstreamLinks.copied')
  } catch { notice.value = t('mediaService.issues.copyFailed') }
}
</script>
