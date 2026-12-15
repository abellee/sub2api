import { DOMWrapper, enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { useEventBus } from '@vueuse/core'
import type { LotteryClient } from '@/api/lotteryClient'
import { refreshUserPoints } from '@/composables/useUserPoints'
import EmberEchoLayout from '../EmberEchoLayout.vue'
import { previewSeconds, type EmberDraft } from '../useEmberInvitation'

let opened: () => void
vi.mock('../scene', () => ({ mountCosmicRuins: (_canvas: unknown, _chest: unknown, _audio: unknown, events: { ready(): void; stageChanged(stage: string): void }) => {
  events.ready()
  opened = () => events.stageChanged('OPEN')
} }))
vi.mock('@/composables/useUserPoints', () => ({ refreshUserPoints: vi.fn() }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 2 } }) }))
enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.mocked(refreshUserPoints).mockClear()
  sessionStorage.clear()
  HTMLDialogElement.prototype.showModal = function () { this.open = true }
  HTMLDialogElement.prototype.close = function () { this.open = false }
})
afterEach(() => vi.useRealTimers())
const result = { condition: { dimension: 'token_usage' }, satisfied: false, detail: '近 7 天累计消耗 Token 量 ≥ 100' }
function visit(runId: string, draft?: Partial<EmberDraft>, extra = {}, offline = false) {
  const server = Date.parse('2026-01-01T00:00:00Z')
  const get = vi.fn().mockResolvedValue({ data: { code: 0, data: {
    server_time: new Date(server).toISOString(), activity: { starts_at: new Date(server - 1000).toISOString(), draws_at: new Date(server + 65000).toISOString(), phase: 'joining', eligible: true, ...extra }
  } } })
  const post = vi.fn().mockResolvedValue({ data: { code: 0, data: { eligible: false, results: [result] } } })
  if (offline) post.mockRejectedValueOnce(new Error('offline'))
  const client = { http: { get, post } } as unknown as LotteryClient
  const view = mount(EmberEchoLayout, { props: { runId, client, draft: draft as EmberDraft } })
  const layer = new DOMWrapper(document.querySelector('.ember-layer')!)
  return { view, layer, post, get }
}

it('模拟跨午夜的固定时段和随机停留，倒计时结束禁止新开启', async () => {
  expect(previewSeconds({ timing: 'fixed', start_time: '23:50', end_time: '00:10' } as EmberDraft)).toBe(1200)
  vi.useFakeTimers()
  const { layer } = visit('preview-01', { timing: 'random', stay_seconds: 3 })
  await vi.advanceTimersByTimeAsync(0)
  expect(layer.get('.countdown strong').text()).toBe('00:00:03')
  expect(layer.get('.enter-button').attributes('disabled')).toBeUndefined()
  await vi.advanceTimersByTimeAsync(3000)
  expect(layer.get('.countdown strong').text()).toBe('00:00:00')
  expect(layer.get('.enter-button').attributes('disabled')).toBeDefined()
})

it('管理员预览显示不满足的条件，禁止开启，不调用正式退出接口', async () => {
  const { view, layer, post } = visit('preview-01', { timing: 'random', stay_seconds: 60, conditions: [{ dimension: 'token_usage', window_days: 7, bonus_mode: 'none' }], condition_match: 'any' })
  await flushPromises()
  expect(layer.get('.eligibility').text()).toContain('满足其一')
  expect(layer.get('.eligibility').text()).toContain('未满足')
  expect(layer.get('.enter-button').attributes('disabled')).toBeDefined()
  await layer.get('.exit-button').trigger('click')
  await layer.get('dialog[aria-labelledby="exit-title"] .confirm').trigger('click')
  await flushPromises()
  expect(post).toHaveBeenCalledTimes(1)
  expect(post.mock.calls[0][0]).toBe('/v1/admin/ember/preview')
  expect(view.emitted('exit')).toHaveLength(1)
})

it('开场前可直接关闭邀请，不调用退出接口', async () => {
  const { view, layer, post } = visit('-42', undefined, { phase: 'upcoming', starts_at: '2026-01-01T00:00:20Z' })
  await flushPromises()
  expect(layer.get('.exit-button').text()).toBe('关闭')
  expect(layer.get('.footnote').text()).toContain('不影响参与资格')
  await layer.get('.exit-button').trigger('click')
  expect(layer.get('dialog[aria-labelledby="exit-title"]').attributes('open')).toBeUndefined()
  expect(view.emitted('exit')).toHaveLength(1)
  expect(post).not.toHaveBeenCalled()
})

