import { defineStore } from 'pinia'
import { ref } from 'vue'
import { fetchThreeNetworkEndpointStatus, type ThreeNetworkEndpointStatus } from '@/api/threeNetworkOptimization'

export const useThreeNetworkEndpointStore = defineStore('threeNetworkEndpoint', () => {
  const status = ref<ThreeNetworkEndpointStatus | null>(null)
  const receivedAt = ref(0)
  let pending: Promise<void> | null = null

  function refresh(): Promise<void> {
    if (pending) return pending
    if (receivedAt.value && Date.now() - receivedAt.value < 60_000) return Promise.resolve()
    pending = fetchThreeNetworkEndpointStatus().then(value => {
      status.value = value
      receivedAt.value = Date.now()
    }).catch(() => { /* Preserve the last known route if the status service is unavailable. */ })
      .finally(() => { pending = null })
    return pending
  }
  return { status, receivedAt, refresh }
})
