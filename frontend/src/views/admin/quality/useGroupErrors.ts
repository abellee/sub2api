import { reactive, shallowRef, watch } from 'vue'
import { quality, type ErrorStats } from '@/api/admin/quality'

export function useGroupErrors(group: () => number) {
  const current = shallowRef<GroupErrors>()
  watch(group, (id, _, cleanup) => {
    if (!id) {
      current.value = undefined
      return
    }
    // Each group owns its response, including a reset that finishes after switching tabs.
    const state = reactive<GroupErrors>({
      data: {}, busy: false, failed: false, now: Math.floor(Date.now() / 1000),
      async load(account?: number) {
        if (state.busy || (account && !window.confirm('解除本组对账号 #' + account + ' 的报错限制？派生组会同步解除这条限制，其他限制保留。'))) return
        state.busy = true
        try {
          state.data = await quality.errorStats(id, account)
          state.failed = false
        } catch {
          state.failed = true
        } finally {
          state.busy = false
        }
      },
    })
    current.value = state
    if (!document.hidden) void state.load()
    const timer = setInterval(() => {
      if (document.hidden) return
      state.now = Math.floor(Date.now() / 1000)
      if (state.now % 5 === 0) void state.load()
    }, 1000)
    cleanup(() => clearInterval(timer))
  }, { immediate: true })
  return current
}

export interface GroupErrors {
  data: Record<number, ErrorStats>
  busy: boolean
  failed: boolean
  now: number
  load: (account?: number) => Promise<void>
}
