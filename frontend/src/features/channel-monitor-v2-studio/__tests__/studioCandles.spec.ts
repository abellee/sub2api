import { describe, expect, it } from 'vitest'
import { pickStudioCandleRow, studioCandleTracks, validStudioCandle, type StudioProjectedRow } from '../studioCandles'
import type { MonitorCandle, MonitorCoverage } from '@/api/channelMonitorV2'
import type { StudioGroupCard } from '../useStudioGroupCards'
const candle: MonitorCandle = { open: 50, high: 90, low: 10, close: 70, sample_seconds: 60, low_sample: false }
const coverage = { requested_start: '2026-12-04T00:00:00Z', requested_end: '2026-12-04T00:10:00Z', bucket_seconds: 300 } as MonitorCoverage
describe('3D candle tracks', () => {
  const row = (key: string, y: number, depth = .5): StudioProjectedRow => ({ key, samples: [
    { low: { x: 20, y: y + 20 }, high: { x: 20, y }, index: 0, depth },
    { low: { x: 100, y: y + 20 }, high: { x: 100, y }, index: 1, depth },
    { low: { x: 180, y: y + 20 }, high: { x: 180, y }, index: 2, depth },
  ] })
  it('keeps the row highlighted across the full spaces between candles', () => {
    const rows = [row('first', 10), row('second', 70)]
    for (const x of [20, 40, 60, 80, 100, 120, 160, 180]) {
      expect(pickStudioCandleRow({ x, y: 20 }, rows, 'first')?.key).toBe('first')
    }
    expect(pickStudioCandleRow({ x: 60, y: 80 }, rows)?.key).toBe('second')
    expect(pickStudioCandleRow({ x: 60, y: 50 }, rows)).toBeUndefined()
    expect(pickStudioCandleRow({ x: 500, y: 20 }, rows)).toBeUndefined()
  })
  it('keeps the current row through overlap, then switches when the pointer leaves it', () => {
    const rows = [row('front', 10, .1), row('back', 25, .6)]
    expect(pickStudioCandleRow({ x: 60, y: 27 }, rows, 'back')?.key).toBe('back')
    expect(pickStudioCandleRow({ x: 60, y: 27 }, rows)?.key).toBe('front')
    expect(pickStudioCandleRow({ x: 60, y: 10 }, rows, 'back')?.key).toBe('front')
  })
  it('handles flat or empty rows without capturing the whole screen', () => {
    const flat = row('flat', 10)
    flat.samples.forEach(sample => { sample.low = { ...sample.high } })
    expect(pickStudioCandleRow({ x: 60, y: 12 }, [flat])?.key).toBe('flat')
    expect(pickStudioCandleRow({ x: 60, y: 50 }, [flat])).toBeUndefined()
    expect(pickStudioCandleRow({ x: 0, y: 0 }, [{ key: 'empty', samples: [] }])).toBeUndefined()
  })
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
  it('displays real legacy summary scores without fabricating OHLC or turning no data into zero', () => {
    const card = { key: 'group2', groupId: 2, platform: 'openai', buckets: [
      { bucket_start: coverage.requested_start, metrics: {}, health: { score: 88 } },
      { bucket_start: '2026-12-04T00:05:00Z', metrics: {}, health: { score: 0 } },
    ] } as unknown as StudioGroupCard
    const [track] = studioCandleTracks([card], coverage)
    expect(track.slots.map(slot => slot.summaryScore)).toEqual([88, 0])
    expect(track.slots.every(slot => slot.candle === null)).toBe(true)
    const [missing] = studioCandleTracks([{ ...card, buckets: [] }], coverage)
    expect(missing.slots.every(slot => slot.summaryScore === null)).toBe(true)
  })
})
