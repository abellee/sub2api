import { afterEach, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { computed, defineComponent } from 'vue'
import { useAirdropPageLock } from '../airdrop/useAirdropPageLock'

enableAutoUnmount(afterEach)
const Lock = defineComponent({ props: { active: Boolean }, setup(props) { useAirdropPageLock(computed(() => props.active)); return () => null } })
let page: HTMLDivElement | undefined
afterEach(() => { page?.remove(); page = undefined; document.body.style.overflow = ''; document.documentElement.style.overflow = '' })

it('blocks background focus and scrolling until the last airdrop view closes', async () => {
  page = document.createElement('div'); page.id = 'app'; document.body.append(page)
  document.body.style.overflow = 'auto'
  const first = mount(Lock, { props: { active: true } }), second = mount(Lock, { props: { active: true } })
  expect(page.hasAttribute('inert')).toBe(true)
  expect(document.body.style.overflow).toBe('hidden')
  expect(document.documentElement.style.overflow).toBe('hidden')
  await first.setProps({ active: false }); expect(page.hasAttribute('inert')).toBe(true)
  second.unmount(); expect(page.hasAttribute('inert')).toBe(false)
  expect(document.body.style.overflow).toBe('auto')
  expect(document.documentElement.style.overflow).toBe('')
})
it('preserves an existing background lock across open, close and unmount', async () => {
  page = document.createElement('div'); page.id = 'app'; page.setAttribute('inert', ''); document.body.append(page)
  const view = mount(Lock, { props: { active: false } })
  await view.setProps({ active: true }); await view.setProps({ active: false })
  expect(page.hasAttribute('inert')).toBe(true)
  await view.setProps({ active: true }); view.unmount()
  expect(page.hasAttribute('inert')).toBe(true)
})