it('倒计时结束后按钮变为退出，确认前不放弃本场资格', async () => {
  vi.useFakeTimers()
  const { layer, get, post } = visit('-42', undefined, { phase: 'upcoming', starts_at: '2026-01-01T00:00:02Z' })
  await vi.advanceTimersByTimeAsync(0)
  expect(layer.get('.exit-button').text()).toBe('关闭')
  get.mockResolvedValueOnce({ data: { code: 0, data: {
    server_time: '2026-01-01T00:00:02Z', activity: { starts_at: '2026-01-01T00:00:02Z', draws_at: '2026-01-01T00:01:00Z', phase: 'joining', eligible: true }
  } } })
  await vi.advanceTimersByTimeAsync(2000)
  expect(layer.get('.exit-button').text()).toBe('退出')
  await layer.get('.exit-button').trigger('click')
  const dialog = layer.get('dialog[aria-labelledby="exit-title"]')
  expect(dialog.attributes('open')).toBeDefined()
  expect(dialog.text()).toContain('无法再参与本场')
  expect(post).not.toHaveBeenCalled()
  await dialog.get('.confirm').trigger('click')
  expect(post).toHaveBeenCalledWith('/v1/embers/42/exit')
})

it('服务端校时，退出先确认，失败留在本场，可重试', async () => {
  const { view, layer, post } = visit('12', undefined, { eligible: false, conditions: [result] })
  await flushPromises()
  expect(layer.get('.countdown strong').text()).toBe('00:01:05')
  expect(layer.get('.enter-button').attributes('disabled')).toBeDefined()
  await layer.get('.exit-button').trigger('click')
  const dialog = layer.get('dialog[aria-labelledby="exit-title"]')
  expect(dialog.text()).toContain('无法再参与本场次余烬回响')
  await dialog.get('button').trigger('click')
  expect(post).not.toHaveBeenCalled()
  await layer.get('.exit-button').trigger('click')
  post.mockRejectedValueOnce(new Error('offline'))
  await dialog.get('.confirm').trigger('click')
  await flushPromises()
  expect(dialog.text()).toContain('退出未成功')
  expect(view.emitted('exit')).toBeUndefined()
  await dialog.get('.confirm').trigger('click')
  await flushPromises()
  expect(post).toHaveBeenCalledWith('/v1/activities/12/ember/exit')
  expect(view.emitted('exit')).toHaveLength(1)
})

it('正式开启前复核条件，已失去资格时不进入星域', async () => {
  const { layer, get, post } = visit('12')
  await flushPromises()
  get.mockRejectedValueOnce(new Error('offline'))
  await layer.get('.enter-button').trigger('click')
  await flushPromises()
  expect(layer.get('.eligibility').text()).toContain('重新核对')
  expect(layer.get('.enter-button').attributes('disabled')).toBeDefined()
  expect(post).not.toHaveBeenCalled()
})

it('留在星域后有可见出口，且保留倒计时', async () => {
  const { layer } = visit('preview-01')
  await flushPromises()
  await layer.get('.enter-button').trigger('click')
  await flushPromises()
  opened()
  await flushPromises()
  await layer.get('.stay').trigger('click')
  expect(layer.find('.reward-panel').exists()).toBe(false)
  expect(layer.get('.countdown').text()).toContain('距结束')
  await layer.get('.leave-realm').trigger('click')
  expect(layer.get('dialog[aria-labelledby="exit-title"]').attributes('open')).toBeDefined()
})

it('已开奖仅允许中奖用户查看奖励，退出不会撤销奖励', async () => {
  const { layer, post } = visit('12', undefined, { phase: 'drawn', drawn_at: '2026-01-01T00:00:00Z', eligible: false, won: { value: 1 } })
  await flushPromises()
  expect(layer.get('.enter-button').text()).toContain('查看奖励')
  await layer.get('.exit-button').trigger('click')
  await layer.get('dialog[aria-labelledby="exit-title"] .confirm').trigger('click')
  expect(post).not.toHaveBeenCalled()
})

