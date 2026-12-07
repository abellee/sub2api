import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import ItemUsageScopeSummary from '../ItemUsageScopeSummary.vue'

const api = vi.hoisted(() => ({ names: vi.fn() }))
vi.mock('@/api/itemUsageNames', async original => ({ ...await original<typeof import('@/api/itemUsageNames')>(), fetchItemUsageGroupNames: api.names }))
vi.mock('vue-i18n', async original => ({ ...await original<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
beforeEach(() => vi.resetAllMocks())

it('shows model and group names in place of identifiers', async () => {
  api.names.mockResolvedValue([{ id: 174, name: 'Gemini Ultra' }, { id: 175, name: 'Gemini Flash' }])
  const wrapper = mount(ItemUsageScopeSummary, { props: { scope: { models: ['gpt-6.2-astra', 'models/gemini-3.1-pro'], group_ids: [174, 175] } } })
  await flushPromises()
  expect(wrapper.text()).toContain('GPT-6.2 Astra、Gemini 3.1 Pro')
  expect(wrapper.text()).toContain('Gemini Ultra、Gemini Flash')
  expect(wrapper.text()).not.toMatch(/174|175|models\//)
})
it('never exposes IDs when a group is unavailable or a lookup fails', async () => {
  api.names.mockRejectedValueOnce(new Error('offline'))
  const wrapper = mount(ItemUsageScopeSummary, { props: { scope: { models: ['123456789'], group_ids: [987654321] } } })
  await flushPromises()
  expect(wrapper.text()).toContain('modelNameUnavailable')
  expect(wrapper.text()).toContain('groupNameUnavailable')
  expect(wrapper.text()).not.toMatch(/123456789|987654321/)
})
it('omits excluded groups without placeholders or incorrectly claiming an unrestricted scope', async () => {
  api.names.mockResolvedValue([{ id: 174, name: 'Public group' }])
  const wrapper = mount(ItemUsageScopeSummary, { props: { scope: { group_ids: [174, 999] } } })
  await flushPromises()
  expect(wrapper.text()).toContain('Public group')
  expect(wrapper.text()).not.toMatch(/999|groupNameUnavailable/)
  await wrapper.setProps({ scope: { group_ids: [999] } }); await flushPromises()
  expect(wrapper.text()).not.toContain('admin.usage.group')
  expect(wrapper.text()).not.toContain('groupNameUnavailable')
})
it('keeps All for unrestricted dimensions and ignores an old lookup after the item changes', async () => {
  let complete!: (names: { id: number; name: string }[]) => void
  api.names.mockReturnValueOnce(new Promise(resolve => { complete = resolve }))
  const wrapper = mount(ItemUsageScopeSummary, { props: { scope: { group_ids: [174] } } })
  await wrapper.setProps({ scope: {} })
  complete([{ id: 174, name: 'Old group' }]); await flushPromises()
  expect(wrapper.text()).not.toContain('Old group')
  expect(wrapper.findAll('p')[0]!.text()).toContain('common.all')
  expect(wrapper.findAll('p')[3]!.text()).toContain('common.all')
})
