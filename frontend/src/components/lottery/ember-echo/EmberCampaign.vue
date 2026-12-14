<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useAuthStore } from '@/stores/auth'
import { apiClient } from '@/api/client'
import { useRoute, useRouter } from 'vue-router'
import { createDefaultLotteryClient } from '@/api/lotteryClient'
import EmberEchoLayout from './EmberEchoLayout.vue'
const props = defineProps<{ runId?: number }>()
const emit = defineEmits<{ exit: [] }>()
const client = createDefaultLotteryClient()
const route = useRoute()
const router = useRouter()
const remaining = ref<number>()
const auth = useAuthStore()
const run = computed(() => props.runId ? String(props.runId) : route.query.run_id)
watch([run, () => auth.user?.id], async ([id, loggedIn], _, onCleanup) => {
  remaining.value = undefined
  if (!loggedIn || typeof id !== 'string' || !/^-?[1-9]\d*$/.test(id)) return
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  try {
    const { data } = await apiClient.get<{ balance: string }>('/user/ember-pool', { signal: controller.signal })
    const [units, fraction = ''] = data.balance.split('.')
    if (!controller.signal.aborted) remaining.value = Number(`${units}.${fraction.slice(0, 2)}`)
  } catch (error) {
    if (!controller.signal.aborted) console.error('余烬奖池加载失败', error)
  }
}, { immediate: true })
</script>
<template>
  <div v-if="!runId" class="fixed inset-0 bg-cover bg-center" style="background-image: url(/campaign/ember-echo/entry/ruins-cover.jpg)" />
  <EmberEchoLayout :remaining-amount="remaining" :client="auth.isAuthenticated ? client : undefined" :key="`${run}:${auth.user?.id}`" :run-id="typeof run === 'string' ? run : 'preview-01'" @exit="runId ? emit('exit') : router.replace('/home')" />
</template>