it('入场邀请显示已开启次数、次数上限和继续开启消耗', async () => {
  const { layer } = visit('-42', undefined, {
    draw_count: 2, wins: 1, max_searches_per_user: 3, extra_searches_per_user: 2,
    allow_extra_search: true, max_wins_per_user: 2,
    entry_cost: { kind: 'points', quantity: 10 },
    extra_entry_cost: { kind: 'item', item_name: '星钥', quantity: 1 },
  })
  await flushPromises()
  expect(layer.get('.usage-summary').text()).toContain('已开启2 次')
  expect(layer.get('.usage-summary').text()).toContain('基础次数3 次')
  expect(layer.get('.usage-summary').text()).toContain('可继续2 次')
  expect(layer.get('.usage-summary').text()).toContain('可中奖1 / 2 次')
  expect(layer.get('.enter-button').text()).toContain('消耗 10 积分')
  expect(layer.get('.eligibility').text()).toContain('参与消耗10 积分')
  expect(layer.get('.eligibility').text()).toContain('继续开启消耗：星钥 ×1（自动扣除）')
})

it('免费次数用完后，空箱显示下次积分消耗，付费再开后按新回执更新并刷新积分', async () => {
  const { layer, post } = visit('-42', undefined, {
    max_searches_per_user: 1, allow_extra_search: true, extra_searches_per_user: 2, entry_cost: { kind: 'none' },
  })
  await flushPromises()
  expect(layer.get('.enter-button').text()).not.toContain('消耗')
  post.mockResolvedValueOnce({ data: { code: 0, data: { amount_cents: 0, draw_count: 1, next_entry_cost: { kind: 'points', quantity: 15 } } } })
  await layer.get('.enter-button').trigger('click')
  await flushPromises()
  opened()
  await flushPromises()
  expect(layer.get('.retry').text()).toContain('消耗 15 积分')
  expect(refreshUserPoints).not.toHaveBeenCalled()
  post.mockResolvedValueOnce({ data: { code: 0, data: { amount_cents: 25, draw_count: 2, next_entry_cost: { kind: 'none' } } } })
  await layer.get('.retry').trigger('click')
  await flushPromises()
  opened()
  await flushPromises()
  expect(layer.get('.retry').text()).toBe('再唤醒一次')
  expect(refreshUserPoints).toHaveBeenCalledTimes(1)
  post.mockResolvedValueOnce({ data: { code: 0, data: { amount_cents: 0, draw_count: 3, next_entry_cost: { kind: 'none' } } } })
  await layer.get('.retry').trigger('click')
  await flushPromises()
  opened()
  await flushPromises()
  expect(layer.find('.retry').exists()).toBe(false)
  expect(refreshUserPoints).toHaveBeenCalledTimes(1)
})

it('中奖后积分不足时保留费用提示，禁止再次扣费', async () => {
  const { layer, post } = visit('-42')
  await flushPromises()
  post.mockResolvedValueOnce({ data: { code: 0, data: {
    amount_cents: 25, draw_count: 1, next_entry_cost: { kind: 'points', quantity: 20 }, search_blocked_reason: '积分不足，搜寻需要 20 积分',
  } } })
  await layer.get('.enter-button').trigger('click')
  await flushPromises()
  opened()
  await flushPromises()
  expect(layer.get('.retry').text()).toContain('消耗 20 积分')
  expect(layer.get('.retry').attributes('disabled')).toBeDefined()
  expect(layer.get('.retry-blocked').text()).toBe('积分不足，开启需要 20 积分')
  expect(post).toHaveBeenCalledTimes(1)
})

it('预览按基础和额外次数切换按钮消耗，不提交真实开箱', async () => {
  const { layer, post } = visit('preview-01', { timing: 'random', stay_seconds: 60, max_searches_per_user: 1,
    entry_cost: { kind: 'points', quantity: 3 }, allow_extra_search: true, extra_searches_per_user: 1,
    extra_search_cost: { kind: 'points', quantity: 8 } })
  await flushPromises()
  expect(layer.get('.enter-button').text()).toContain('消耗 3 积分')
  await layer.get('.enter-button').trigger('click')
  await flushPromises()
  opened()
  await flushPromises()
  expect(layer.get('.retry').text()).toContain('消耗 8 积分')
  expect(post).not.toHaveBeenCalled()
})

it('新场次开启时提交一次，动画播放后显示服务端回执', async () => {
  const { layer, get, post } = visit('-42')
  await flushPromises()
  expect(get).toHaveBeenCalledWith('/v1/embers/42')
  post.mockResolvedValueOnce({ data: { code: 0, data: { amount_cents: 25, paid: false } } })
  await layer.get('.enter-button').trigger('click')
  await flushPromises()
  expect(post).toHaveBeenCalledWith('/v1/embers/42/open', undefined, expect.objectContaining({ headers: expect.objectContaining({ 'Idempotency-Key': expect.stringMatching(/^ember-/) }) }))
  expect(layer.find('.reward-panel').exists()).toBe(false)
  opened()
  await flushPromises()
  expect(layer.get('.reward-panel').text()).toContain('0.25')
  expect(layer.get('.reward-panel').text()).toContain('处理中')
  expect(post).toHaveBeenCalledTimes(1)
})

