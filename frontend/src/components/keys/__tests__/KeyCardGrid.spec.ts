import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import KeyCardGrid from '../KeyCardGrid.vue'
import type { ApiKey } from '@/types'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
const rows = [{ id: 1, name: 'First', key: 'sk-one' }, { id: 2, name: 'Second', key: 'sk-two' }] as ApiKey[]
const render = (selectedKeys: number[] = []) => mount(KeyCardGrid, {
  props: {
    data: rows, loading: false, bulkMode: false, selectedKeys,
    columns: [{ key: 'name', label: 'Name' }, { key: 'key', label: 'Key' }, { key: 'id', label: 'ID', sortable: true }, { key: 'actions', label: 'Actions' }]
  },
  slots: { 'cell-key': '<template #default="{ value }"><code>masked {{ value.slice(-3) }}</code></template>' }
})

describe('KeyCardGrid', () => {
  it('renders a card for every key with the supplied field renderer', () => {
    const wrapper = render()
    expect(wrapper.findAll('[data-key-id]')).toHaveLength(2)
    expect(wrapper.find('table').exists()).toBe(false)
    expect(wrapper.findAll('.key-card-header .key-card-tags')).toHaveLength(2)
    expect(wrapper.get('.key-card-tags').text()).toBe('')
    expect(wrapper.get('[data-key-id="1"] h2').text()).toBe('First')
    expect(wrapper.get('[data-key-id="1"] code').text()).toBe('masked one')
    expect(wrapper.text()).not.toContain('sk-one')
  })

  it('swaps concurrency for individual selections only in bulk mode', async () => {
    const wrapper = mount(KeyCardGrid, {
      props: {
        data: rows, loading: false, bulkMode: false, selectedKeys: [],
        columns: ['name', 'status', 'expires_at', 'current_concurrency'].map(key => ({ key, label: key }))
      },
      slots: { 'cell-status': 'Active', 'cell-expires_at': 'Expiry', 'cell-current_concurrency': 'Concurrent' }
    })
    const card = wrapper.get('[data-key-id="1"]')
    expect(card.get('header').text()).toBe('ActiveFirstExpiryConcurrent')
    expect(wrapper.find('input').exists()).toBe(false)
    expect(wrapper.find('[data-field]').exists()).toBe(false)
    await wrapper.setProps({ bulkMode: true, selectedKeys: [1] })
    expect(card.get('header').text()).toBe('ActiveFirstExpiry')
    expect(wrapper.findAll('input')).toHaveLength(2)
    await wrapper.get('[data-key-id="2"] input').setValue(true)
    expect(wrapper.emitted('update:selectedKeys')?.[0]).toEqual([[1, 2]])
    await card.get('input').setValue(false)
    expect(wrapper.emitted('update:selectedKeys')?.[1]).toEqual([[]])
    await wrapper.setProps({ bulkMode: false, columns: [{ key: 'name', label: 'Name' }] })
    expect(card.get('header').text()).toBe('First')
  })

  it('renders plain field labels and hides fields removed by the settings', async () => {
    const wrapper = render()
    expect(wrapper.get('[data-key-id="1"] [data-field="id"] dt').text()).toBe('ID')
    expect(wrapper.find('.key-card-fields button').exists()).toBe(false)
    await wrapper.setProps({ columns: [{ key: 'name', label: 'Name' }] })
    expect(wrapper.find('[data-field="id"]').exists()).toBe(false)
  })

  it('places additional field rows after their matching field', () => {
    const wrapper = mount(KeyCardGrid, {
      props: { data: rows, loading: false, bulkMode: false, selectedKeys: [], columns: [{ key: 'group', label: 'Group' }, { key: 'usage', label: 'Usage' }] },
      slots: { 'after-field-group': '<div class="key-card-field" data-field="inflation"><dt>Inflation</dt><dd>22.0%</dd></div>' }
    })
    expect(wrapper.get('[data-key-id="1"] .key-card-fields').findAll('[data-field]').map(field => field.attributes('data-field'))).toEqual(['group', 'inflation', 'usage'])
  })

  it('uses the widest action row and releases its space when that card is removed', async () => {
    const wrapper = mount(KeyCardGrid, {
      props: { data: rows, loading: false, bulkMode: false, selectedKeys: [], columns: [] },
      slots: {
        'cell-actions': `<template #default="{ row }">
          <div style="column-gap: 6px"><button>Use</button><button v-if="row.id === 2">Import</button></div>
        </template>`
      }
    })
    const grid = wrapper.get<HTMLElement>('.key-card-rows').element
    const buttons = wrapper.findAll('footer button')
    for (const button of buttons) {
      const width = button.text() === 'Import' ? 150 : 180
      vi.spyOn(button.element, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 0, width, 40))
    }
    await wrapper.setProps({ data: [...rows, { id: 3 } as ApiKey] })
    await wrapper.vm.$nextTick()
    expect(grid.style.getPropertyValue('--actions-width')).toBe('336px')
    await wrapper.setProps({ data: rows.slice(0, 1) })
    await wrapper.vm.$nextTick()
    expect(grid.style.getPropertyValue('--actions-width')).toBe('180px')
    wrapper.unmount()
  })

  it('shows skeletons only while the first page is loading', async () => {
    const wrapper = render()
    await wrapper.setProps({ data: [], loading: true })
    expect(wrapper.findAll('.key-card-skeleton')).toHaveLength(6)
    await wrapper.setProps({ data: rows })
    expect(wrapper.find('.key-card-skeleton').exists()).toBe(false)
    expect(wrapper.findAll('[data-key-id]')).toHaveLength(2)
  })
})
