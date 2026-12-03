import type { MonitorCandle, MonitorCoverage, MonitorMatrixBucket } from '@/api/channelMonitorV2'
import type { StudioGroupCard } from './useStudioGroupCards'
import { alignBuckets, coverageBucketStarts } from './studioBuckets'
import { studioBrandFill } from './studioBrand'
import { healthScoreClass } from '@/features/channel-monitor-v2/monitorFormat'
import { isStudioBucketEmpty } from './studioBuckets'

export const STUDIO_CANDLE_TRACK_GAP = 1.35
export const STUDIO_CANDLE_SERIES = [
  { candle: 'candle', score: 'summaryScore', offset: .24, hollow: false },
  { candle: 'syncCacheCandle', score: 'syncCacheScore', offset: -.24, hollow: true },
] as const

/** Use the same eleven score bands as the original monitor interval grid. */
export function studioCandleCellColor(bucket?: MonitorMatrixBucket, candle?: MonitorCandle | null): string | null {
  if (!bucket || (isStudioBucketEmpty(bucket) && !candle && bucket.metrics?.sync_cache_rate == null)) return null
  const health = { ...bucket.health, score: bucket.health?.score ?? candle?.close ?? null }
  const band = healthScoreClass(health, 'overall', 1)
  const colors: Record<string, string> = {
    'health-score10': '#14b8a6', 'health-score9': '#2dd4bf', 'health-score8': '#5eead4',
    'health-score7': '#a3e635', 'health-score6': '#facc15', 'health-score5': '#fbbf24',
    'health-score4': '#f59e0b', 'health-score3': '#fb923c', 'health-score2': '#fb7185',
    'health-score1': '#f87171', 'health-score0': '#f43f5e',
    'health-healthy': '#14b8a6', 'health-warning': '#f59e0b', 'health-critical': '#f43f5e',
  }
  return colors[band] || '#94a3b8'
}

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
      card, number: index + 1, z: -index * STUDIO_CANDLE_TRACK_GAP,
      color: studioBrandFill(card.platform),
      slots: alignBuckets(starts, card.buckets).map(slot => ({
        start: slot.start,
        bucket: slot.bucket as MonitorMatrixBucket | undefined,
        candle: validStudioCandle(slot.bucket?.candle) ? slot.bucket.candle : null,
        syncCacheCandle: validStudioCandle(slot.bucket?.sync_cache_candle) ? slot.bucket.sync_cache_candle : null,
        syncCacheScore: slot.bucket?.metrics?.sync_cache_rate != null && Number.isFinite(slot.bucket.metrics.sync_cache_rate) && slot.bucket.metrics.sync_cache_rate >= 0 && slot.bucket.metrics.sync_cache_rate <= 1 ? slot.bucket.metrics.sync_cache_rate * 100 : null,
        summaryScore: slot.bucket?.health?.score != null && Number.isFinite(slot.bucket.health.score) && slot.bucket.health.score >= 0 && slot.bucket.health.score <= 100 ? slot.bucket.health.score : null,
      })),
    }))
}
