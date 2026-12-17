import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { beforeEach, expect, it, vi } from 'vitest'
import en from '@/i18n/locales/en/mcp'
import zh from '@/i18n/locales/zh/mcp'
import zhCommon from '@/i18n/locales/zh/common'
import enCommon from '@/i18n/locales/en/common'
import { previewSettings } from '@/views/user/mcpPreview'
import CreativePreferences from '../CreativePreferences.vue'

const api = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn(), isAdmin: false }))
vi.mock('@/api/client', () => ({ apiClient: api }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => api }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: vi.fn() }) }))

function render(locale = 'zh') {
  const i18n = createI18n({ legacy: false, locale, messages: { zh: { ...zhCommon, mcp: zh }, en: { ...enCommon, mcp: en } } })
  return mount(CreativePreferences, { global: { plugins: [i18n], stubs: { teleport: true, BaseDialog: { props: ['show'], template: '<section v-if="show"><slot /><slot name="footer" /></section>' }, Icon: true } } })
}

async function openOptions(wrapper: ReturnType<typeof render>, selector: string) {
  await wrapper.get(selector).trigger('click')
  return wrapper.get('.creative-dropdown[role="listbox"]').findAll('[role="option"]')
}

beforeEach(() => {
  vi.clearAllMocks()
  api.isAdmin = false
})

it('shows the four platform defaults without changing personal groups or saving defaults', async () => {
  const data = previewSettings()
  const original = structuredClone(data.preferences)
  api.get.mockResolvedValueOnce({ data })
  api.put.mockResolvedValueOnce({ data: { ...original, custom: false } })
  const wrapper = render()
  await flushPromises()
  expect(wrapper.text()).toContain('日常画图')
  const switchMode = wrapper.findAll('button[aria-pressed]').slice(0, 2)
  await switchMode[0].trigger('click')
  const defaults = wrapper.get('[data-testid="platform-defaults"]')
  expect(defaults.findAll('input, select, button')).toHaveLength(0)
  expect(defaults.get('[data-testid="default-image"]').text()).toMatch(/gpt-image-2.*2K.*1:1.*1 张/)
  expect(defaults.get('[data-testid="default-edit"]').text()).toMatch(/Nano Banana Pro.*4K.*模型默认.*2 张/)
  expect(defaults.get('[data-testid="default-video"]').text()).toMatch(/720p.*16:9.*5 秒/)
  expect(defaults.get('[data-testid="default-animate"]').text()).toMatch(/1080p.*9:16.*8 秒/)
  const order = defaults.get('[data-testid="default-image"] ol').findAll('li').map(row => row.text())
  expect(order).toEqual(['首选GPT Image 普惠组gpt-image-2', '备用 1GPT Image 官方组gpt-image-2', '备用 2Gemini 创意组Nano Banana Pro'])
  expect(defaults.get('[data-testid="default-edit"]').text()).toContain('未开启备用方案')
  expect(defaults.get('[data-testid="default-animate"]').text()).toContain('暂无可用备用方案')
  await switchMode[1].trigger('click')
  expect(wrapper.text()).toContain('日常画图')
  expect(wrapper.find('[data-testid="platform-defaults"]').exists()).toBe(false)
  await switchMode[0].trigger('click')
  await wrapper.get('[data-testid="save-preferences"]').trigger('click')
  expect(api.put).toHaveBeenCalledWith('/user/mcp/preferences', { ...original, custom: false })
  expect(api.get).toHaveBeenCalledTimes(1)
  wrapper.unmount()
})