it('预览接口不可用时标明模拟，仍可载入场景且不触发正式抽取', async () => {
  const { layer, post, get } = visit('preview-01', { timing: 'random', stay_seconds: 60,
    conditions: [{ dimension: 'token_usage', window_days: 7, bonus_mode: 'none' }] }, {}, true)
  await flushPromises()
  expect(layer.get('.eligibility').text()).toContain('仅演示')
  await layer.get('.enter-button').trigger('click')
  await flushPromises()
  expect(layer.find('.cosmic-ruins.visible').exists()).toBe(true)
  expect(post).toHaveBeenCalledTimes(1)
  expect(get).not.toHaveBeenCalled()
})

it('充值达标后原地复核同场资格，忽略其他场次和重复推送，不自动开箱', async () => {
  const rule = { condition: { dimension: 'historical_recharge', threshold: 20 }, satisfied: false, detail: '历史累计充值 $19.00（要求 ≥ $20.00）' }
  const { layer, get, post } = visit('-42', undefined, { eligible: false, conditions: [rule] })
  await flushPromises()
  const updates = useEventBus('ember-runs')
  expect(layer.get('.enter-button').attributes('disabled')).toBeDefined()
  updates.emit([{ id: 42, eligible: true }, { id: -42, eligible: false }])
  await flushPromises()
  expect(get).toHaveBeenCalledTimes(1)
  get.mockResolvedValueOnce({ data: { code: 0, data: {
    server_time: '2026-01-01T00:00:00Z', activity: { starts_at: '2025-12-31T23:59:59Z', draws_at: '2026-01-01T00:01:00Z', phase: 'joining',
      eligible: true, conditions: [{ ...rule, detail: '历史累计充值 $20.00（要求 ≥ $20.00）', satisfied: true }] }
  } } })
  updates.emit([{ id: -42, eligible: true }])
  await flushPromises()
  expect(layer.get('.eligibility').text()).toContain('已满足')
  expect(layer.get('.enter-button').attributes('disabled')).toBeUndefined()
  updates.emit([{ id: -42, eligible: true }])
  await flushPromises()
  expect(get).toHaveBeenCalledTimes(2)
  expect(post).not.toHaveBeenCalled()
})

it('未达标时切回页面补查资格，仍未达标则保持禁用', async () => {
  const { layer, get, post } = visit('-42', undefined, { eligible: false })
  await flushPromises()
  document.dispatchEvent(new Event('visibilitychange'))
  await flushPromises()
  expect(get).toHaveBeenCalledTimes(2)
  expect(layer.get('.enter-button').attributes('disabled')).toBeDefined()
  expect(post).not.toHaveBeenCalled()
})

it('同场资格不变时也会移除旧条件，展示本场上限和最新费用，开箱提交看到的版本', async () => {
  const { layer, get, post } = visit('-42', undefined, { conditions: [{ ...result, satisfied: true }], ember_version: 'old', ember_budget: 12.5 })
  await flushPromises()
  expect(layer.get('.pool-balance').text()).toContain('$12.50')
  expect(layer.get('.eligibility').text()).toContain('Token')
  get.mockResolvedValueOnce({ data: { code: 0, data: {
    server_time: '2026-01-01T00:00:00Z', activity: { starts_at: '2025-12-31T23:59:59Z', draws_at: '2026-01-01T00:01:00Z', phase: 'joining',
      eligible: true, conditions: [], ember_version: 'new', ember_budget: 12.5, entry_cost: { kind: 'item', item_name: '星钥', quantity: 2 } }
  } } })
  useEventBus('ember-runs').emit([{ id: -42, eligible: true, ember_version: 'new' }])
  await flushPromises()
  expect(layer.get('.eligibility').text()).not.toContain('Token')
  expect(layer.get('.eligibility').text()).toContain('星钥 ×2')
  expect(post).not.toHaveBeenCalled()
  post.mockRejectedValueOnce({ status: 409 })
  await layer.get('.enter-button').trigger('click')
  await flushPromises()
  expect(post).toHaveBeenCalledWith('/v1/embers/42/open?version=new', undefined, expect.objectContaining({ headers: expect.objectContaining({ 'Idempotency-Key': expect.stringMatching(/^ember-/) }) }))
  expect(post).toHaveBeenCalledTimes(1)
  expect(get).toHaveBeenCalledTimes(3)
})
