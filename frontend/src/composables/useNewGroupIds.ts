import { shallowRef, watchEffect, type Ref } from 'vue'

const newGroupDuration = 72 * 60 * 60 * 1000

export function useNewGroupIds(groups: Ref<readonly { id: number; created_at?: string }[]>) {
  const ids = shallowRef(new Set<number>())

  watchEffect((onCleanup) => {
    let timer: ReturnType<typeof setTimeout>
    function refresh() {
      const now = Date.now()
      const recent = new Set<number>()
      let nextExpiry = Infinity
      for (const group of groups.value) {
        if (!group.created_at) continue
        const created = Date.parse(group.created_at)
        const expiry = created + newGroupDuration
        if (created <= now && now < expiry) {
          recent.add(group.id)
          nextExpiry = Math.min(nextExpiry, expiry)
        }
      }
      ids.value = recent
      if (nextExpiry < Infinity) timer = setTimeout(refresh, nextExpiry - now)
    }
    refresh()
    onCleanup(() => clearTimeout(timer))
  })

  return ids
}
