import type { MonitorCandle, MonitorCoverage, MonitorMatrixBucket } from '@/api/channelMonitorV2'
import type { StudioGroupCard } from './useStudioGroupCards'
import { alignBuckets, coverageBucketStarts } from './studioBuckets'
import { studioBrandFill } from './studioBrand'

type Point = { x: number; y: number }
export type StudioProjectedRow = {
  key: string
  samples: { low: Point; high: Point; index: number; depth: number }[]
}

function segmentDistance(point: Point, a: Point, b: Point): number {
  const dx = b.x - a.x, dy = b.y - a.y
  const length = dx * dx + dy * dy
  const t = length ? Math.max(0, Math.min(1, ((point.x - a.x) * dx + (point.y - a.y) * dy) / length)) : 0
  return Math.hypot(point.x - a.x - t * dx, point.y - a.y - t * dy)
}

function insidePolygon(point: Point, polygon: Point[]): boolean {
  let inside = false
  for (let i = 0, j = polygon.length - 1; i < polygon.length; j = i++) {
    const a = polygon[i], b = polygon[j]
    if ((a.y > point.y) !== (b.y > point.y) && point.x < (b.x - a.x) * (point.y - a.y) / (b.y - a.y) + a.x) inside = !inside
  }
  return inside
}

/** Keep a whole projected row interactive, including the gaps between its candles. */
export function pickStudioCandleRow(point: Point, rows: StudioProjectedRow[], preferredKey = '', padding = 6): { key: string; index: number } | undefined {
  const hits: { key: string; index: number; distance: number; depth: number }[] = []
  for (const row of rows) {
    let distance = Infinity, index = 0, depth = Infinity
    row.samples.forEach((sample, i) => {
      const next = row.samples[i + 1] || sample
      const polygon = [sample.low, sample.high, next.high, next.low]
      const d = insidePolygon(point, polygon) ? 0 : Math.min(...polygon.map((a, j) => segmentDistance(point, a, polygon[(j + 1) % polygon.length])))
      if (d < distance) {
        distance = d
        const near = segmentDistance(point, sample.low, sample.high) <= segmentDistance(point, next.low, next.high) ? sample : next
        index = near.index; depth = near.depth
      }
    })
    if (distance <= padding) hits.push({ key: row.key, index, distance, depth })
  }
  // Overlapping row envelopes keep the current hover until the pointer leaves it.
  const preferred = hits.find(hit => hit.key === preferredKey)
  const hit = preferred || hits.sort((a, b) => a.distance - b.distance || a.depth - b.depth)[0]
  return hit ? { key: hit.key, index: hit.index } : undefined
}

export function validStudioCandle(candle?: MonitorCandle): candle is MonitorCandle {
  if (!candle) return false
  return [candle.open, candle.high, candle.low, candle.close].every(value => Number.isFinite(value) && value >= 0 && value <= 100)
    && candle.low <= Math.min(candle.open, candle.close) && candle.high >= Math.max(candle.open, candle.close)
    && candle.high >= candle.low
}

/** Stable group order keeps identical brand colors on separate numbered depth tracks. */
export function studioCandleTracks(cards: StudioGroupCard[], coverage: MonitorCoverage | null) {
  const starts = coverage ? coverageBucketStarts(coverage) : []
  return [...cards].sort((a, b) => (a.sourcePlatform || a.platform || '').localeCompare(b.sourcePlatform || b.platform || '') || (a.groupId || 0) - (b.groupId || 0) || a.key.localeCompare(b.key))
    .map((card, index) => ({
      card, number: index + 1, z: -index * 1.1,
      color: studioBrandFill(card.platform),
      slots: alignBuckets(starts, card.buckets).map(slot => ({
        start: slot.start,
        bucket: slot.bucket as MonitorMatrixBucket | undefined,
        candle: validStudioCandle(slot.bucket?.candle) ? slot.bucket.candle : null,
        summaryScore: slot.bucket?.health?.score != null && Number.isFinite(slot.bucket.health.score) && slot.bucket.health.score >= 0 && slot.bucket.health.score <= 100 ? slot.bucket.health.score : null,
      })),
    }))
}