it('saves the preferred model and updates examples when the default changes', async () => {
  const data = previewSettings()
  api.get.mockResolvedValueOnce({ data })
  api.put.mockImplementationOnce((_url, preferences) => ({ data: preferences }))
  const wrapper = render()
  await flushPromises()
  expect(wrapper.text()).toContain('主力模型 · grok-imagine-video')
  expect(wrapper.text()).toContain('不会更改默认设置')
  expect(wrapper.get('[data-testid="example-model"]').text()).toContain('gpt-image-2.5-flare')
  expect(wrapper.get('[data-testid="example-group"]').text()).toContain('精品画图')
  expect(wrapper.get('[data-testid="example-models"]').text()).toMatch(/TokenFree 创作 MCP.*日常画图.*模型白名单/)
  expect(wrapper.get('[data-testid="example-modelsById"]').text()).toMatch(/TokenFree 管理 MCP.*ID 1 的模型白名单/)
  expect(wrapper.get('[data-testid="example-both"]').text()).toMatch(/TokenFree 创作 MCP.*精品画图.*gpt-image-2.5-flare/)
  await wrapper.get('[data-testid="add-image"]').trigger('click')
  await wrapper.get('#personal-mcp input[maxlength="40"]').setValue('新分组')
  const dialog = wrapper.get('#personal-mcp')
  expect(dialog.find('select, input[type=checkbox]').exists()).toBe(false)
  expect(dialog.findAll('.select-trigger')).toHaveLength(3)
  expect(dialog.text()).not.toMatch(/1K|2K|4K/)
  const models = await openOptions(wrapper, '#personal-model')
  await models.find(o => o.text() === 'gpt-image-2.5-flare')!.trigger('click')
  expect(dialog.text()).not.toMatch(/1K|2K|4K/)
  await dialog.get('[role=switch]').trigger('click')
  expect(dialog.get('[role=switch]').attributes('aria-checked')).toBe('true')
  await wrapper.get('#personal-mcp').trigger('submit')
  expect(wrapper.get('[data-testid="example-model"]').text()).toContain('「gpt-image-2」')
  await wrapper.get('[data-testid="save-preferences"]').trigger('click')
  await flushPromises()
  expect(api.put.mock.calls[0][1].entries.at(-1)).toMatchObject({ id: 4, preferred_model: 'gpt-image-2.5-flare' })
  expect(wrapper.emitted('settings')).toHaveLength(2)
  expect(wrapper.get('[data-testid="example-models"]').text()).toContain('新分组')
  expect(wrapper.get('[data-testid="example-modelsById"]').text()).toContain('ID 4 ')
  await wrapper.get('.example-switch button:last-child').trigger('click')
  expect(wrapper.get('[data-testid="example-both"]').text()).toMatch(/TokenFree 创作 MCP.*精品视频.*grok-imagine-video/)
  expect(wrapper.get('[data-testid="example-models"]').text()).toContain('日常视频')
  expect(wrapper.get('[data-testid="example-modelsById"]').text()).toContain('ID 5 ')
  wrapper.unmount()
})

it('ignores retired settings and does not suggest a platform-only model for a personal default', async () => {
  const data = previewSettings()
  Object.assign(data.preferences, { fallback: true })
  Object.assign(data.preferences.entries[1], { models: ['gpt-image-2.5-flare'] })
  data.options[0].capabilities = data.options[0].capabilities.filter(c => c.model === 'gpt-image-2')
  api.get.mockResolvedValueOnce({ data })
  api.put.mockImplementationOnce((_url, preferences) => ({ data: preferences }))
  const wrapper = render()
  await flushPromises()
  expect(wrapper.text()).not.toContain('高级设置')
  expect(wrapper.get('[data-testid="example-model"]').text()).toContain('[其他模型名]')
  expect(wrapper.get('[data-testid="example-both"]').text()).toContain('gpt-image-2.5-flare')
  await wrapper.get('[data-testid="save-preferences"]').trigger('click')
  await flushPromises()
  const saved = api.put.mock.calls[0][1]
  expect(saved).not.toHaveProperty('fallback')
  expect(saved.entries[1]).not.toHaveProperty('models')
  wrapper.unmount()
})

it('clears conflicting backups and model when changing the group, but keeps them when reselecting', async () => {
  const data = previewSettings()
  data.preferences.entries[0].backup_ids = [4]
  data.preferences.entries[0].backup_models = { 4: 'gpt-image-2.5-flare' }
  api.get.mockResolvedValueOnce({ data })
  const wrapper = render()
  await flushPromises()
  await wrapper.findAll('button').find(b => b.text() === '编辑')!.trigger('click')
  const dialog = wrapper.get('#personal-mcp')
  const groups = await openOptions(wrapper, '#personal-group')
  expect(groups.map(o => o.text().split(' · ')[0])).toEqual(['GPT Image 普惠组', 'GPT Image 官方组', 'Gemini 创意组', 'GPT Image 高速组'])
  await groups[0].trigger('click')
  expect(dialog.get('#personal-model').text()).toBe('gpt-image-2')
  expect(dialog.get('fieldset').text()).toContain('高速组')
  expect(dialog.get('#backup-model-4').text()).toBe('gpt-image-2.5-flare')
  await (await openOptions(wrapper, '#personal-group'))[3].trigger('click')
  expect(dialog.get('#personal-model').text()).toBe('自动选择')
  expect(dialog.get('fieldset').text()).not.toContain('高速组')
  await dialog.trigger('submit')
  api.put.mockImplementationOnce((_url, preferences) => ({ data: preferences }))
  await wrapper.get('[data-testid="save-preferences"]').trigger('click')
  await flushPromises()
  expect(api.put.mock.calls[0][1].entries[0]).toMatchObject({ id: 4, backup_ids: [], backup_models: {} })
  wrapper.unmount()
})

