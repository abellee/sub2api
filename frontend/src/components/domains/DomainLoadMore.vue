<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()
const props = defineProps<{ loading: boolean; error?: string }>()
const emit = defineEmits<{ load: [] }>()
const trigger = ref<HTMLElement>()
let observer: IntersectionObserver | undefined

onMounted(() => {
  if (!trigger.value || typeof IntersectionObserver === 'undefined') return
  observer = new IntersectionObserver(([entry]) => {
    if (entry.isIntersecting && !props.loading && !props.error) emit('load')
  }, { rootMargin: '0px 0px 180px' })
  observer.observe(trigger.value)
})
onUnmounted(() => observer?.disconnect())
</script>

<template>
  <div ref="trigger" class="flex flex-wrap items-center justify-center gap-2 pt-4 text-sm" aria-live="polite">
    <span v-if="error" role="alert" class="text-red-500">{{ error }}</span>
    <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="emit('load')">
      {{ t(loading ? 'common.loading' : error ? 'domains.retry' : 'domains.more') }}
    </button>
  </div>
</template>
