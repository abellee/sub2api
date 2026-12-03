import { describe, expect, it } from 'vitest'
import { studioCandleTracks, validStudioCandle } from '../studioCandles'
import type { MonitorCandle, MonitorCoverage } from '@/api/channelMonitorV2'
import type { StudioGroupCard } from '../useStudioGroupCards'
const candle: MonitorCandle = { open: 50, high: 90, low: 10, close: 70, sample_seconds: 60, low_sample: false }
const coverage = { requested_start: '2026-12-04T00:00:00Z', requested_end: '2026-12-04T00:10:00Z', bucket_seconds: 300 } as MonitorCoverage
describe('3D candle tracks', () => {
  it('keeps brand colors identical while ordering same-brand groups on distinct tracks', () => {
    const card = (id: number) => ({ key: `openai:${id}`, platform: 'openai', sourcePlatform: 'openai', groupId: id, buckets: [{ bucket_start: coverage.requested_start, metrics: {}, health: {}, candle }] }) as unknown as StudioGroupCard
    const tracks = studioCandleTracks([card(9), card(2)], coverage)
    expect(tracks.map(track => track.card.groupId)).toEqual([2, 9])
    expect(tracks[0].color).toBe(tracks[1].color)
    expect(tracks[0].number).not.toBe(tracks[1].number)
    expect(tracks[0].z).not.toBe(tracks[1].z)
    expect(tracks[0].slots[0].candle).toEqual(candle)
    expect(tracks[0].slots[1].candle).toBeNull()
  })
  it('rejects fake bounds, invalid scores, and absent OHLC instead of synthesizing candles', () => {
    expect(validStudioCandle(candle)).toBe(true)
    expect(validStudioCandle({ ...candle, high: 20 })).toBe(false)
    expect(validStudioCandle({ ...candle, low: 60 })).toBe(false)
    expect(validStudioCandle({ ...candle, close: NaN })).toBe(false)
    expect(validStudioCandle(undefined)).toBe(false)
  })
})
