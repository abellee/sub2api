import { mount, flushPromises } from '@vue/test-utils'
import { it, expect, vi, afterEach } from 'vitest'
import { quality, type GroupDiagnosis } from '@/api/admin/quality'
import GroupDiagnosisView from './GroupDiagnosis.vue'
vi.mock('@/api/client', () => ({ apiClient: {} }))

const props = { group: 2, name: '测试组', local: false }
const empty = {
  Value: null,
  Weight: 0,
  Samples: 0,
  Conclusion: '暂无有效数据',
  Breach: false,
  Accounts: null,
  Users: null,
}
const report: GroupDiagnosis = {
  End: 1800000000,
  Cache: {
    ...empty,
    Value: 50,
    Samples: 10,
    Weight: 50000,
    Breach: true,
    Conclusion: '首轮缓存偏低',
    Accounts: [{ ID: 11, Weight: 10000, Samples: 3, Value: 10, Without: 60, Matched: 0, Worse: 0, Gap: 0 }],
  },
  First: empty,
  Error: empty,
  Success: 10,
  Client: 0,
  Platform: 0,
  Provider: 0,
  Unknown: 0,
  Canceled: 2,
  Recovered: 0,
  Followups: 0,
  NoSession: 0,
  Switched: 0,
  FollowCache: null,
  ColdFirst: null,
  WarmFirst: null,
  ColdSamples: 0,
  WarmSamples: 0,
}
afterEach(() => {
  vi.restoreAllMocks()
  localStorage.clear()
})
it('按选中的分组和阈值手动排查，详情默认折叠，修改条件后清除旧报告', async () => {
  const request = vi.spyOn(quality, 'diagnose').mockResolvedValue(report)
  const w = mount(GroupDiagnosisView, { props })
  expect(request).not.toHaveBeenCalled()
  await w.get('select').setValue('360')
  await w.findAll('input')[0].setValue('81.5')
  await w.get('form').trigger('submit')
  await flushPromises()
  expect(request).toHaveBeenCalledWith(
    2,
    { minutes: 360, cache: 81.5, error: 5, first: 5 },
    expect.any(AbortSignal),
  )
  expect(w.get('article').text()).toContain('首轮缓存偏低')
  expect(w.findAll('details')).toHaveLength(3)
  expect(w.get('details').element.open).toBe(false)
  expect(w.get('tbody').text()).toContain('#11')
  expect(w.get('tbody').text()).toContain('60.00%')
  expect(w.text()).toContain('2 次取消')
  await w.findAll('input')[1].setValue('8')
  expect(w.find('article').exists()).toBe(false)
  await w.setProps({ group: 3 })
  expect(w.get('input').element.value).toBe('70')
  await w.setProps({ group: 2 })
  expect(w.get('input').element.value).toBe('81.5')
  w.unmount()
})
it('换组取消未完成的查询，忽略旧响应，失败可以重试', async () => {
  let finish!: (value: GroupDiagnosis) => void
  const request = vi
    .spyOn(quality, 'diagnose')
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve
        }),
    )
    .mockRejectedValueOnce(new Error('失败'))
  const w = mount(GroupDiagnosisView, { props })
  await w.get('form').trigger('submit')
  await w.setProps({ group: 3 })
  expect(request.mock.calls[0][2].aborted).toBe(true)
  finish(report)
  await flushPromises()
  expect(w.find('article').exists()).toBe(false)
  await w.get('form').trigger('submit')
  await flushPromises()
  expect(w.get('[role=alert]').text()).toContain('失败')
  expect(w.get('button').element.disabled).toBe(false)
  w.unmount()
})
