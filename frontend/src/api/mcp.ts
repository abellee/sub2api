import { apiClient } from './client'

export const creativeKinds = ['image', 'edit', 'video', 'animate'] as const
export type CreativeKind = typeof creativeKinds[number]
export interface CreativeDefault {
  enabled: boolean
  model: string
  spec: string
  ratio: string
  count: number
  duration: number
}
export interface CreativePlatformDefault extends CreativeDefault {
  failover?: boolean
  candidates: { name: string; model: string }[]
}
export type CreativeDefaults = Partial<Record<CreativeKind, CreativePlatformDefault>>
export interface CreativeSettings {
  platform_models?: Partial<Record<'image' | 'video', string[]>>
  supports_preferred_model?: boolean
  preferences: CreativePreferences
  options: CreativeOption[]
  defaults?: CreativeDefaults
  supports_group_backups?: boolean
  supports_backup_models?: boolean
}

export interface CreativeOption { id: number; type: 'image'|'video'; name: string; rate: number; capabilities: { kind: string; model: string; spec: string; base_price?: number }[] }
export interface CreativeFavorite { type: 'image'|'video'; id: number; alias: string; description: string; default: boolean; preferred_model?: string; backup_ids?: number[]; backup_models?: Record<number, string> }
export interface CreativePreferences { version: number; custom: boolean; entries: CreativeFavorite[] }

export type MCPAccessScope = 'user' | 'admin'

export interface MCPGrant {
  creative?: boolean
  id: string
  client_id: string
  client_name: string
  scope: MCPAccessScope
  read_only: boolean
  created_at: string
  expires_at: string
  last_used_at: string | null
  revoked_at: string | null
  invalidated: boolean
}

export interface MCPAuthorization {
  response_type: string
  client_id: string
  redirect_uri: string
  scope?: string
  state?: string
  code_challenge: string
  code_challenge_method: string
  resource: string
}

export interface MCPConsent {
  client_id: string
  client_name: string
  redirect_uri: string
  resource: string
  scope: 'mcp'
}

export interface MCPAuthorizationDecision {
  authorization: MCPAuthorization
  approved: boolean
  scope: MCPAccessScope
  read_only: boolean
}

export const mcpAPI = {
  async getConnectionConfig(): Promise<{ resource: string; media_resource?: string }> {
    const { data } = await apiClient.get<{ resource: string; media_resource?: string }>('/user/mcp/config')
    return data
  },
  async listGrants(): Promise<MCPGrant[]> {
    const { data } = await apiClient.get<MCPGrant[]>('/user/mcp/grants')
    return data
  },
  async getCreativePreferences(): Promise<CreativeSettings> {
    const { data } = await apiClient.get<CreativeSettings>('/user/mcp/preferences')
    // Local Vite can point at a server that predates the defaults field.
    if (import.meta.env.DEV && !data.defaults && (await import('@/stores/auth')).useAuthStore().isAdmin) {
      const { previewPlatformDefaults } = await import('@/views/user/mcpPreview')
      data.defaults = await previewPlatformDefaults().catch(() => undefined)
    }
    return data
  },
  async saveCreativePreferences(preferences: CreativePreferences): Promise<CreativePreferences> {
    // Older servers may still return retired personal routing settings.
    const { version, custom, entries } = preferences
    const { data } = await apiClient.put<CreativePreferences>('/user/mcp/preferences', {
      version, custom,
      entries: entries.map(({ type, id, alias, description, default: isDefault, preferred_model, backup_ids, backup_models }) =>
        ({ type, id, alias, description, default: isDefault, preferred_model, backup_ids: backup_ids?.slice(),
          backup_models: backup_models && { ...backup_models } }))
    })
    return data
  },
  async getCreativeHistory(): Promise<{app: string; created_at: string; model: string; kind: string; spec: string; alias: string; group: string; status: string; cost: number | null; url: string | null}[]> {
    const { data } = await apiClient.get('/user/mcp/history')
    return data
  },
  async revokeGrant(id: string): Promise<void> {
    await apiClient.delete(`/user/mcp/grants/${encodeURIComponent(id)}`)
  },
  async previewAuthorization(authorization: MCPAuthorization): Promise<MCPConsent> {
    const { data } = await apiClient.get<MCPConsent>('/user/mcp/authorize', { params: authorization })
    return data
  },
  async exchangeComplete(receipt: string): Promise<boolean> {
    const { data } = await apiClient.post<{ complete: boolean }>('/user/mcp/authorize/status', { receipt })
    return data.complete
  },
  async authorize(input: MCPAuthorizationDecision): Promise<{ redirect_url: string; receipt?: string }> {
    const { data } = await apiClient.post<{ redirect_url: string; receipt?: string }>('/user/mcp/authorize', input)
    return data
  }
}
