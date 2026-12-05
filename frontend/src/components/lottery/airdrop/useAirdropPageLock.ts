import { onBeforeUnmount, watch, type Ref } from 'vue'

let locks = 0
let root: HTMLElement | null, wasInert = false, bodyOverflow = '', pageOverflow = ''

export function useAirdropPageLock(active: Readonly<Ref<boolean>>) {
  let locked = false
  function update(value: boolean) {
    if (value === locked) return
    locked = value
    if (value) {
      if (locks++ > 0) return
      root = document.getElementById('app'); wasInert = !!root?.hasAttribute('inert')
      root?.setAttribute('inert', '')
      bodyOverflow = document.body.style.overflow; pageOverflow = document.documentElement.style.overflow
      document.body.style.overflow = 'hidden'; document.documentElement.style.overflow = 'hidden'
    } else if (--locks === 0) {
      if (!wasInert) root?.removeAttribute('inert')
      document.body.style.overflow = bodyOverflow; document.documentElement.style.overflow = pageOverflow
      root = null
    }
  }
  watch(active, update, { immediate: true, flush: 'sync' })
  onBeforeUnmount(() => update(false))
}