it('blocks saving a preferred model on a legacy server', async () => {
  const data = previewSettings()
  data.supports_preferred_model = false
  api.get.mockResolvedValueOnce({ data })
  const wrapper = render()
  await flushPromises()
  await wrapper.get('[data-testid="save-preferences"]').trigger('click')
  expect(api.put).not.toHaveBeenCalled()
  expect(wrapper.get('[role="alert"]').text()).toContain('还不支持保存主力模型')
  wrapper.unmount()
})

it('shows only available defaults, even with no selectable groups', async () => {
  const { preferences, defaults } = previewSettings()
  api.get.mockResolvedValueOnce({ data: {
    preferences: { ...preferences, custom: false }, options: [],
    defaults: { image: defaults.image, edit: defaults.edit, video: { ...defaults.video, enabled: false } }
  } })
  const wrapper = render('en')
  await flushPromises()
  expect(wrapper.get('[data-testid="default-image"]').text()).toMatch(/1 image/)
  expect(wrapper.get('[data-testid="default-edit"]').text()).toMatch(/2 images/)
  expect(wrapper.get('[data-testid="default-video"]').text()).toContain('Unavailable')
  expect(wrapper.get('[data-testid="default-animate"]').text()).toContain('Unavailable')
  expect(wrapper.text()).not.toContain('grok-imagine-video')
  wrapper.unmount()
})

it.each([false, true])('keeps the legacy Vite fallback admin-only (admin %s)', async admin => {
  const { preferences, options, defaults } = previewSettings()
  api.isAdmin = admin
  api.get.mockResolvedValueOnce({ data: { preferences: { ...preferences, custom: false }, options } })
  if (admin) {
    api.get.mockResolvedValueOnce({ data: { config: { defaults: { image: defaults.image } } } })
    api.get.mockResolvedValueOnce({ data: options })
    api.post.mockResolvedValueOnce({ data: { order: [1, 99, 3], models: { 1: 'gpt-image-2', 99: 'private', 3: 'alternate' } } })
  }
  const wrapper = render()
  await vi.dynamicImportSettled()
  await flushPromises()
  expect(api.get).toHaveBeenCalledTimes(admin ? 3 : 1)
  expect(api.post).toHaveBeenCalledTimes(admin ? 1 : 0)
  if (admin) {
    expect(api.get).toHaveBeenCalledWith('/admin/media-service/creative')
    expect(api.post).toHaveBeenCalledWith('/admin/media-service/creative/preview', expect.objectContaining({ kind: 'image', input: {} }))
    expect(wrapper.text()).toContain('备用 1Gemini 创意组alternate')
    expect(wrapper.text()).not.toContain('private')
  } else {
    expect(wrapper.text()).toContain('暂时无法读取平台默认设置')
    expect(wrapper.text()).not.toContain('gpt-image-2')
  }
  wrapper.unmount()
})

it.each([true, false])('keeps ordered backups on the individual alias (server support %s)', async supported => {
  const data = previewSettings()
  data.supports_group_backups = supported
  api.get.mockResolvedValueOnce({ data })
  if (supported) api.put.mockResolvedValueOnce({ data: data.preferences })
  const wrapper = render()
  await flushPromises()
  await wrapper.get('[data-testid="add-image"]').trigger('click')
  await wrapper.get('#personal-mcp input[maxlength="40"]').setValue('速写')
  const selector = '[data-testid="add-backup"] button'
  const first = await openOptions(wrapper, selector)
  expect(first.map(o => o.text().split(' · ')[0])).toEqual(['GPT Image 普惠组', 'GPT Image 官方组', 'Gemini 创意组'])
  await first[0].trigger('click')
  const models = await openOptions(wrapper, '#backup-model-1')
  await models.find(o => o.text() === 'gpt-image-2.5-flare')!.trigger('click')
  const next = await openOptions(wrapper, selector)
  expect(next.some(o => o.text().includes('普惠组'))).toBe(false)
  await next.find(o => o.text().includes('Gemini'))!.trigger('click')
  await wrapper.get('#personal-mcp button[aria-label="下移"]').trigger('click')
  expect(wrapper.get('#backup-model-1').text()).toBe('gpt-image-2.5-flare')
  expect(wrapper.get('#backup-model-3').text()).toContain('Nano Banana Pro')
  await wrapper.get('#personal-mcp').trigger('submit')
  expect(wrapper.text()).toContain('备用 1Gemini 创意组')
  await wrapper.get('[data-testid="save-preferences"]').trigger('click')
  await flushPromises()
  if (supported) {
    expect(api.put.mock.calls[0][1].entries.at(-1)).toMatchObject({ id: 4, backup_ids: [3, 1], backup_models: { 1: 'gpt-image-2.5-flare' } })
  } else {
    expect(api.put).not.toHaveBeenCalled()
    expect(wrapper.get('[role="alert"]').text()).toContain('还不支持保存备用分组')
  }
  wrapper.unmount()
})

