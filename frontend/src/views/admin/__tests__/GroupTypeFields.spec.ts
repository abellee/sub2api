import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import GroupTypeFields from '../GroupTypeFields.vue'
import Select from '@/components/common/Select.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

describe('Group type fields', () => {
  it('limits units to the chosen type and resets an incompatible unit', async () => {
    const wrapper = mount(GroupTypeFields, {
      props: { kind: 'chat', unit: 'usage' },
      global: { stubs: { Select: true } },
    })
    const [kind, unit] = wrapper.findAllComponents(Select)
    const options = () => unit.props('options').map(option => option.value)
    expect(options()).toEqual(['usage', 'request'])
    kind.vm.$emit('update:modelValue', 'image')
    expect(wrapper.emitted('update:unit')).toEqual([['image']])
    await wrapper.setProps({ kind: 'image', unit: 'image' })
    expect(options()).toEqual(['image', 'token'])
    kind.vm.$emit('update:modelValue', 'video')
    expect(wrapper.emitted('update:kind')).toEqual([['image'], ['video']])
    await wrapper.setProps({ kind: 'video', unit: 'video' })
    expect(options()).toEqual(['video', 'token', 'second'])
    wrapper.unmount()
  })
})
