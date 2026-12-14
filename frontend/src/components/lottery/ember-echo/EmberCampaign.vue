<script setup lang="ts">
import { computed } from 'vue'
import { useAuthStore } from '@/stores/auth'
import { useRoute, useRouter } from 'vue-router'
import { createDefaultLotteryClient } from '@/api/lotteryClient'
import EmberEchoLayout from './EmberEchoLayout.vue'
const props = defineProps<{ runId?: number }>()
const emit = defineEmits<{ exit: [] }>()
const client = createDefaultLotteryClient()
const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const run = computed(() => props.runId ? String(props.runId) : route.query.run_id)
</script>
<template>
  <div v-if="!runId" class="fixed inset-0 bg-cover bg-center" style="background-image: url(/campaign/ember-echo/entry/ruins-cover.jpg)" />
  <EmberEchoLayout :client="auth.isAuthenticated ? client : undefined" :key="`${run}:${auth.user?.id}`" :run-id="typeof run === 'string' ? run : 'preview-01'" @exit="runId ? emit('exit') : router.replace('/home')" />
</template>
