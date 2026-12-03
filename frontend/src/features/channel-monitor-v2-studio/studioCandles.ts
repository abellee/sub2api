import type { MonitorCandle, MonitorCoverage, MonitorMatrixBucket } from '@/api/channelMonitorV2'
import type { StudioGroupCard } from './useStudioGroupCards'
import { alignBuckets, coverageBucketStarts } from './studioBuckets'
import { studioBrandFill } from './studioBrand'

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
      })),
    }))
}
