import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import AnnouncementBell from '../AnnouncementBell.vue'
import AnnouncementPopup from '../AnnouncementPopup.vue'
import { useAnnouncementStore } from '@/stores/announcements'
import type { UserAnnouncement } from '@/types'

const { getById, markRead, showError, showSuccess } = vi.hoisted(() => ({
  getById: vi.fn(), markRead: vi.fn(), showError: vi.fn(), showSuccess: vi.fn()
}))
vi.mock('@/api', () => ({ announcementsAPI: { getById, markRead } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/utils/format', () => ({ formatRelativeTime: () => 'now', formatDateTimeToMinute: (time: string) => time }))
vi.mock('../AnnouncementReactions.vue', () => ({ default: { template: '<div />' } }))

const sample: UserAnnouncement = {
  id: 1, title: 'Notice', summary: 'A short summary', notify_mode: 'silent',
  created_at: '2026-09-30', updated_at: '2026-09-30'
}

async function openList() {
  const wrapper = mount({
    components: { AnnouncementBell, AnnouncementPopup },
    template: '<AnnouncementBell /><AnnouncementPopup />'
  }, { global: { stubs: { Teleport: true, Transition: true, Icon: true } } })
  await wrapper.get('button').trigger('click')
  return wrapper
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  setActivePinia(createPinia())
  vi.clearAllMocks()
  vi.spyOn(console, 'error').mockImplementation(() => {})
  useAnnouncementStore().announcements = [{ ...sample }]
  markRead.mockResolvedValue(undefined)
  getById.mockResolvedValue({ ...sample, content: 'Details' })
})
afterEach(() => { vi.restoreAllMocks() })

describe('announcement cards', () => {
  it('paginates the ordered summaries in groups of 20 without loading any bodies', async () => {
    const store = useAnnouncementStore()
    store.announcements = Array.from({ length: 41 }, (_, index) => ({
      ...sample, id: 41 - index, title: 'Notice ' + (41 - index), is_pinned: index === 40
    }))
    const wrapper = await openList()
    const titles = () => wrapper.findAll('.announcement-card strong').map(node => node.text())
    expect(titles()).toHaveLength(20)
    expect(titles()[0]).toBe('Notice 41')
    expect(titles()[19]).toBe('Notice 22')
    const next = wrapper.get('button[aria-label="pagination.next"]')
    await next.trigger('click')
    expect(titles()).toHaveLength(20)
    expect(titles()[0]).toBe('Notice 21')
    await next.trigger('click')
    expect(titles()).toEqual(['Notice 1'])
    expect(next.attributes('disabled')).toBeDefined()
    store.announcements = [{ ...sample }]
    await wrapper.vm.$nextTick()
    expect(titles()).toEqual(['Notice'])
    expect(getById).not.toHaveBeenCalled()
  })

  it('renders saved summaries, covers, timestamps and icons with no image placeholder', async () => {
    useAnnouncementStore().announcements = [
      { ...sample, id: 2, title: 'News', icon: '🎉', is_pinned: true, cover_url: '/cover.jpg' },
      { ...sample, icon: '📅', content: '![Not a thumbnail](/do-not-load.png)' },
    ]
    const wrapper = await openList()
    const cards = wrapper.findAll('.announcement-card')
    expect(cards[0].get('img').attributes('src')).toBe('/cover.jpg')
    expect(cards[0].get('.announcement-pinned + strong').text()).toBe('🎉News')
    expect(cards[0].get('.announcement-pinned').text()).toBe('announcements.pinned')
    expect(cards[1].get('strong').text()).toBe('📅Notice')
    expect(cards[1].find('.announcement-pinned').exists()).toBe(false)
    expect(cards[0].get('time').attributes('datetime')).toBe(sample.created_at)
    expect(cards[0].get('.announcement-summary').text()).toBe(sample.summary)
    expect(cards[1].find('img').exists()).toBe(false)
    expect(cards[1].text()).not.toContain('Not a thumbnail')
    await cards[0].get('img').trigger('error')
    expect(cards[0].get('img').attributes('hidden')).toBeDefined()
  })

  it('opens one detail on demand, closing it keeps the list on the same page', async () => {
    const store = useAnnouncementStore()
    store.announcements = Array.from({ length: 21 }, (_, i) => ({ ...sample, id: 21 - i }))
    const wrapper = await openList()
    await wrapper.get('button[aria-label="pagination.next"]').trigger('click')
    await wrapper.get('.announcement-card').trigger('click')
    await flushPromises()
    expect(getById).toHaveBeenCalledTimes(1)
    expect(getById).toHaveBeenCalledWith(1)
    expect(markRead).toHaveBeenCalledTimes(1)
    expect(markRead).toHaveBeenCalledWith(1)
    expect(wrapper.get('.markdown-body').text()).toBe('Details')
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await wrapper.vm.$nextTick()
    expect(wrapper.find('.markdown-body').exists()).toBe(false)
    expect(wrapper.findAll('.announcement-card')).toHaveLength(1)
    expect(wrapper.find('.announcement-dot').exists()).toBe(false)
    expect(store.unreadCount).toBe(20)
  })

  it('opens images in historical announcements without closing the detail on Escape', async () => {
    getById.mockResolvedValue({ ...sample, content: '![Notice](/notice.png)' })
    const wrapper = await openList()
    await wrapper.get('.announcement-card').trigger('click')
    await flushPromises()
    await wrapper.get('.markdown-body img').trigger('click')
    expect(wrapper.find('.library-lightbox').exists()).toBe(true)
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await wrapper.vm.$nextTick()
    expect(wrapper.find('.library-lightbox').exists()).toBe(false)
    expect(wrapper.find('.markdown-body').exists()).toBe(true)
  })

  it('keeps a failed read confirmation open and only reports success after retry', async () => {
    markRead.mockRejectedValue(new Error('offline'))
    const wrapper = await openList()
    await wrapper.get('.announcement-card').trigger('click')
    await flushPromises()
    const confirm = () => wrapper.findAll('button').find(button => button.text() === 'announcements.markRead')!
    await confirm().trigger('click')
    await flushPromises()
    expect(markRead).toHaveBeenCalledTimes(2)
    expect(showSuccess).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalled()
    expect(wrapper.find('.markdown-body').exists()).toBe(true)
    markRead.mockResolvedValue(undefined)
    await confirm().trigger('click')
    await flushPromises()
    expect(showSuccess).toHaveBeenCalledWith('announcements.markedAsRead')
    expect(wrapper.find('.markdown-body').exists()).toBe(false)
    expect(useAnnouncementStore().unreadCount).toBe(0)
  })
})
