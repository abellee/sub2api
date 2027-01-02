import { mount } from '@vue/test-utils'
import { reactive } from 'vue'
import { describe, expect, it, vi } from 'vitest'
import GroupModelAllowlistEditor from '../GroupModelAllowlistEditor.vue'
import { buildModelAllowlistConfig, hydrateModelAllowlistState } from '../groupModelAllowlist'

vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (key: string, params?: { model?: string }) => key.split('.').pop() + (params?.model ?? '') }),
}))

describe('GroupModelAllowlistEditor', () => {
  it('creates, reorders, renames and removes series without changing permissions', async () => {
    const state = reactive(hydrateModelAllowlistState({ enabled: true, models: ['m1', 'm2'] }, ['m3']))
    const wrapper = mount(GroupModelAllowlistEditor, { props: { state, loading: false } })
    const input = wrapper.get('[aria-label="seriesName"]')
    const submit = async (name: string) => {
      await input.setValue(name)
      await input.trigger('keydown.enter')
    }
    await submit(' A ')
    await submit('a')
    expect(wrapper.get('[role="alert"]').text()).toBe('duplicateSeries')
    await submit('B')
    await wrapper.get('select[aria-label="assignSeriesm2"]').setValue('B')
    await wrapper.get('select[aria-label="assignSeriesm1"]').setValue('A')
    expect(wrapper.get('select[aria-label="assignSeriesm3"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[title="moveUpB"]').trigger('click')
    await wrapper.get('[title="renameSeries"]').trigger('click')
    await submit('写作')
    expect(buildModelAllowlistConfig(state).series).toEqual([
      { name: '写作', models: ['m2'] },
      { name: 'A', models: ['m1'] },
    ])
    await wrapper.get('[title="removeSeries"]').trigger('click')
    expect(buildModelAllowlistConfig(state)).toEqual({
      enabled: true, models: ['m1', 'm2'], series: [{ name: 'A', models: ['m1'] }],
    })
    await wrapper.findAll('button').find(b => b.text() === 'manualOrder')!.trigger('click')
    await wrapper.get('[title="moveUpm2"]').trigger('click')
    expect(buildModelAllowlistConfig(state).models).toEqual(['m2', 'm1'])
    wrapper.unmount()
  })
})
