import { apiClient } from './client'

export interface CreativeOption { id: number; type: 'image'|'video'; name: string; rate: number; capabilities: { kind: string; model: string; spec: string; base_price?: number }[] }
export interface CreativeFavorite { type: 'image'|'video'; id: number; alias: string; description: string; default: boolean; models: string[] }
export interface CreativePreferences { version: number; custom: boolean; fallback: boolean; entries: CreativeFavorite[] }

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
  async getCreativePreferences(): Promise<{preferences: CreativePreferences; options: CreativeOption[]}> {
    const { data } = await apiClient.get<{ preferences: CreativePreferences; options: CreativeOption[] }>('/user/mcp/preferences')
    return data
  },
  async saveCreativePreferences(preferences: CreativePreferences): Promise<CreativePreferences> {
    const { data } = await apiClient.put<CreativePreferences>('/user/mcp/preferences', preferences)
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
  async authorize(input: MCPAuthorizationDecision): Promise<{ redirect_url: string }> {
    const { data } = await apiClient.post<{ redirect_url: string }>('/user/mcp/authorize', input)
    return data
  }
}
