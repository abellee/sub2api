import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h, ref } from 'vue'
import { describe, expect, it, vi } from 'vitest'
import type { MonitorRange } from '@/api/channelMonitorV2'
import StudioGroupStatusCard from '../StudioGroupStatusCard.vue'
import { useStudioGroupCards } from '../useStudioGroupCards'

const admin = ref(false)
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ get isAdmin() { return admin.value } }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({}) }))
vi.mock('@/utils/featureFlags', () => ({ isChannelMonitorThroughputHidden: () => false }))
vi.mock('vue-i18n', async () => ({ ...await vi.importActual('vue-i18n'), useI18n: () => ({ t: (key: string) => key, locale: { value: 'zh' } }) }))
vi.mock('@/api/groups', () => ({ userGroupsAPI: {} }))
vi.mock('@/api/admin/groups', () => ({ groupsAPI: {} }))
vi.mock('@/api/channelMonitorV2', () => ({
  getSnapshot: async () => ({ config: {} }),
  getMatrix: async () => ({ items: [{
    platform: 'openai', group_id: 27, group_name: 'Test', buckets: [], health: { overall: 'healthy' },
    metrics: { request_count: 100, success_rate: 1, ttft: { p50_ms: 150 }, stream_cache_rate: .9, sync_cache_rate: .1, cache_rate: .7 },
  }] }),
}))

describe('channel card cache visibility', () => {
  it('restricts the combined rate to admins even with throughput visible and the same response', async () => {
    const wrapper = mount(defineComponent({
      setup() {
        const { groupCards, showThroughput } = useStudioGroupCards({
          range: ref<MonitorRange>('90m'), autoRefresh: false, groupData: { groups: ref([]), rates: ref({}) },
        })
        return () => groupCards.value.length ? h(StudioGroupStatusCard, {
          card: groupCards.value[0], faceCoverage: null, healthThresholds: null, showThroughput: showThroughput.value,
        }) : null
      },
    }))
    await flushPromises()
    const rates = () => wrapper.findAll('dd').slice(2).map(node => node.text())
    expect(rates()).toEqual(['90.0%', '10.0%'])
    admin.value = true
    await flushPromises()
    expect(rates()).toEqual(['90.0%', '10.0%', '70.0%'])
    admin.value = false
    await flushPromises()
    expect(rates()).toEqual(['90.0%', '10.0%'])
    wrapper.unmount()
  })
})
