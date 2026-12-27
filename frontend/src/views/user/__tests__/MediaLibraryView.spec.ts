import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh'
import { flushPromises, mount } from '@vue/test-utils'
import MediaLibraryView from '../MediaLibraryView.vue'
import MediaLibraryCard from '@/components/media/MediaLibraryCard.vue'
import { mediaLibraryAPI, type MediaFile } from '@/api/mediaLibrary'

vi.mock('@/api/mediaLibrary', () => ({ mediaLibraryAPI: { list: vi.fn(), delete: vi.fn(), retention: vi.fn(), callback: vi.fn(), testCallback: vi.fn(), saveCallback: vi.fn(), deleteCallback: vi.fn() } }))
const copyToClipboard = vi.hoisted(() => vi.fn())
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard }) }))
vi.mock('vue-router', () => ({ onBeforeRouteLeave: vi.fn() }))
vi.mock('@/components/user/dashboard/studio/DashboardStudioLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
let wrapper: ReturnType<typeof mount>
let observers: Array<{ callback: IntersectionObserverCallback; targets: Set<Element> }>
function file(index: number): MediaFile {
  return { id: `mf${index}`, task_id: 'task', file_id: `f${index}`, model: `model-${index}`, download_url: `/download/${index}`, content_type: index % 2 ? 'video/mp4' : 'image/png', size_bytes: 100, created_at: new Date(2026, 10, 9, 0, index).toISOString(), expires_at: new Date(Date.now() + 7200000).toISOString() }
}
async function open(files: MediaFile[]) {
  vi.mocked(mediaLibraryAPI.list).mockResolvedValue({ items: files, next_cursor: '' })
  wrapper = mount(MediaLibraryView, { attachTo: document.body, global: { plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh } })] } })
  await flushPromises()
}
async function confirm() {
  const button = document.querySelector<HTMLButtonElement>('[role="dialog"] .key-dialog-danger')!
  button.click()
  await flushPromises()
}
beforeEach(() => {
  vi.resetAllMocks()
  vi.mocked(mediaLibraryAPI.retention).mockResolvedValue({ file_retention_minutes: 60 })
  vi.spyOn(Date, 'now').mockReturnValue(new Date('2026-11-09T01:00:00Z').getTime())
  observers = []
  vi.stubGlobal('IntersectionObserver', class {
    targets = new Set<Element>()
    constructor(public callback: IntersectionObserverCallback) { observers.push(this) }
    observe(target: Element) { this.targets.add(target) }
    disconnect() { this.targets.clear() }
  })
})
afterEach(() => { wrapper?.unmount(); document.body.innerHTML = ''; vi.restoreAllMocks(); vi.unstubAllGlobals() })

it('shows task times and only polls active tasks, keeping multiple downloads in one row', async () => {
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
  try {
    const created = '2026-12-26T00:00:00Z'
    const finished = '2026-12-26T00:02:30Z'
    const pending = { task_id: 'task', model: 'test', kind: 'video', created_at: created, completed_at: null, progress: 0, status: 'processing' }
    const failed = { ...pending, task_id: 'failed', completed_at: finished, progress: 72, status: 'failed' }
    const done = { ...pending, completed_at: finished, progress: 100, status: 'succeeded' }
    vi.mocked(mediaLibraryAPI.list).mockResolvedValueOnce({ tasks: [pending, failed], items: [], next_cursor: '' })
      .mockResolvedValueOnce({ tasks: [done], items: [file(1), file(3)], next_cursor: '' })
    await open([])
    const row = () => wrapper.get('[data-task-id="task"]')
    expect(row().text()).toContain('生成中')
    expect(row().get('time').attributes('datetime')).toBe(created)
    expect(row().findAll('time')).toHaveLength(1)
    expect(row().text()).toContain('0%')
    expect(row().get('[role="progressbar"]').attributes('aria-valuenow')).toBe('0')
    const failure = wrapper.get('[data-task-id="failed"]')
    expect(failure.text()).toContain('失败')
    expect(failure.text()).toContain('72%')
    expect(failure.get('svg .progress-arc').attributes('stroke-dashoffset')).toBe('28')
    expect(failure.findAll('time')[1].attributes('datetime')).toBe(finished)
    expect(failure.find('a[download]').exists()).toBe(false)
    expect(wrapper.get('[data-clear]').attributes('disabled')).toBeDefined()
    await vi.advanceTimersByTimeAsync(5000)
    expect(mediaLibraryAPI.list).toHaveBeenLastCalledWith('', expect.any(AbortSignal), 'all', ['task'])
    expect(wrapper.findAll('.task-row')).toHaveLength(2)
    expect(row().text()).toContain('成功')
    expect(row().findAll('time')[1].attributes('datetime')).toBe(finished)
    expect(row().text()).toContain('100%')
    expect(row().get('.progress-arc').attributes('stroke-dashoffset')).toBe('0')
    expect(row().findAll('a[download]')).toHaveLength(2)
    await vi.advanceTimersByTimeAsync(5000)
    expect(mediaLibraryAPI.list).toHaveBeenCalledTimes(2)
  } finally {
    vi.useRealTimers()
  }
})

