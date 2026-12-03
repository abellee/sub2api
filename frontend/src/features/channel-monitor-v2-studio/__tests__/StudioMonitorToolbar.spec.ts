import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import StudioMonitorToolbar from '../StudioMonitorToolbar.vue'
vi.mock('vue-i18n', async () => ({ ...await vi.importActual('vue-i18n'), useI18n: () => ({ t: (key: string, value?: unknown) => value ? `${key}:${JSON.stringify(value)}` : key, locale: { value: 'zh' } }) }))
enableAutoUnmount(afterEach)
const props = { range: '90m' as const, updatedAt: '2026-12-04T00:00:00Z', bootstrapActive: true, bootstrapPercent: 37, busy: false }
describe('monitor toolbar', () => {
  it('uses the refresh slot for progress and exposes both requested tooltip texts', async () => {
    const wrapper = mount(StudioMonitorToolbar, { props })
    expect(wrapper.find('.monitor-scene-refresh').exists()).toBe(false)
    expect(wrapper.get('[role="progressbar"]').attributes('aria-valuenow')).toBe('37')
    const tooltip = document.body.querySelector('[role="tooltip"]')!
    expect(tooltip.textContent).toContain('channelMonitorV2.bootstrap.description')
    expect(tooltip.textContent).toContain('37')
    await wrapper.get('.group').trigger('mouseenter')
    expect((tooltip as HTMLElement).style.display).not.toBe('none')
    await wrapper.setProps({ bootstrapActive: false })
    expect(wrapper.find('[role="progressbar"]').exists()).toBe(false)
    await wrapper.get('.monitor-scene-refresh').trigger('click')
    expect(wrapper.emitted('refresh')).toHaveLength(1)
  })
  it('puts the timestamp before range controls and emits the selected range', async () => {
    const wrapper = mount(StudioMonitorToolbar, { props: { ...props, bootstrapActive: false } })
    expect(wrapper.element.children[0].className).toBe('monitor-scene-updated')
    await wrapper.findAll('.monitor-scene-ranges button')[2].trigger('click')
    expect(wrapper.emitted('update:range')).toEqual([['7d']])
  })
})