it('shows video groups only and prevents losing the backup model on an older server', async () => {
  const data = previewSettings()
  data.supports_backup_models = false
  api.get.mockResolvedValueOnce({ data })
  const wrapper = render()
  await flushPromises()
  await wrapper.get('[data-testid="add-video"]').trigger('click')
  const choices = await openOptions(wrapper, '#personal-group')
  expect(wrapper.get('#personal-mcp').text()).not.toMatch(/480p|720p|1080p/)
  expect(choices).toHaveLength(3)
  expect(choices.every(o => o.text().includes('视频'))).toBe(true)
  await choices[0].trigger('click')
  await (await openOptions(wrapper, '#personal-model'))[1].trigger('click')
  expect(wrapper.get('#personal-mcp').text()).not.toMatch(/480p|720p|1080p/)
  const backups = await openOptions(wrapper, '[data-testid="add-backup"] button')
  expect(backups).toHaveLength(2)
  await backups.find(o => o.text().includes('官方组'))!.trigger('click')
  const models = await openOptions(wrapper, '#backup-model-6')
  await models.find(o => o.text() === 'grok-imagine-video-1.5')!.trigger('click')
  await wrapper.get('#personal-alias').setValue('视频预览')
  await wrapper.get('#personal-mcp').trigger('submit')
  await wrapper.get('[data-testid="save-preferences"]').trigger('click')
  expect(wrapper.get('[role="alert"]').text()).toContain('还不支持保存备用模型')
  expect(api.put).not.toHaveBeenCalled()
  wrapper.unmount()
})

it('uses authorized media bindings on the existing settings page when the legacy API returns only rule groups', async () => {
  const { preferences, defaults, options } = previewSettings()
  api.isAdmin = true
  const groups = [
    ['image', 'gpt-image-2', 'gpt-image-2.6'],
    ['image', 'muse-image-2.0'],
    ['image', 'gemini-nano-banana-3'],
    ['both', 'grok-imagine-image', 'grok-imagine-video-1.5'],
    ['video', 'h3-movie-fast-768p'],
    ['video', 'happywan-720p'],
    ['video', 'private-video'],
    ['image', 'disabled-image'],
    ['image', 'unbound-image']
  ].map(([kind, ...models], i) => ({
    id: i + 1, name: 'Group ' + (i + 1), kind, platform: i === 2 ? 'gemini' : 'openai',
    allow_image_generation: true, subscription_type: 'standard', rate_multiplier: 1,
    model_allowlist: { enabled: true, models }
  }))
  const bindings = groups.slice(0, -1).map(g => ({
    group_id: g.id, enabled: g.id !== 8, estimate_kind: g.kind === 'video' ? 'video' : 'image',
    schema_id: 'main', video_schema_id: g.kind === 'image' ? '' : 'movie'
  }))
  api.get.mockResolvedValueOnce({ data: { preferences: { ...preferences, entries: [] }, options: options.slice(0, 2), defaults } })
    .mockResolvedValueOnce({ data: { config: { defaults }, bindings } })
    .mockResolvedValueOnce({ data: groups.filter(g => g.id !== 7) })
    .mockResolvedValueOnce({ data: groups })
    .mockResolvedValueOnce({ data: { 3: 0.7 } })
  const wrapper = render()
  await vi.dynamicImportSettled()
  await flushPromises()
  const settings = wrapper.emitted('settings')![0][0] as import('@/api/mcp').CreativeSettings
  expect(settings.options.filter(o => o.type === 'video').map(o => o.id)).toEqual([4, 5, 6])
  expect(settings.options.find(o => o.id === 4 && o.type === 'video')?.capabilities.every(c => c.model === 'grok-imagine-video-1.5')).toBe(true)
  expect(settings.options.find(o => o.id === 1)?.capabilities.some(c => c.model === 'gpt-image-2.6')).toBe(true)
  await wrapper.get('[data-testid="add-image"]').trigger('click')
  const actual = await openOptions(wrapper, '#personal-group')
  expect(actual).toHaveLength(4)
  expect(actual[2].text()).toContain('Group 3 · ×0.7')
  await actual[2].trigger('click')
  const backup = await openOptions(wrapper, '[data-testid="add-backup"] button')
  expect(backup).toHaveLength(3)
  expect(backup[2].text()).toContain('Group 4')
  expect(api.put).not.toHaveBeenCalled()
  wrapper.unmount()
})
