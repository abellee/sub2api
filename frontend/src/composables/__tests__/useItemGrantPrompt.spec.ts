import { beforeEach, expect, it } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick } from 'vue'
import { useAuthStore } from '@/stores/auth'
import { useItemGrantPrompt } from '../useItemGrantPrompt'
import type { ItemGrant } from '@/api/inventory'

const grant: ItemGrant = { id: 1, user_id: 2, item_id: 7, name: '护盾', description: '', quantity: 1, cover_asset: 'cover', general_animation_asset: '', created_at: new Date().toISOString() }
beforeEach(() => { setActivePinia(createPinia()); localStorage.clear(); useAuthStore().user = { id: 2 } as never })

it('queues each receipt once, persists acknowledgement and ignores another identity', () => {
  const prompt = useItemGrantPrompt()
  expect(prompt.enqueue({ ...grant, user_id: 0 })).toBe(false)
  expect(prompt.enqueue(grant)).toBe(true)
  expect(prompt.enqueue(grant)).toBe(false)
  expect(prompt.enqueue({ ...grant, id: 2 })).toBe(true)
  expect(prompt.current.value?.id).toBe(1)
  prompt.acknowledge()
  expect(prompt.current.value?.id).toBe(2)
  expect(useItemGrantPrompt().enqueue(grant)).toBe(false)
})

it('clears queued rewards on identity change and tolerates broken storage', async () => {
  const prompt = useItemGrantPrompt()
  localStorage.setItem('item_grant_popup_2', 'invalid')
  expect(prompt.enqueue(grant)).toBe(true)
  useAuthStore().user = null
  await nextTick()
  expect(prompt.current.value).toBeNull()
  expect(prompt.enqueue(grant)).toBe(false)
})
it('acknowledges the exact airdrop grant before or after its socket notification without discarding another grant', () => {
  const prompt = useItemGrantPrompt()
  prompt.enqueue(grant)
  prompt.enqueue({ ...grant, id: 2 })
  prompt.acknowledge(2)
  expect(prompt.current.value?.id).toBe(1)
  expect(prompt.enqueue({ ...grant, id: 2 })).toBe(false)
  prompt.acknowledge(3)
  expect(prompt.enqueue({ ...grant, id: 3 })).toBe(false)
  expect(prompt.current.value?.id).toBe(1)
})
