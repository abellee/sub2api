import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import AnnouncementsView from '../AnnouncementsView.vue'
import Select from '@/components/common/Select.vue'

const mocks = vi.hoisted(() => ({
  list: vi.fn(), create: vi.fn(), update: vi.fn(), getAll: vi.fn(),
  sendGroupNotification: vi.fn(), showError: vi.fn(), showSuccess: vi.fn(),
  uploadPushImage: vi.fn(),
}))
vi.mock('@/api/admin', () => ({ adminAPI: { announcements: mocks, groups: mocks } }))
vi.mock('@/api/pushNotifications', () => ({ sendGroupNotification: mocks.sendGroupNotification, uploadPushImage: mocks.uploadPushImage }))
vi.mock('@/stores/app', () => ({ useAppStore: () => mocks }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string, values?: { error?: string }) => values?.error ? `${key}: ${values.error}` : key }),
}))

beforeEach(() => {
  vi.resetAllMocks()
  mocks.list.mockResolvedValue({ items: [], page: 1, page_size: 20, total: 0, pages: 0 })
  mocks.getAll.mockResolvedValue([])
  mocks.create.mockImplementation(async payload => ({ ...payload, id: 42, starts_at: '2099-01-01T00:00:00Z', ends_at: '2099-01-02T00:00:00Z' }))
  mocks.sendGroupNotification.mockResolvedValue({ group: { delivered: 1, failed: 0 } })
})

async function selectImage(wrapper: Awaited<ReturnType<typeof render>>, file: File) {
  const input = wrapper.get('input[type="file"]')
  Object.defineProperty(input.element, 'files', { configurable: true, value: [file] })
  await input.trigger('change')
}

