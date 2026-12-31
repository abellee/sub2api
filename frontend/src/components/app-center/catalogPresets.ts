import type { CatalogApp } from '@/api/appCatalog'
import codex from '@/assets/app-center/codex.png'
import antigravity from '@/assets/app-center/antigravity.png'
import claude from '@/assets/auth-canvas/brands/claude.svg'

export const presets = [
  { source: 'codex', name: 'Codex', url: 'https://openai.com/codex/', download: 'https://chatgpt.com/codex', logo: codex },
  { source: 'antigravity', name: 'Antigravity', url: 'https://antigravity.google/', download: 'https://antigravity.google/download/', logo: antigravity },
  { source: 'claude', name: 'Claude Code Desktop', url: 'https://code.claude.com/docs/en/desktop', download: 'https://claude.com/download', logo: claude },
]

function normalizeUrl(url: string) {
  return url?.trim().replace(/\/+$/, '')
}

export function catalogPreset(app: CatalogApp) {
  // 用户侧列表没有更新源，已有的快捷应用可通过官网地址识别。
  return presets.find(preset => app.update_source === preset.source || normalizeUrl(app.official_url) === normalizeUrl(preset.url))
}

export function catalogLogo(app: CatalogApp) {
  return app.icon_url?.trim() || catalogPreset(app)?.logo
}
