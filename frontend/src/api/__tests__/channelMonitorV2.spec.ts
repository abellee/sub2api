import { afterEach, describe, expect, it, vi } from 'vitest'
import { apiClient } from '../client'
import { getCacheClients, getMatrix, repeatedArrayParamsSerializer } from '../channelMonitorV2'

afterEach(() => vi.restoreAllMocks())

describe('channel monitor V2 query serialization', () => {
  it('scopes client distributions to the group and selects the correct authorization route', async () => {
    const get = vi.spyOn(apiClient, 'get').mockResolvedValue({ data: { coverage: {}, items: [] } })
    const filter = { range: '90m' as const, platforms: ['openai'], groupIds: [2], models: [] }
    await getCacheClients(filter)
    expect(get).toHaveBeenLastCalledWith('/channel-monitor-v2/cache-clients', expect.objectContaining({ params: { range: '90m', platform: ['openai'], group_id: [2], model: undefined } }))
    await getCacheClients(filter, true)
    expect(get).toHaveBeenLastCalledWith('/admin/channel-monitor-v2/cache-clients', expect.any(Object))
  })
  it('uses repeated keys without bracket suffixes for array filters', () => {
    const query = repeatedArrayParamsSerializer({
      range: '90m',
      platform: ['openai', 'grok'],
      group_id: [1, 2],
      model: undefined,
      group_by: 'platform_group_model',
    })

    expect(query).toBe('range=90m&platform=openai&platform=grok&group_id=1&group_id=2&group_by=platform_group_model')
    expect(query).not.toContain('%5B%5D')
  })

  it('sends the matrix grouping with the shared filters', async () => {
    const get = vi.spyOn(apiClient, 'get').mockResolvedValue({
      data: { coverage: {}, group_by: 'platform_group', items: [] },
    })

    await getMatrix({ range: '24h', platforms: ['openai'], groupIds: [7], models: [] }, 'platform_group', true)

    expect(get).toHaveBeenCalledWith('/admin/channel-monitor-v2/matrix', expect.objectContaining({
      params: {
        range: '24h',
        platform: ['openai'],
        group_id: [7],
        model: undefined,
        group_by: 'platform_group',
      },
    }))
  })
})
