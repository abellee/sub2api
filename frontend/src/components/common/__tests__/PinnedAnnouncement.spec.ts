import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick } from 'vue'
import PinnedAnnouncement from '../PinnedAnnouncement.vue'
import { useAnnouncementStore } from '@/stores/announcements'

const { list, getById, markRead } = vi.hoisted(() => ({
  list: vi.fn(), getById: vi.fn(), markRead: vi.fn()
}))
vi.mock('@/api', () => ({ announcementsAPI: { list, getById, markRead } }))

const announcement = (id: number, pinned = true) => ({
  id, title: 'Notice ' + id, is_pinned: pinned, icon: pinned ? '📢' : '',
  notify_mode: 'silent' as const, created_at: '2026-12-01', updated_at: '2026-12-01'
})

enableAutoUnmount(afterEach)
beforeEach(() => {
  setActivePinia(createPinia())
  vi.useFakeTimers()
  vi.resetAllMocks()
})
afterEach(() => { vi.useRealTimers() })

describe('pinned announcements', () => {
  it('rotates one title at a time every five seconds including older pages', async () => {
    const store = useAnnouncementStore()
    list.mockResolvedValue(Array.from({ length: 23 }, (_, i) => announcement(23 - i, i === 0 || i === 22)))
    await store.fetchAnnouncements()
    const wrapper = mount(PinnedAnnouncement)
    expect(wrapper.text()).toBe('📢Notice 23')
    await vi.advanceTimersByTimeAsync(4999)
    expect(wrapper.text()).toBe('📢Notice 23')
    await vi.advanceTimersByTimeAsync(1)
    expect(wrapper.text()).toBe('📢Notice 1')
    await wrapper.get('button').trigger('click')
    expect(store.detail?.id).toBe(1)
    await vi.advanceTimersByTimeAsync(5000)
    expect(wrapper.text()).toBe('📢Notice 23')
    expect(store.detail?.id).toBe(1)
    wrapper.unmount()
    expect(vi.getTimerCount()).toBe(0)
  })

  it('keeps the current title when the navigation remounts after a page change', async () => {
    const store = useAnnouncementStore()
    store.announcements = [announcement(2), announcement(1)]
    const firstPage = mount(PinnedAnnouncement)
    expect(firstPage.text()).toBe('📢Notice 2')
    await vi.advanceTimersByTimeAsync(5000)
    expect(firstPage.text()).toBe('📢Notice 1')

    firstPage.unmount()
    const nextPage = mount(PinnedAnnouncement)
    expect(nextPage.text()).toBe('📢Notice 1')
    await vi.advanceTimersByTimeAsync(5000)
    expect(nextPage.text()).toBe('📢Notice 2')
  })

  it('starts and stops as pinned items change, including a pin with no icon', async () => {
    const store = useAnnouncementStore()
    const wrapper = mount(PinnedAnnouncement)
    expect(wrapper.find('button').exists()).toBe(false)
    store.announcements = [announcement(3), announcement(2)]
    await nextTick()
    await vi.advanceTimersByTimeAsync(5000)
    store.announcements = [{ ...announcement(1), icon: '' }]
    await nextTick()
    expect(wrapper.text()).toBe('Notice 1')
    expect(vi.getTimerCount()).toBe(0)
    store.reset()
    await nextTick()
    expect(wrapper.find('button').exists()).toBe(false)
  })

  it('does not mark an unloaded, closed or failed detail as read', async () => {
    const store = useAnnouncementStore()
    const item = announcement(2)
    store.openDetail(item)
    getById.mockResolvedValueOnce({ ...item, content: 'Body' }).mockRejectedValueOnce(new Error('offline'))
    const pending = store.loadDetail(2)
    store.closeDetail()
    await pending
    store.openDetail(item)
    await expect(store.loadDetail(2)).rejects.toThrow('offline')
    expect(markRead).not.toHaveBeenCalled()
    store.reset()
    expect(store.detail).toBeNull()
  })
})