describe('announcement image uploads', () => {
  it.each(['http://127.0.0.1:3000', 'http://localhost:3000', 'https://llmfree.work'])('inserts and saves a portable image path when uploading from %s', async (origin) => {
    mocks.uploadPushImage.mockResolvedValue(`${origin}/push-api/v1/images/abc.png`)
    const wrapper = await render()
    await wrapper.get('textarea').setValue('before after')
    const textarea = wrapper.get('textarea').element as HTMLTextAreaElement
    textarea.setSelectionRange(7, 7)
    const file = new File(['png'], 'image.png', { type: 'image/png' })
    await selectImage(wrapper, file)
    await flushPromises()
    const content = 'before \n\n![](/push-api/v1/images/abc.png)\n\nafter'
    expect(mocks.uploadPushImage).toHaveBeenCalledWith(file)
    expect((wrapper.get('textarea').element as HTMLTextAreaElement).value).toBe(content)
    await wrapper.get('#announcement-form').trigger('submit')
    await flushPromises()
    expect(mocks.create).toHaveBeenCalledWith(expect.objectContaining({ content }))
    wrapper.unmount()
  })

  it('blocks save and close while uploading and preserves the text on failure', async () => {
    let reject!: (reason: Error) => void
    mocks.uploadPushImage.mockReturnValue(new Promise((_, fail) => { reject = fail }))
    const wrapper = await render()
    await selectImage(wrapper, new File(['png'], 'image.png', { type: 'image/png' }))
    expect(wrapper.get('fieldset').attributes('disabled')).toBeDefined()
    await wrapper.get('#announcement-form').trigger('submit')
    expect(mocks.create).not.toHaveBeenCalled()
    const cancel = wrapper.findAll('button').find(button => button.text() === 'common.cancel')!
    expect(cancel.attributes('disabled')).toBeDefined()
    reject(new Error('Upload unavailable'))
    await flushPromises()
    expect(mocks.showError).toHaveBeenCalledWith('Upload unavailable')
    expect((wrapper.get('textarea').element as HTMLTextAreaElement).value).toBe('凌晨维护，请提前保存。')
    expect(wrapper.get('fieldset').attributes('disabled')).toBeUndefined()
    expect((wrapper.get('input[type="file"]').element as HTMLInputElement).value).toBe('')
    wrapper.unmount()
  })

  it('rejects unsupported and oversized images before uploading', async () => {
    const wrapper = await render()
    await selectImage(wrapper, new File(['svg'], 'image.svg', { type: 'image/svg+xml' }))
    expect(mocks.showError).toHaveBeenLastCalledWith('admin.pushNotifications.form.imageInvalid')
    await selectImage(wrapper, new File([new Uint8Array(2 * 1024 * 1024 + 1)], 'large.png', { type: 'image/png' }))
    expect(mocks.showError).toHaveBeenLastCalledWith('admin.pushNotifications.form.imageTooLarge')
    expect(mocks.uploadPushImage).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})

async function renderPage() {
  const wrapper = mount(AnnouncementsView, { global: { stubs: {
    AppLayout: { template: '<main><slot /></main>' },
    TablePageLayout: { template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>' },
    BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' },
    AnnouncementTargetingEditor: true, AnnouncementReadStatusDialog: true,
    AnnouncementPopup: true,
    ConfirmDialog: {
      props: ['show', 'title', 'message', 'confirmText', 'cancelText'],
      emits: ['confirm', 'cancel'],
      template: '<div v-if="show" data-resend-confirm><p>{{ message }}</p><button class="resend-second-confirm" @click="$emit(&quot;confirm&quot;)">{{ confirmText }}</button><button @click="$emit(&quot;cancel&quot;)">{{ cancelText }}</button></div>',
    },
    Pagination: true, Icon: true,
    DataTable: {
      props: ['data'],
      template: `<div v-for="row in data" :key="row.id">
        <slot name="cell-title" :value="row.title" :row="row" />
        <slot name="cell-actions" :row="row" />
      </div>`,
    },
  } } })
  await flushPromises()
  return wrapper
}

async function render() {
  const wrapper = await renderPage()
  await wrapper.findAll('button').find(button => button.text() === 'admin.announcements.createAnnouncement')!.trigger('click')
  await wrapper.get('#announcement-form input[type="text"]').setValue('维护公告')
  await wrapper.get('#announcement-form textarea').setValue('凌晨维护，请提前保存。')
  return wrapper
}

describe('pinned announcements', () => {
  it('applies pinned only as a list filter and clears it when switching to an ordinary status', async () => {
    const wrapper = await renderPage()
    const filter = wrapper.getComponent(Select)
    expect(filter.props('options').map((item: { value: string }) => item.value)).toContain('pinned')
    filter.vm.$emit('update:modelValue', 'pinned')
    filter.vm.$emit('change', 'pinned')
    await flushPromises()
    expect(mocks.list.mock.lastCall?.[0]).toBe(1)
    expect(mocks.list.mock.lastCall?.[2]).toMatchObject({ pinned_only: true })
    expect(mocks.list.mock.lastCall?.[2].status).toBeUndefined()
    filter.vm.$emit('update:modelValue', 'active')
    filter.vm.$emit('change', 'active')
    await flushPromises()
    expect(mocks.list.mock.lastCall?.[2].status).toBe('active')
    expect(mocks.list.mock.lastCall?.[2].pinned_only).toBeUndefined()
    wrapper.unmount()
  })

  it.each([false, true])('saves an icon independently of pinned=%s and resets the next form', async (pinned) => {
    const wrapper = await render()
    await wrapper.get('#announcement-pinned').setValue(pinned)
    await wrapper.get('[name="announcement-icon"][value="🚀"]').setValue(true)
    await wrapper.get('#announcement-form').trigger('submit')
    await flushPromises()
    expect(mocks.create).toHaveBeenCalledWith(expect.objectContaining({
      title: '维护公告', is_pinned: pinned, icon: '🚀',
    }))
    await wrapper.findAll('button').find(button => button.text() === 'admin.announcements.createAnnouncement')!.trigger('click')
    expect((wrapper.get('#announcement-pinned').element as HTMLInputElement).checked).toBe(false)
    expect((wrapper.get('[name="announcement-icon"]:checked').element as HTMLInputElement).value).toBe('')
    wrapper.unmount()
  })

  it.each([
    { action: 'remove just the icon', selector: '[name="announcement-icon"][value=""]', checked: true, patch: { icon: '' } },
    { action: 'unpin without clearing the icon', selector: '#announcement-pinned', checked: false, patch: { is_pinned: false } },
  ])('shows the saved icon and allows the editor to $action', async ({ selector, checked, patch }) => {
    const row = {
      id: 42, title: '维护公告', content: '凌晨维护', created_at: '2026-01-01T00:00:00Z',
      is_pinned: true, icon: '🛠️', status: 'active', notify_mode: 'silent', targeting: { any_of: [] },
    }
    mocks.list.mockResolvedValueOnce({ items: [row], page: 1, page_size: 20, total: 1, pages: 1 })
    const wrapper = await renderPage()
    expect(wrapper.text()).toMatch(/🛠️\s*维护公告/)
    expect(wrapper.get('.badge').element.nextElementSibling?.textContent).toBe('🛠️')
    await wrapper.get('[title="admin.announcements.preview"]').trigger('click')
    expect(wrapper.getComponent({ name: 'AnnouncementPopup' }).props('announcement')).toEqual(row)
    await wrapper.get('[title="common.edit"]').trigger('click')
    expect((wrapper.get('[name="announcement-icon"]:checked').element as HTMLInputElement).value).toBe('🛠️')
    await wrapper.get(selector).setValue(checked)
    await wrapper.get('#announcement-form').trigger('submit')
    await flushPromises()
    expect(mocks.update).toHaveBeenCalledWith(42, patch)
    wrapper.unmount()
  })
})

async function publish(wrapper: Awaited<ReturnType<typeof render>>) {
  const status = wrapper.findAllComponents(Select).find(component => component.props('options').length === 3 && component.props('options')[0].value === 'draft')!
  status.vm.$emit('update:modelValue', 'active')
  await wrapper.vm.$nextTick()
}

describe('announcement group notification', () => {
  it('leaves group notification unchecked and preserves existing website notification settings', async () => {
    const wrapper = await render()
    expect((wrapper.get('#announcement-group-notify').element as HTMLInputElement).checked).toBe(false)
    expect(wrapper.get('#announcement-group-notify').attributes('disabled')).toBeDefined()
    await publish(wrapper)
    await wrapper.get('#announcement-form').trigger('submit')
    await flushPromises()
    expect(mocks.create).toHaveBeenCalledWith(expect.objectContaining({ status: 'active', notify_mode: 'silent' }))
    expect(mocks.sendGroupNotification).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('saves the website schedule but omits it from the group notice', async () => {
    const wrapper = await render()
    await publish(wrapper)
    const [start, end] = wrapper.findAll('input[type="datetime-local"]')
    await start.setValue('2099-01-01T08:00')
    await end.setValue('2099-01-02T08:00')
    await wrapper.get('#announcement-group-notify').setValue(true)
    await wrapper.get('#announcement-form').trigger('submit')
    await flushPromises()
    expect(mocks.create).toHaveBeenCalledWith(expect.objectContaining({
      starts_at: new Date('2099-01-01T08:00').getTime() / 1000,
      ends_at: new Date('2099-01-02T08:00').getTime() / 1000,
    }))
    expect(mocks.sendGroupNotification).toHaveBeenCalledTimes(1)
    const payload = mocks.sendGroupNotification.mock.calls[0][0]
    expect(payload.requestID).toBe('announcement-42')
    expect(JSON.parse(payload.body)).toEqual({
      类型: '公告', 标题: '维护公告', 内容: '凌晨维护，请提前保存。', 适用范围: 'admin.announcements.targetingSummaryAll',
    })
    expect(payload).not.toHaveProperty('url')
    wrapper.unmount()
  })

  it('retries only group delivery after saving, keeping the same request ID and preventing duplicate creation', async () => {
    mocks.sendGroupNotification.mockRejectedValueOnce(new Error('连接失败'))
    const wrapper = await render()
    await publish(wrapper)
    await wrapper.get('#announcement-group-notify').setValue(true)
    await wrapper.get('#announcement-form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('admin.announcements.groupNotifyPending')
    expect(wrapper.get('fieldset').attributes('disabled')).toBeDefined()
    expect(mocks.showError).toHaveBeenCalledWith('admin.announcements.groupNotifyFailed: 连接失败')
    expect(mocks.showSuccess).not.toHaveBeenCalled()
    await wrapper.get('#announcement-form').trigger('submit')
    await flushPromises()
    expect(mocks.create).toHaveBeenCalledTimes(1)
    expect(mocks.sendGroupNotification).toHaveBeenCalledTimes(2)
    expect(mocks.sendGroupNotification.mock.calls.map(([input]) => input.requestID)).toEqual(['announcement-42', 'announcement-42'])
    expect(wrapper.find('#announcement-form').exists()).toBe(false)
    wrapper.unmount()
  })

  it('does not send drafts even after checking the box and clears the checkbox for the next announcement', async () => {
    const wrapper = await render()
    await publish(wrapper)
    await wrapper.get('#announcement-group-notify').setValue(true)
    const status = wrapper.findAllComponents(Select).find(component => component.props('modelValue') === 'active')!
    status.vm.$emit('update:modelValue', 'draft')
    await wrapper.vm.$nextTick()
    await wrapper.get('#announcement-form').trigger('submit')
    await flushPromises()
    expect(mocks.sendGroupNotification).not.toHaveBeenCalled()
    await wrapper.findAll('button').find(button => button.text() === 'admin.announcements.createAnnouncement')!.trigger('click')
    expect((wrapper.get('#announcement-group-notify').element as HTMLInputElement).checked).toBe(false)
    wrapper.unmount()
  })
})

describe('resend a saved announcement', () => {
  const row = {
    id: 42, title: '维护公告', content: '维护改到 03:00', created_at: '2026-01-01T00:00:00Z',
    status: 'active', notify_mode: 'silent', targeting: { any_of: [] },
  }
  const action = '[title="admin.announcements.groupNotifyAgain"]'

  it('requires two confirmations, keeps the request ID for a retry, and gives a new send its own ID', async () => {
    mocks.list.mockResolvedValueOnce({ items: [row], page: 1, page_size: 20, total: 1, pages: 1 })
    const wrapper = await renderPage()
    await wrapper.get(action).trigger('click')
    expect(mocks.sendGroupNotification).not.toHaveBeenCalled()
    await wrapper.get('.key-dialog-cancel').trigger('click')
    expect(mocks.sendGroupNotification).not.toHaveBeenCalled()
    await wrapper.get(action).trigger('click')
    mocks.sendGroupNotification.mockRejectedValueOnce(new Error('offline'))
    await wrapper.get('.key-dialog-primary').trigger('click')
    expect(mocks.sendGroupNotification).not.toHaveBeenCalled()
    await wrapper.get('.resend-second-confirm').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('offline')
    const first = mocks.sendGroupNotification.mock.calls[0][0]
    expect(first.requestID).toMatch(/^announcement-42-.+/)
    expect(JSON.parse(first.body)).toEqual({
      类型: '公告', 标题: row.title, 内容: row.content, 适用范围: 'admin.announcements.targetingSummaryAll',
    })
    mocks.sendGroupNotification.mockResolvedValueOnce({ group: { queued: true, delivered: 0, failed: 0 } })
    await wrapper.get('.key-dialog-primary').trigger('click')
    expect(mocks.sendGroupNotification).toHaveBeenCalledTimes(1)
    await wrapper.get('.resend-second-confirm').trigger('click')
    await flushPromises()
    expect(mocks.showSuccess).toHaveBeenLastCalledWith('admin.announcements.groupNotifyQueued')
    expect(mocks.sendGroupNotification.mock.calls[1][0]).toEqual(first)
    await wrapper.get(action).trigger('click')
    await wrapper.get('.key-dialog-primary').trigger('click')
    expect(mocks.sendGroupNotification).toHaveBeenCalledTimes(2)
    await wrapper.get('.resend-second-confirm').trigger('click')
    await flushPromises()
    expect(mocks.sendGroupNotification.mock.calls[2][0].requestID).not.toBe(first.requestID)
    expect(mocks.create).not.toHaveBeenCalled()
    expect(mocks.update).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('keeps drafts and archived announcements out of group delivery', async () => {
    const items = [{ ...row, status: 'draft' }, { ...row, id: 43, status: 'archived' }]
    mocks.list.mockResolvedValueOnce({ items, page: 1, page_size: 20, total: 2, pages: 1 })
    const wrapper = await renderPage()
    expect(wrapper.find(action).exists()).toBe(false)
    wrapper.unmount()
  })
})
