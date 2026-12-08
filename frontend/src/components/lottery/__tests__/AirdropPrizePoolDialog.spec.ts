import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { DOMWrapper, enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import AirdropPrizePoolDialog from '../airdrop/AirdropPrizePoolDialog.vue'
import type { LotteryClient } from '@/api/lotteryClient'
const api = vi.hoisted(() => ({ activeAirdrops: vi.fn() }))
vi.mock('@/api/airdrop', async original => ({ ...await original<typeof import('@/api/airdrop')>(), ...api }))
vi.mock('@/api/pointsShop', () => ({ pointsAssetURL: (id: string) => `/assets/${id}` }))
vi.mock('vue-i18n', async original => ({ ...await original<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
beforeEach(() => vi.resetAllMocks())
const body = new DOMWrapper(document.body)
const client = {} as LotteryClient
const run = { id: 8, name: 'Current supply', starts_at: '', ends_at: '', prize_pool: [{ item_id: 7, name: 'Shield', quantity: 2, total_quantity: 10, remaining_quantity: 8 }] }
it('receives live quantities for the selected run without HTTP refreshes', async () => {
  const wrapper = mount(AirdropPrizePoolDialog, { props: { client, run: { ...run, prize_pool: [{ ...run.prize_pool[0]!, remaining_quantity: 6 }] } } }); await flushPromises()
  expect(body.get('[data-testid="airdrop-prize-pool"]').text()).toContain('剩余 6 件')
  expect(body.get('[data-testid="airdrop-prize-pool"]').text()).not.toContain('Other run')
  await wrapper.setProps({ run: { ...run, prize_pool: [{ ...run.prize_pool[0]!, remaining_quantity: 0 }, { item_id: 9, name: 'Legacy', quantity: 1, total_quantity: null, remaining_quantity: null }] } }); await flushPromises()
  expect(body.get('[data-testid="airdrop-prize-pool"]').text()).toContain('补给已耗尽')
  expect(body.get('[data-testid="airdrop-prize-pool"]').text()).toContain('数量不限')
  expect(api.activeAirdrops).not.toHaveBeenCalled()
  expect(body.find('[data-testid="airdrop-pool-refresh"]').exists()).toBe(false)
})
it('clears removed prizes when the pushed run changes', async () => {
  const wrapper = mount(AirdropPrizePoolDialog, { props: { client, run } }); await flushPromises()
  await wrapper.setProps({ run: { ...run, prize_pool: [] } })
  expect(body.get('[data-testid="airdrop-prize-pool"]').text()).toContain('物资清单暂不可用')
  expect(body.find('[data-testid="airdrop-pool-prize"]').exists()).toBe(false)
  expect(api.activeAirdrops).not.toHaveBeenCalled()
})
it('keeps preview local and returns focus within the dialog', async () => {
  const wrapper = mount(AirdropPrizePoolDialog, { props: { client, run, preview: true } }); await flushPromises()
  expect(api.activeAirdrops).not.toHaveBeenCalled()
  const back = body.get('[data-testid="airdrop-pool-back"]')
  ;(back.element as HTMLButtonElement).focus()
  await back.trigger('keydown', { key: 'Tab' })
  expect(document.activeElement).toBe(body.get('.pool-cell').element)
  await back.trigger('click')
  expect(wrapper.emitted('close')).toHaveLength(1)
})
it('shows real covers and changes the bottom details only when a prize is clicked', async () => {
  const detailed = { ...run, prize_pool: [
    { ...run.prize_pool[0]!, cover_asset: 'shield-cover', description: 'Shield details', use_mode: 'active' as const, effect: { kind: 'usage_credit' as const, credit: '2.5', min_percent: 10, exhaust_percent: 5 } },
    { item_id: 9, name: 'Bonus', quantity: 1, total_quantity: 5, remaining_quantity: 0, cover_asset: 'bonus-cover', description: 'Bonus details', use_mode: 'passive' as const, effect: { kind: 'grant_points' as const, points: 100 }, usage_scope: { models: ['example-model'] } }
  ] }
  const wrapper = mount(AirdropPrizePoolDialog, { props: { client, run: detailed, preview: true } }); await flushPromises()
  const cells = body.findAll('.pool-cell')
  expect(body.get('.pool-grid').attributes('aria-label')).toBe('本场空投物资')
  expect(body.get('[role="dialog"]').attributes('aria-label')).toBe('本场空投物资清单')
  expect(body.findAll('.pool-cover img').map(img => img.attributes('src'))).toEqual(['/assets/shield-cover', '/assets/bonus-cover'])
  const details = body.get('[data-testid="airdrop-pool-details"]')
  expect(details.text()).toContain('Shield details')
  expect(details.text()).toContain('$2.50')
  await cells[1]!.trigger('mouseenter')
  expect(details.text()).toContain('Shield details')
  await cells[1]!.trigger('focus')
  expect(details.text()).toContain('Shield details')
  await cells[1]!.trigger('click')
  expect(details.text()).toContain('Bonus details')
  expect(details.text()).toContain('+100')
  expect(details.text()).toContain('补给已耗尽')
  await details.findAll('[role="tab"]')[1]!.trigger('click')
  expect(details.text()).toContain('example-model')
  await cells[0]!.trigger('click')
  expect(details.text()).toContain('Shield details')
  await cells[1]!.trigger('focus')
  expect(details.text()).toContain('Shield details')
  await body.findAll('.pool-cover img')[1]!.trigger('error')
  expect(cells[1]!.find('svg').exists()).toBe(true)
  await body.get('[data-testid="airdrop-prize-pool"]').trigger('keydown', { key: 'Escape' })
  expect(wrapper.emitted('close')).toHaveLength(1)
})
it('keeps the selected prize after a stock refresh and falls back when it disappears', async () => {
  const extra = { ...run.prize_pool[0]!, item_id: 9, name: 'Second' }
  const wrapper = mount(AirdropPrizePoolDialog, { props: { client, run: { ...run, prize_pool: [...run.prize_pool, extra] } } }); await flushPromises()
  await body.findAll('.pool-cell')[1]!.trigger('click')
  await wrapper.setProps({ run: { ...run, prize_pool: [...run.prize_pool, { ...extra, remaining_quantity: 3 }] } }); await flushPromises()
  expect(body.get('[data-testid="airdrop-pool-details"]').text()).toContain('Second')
  expect(body.get('[data-testid="airdrop-pool-details"]').text()).toContain('剩余 3 件')
  await wrapper.setProps({ run }); await flushPromises()
  expect(body.get('[data-testid="airdrop-pool-details"]').text()).toContain('Shield')
})