function reachBottom() {
  const target = wrapper.get('.library-load-more').element
  const observer = observers.find(item => item.targets.has(target))!
  observer.callback([{ target, isIntersecting: true } as IntersectionObserverEntry], observer as unknown as IntersectionObserver)
}

describe('user media library', () => {
  it('discovers a queued task in an open empty library, then shows progress and failure without a file', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    try {
      const queued = { task_id: 'new', kind: 'video', model: 'video', status: 'queued', progress: null, created_at: '2026-12-26T01:00:00Z', completed_at: null }
      const first = { items: [], tasks: [], next_cursor: '', watch_cursor: 'first' }
      const added = { ...first, tasks: [queued], watch_cursor: 'new' }
      let notify!: (page: typeof added) => void
      const list = vi.mocked(mediaLibraryAPI.list)
      list.mockResolvedValueOnce(first)
        .mockImplementationOnce(() => new Promise(resolve => { notify = resolve }))
        .mockImplementationOnce(() => new Promise(() => {}))
        .mockResolvedValueOnce({ ...first, tasks: [{ ...queued, status: 'processing', progress: 41 }] })
        .mockResolvedValueOnce({ ...first, tasks: [{ ...queued, status: 'failed', progress: 41, completed_at: '2026-12-26T01:02:00Z' }] })
      await open([])
      expect(list).toHaveBeenLastCalledWith('', expect.any(AbortSignal), 'all', undefined, 'first')
      await vi.advanceTimersByTimeAsync(10000)
      expect(list).toHaveBeenCalledTimes(2)
      notify(added)
      await flushPromises()
      const row = () => wrapper.get('[data-task-id="new"]')
      expect(row().text()).toContain('排队中')
      expect(row().findAll('time')).toHaveLength(1)
      expect(row().get('.download-disabled').attributes('disabled')).toBeDefined()
      expect(list).toHaveBeenLastCalledWith('', expect.any(AbortSignal), 'all', undefined, 'new')
      await vi.advanceTimersByTimeAsync(5000)
      expect(row().text()).toContain('41%')
      await vi.advanceTimersByTimeAsync(5000)
      expect(row().text()).toContain('失败')
      expect(row().findAll('time')).toHaveLength(2)
      await vi.advanceTimersByTimeAsync(5000)
      expect(list).toHaveBeenCalledTimes(5)
    } finally { vi.useRealTimers() }
  })

  it('resumes from the last creation, keeps pagination and ignores stale events after changing filters', async () => {
    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    const old = { task_id: 'old', kind: 'image', model: 'image', status: 'failed', progress: null, created_at: '2026-12-26T01:00:00Z', completed_at: '2026-12-26T01:02:00Z' }
    const first = { items: [], tasks: [old], next_cursor: 'older', watch_cursor: 'first' }
    const added = { items: [], tasks: [{ ...old, task_id: 'new' }, old], next_cursor: '', watch_cursor: 'new' }
    let stale!: (page: typeof added) => void
    const list = vi.mocked(mediaLibraryAPI.list)
    list.mockResolvedValueOnce(first)
      .mockImplementationOnce(() => new Promise(() => {}))
      .mockResolvedValueOnce(added)
      .mockImplementationOnce(() => new Promise(resolve => { stale = resolve }))
      .mockResolvedValueOnce({ items: [], tasks: [{ ...old, task_id: 'older' }], next_cursor: '' })
      .mockResolvedValueOnce({ items: [], tasks: [], next_cursor: '' })
    await open([])
    hidden.mockReturnValue(true)
    document.dispatchEvent(new Event('visibilitychange'))
    expect(list.mock.calls[1][1]?.aborted).toBe(true)
    hidden.mockReturnValue(false)
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(list.mock.calls[2][4]).toBe('first')
    expect(wrapper.findAll('.task-row').map(row => row.attributes('data-task-id'))).toEqual(['new', 'old'])
    reachBottom()
    await flushPromises()
    expect(list.mock.calls[4][0]).toBe('older')
    expect(wrapper.findAll('.task-row')).toHaveLength(3)
    await wrapper.get('.library-tabs button:nth-child(3)').trigger('click')
    expect(list.mock.calls[3][1]?.aborted).toBe(true)
    stale(added)
    await flushPromises()
    expect(wrapper.findAll('.task-row')).toHaveLength(0)
  })

  it('reloads the first page when the creation cursor expires', async () => {
    const page = { items: [], tasks: [], next_cursor: '' }
    const list = vi.mocked(mediaLibraryAPI.list)
    list.mockResolvedValueOnce({ ...page, watch_cursor: 'expired' })
      .mockResolvedValueOnce({ ...page, watch_cursor: '' })
      .mockResolvedValueOnce({ items: [file(0)], next_cursor: '' })
    await open([])
    expect(list).toHaveBeenCalledTimes(3)
    expect(wrapper.findAll('.task-row')).toHaveLength(1)
  })

  it('copies the full ID of the chosen task and uses the studio delete dialog', async () => {
    const id = 'mtask_0123456789abcdef0123456789abcdef'
    await open([file(0), { ...file(1), task_id: id }])
    const row = wrapper.get(`[data-task-id="${id}"]`)
    await row.get('button[aria-label="复制任务 ID"]').trigger('click')
    expect(copyToClipboard).toHaveBeenCalledWith(id)
    await row.get('.card-delete').trigger('click')
    expect(document.querySelector('.key-dialog.key-confirm')).not.toBeNull()
    document.querySelector<HTMLButtonElement>('.key-dialog-cancel')!.click()
    await flushPromises()
    expect(mediaLibraryAPI.delete).not.toHaveBeenCalled()
    await vi.waitFor(() => expect(document.querySelector('[role="dialog"]')).toBeNull())
  })
  it('renders one loading message during the initial request and pagination', async () => {
    let finish!: (page: { items: MediaFile[]; next_cursor: string }) => void
    vi.mocked(mediaLibraryAPI.list).mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    await open([])
    expect(wrapper.findAll('[role="status"]')).toHaveLength(1)
    expect(wrapper.find('.library-load-more').exists()).toBe(false)
    finish({ items: [file(0)], next_cursor: 'next' })
    await flushPromises()
    vi.mocked(mediaLibraryAPI.list).mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    reachBottom()
    await flushPromises()
    expect(wrapper.findAll('[role="status"]')).toHaveLength(1)
    expect(wrapper.find('.library-load-more [role="status"]').exists()).toBe(true)
    finish({ items: [], next_cursor: '' })
    await flushPromises()
  })
  it('pauses in hidden tabs and batches active IDs without overlapping polls', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    try {
      const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
      const tasks = Array.from({ length: 51 }, (_, i) => ({
        task_id: `mtask_${i}`, model: 'video', kind: 'video', status: 'processing', progress: null,
        created_at: '2026-12-26T00:00:00Z', completed_at: null
      }))
      const page = { tasks, items: [], next_cursor: '' }
      let finish!: (result: typeof page) => void
      vi.mocked(mediaLibraryAPI.list).mockResolvedValueOnce(page)
        .mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
        .mockResolvedValueOnce({ ...page, tasks: tasks.slice(50) })
      await open([])
      await vi.advanceTimersByTimeAsync(10000)
      expect(mediaLibraryAPI.list).toHaveBeenCalledTimes(1)
      hidden.mockReturnValue(false)
      await vi.advanceTimersByTimeAsync(15000)
      expect(mediaLibraryAPI.list).toHaveBeenCalledTimes(2)
      expect(vi.mocked(mediaLibraryAPI.list).mock.calls[1][3]).toHaveLength(50)
      finish({ ...page, tasks: tasks.slice(0, 50) })
      await flushPromises()
      expect(mediaLibraryAPI.list).toHaveBeenLastCalledWith('', expect.any(AbortSignal), 'all', ['mtask_50'])
    } finally {
      vi.useRealTimers()
    }
  })
  it('previews proxy files and shows provider expiry only above the list', async () => {
    await open([{ ...file(0), remote: true, expires_at: null }, { ...file(1), remote: true, expires_at: null }])
    expect(wrapper.get('.library-hint').text()).toBe('链接有效期由上游决定，请及时下载保存。')
    expect(wrapper.find('.card-countdown').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('有效期跟随上游')
    expect(wrapper.text()).not.toContain('长期保存')
    await wrapper.get('[data-media-id="mf0"] .card-preview').trigger('click')
    expect(document.querySelector('.library-lightbox img')?.getAttribute('src')).toBe('/download/0')
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await flushPromises()
    await wrapper.get('[data-media-id="mf1"] .card-preview').trigger('click')
    expect(document.querySelector('.library-lightbox video[controls]')?.getAttribute('src')).toContain('/download/1')
  })
  it.each([0, 30])('warns about disk cleanup with retention set to %s minutes', async (minutes) => {
    vi.mocked(mediaLibraryAPI.retention).mockResolvedValue({ file_retention_minutes: minutes, disk_usage_threshold_percent: 85 })
    await open([])
    expect(wrapper.get('.library-hint').text()).toContain('磁盘占用超过 85% 时，可能提前清理图片')
    expect(wrapper.get('.library-hint').text()).not.toContain('永久保留')
    if (minutes) expect(wrapper.get('.library-hint').text()).toContain('文件保留 30 分钟')
  })
  it('shows current retention even when the library is empty and refreshes it', async () => {
    await open([])
    expect(wrapper.get('.library-hint').text()).toBe('文件保留 60 分钟，到期自动清理，请及时保存')
    vi.mocked(mediaLibraryAPI.retention).mockResolvedValue({ file_retention_minutes: 5 })
    await wrapper.get('button[aria-label="刷新作品"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('.library-hint').text()).toBe('文件保留 5 分钟，到期自动清理，请及时保存')
  })

  it('shows permanent retention without an expiration warning', async () => {
    vi.mocked(mediaLibraryAPI.retention).mockResolvedValue({ file_retention_minutes: 0 })
    await open([])
    expect(wrapper.get('.library-hint').text()).toBe('文件永久保留，不会到期自动清理')
  })

  it('keeps the existing reminder when retention cannot be read', async () => {
    vi.mocked(mediaLibraryAPI.retention).mockRejectedValue(new Error('offline'))
    await open([file(0)])
    expect(wrapper.get('.library-hint').text()).toBe('到期自动清理，请及时保存')
    expect(wrapper.findAll('.media-card')).toHaveLength(1)
  })

	 it('updates remaining time and handles expiry and indefinite retention', async () => {
		const media = file(0)
		wrapper = mount(MediaLibraryCard, { props: { file: media, now: Date.now(), disabled: false }, global: { plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh } })] } })
		expect(wrapper.text()).toContain('剩余 02:00:00')
		await wrapper.setProps({ now: Date.now() + 1000 })
		expect(wrapper.text()).toContain('剩余 01:59:59')
		await wrapper.setProps({ now: Date.now() + 7200000 })
		expect(wrapper.text()).toContain('已到期')
		await wrapper.setProps({ file: { ...media, expires_at: null } })
		expect(wrapper.text()).toContain('长期保存')
	 })
  it('opens image and video lightboxes, updates the countdown and confirms single deletion', async () => {
    await open([file(0), file(1)])
    expect(wrapper.findAll('.media-card')).toHaveLength(2)
    expect(wrapper.text()).toContain('剩余 02:00:')
    await wrapper.get('[data-media-id="mf0"] .card-preview').trigger('click')
    expect(document.querySelector('.library-lightbox img')?.getAttribute('src')).toBe('/download/0')
    expect(document.querySelector('.library-lightbox .modal-content')).toBeNull()
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await flushPromises()
    await wrapper.get('[data-media-id="mf1"] .card-preview').trigger('click')
    expect(document.querySelector('.library-lightbox video[controls]')).not.toBeNull()
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await flushPromises()
    await wrapper.get('[data-media-id="mf0"] .card-delete').trigger('click')
    expect(mediaLibraryAPI.delete).not.toHaveBeenCalled()
    vi.mocked(mediaLibraryAPI.delete).mockResolvedValue({ deleted_ids: ['mf0'], failed_ids: [] })
    await confirm()
    expect(mediaLibraryAPI.delete).toHaveBeenCalledWith(['mf0'])
    expect(wrapper.find('[data-media-id="mf0"]').exists()).toBe(false)
  })

  it('zooms and rotates on the overlay, resets on navigation and restores focus on close', async () => {
    await open([file(0), file(1), file(2)])
    const origin = wrapper.get('[data-media-id="mf0"] .card-preview').element as HTMLButtonElement
    origin.focus()
    await wrapper.get('[data-media-id="mf0"] .card-preview').trigger('click')
    const lightbox = () => document.querySelector<HTMLElement>('.library-lightbox')!
    async function click(label: string) {
      lightbox().querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`)!.click()
      await flushPromises()
    }
    const transform = () => lightbox().querySelector<HTMLElement>('.lightbox-media')!.style.transform
    expect(document.activeElement).toBe(lightbox().querySelector('.lightbox-close'))
    expect(document.body.classList.contains('media-lightbox-open')).toBe(true)
    await click('放大')
    await click('顺时针旋转')
    expect(transform()).toContain('scale(1.25) rotate(90deg)')
    await click('缩小')
    expect(transform()).toContain('scale(1) rotate(90deg)')
    await click('重置缩放和旋转')
    expect(transform()).toContain('scale(1) rotate(0deg)')
    for (let i = 0; i < 15; i++) await click('放大')
    expect(transform()).toContain('scale(4)')
    expect(lightbox().querySelector<HTMLButtonElement>('[aria-label="放大"]')!.disabled).toBe(true)
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight' }))
    await flushPromises()
    expect(lightbox().querySelector('video[controls]')?.getAttribute('src')).toBe('/download/1')
    expect(transform()).toContain('scale(1) rotate(0deg)')
    await click('下一个作品')
    expect(lightbox().querySelector('img')?.getAttribute('src')).toBe('/download/2')
    expect(lightbox().querySelector<HTMLButtonElement>('[aria-label="下一个作品"]')!.disabled).toBe(true)
    await click('上一个作品')
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowLeft' }))
    await flushPromises()
    for (let i = 0; i < 5; i++) await click('缩小')
    expect(transform()).toContain('scale(0.25)')
    expect(lightbox().querySelector<HTMLButtonElement>('[aria-label="缩小"]')!.disabled).toBe(true)
    const last = lightbox().querySelector<HTMLAnchorElement>('[aria-label="下载文件"]')!
    last.focus()
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', cancelable: true }))
    expect(document.activeElement).toBe(lightbox().querySelector('.lightbox-close'))
    lightbox().querySelector<HTMLElement>('.lightbox-stage')!.click()
    await flushPromises()
    expect(document.querySelector('.library-lightbox')).toBeNull()
    expect(document.body.classList.contains('media-lightbox-open')).toBe(false)
    expect(document.activeElement).toBe(origin)
  })

  it('downloads the original image and video from cards and the current lightbox', async () => {
    const media = [file(0), file(1)]
    media[0].download_url = 'https://d.example/downloads/image.png?token=image-signature'
    media[1].download_url = 'https://d.example/downloads/video.mp4?token=video-signature'
    await open(media)
    for (const item of media) {
      const card = wrapper.get(`[data-media-id="${item.id}"]`)
      const download = card.get('a[aria-label="下载文件"]')
      expect(download.attributes('href')).toBe(item.download_url)
      expect(download.attributes('download')).toBeDefined()
      expect(download.attributes('referrerpolicy')).toBe('no-referrer')
      expect(download.find('img, video').exists()).toBe(false)
    }
    await wrapper.get('[data-media-id="mf0"] .card-preview').trigger('click')
    const link = () => document.querySelector<HTMLAnchorElement>('.lightbox-download')!
    expect(link().getAttribute('href')).toBe(media[0].download_url)
    expect(link().hasAttribute('download')).toBe(true)
    document.querySelector<HTMLButtonElement>('.lightbox-next')!.click()
    await flushPromises()
    expect(link().getAttribute('href')).toBe(media[1].download_url)
    expect(document.querySelector('.library-lightbox video')).not.toBeNull()
    expect(mediaLibraryAPI.delete).not.toHaveBeenCalled()
  })

  it('clears unloaded files of all types in batches of 10 and retains failures for retry', async () => {
    await open([file(0)])
    await wrapper.get('.library-tabs button:nth-child(2)').trigger('click')
    await flushPromises()
    const all = Array.from({ length: 121 }, (_, i) => file(i))
    vi.mocked(mediaLibraryAPI.list).mockResolvedValueOnce({ items: all.slice(0, 50), next_cursor: 'next' })
      .mockResolvedValueOnce({ items: all.slice(50, 100), next_cursor: 'last' })
      .mockResolvedValueOnce({ items: all.slice(100), next_cursor: '' })
    let resolveFirst!: (result: { deleted_ids: string[]; failed_ids: string[] }) => void
    vi.mocked(mediaLibraryAPI.delete).mockImplementationOnce(() => new Promise(resolve => { resolveFirst = resolve }))
      .mockImplementation(async ids => ({ deleted_ids: ids.filter(id => id !== 'mf12'), failed_ids: ids.filter(id => id === 'mf12') }))
    await wrapper.get('[data-clear]').trigger('click')
    expect(mediaLibraryAPI.delete).not.toHaveBeenCalled()
    await confirm()
    expect(mediaLibraryAPI.delete).toHaveBeenCalledTimes(1)
    expect(document.querySelector('[role="dialog"] [role="progressbar"]')?.getAttribute('aria-valuenow')).toBe('0')
    const first = vi.mocked(mediaLibraryAPI.delete).mock.calls[0][0]
    resolveFirst({ deleted_ids: first, failed_ids: [] })
    await flushPromises()
    expect(vi.mocked(mediaLibraryAPI.delete).mock.calls.map(call => call[0].length)).toEqual([...Array(12).fill(10), 1])
    expect(mediaLibraryAPI.list).toHaveBeenLastCalledWith('last', expect.any(AbortSignal))
    expect(document.querySelector('[role="dialog"] [role="progressbar"]')?.getAttribute('aria-valuenow')).toBe('121')
    expect(document.body.textContent).toContain('1 个文件删除失败')
    expect(wrapper.findAll('.media-card')).toHaveLength(1)
    expect(wrapper.find('[data-media-id="mf12"]').exists()).toBe(true)
    vi.mocked(mediaLibraryAPI.delete).mockResolvedValue({ deleted_ids: ['mf12'], failed_ids: [] })
    const retry = [...document.querySelectorAll<HTMLButtonElement>('[role="dialog"] button')].find(button => button.textContent === '请重试')!
    retry.click()
    await flushPromises()
    expect(mediaLibraryAPI.delete).toHaveBeenLastCalledWith(['mf12'])
    expect(wrapper.findAll('.media-card')).toHaveLength(0)
  })

  it('only loads the next page on scroll, preserves existing cards and can retry a page failure', async () => {
    vi.mocked(mediaLibraryAPI.list).mockResolvedValueOnce({ items: [file(0)], next_cursor: 'next' })
    wrapper = mount(MediaLibraryView, { attachTo: document.body, global: { plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh } })] } }); await flushPromises()
    expect(mediaLibraryAPI.list).toHaveBeenCalledTimes(1)
    expect(wrapper.findAll('.media-card')).toHaveLength(1)
    expect(wrapper.find('h2').exists()).toBe(false)
    const originalCard = wrapper.get('[data-media-id="mf0"]').element
    vi.mocked(mediaLibraryAPI.list).mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({ items: [file(1)], next_cursor: '' })
    reachBottom()
    await flushPromises()
    expect(wrapper.findAll('.media-card')).toHaveLength(1)
    await wrapper.get('.library-load-more button').trigger('click')
    await flushPromises()
    expect(mediaLibraryAPI.list).toHaveBeenLastCalledWith('next', expect.any(AbortSignal), 'all')
    expect(wrapper.findAll('.media-card')).toHaveLength(2)
    expect(wrapper.get('[data-media-id="mf0"]').element).toBe(originalCard)
    expect(wrapper.get('.library-load-more').isVisible()).toBe(false)
  })

  it('leaves a network-failed delete batch available', async () => {
    await open([file(0), file(1)])
    vi.mocked(mediaLibraryAPI.delete).mockRejectedValue(new Error('offline'))
    await wrapper.get('[data-clear]').trigger('click'); await confirm()
    expect(wrapper.findAll('.media-card')).toHaveLength(2)
    expect(document.body.textContent).toContain('2 个文件删除失败')
  })

  it('stops previews before sending a clear request and explains files with active transfers', async () => {
    await open([file(0), file(1)])
    expect(wrapper.find('img[src="/download/0"]').exists()).toBe(true)
    let finish!: (result: { deleted_ids: string[]; failed_ids: string[]; busy_ids: string[] }) => void
    vi.mocked(mediaLibraryAPI.delete).mockImplementationOnce(() => {
      expect(wrapper.find('.card-preview img, .card-preview video').exists()).toBe(false)
      return new Promise(resolve => { finish = resolve })
    })
    await wrapper.get('[data-clear]').trigger('click'); await confirm()
    expect(wrapper.find('.card-preview img, .card-preview video').exists()).toBe(false)
    finish({ deleted_ids: ['mf1'], failed_ids: ['mf0'], busy_ids: ['mf0'] })
    await flushPromises()
    expect(document.body.textContent).toContain('1 个文件仍在传输')
    expect(wrapper.find('img[src="/download/0"]').exists()).toBe(true)
    vi.mocked(mediaLibraryAPI.delete).mockResolvedValue({ deleted_ids: ['mf0'], failed_ids: [], busy_ids: [] })
    const retry = [...document.querySelectorAll<HTMLButtonElement>('[role="dialog"] button')].find(button => button.textContent === '请重试')!
    retry.click(); await flushPromises()
    expect(mediaLibraryAPI.delete).toHaveBeenLastCalledWith(['mf0'])
    expect(wrapper.findAll('.media-card')).toHaveLength(0)
    expect(document.body.textContent).not.toContain('仍在传输')
  })

  it('aborts an active video preview when deletion pauses its card', async () => {
    const pause = vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {})
    const load = vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {})
    wrapper = mount(MediaLibraryCard, { props: { file: file(1), now: Date.now(), disabled: false }, global: { plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh } })] } })
    const target = wrapper.get('.media-card').element
    const observer = observers.find(item => item.targets.has(target))!
    observer.callback([{ target, isIntersecting: true } as IntersectionObserverEntry], observer as unknown as IntersectionObserver)
    await flushPromises()
    expect(wrapper.get('video').attributes('src')).toBe('/download/1#t=0.1')
    await wrapper.setProps({ paused: true })
    expect(pause).toHaveBeenCalledOnce()
    expect(load).toHaveBeenCalledOnce()
    expect(wrapper.find('video').exists()).toBe(false)
    await wrapper.setProps({ paused: false })
    expect(wrapper.get('video').attributes('src')).toBe('/download/1#t=0.1')
  })

  it('restarts pagination when switching media type and blocks overlapping page requests', async () => {
    await open([file(0)])
    let resolve!: (result: { items: MediaFile[]; next_cursor: string }) => void
    vi.mocked(mediaLibraryAPI.list).mockImplementationOnce(() => new Promise(done => { resolve = done }))
    await wrapper.get('.library-tabs button:nth-child(3)').trigger('click')
    expect(mediaLibraryAPI.list).toHaveBeenLastCalledWith('', expect.any(AbortSignal), 'video')
    expect(wrapper.get('[data-clear]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('.library-tabs button:first-child').attributes('disabled')).toBeDefined()
    resolve({ items: [file(1)], next_cursor: '' })
    await flushPromises()
    expect(wrapper.find('[data-media-id="mf0"]').exists()).toBe(false)
    expect(wrapper.find('[data-media-id="mf1"]').exists()).toBe(true)
  })

  it('does not start clearing if collecting an unloaded page fails and can retry', async () => {
    await open([file(0)])
    vi.mocked(mediaLibraryAPI.list).mockResolvedValueOnce({ items: [file(0)], next_cursor: 'next' }).mockRejectedValueOnce(new Error('offline'))
    await wrapper.get('[data-clear]').trigger('click'); await confirm()
    expect(mediaLibraryAPI.delete).not.toHaveBeenCalled()
    expect(document.body.textContent).toContain('尚未开始删除')
    vi.mocked(mediaLibraryAPI.list).mockResolvedValue({ items: [file(0), file(1)], next_cursor: '' })
    vi.mocked(mediaLibraryAPI.delete).mockResolvedValue({ deleted_ids: ['mf0', 'mf1'], failed_ids: [] })
    const retry = [...document.querySelectorAll<HTMLButtonElement>('[role="dialog"] button')].find(button => button.textContent === '请重试')!
    retry.click(); await flushPromises()
    expect(mediaLibraryAPI.delete).toHaveBeenCalledWith(['mf0', 'mf1'])
    expect(wrapper.findAll('.media-card')).toHaveLength(0)
  })

  it('disables clearing when loading fails and allows retry', async () => {
    vi.mocked(mediaLibraryAPI.list).mockRejectedValueOnce(new Error('offline'))
    wrapper = mount(MediaLibraryView, { attachTo: document.body, global: { plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh } })] } }); await flushPromises()
    expect(wrapper.get('[data-clear]').attributes('disabled')).toBeDefined()
    vi.mocked(mediaLibraryAPI.list).mockResolvedValue({ items: [file(0)], next_cursor: '' })
    await wrapper.get('[role="alert"] button').trigger('click'); await flushPromises()
    expect(wrapper.findAll('.media-card')).toHaveLength(1)
  })
})

it('tests the draft, keeps the saved secret private and confirms disabling notifications', async () => {
  vi.mocked(mediaLibraryAPI.callback).mockResolvedValue({ url: 'https://example.org/old' })
  vi.mocked(mediaLibraryAPI.testCallback).mockResolvedValueOnce({ http_status: 204 }).mockResolvedValueOnce({ http_status: 403 })
  vi.mocked(mediaLibraryAPI.saveCallback).mockResolvedValue({ url: 'https://example.org/new' })
  await open([])
  await wrapper.get('[data-callback]').trigger('click')
  await flushPromises()
  const modal = document.querySelector<HTMLElement>('[role="dialog"]')!
  const click = async (label: string) => {
    Array.from(modal.querySelectorAll('button')).find(button => button.textContent?.trim() === label)!.click()
    await flushPromises()
  }
  const set = async (type: string, value: string) => {
    const field = modal.querySelector<HTMLInputElement>('input[type="' + type + '"]')!
    field.value = value
    field.dispatchEvent(new Event('input', { bubbles: true }))
    await flushPromises()
  }
  expect(modal.querySelector('dl')?.textContent).toContain('请求方式POST')
  expect(modal.querySelector('dl')?.textContent).toContain('Content-Typeapplication/json')
  expect(modal.querySelector('details')?.textContent).toContain('POST 请求')
  expect(modal.textContent).toContain('X-TokenFree-Signature')
  expect(modal.textContent).toContain('task.submit_unknown')
  await click('测试连通性')
  expect(mediaLibraryAPI.testCallback).toHaveBeenCalledWith({ url: 'https://example.org/old', secret: undefined })
  expect(modal.textContent).toContain('HTTP 204')
  await set('url', 'https://example.org/new')
  await click('测试连通性')
  expect(mediaLibraryAPI.testCallback).toHaveBeenCalledTimes(1)
  await set('password', 'new-callback-secret')
  await click('测试连通性')
  expect(modal.textContent).toContain('HTTP 403')
  expect(mediaLibraryAPI.saveCallback).not.toHaveBeenCalled()
  await click('保存')
  expect(mediaLibraryAPI.saveCallback).toHaveBeenCalledWith({ url: 'https://example.org/new', secret: 'new-callback-secret' })
  expect(modal.querySelector<HTMLInputElement>('input[type="password"]')!.value).toBe('')
  await click('关闭回调')
  expect(mediaLibraryAPI.deleteCallback).not.toHaveBeenCalled()
  await click('关闭回调')
  expect(mediaLibraryAPI.deleteCallback).toHaveBeenCalledTimes(1)
})

it('generates a fresh signing secret locally and only copies it on request', async () => {
  const url = 'https://example.org/hook'
  vi.mocked(mediaLibraryAPI.callback).mockResolvedValue({ url })
  vi.mocked(mediaLibraryAPI.saveCallback).mockResolvedValue({ url })
  await open([])
  await wrapper.get('[data-callback]').trigger('click')
  await flushPromises()
  const dialog = document.querySelector<HTMLElement>('[role="dialog"]')!
  const input = dialog.querySelector<HTMLInputElement>('#callback-secret')!
  const generate = dialog.querySelector<HTMLButtonElement>('.secret-generate')!
  expect(generate.textContent).toContain('自动生成')
  expect(dialog.querySelector('.secret-copy')).toBeNull()
  generate.click()
  await flushPromises()
  const first = input.value
  expect(first).toMatch(/^[0-9a-f]{64}$/)
  generate.click()
  await flushPromises()
  const secret = input.value
  expect(secret).toMatch(/^[0-9a-f]{64}$/)
  expect(secret).not.toBe(first)
  expect(input.type).toBe('password')
  expect(copyToClipboard).not.toHaveBeenCalled()
  expect(mediaLibraryAPI.saveCallback).not.toHaveBeenCalled()
  expect(mediaLibraryAPI.testCallback).not.toHaveBeenCalled()
  dialog.querySelector<HTMLButtonElement>('.secret-copy')!.click()
  expect(copyToClipboard.mock.calls[0][0]).toBe(secret)
  dialog.querySelector<HTMLButtonElement>('.callback-copy')!.click()
  expect(copyToClipboard.mock.calls[1][0]).not.toContain(secret)
  dialog.querySelector<HTMLButtonElement>('.key-dialog-primary')!.click()
  await flushPromises()
  expect(mediaLibraryAPI.saveCallback).toHaveBeenCalledWith({ url, secret })
  expect(input.value).toBe('')
  expect(dialog.querySelector('.secret-copy')).toBeNull()
})

it('uses the studio theme and copies a self-contained prompt without webhook settings', async () => {
  vi.mocked(mediaLibraryAPI.callback).mockResolvedValue({ url: 'https://example.org/private-token' })
  await open([])
  await wrapper.get('[data-callback]').trigger('click')
  await flushPromises()
  const dialog = document.querySelector<HTMLElement>('[role="dialog"]')!
  expect(dialog.querySelector('.key-dialog')).not.toBeNull()
  expect(dialog.querySelector('.key-dialog-primary')?.textContent).toContain('保存')
  const input = dialog.querySelector<HTMLInputElement>('input[type="password"]')!
  input.value = 'do-not-copy-this-secret'
  input.dispatchEvent(new Event('input', { bubbles: true }))
  const copy = dialog.querySelector<HTMLButtonElement>('.callback-copy')!
  expect(copy.textContent).toContain('复制提示词')
  copy.click()
  await flushPromises()
  expect(dialog.querySelector('details')?.open).toBe(false)
  const prompt = copyToClipboard.mock.calls[0][0]
  for (const text of ['HTTPS POST', 'application/json', 'X-TokenFree-Timestamp', 'X-TokenFree-Signature',
    'HMAC-SHA256', 'rawBody', 'task.submit_unknown', 'task.accepted', 'task.succeeded', 'task.failed',
    'callback.test', 'task_id', 'event_id', 'error.message', 'urls', 'TOKENFREE_WEBHOOK_SECRET']) {
    expect(prompt).toContain(text)
  }
  expect(prompt).not.toContain(input.value)
  expect(prompt).not.toContain('private-token')
  expect(mediaLibraryAPI.saveCallback).not.toHaveBeenCalled()
  expect(mediaLibraryAPI.testCallback).not.toHaveBeenCalled()
})

it('shows when the target server lacks webhook support', async () => {
  vi.mocked(mediaLibraryAPI.callback).mockRejectedValue({ status: 404 })
  await open([])
  await wrapper.get('[data-callback]').trigger('click')
  await flushPromises()
  expect(document.querySelector('[role="dialog"] [role="alert"]')?.textContent).toContain('尚未提供回调接口')
  expect(document.querySelector('[role="dialog"] input[type="url"]')).not.toBeNull()
  document.querySelector<HTMLButtonElement>('[role="dialog"] .callback-copy')!.click()
  expect(copyToClipboard).toHaveBeenCalledTimes(1)
})
