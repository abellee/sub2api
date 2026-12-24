import { defineComponent, ref } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import AnthropicTemperatureCompatField from '../AnthropicTemperatureCompatField.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

function mountField() {
  return mount(defineComponent({
    components: { AnthropicTemperatureCompatField },
    setup: () => ({ config: ref({ enabled: false, temperature: 1 }) }),
    template: '<AnthropicTemperatureCompatField ref="field" v-model="config" id-prefix="temperature" />',
  }))
}

describe('AnthropicTemperatureCompatField', () => {
  it('enables compatibility and accepts custom values including zero', async () => {
    const wrapper = mountField()
    expect(wrapper.find('input').exists()).toBe(false)
    await wrapper.get('button[role=switch]').trigger('click')
    expect(wrapper.vm.config).toEqual({ enabled: true, temperature: 1 })
    const field = wrapper.findComponent(AnthropicTemperatureCompatField)
    for (const value of ['0.25', '0', '1']) {
      await wrapper.get('input').setValue(value)
      expect(wrapper.vm.config.temperature).toBe(Number(value))
      expect(field.vm.validate()).toBe(true)
    }
    wrapper.unmount()
  })

  it('rejects blank and out of range values, and follows saved settings', async () => {
    const wrapper = mountField()
    wrapper.vm.config = { enabled: true, temperature: 0.5 }
    await flushPromises()
    expect((wrapper.get('input').element as HTMLInputElement).value).toBe('0.5')
    const field = wrapper.findComponent(AnthropicTemperatureCompatField)
    for (const value of ['', '-0.1', '1.1']) {
      await wrapper.get('input').setValue(value)
      expect(field.vm.validate()).toBe(false)
      await flushPromises()
      expect(wrapper.find('[role=alert]').exists()).toBe(true)
    }
    field.vm.resetValidation()
    await flushPromises()
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
    await wrapper.get('input').setValue('1')
    await wrapper.get('button[role=switch]').trigger('click')
    expect(wrapper.vm.config).toEqual({ enabled: false, temperature: 1 })
    expect(field.vm.validate()).toBe(true)
    wrapper.unmount()
  })

  it('removes temperature for all or manually selected models', async () => {
    const wrapper = mountField()
    const field = wrapper.findComponent(AnthropicTemperatureCompatField)
    await wrapper.get('button[role=switch]').trigger('click')
    await wrapper.get('input[type=number]').setValue('')
    await wrapper.get('select').setValue('remove')
    expect(wrapper.vm.config).toEqual({ enabled: true, temperature: 1, remove: true, all_models: true })
    expect(field.vm.validate()).toBe(true)
    expect(wrapper.find('input[type=number]').exists()).toBe(false)
    await wrapper.findAll('input[type=radio]')[1].setValue()
    await wrapper.get('textarea').setValue(' , ， ')
    expect(field.vm.validate()).toBe(false)
    await flushPromises()
    expect(wrapper.find('[role=alert]').exists()).toBe(true)
    await wrapper.get('textarea').setValue('claude-opus-*，client-a,client-a')
    expect(field.vm.validate()).toBe(true)
    expect(wrapper.vm.config).toMatchObject({ all_models: false, models: ['claude-opus-*', 'client-a'] })
    await wrapper.get('select').setValue('replace')
    expect(wrapper.vm.config).toEqual({ enabled: true, temperature: 1 })
    wrapper.unmount()
  })
})
