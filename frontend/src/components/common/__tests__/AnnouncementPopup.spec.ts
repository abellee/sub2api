import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

import AnnouncementPopup from '../AnnouncementPopup.vue'
import { useAnnouncementStore } from '@/stores/announcements'

vi.mock('../AnnouncementReactions.vue', () => ({ default: { template: '<div />' } }))
enableAutoUnmount(afterEach)

const announcementMarkdownStyles = readFileSync(
  resolve(process.cwd(), 'src/styles/announcement-markdown.css'),
  'utf8',
)

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => key,
    }),
  }
})

const announcement = {
  id: 1,
  title: 'Preview announcement',
  icon: '📢',
  content: '## Preview heading\n\n<div>HTML content</div><script>window.__xss = true</script>',
  status: 'draft' as const,
  notify_mode: 'popup' as const,
  targeting: { any_of: [] },
  created_at: '2026-07-24T07:30:00Z',
  updated_at: '2026-07-24T07:30:00Z',
}

describe('AnnouncementPopup', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  afterEach(() => {
    vi.restoreAllMocks()
    document.body.innerHTML = ''
    document.body.style.overflow = ''
  })

  it.each([true, false])('opens popup images in a lightbox (preview: %s)', async (preview) => {
    const imageAnnouncement = { ...announcement, content: '![Notice](/notice.png)' }
    const store = useAnnouncementStore()
    store.currentPopup = imageAnnouncement
    const loadDetail = vi.spyOn(store, 'loadDetail').mockResolvedValue(imageAnnouncement)
    const wrapper = mount(AnnouncementPopup, { props: { announcement: imageAnnouncement, preview } })
    await flushPromises()
    expect(loadDetail).toHaveBeenCalledTimes(preview ? 0 : 1)
    document.body.querySelector<HTMLImageElement>('.markdown-body img')!.click()
    await wrapper.vm.$nextTick()
    expect(document.body.querySelector('.library-lightbox img')?.getAttribute('src')).toContain('/notice.png')
    document.body.querySelector<HTMLButtonElement>('.lightbox-close')!.click()
    await wrapper.vm.$nextTick()
    expect(document.body.querySelector('.library-lightbox')).toBeNull()
    expect(document.body.querySelector('.markdown-body')).not.toBeNull()
  })

  it('renders mixed Markdown and HTML inside the shared styled container', async () => {
    const store = useAnnouncementStore()
    store.currentPopup = {
      id: 1,
      title: 'Mixed content announcement',
      content: [
        '## Markdown heading',
        '',
        '<div><h3>HTML heading</h3><ul><li>HTML list item</li></ul></div>',
        '',
        '<table><thead><tr><th>Status</th></tr></thead><tbody><tr><td>OK</td></tr></tbody></table>',
        '<script>window.__announcementXss = true</script>',
      ].join('\n'),
      notify_mode: 'popup',
      created_at: '2026-07-24T07:30:00Z',
      updated_at: '2026-07-24T07:30:00Z',
    }

    vi.spyOn(store, 'loadDetail').mockResolvedValue(store.currentPopup)
    mount(AnnouncementPopup)
    await flushPromises()

    const content = document.body.querySelector('.markdown-body')
    expect(content?.querySelector('h2')?.textContent).toBe('Markdown heading')
    expect(content?.querySelector('h3')?.textContent).toBe('HTML heading')
    expect(content?.querySelector('li')?.textContent).toBe('HTML list item')
    expect(content?.querySelector('table td')?.textContent).toBe('OK')
    expect(content?.querySelector('script')).toBeNull()
  })

  it.each(['h2', 'h3', 'ul', 'li', 'blockquote', 'table', 'th', 'td', 'code'])(
    'loads a shared style rule for mixed-content <%s> elements',
    (element) => {
      expect(announcementMarkdownStyles).toContain(`.markdown-body ${element}`)
    },
  )

  it('previews an admin announcement without marking it as read', async () => {
    const store = useAnnouncementStore()
    const dismissPopup = vi.spyOn(store, 'dismissPopup')
    const wrapper = mount(AnnouncementPopup, {
      props: {
        announcement,
        preview: true,
      },
    })

    expect(document.body.textContent).toContain('Preview announcement')
    expect(document.body.querySelector('.modal-title')?.textContent).toContain('📢')
    expect(document.body.querySelector('.markdown-body h2')?.textContent).toBe('Preview heading')
    expect(document.body.querySelector('.markdown-body script')).toBeNull()
    expect(document.body.textContent).toContain('common.close')

    const dismissButton = document.body.querySelector<HTMLButtonElement>(
      '[data-testid="announcement-popup-dismiss"]',
    )
    dismissButton?.click()
    await wrapper.vm.$nextTick()

    expect(wrapper.emitted('close')).toHaveLength(1)
    expect(dismissPopup).not.toHaveBeenCalled()

    await wrapper.setProps({ announcement: null })
    expect(document.body.classList.contains('modal-open')).toBe(false)
  })

  it('keeps the existing user popup dismissal behavior', async () => {
    const store = useAnnouncementStore()
    store.currentPopup = announcement
    vi.spyOn(store, 'loadDetail').mockResolvedValue(announcement)
    const dismissPopup = vi.spyOn(store, 'dismissPopup').mockResolvedValue()
    const wrapper = mount(AnnouncementPopup)
    await flushPromises()

    const dismissButton = document.body.querySelector<HTMLButtonElement>(
      '[data-testid="announcement-popup-dismiss"]',
    )
    dismissButton?.click()
    await wrapper.vm.$nextTick()

    expect(dismissPopup).toHaveBeenCalledTimes(1)
    expect(dismissPopup).toHaveBeenCalledWith(true)
    expect(wrapper.emitted('close')).toBeUndefined()
  })

  it('lets users close an unavailable popup without marking it as read', async () => {
    const store = useAnnouncementStore()
    store.currentPopup = announcement
    vi.spyOn(store, 'loadDetail').mockRejectedValue(new Error('offline'))
    const dismissPopup = vi.spyOn(store, 'dismissPopup').mockResolvedValue()
    mount(AnnouncementPopup)
    await flushPromises()
    expect(document.body.querySelector('[role="alert"]')?.textContent).toContain('announcements.detailLoadFailed')
    document.body.querySelector<HTMLButtonElement>('[data-testid="announcement-popup-dismiss"]')!.click()
    expect(dismissPopup).toHaveBeenCalledWith(false)
  })

  it('retries failed detail loads and discards results for an older selection', async () => {
    const store = useAnnouncementStore()
    let finish!: (value: typeof announcement) => void
    vi.spyOn(store, 'loadDetail')
      .mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({ ...announcement, id: 2, content: 'New body' })
    store.openDetail(announcement)
    mount(AnnouncementPopup)
    store.openDetail({ ...announcement, id: 2 })
    await flushPromises()
    document.body.querySelector<HTMLButtonElement>('[role="alert"] button')!.click()
    await flushPromises()
    expect(document.body.querySelector('.markdown-body p')?.textContent).toBe('New body')
    finish(announcement)
    await flushPromises()
    expect(document.body.querySelector('.markdown-body p')?.textContent).toBe('New body')
  })
})
