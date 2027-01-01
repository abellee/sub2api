import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import AppCenterView from '../AppCenterView.vue'

const { listCatalogApps } = vi.hoisted(() => ({
  listCatalogApps: vi.fn(),
}))

vi.mock('@/api/appCatalog', () => ({
  listCatalogApps,
}))

vi.mock('vue-i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({
    t: (key: string) => key,
  }),
}))

const dialogStub = {
  props: ['show', 'title'],
  inheritAttrs: false,
  template: '<div v-if="show" v-bind="$attrs"><h3>{{ title }}</h3><slot /><slot name="footer" /></div>',
}

function mountView() {
  return mount(AppCenterView, {
    global: {
      stubs: {
        StudioLayout: { template: '<div><slot /></div>' },
        Icon: true,
        Teleport: { template: '<div><slot /></div>' },
        BaseDialog: dialogStub,
      },
    },
  })
}

describe('用户侧应用中心', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    listCatalogApps.mockResolvedValue({ items: [], total: 0 })
  })

  it('按分类切换应用并使用对应平台的最新下载入口', async () => {
    listCatalogApps.mockResolvedValue({ items: [
      { id: 1, name: 'Editor', category: '编程', download_count: 37, download_page_url: 'https://example.com', downloads: [
        { slot: 'mac', label: 'macOS', version: '1.2.3', size: 3000 },
        { slot: 'win', label: 'Windows', version: '1.2.4', size: 2097152 },
      ] },
      { id: 2, name: 'Other' },
    ] })
    const wrapper = mountView()
    await flushPromises()
    const tabs = wrapper.findAll('[data-testid="category-tab"]')
    expect(tabs).toHaveLength(3)
    await tabs[1].trigger('click')
    expect(wrapper.findAll('[data-testid="app-card"]')).toHaveLength(1)
    expect(wrapper.find('[data-testid="app-download-count"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="download-page-button"]').exists()).toBe(false)
    expect(wrapper.find('select').exists()).toBe(false)
    const trigger = wrapper.get('.select-trigger')
    expect(trigger.attributes('aria-label')).toBe('admin.appCatalog.platform')
    await trigger.trigger('click')
    const options = wrapper.findAll('[role="option"]')
    expect(options).toHaveLength(2)
    expect(options[1].text()).toContain('1.2.4')
    await options[1].trigger('click')
    expect(trigger.text()).toContain('Windows')
    expect(wrapper.get('[data-testid="installer-download"]').text()).toContain('2.0 MiB')
    expect(wrapper.get('[data-testid="installer-download"]').attributes('href')).toMatch(/\/app-catalog\/1\/download\/win$/)
    await tabs[2].trigger('click')
    expect(wrapper.text()).toContain('Other')
    expect(wrapper.text()).not.toContain('Editor')
    await tabs[0].trigger('click')
    expect(wrapper.findAll('[data-testid="app-card"]')).toHaveLength(2)
  })

  it('已添加的三个桌面应用不用重新保存即可显示内置图标，详情沿用同一张图', async () => {
    listCatalogApps.mockResolvedValue({ items: [
      { id: 1, official_url: 'https://openai.com/codex', name: 'Codex', icon_url: '' },
      { id: 2, official_url: 'https://antigravity.google/', name: 'Antigravity' },
      { id: 3, official_url: 'https://code.claude.com/docs/en/desktop', name: 'Claude Code Desktop' },
    ] })
    const wrapper = mountView()
    await flushPromises()
    const logos = wrapper.findAll('[data-testid="app-card"] img').map(img => img.attributes('src'))
    expect(new Set(logos).size).toBe(3)
    for (const logo of logos) expect(logo).toMatch(/^(\/|data:image)/)
    await wrapper.get('[data-testid="view-app-button"]').trigger('click')
    expect(wrapper.get('[data-testid="detail-logo"] img').attributes('src')).toBe(logos[0])
  })

  it('自定义图标优先，单个安装包在卡片和详情里直接下载', async () => {
    listCatalogApps.mockResolvedValue({ items: [{
      id: 4, name: 'Codex', official_url: 'https://openai.com/codex/', icon_url: 'https://cdn.example/custom.png',
      downloads: [{ slot: 'mac', label: 'macOS', version: '1.2.3', size: 1048576 }],
    }] })
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.get('[data-testid="app-card"] img').attributes('src')).toBe('https://cdn.example/custom.png')
    await wrapper.get('[data-testid="view-app-button"]').trigger('click')
    expect(wrapper.find('.select-trigger').exists()).toBe(false)
    const links = wrapper.findAll('[data-testid="installer-download"]')
    expect(links).toHaveLength(2)
    for (const link of links) expect(link.attributes('href')).toMatch(/\/app-catalog\/4\/download\/mac$/)
  })

  it('无应用时显示空状态', async () => {
    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.get('[data-testid="app-center-page"]').text()).toContain('appCenter.description')
    expect(wrapper.get('[data-testid="app-center-empty"]').text()).toContain('appCenter.empty')
    expect(wrapper.find('[data-testid="app-card"]').exists()).toBe(false)
  })

  it('展示已添加的应用，点击详情弹出 Logo 和截图', async () => {
    listCatalogApps.mockResolvedValue({
      items: [{
        id: 4,
        official_url: '',
        github_url: 'https://github.com/acme/demo',
        name: 'Grok App',
        icon_url: 'https://cdn.example/logo.png',
        description: '开源 **Grok App**\n\n- 核心亮点 A\n- 核心亮点 B',
        download_page_url: 'https://github.com/acme/demo/releases',
        screenshots: ['https://cdn.example/a.png', 'https://cdn.example/b.png'],
        changelog: '## 0.2.35\n\n- **修复** 崩溃',
        version: '0.2.35',
        created_at: '',
        updated_at: '2026-09-13T08:00:00Z',
      }],
      total: 1,
    })
    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.find('[data-testid="app-center-empty"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="app-updated-at"]').text()).toContain('admin.appCatalog.lastUpdated')
    const intro = wrapper.get('[data-testid="app-intro-preview"]')
    expect(intro.classes()).toContain('line-clamp-4')
    expect(intro.find('strong').text()).toBe('Grok App')
    expect(wrapper.find('[data-testid="edit-app-button"]').exists()).toBe(false)
    const card = wrapper.get('[data-testid="app-card"]')
    expect(card.text()).not.toContain('admin.appCatalog.download')
    const cardDownload = card.get('[data-testid="download-page-button"]')
    expect(cardDownload.text()).toBe('appCenter.openDownloadPage')
    expect(cardDownload.attributes('href')).toBe('https://github.com/acme/demo/releases')
    expect(cardDownload.classes()).toContain('btn-sm')
    expect(cardDownload.classes()).not.toContain('w-full')
    const footer = card.get('[data-testid="app-updated-at"]').element.parentElement
    expect(footer?.contains(cardDownload.element)).toBe(true)

    await wrapper.get('[data-testid="view-app-button"]').trigger('click')
    await flushPromises()

    const dialog = wrapper.get('[data-testid="app-detail-dialog"]')
    expect(dialog.text()).not.toContain('admin.appCatalog.download')
    const detailDownload = dialog.get('[data-testid="download-page-button"]')
    expect(detailDownload.text()).toBe('appCenter.openDownloadPage')
    expect(detailDownload.attributes('href')).toBe('https://github.com/acme/demo/releases')
    expect(detailDownload.classes()).not.toContain('w-full')
    const closeButton = dialog.findAll('button').find((button) => button.text() === 'common.close')
    expect(closeButton).toBeTruthy()
    expect(dialog.html().indexOf('common.close')).toBeLessThan(dialog.html().indexOf('data-testid="download-page-button"'))
    expect(wrapper.get('[data-testid="detail-logo"] img').attributes('src')).toBe('https://cdn.example/logo.png')
    const thumbs = wrapper.findAll('[data-testid="app-screenshot-thumb"]')
    expect(thumbs).toHaveLength(2)

    await thumbs[0].trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="lightbox-image"]').attributes('src')).toBe('https://cdn.example/a.png')
  })

  it('服务不可用时显示空状态而不是报错页', async () => {
    listCatalogApps.mockRejectedValue(new Error('down'))
    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.get('[data-testid="app-center-empty"]').exists()).toBe(true)
  })
})
