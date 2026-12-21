import { describe, expect, it } from 'vitest'
import {
  cacheTone,
  splitCacheTone,
  errorRateTone,
  metricRingProgress,
  overallToneFromRow,
  sparklinePoints,
  sparklineValues,
  statusFace,
  hexLuminance,
  collectStudioGroupRates,
  formatStudioCacheRate,
  formatStudioErrorRate,
  formatStudioMultiplier,
  formatStudioSuccessRate,
  formatStudioTtft,
  studioSampleInsufficient,
  groupStudioCardsByBrand,
  sortStudioCardsByStatus,
  studioAccentFromState,
  studioSparkPaint,
  allocStudioSparkIds,
  lookupStudioGroupRate,
  mergeSelectedStudioGroups,
  pickStudioActiveGroups,
  studioGroupActivityScore,
  studioChartGap,
  studioChartDots,
  studioChartArea,
  studioChartTrackWidth,
  studioFaceDepth,
  studioFacePalette,
  studioCacheTone,
  studioSuccessTone,
  studioTtftTone,
  studioValueShade,
  ttftTone,
} from '../studioFormat'
import type { MonitorHealth, MonitorMetric } from '@/api/channelMonitorV2'

function metric(partial: Partial<MonitorMetric> = {}): MonitorMetric {
  return {
    success_requests: 0,
    error_requests: 0,
    request_count: 0,
    token_count: 0,
    rpm: 0,
    tpm: 0,
    error_rate: 0,
    cache_rate: 0,
    cache_rate_numerator: 0,
    cache_rate_denominator: 0,
    ttft: { sample_count: 0, p50_ms: null, p95_ms: null, avg_ms: null },
    duration: { sample_count: 0, p50_ms: null, p95_ms: null, avg_ms: null },
    ...partial,
  }
}

function health(partial: Partial<MonitorHealth> = {}): MonitorHealth {
  return {
    overall: 'unknown',
    error_rate: 'unknown',
    ttft: 'unknown',
    minimum_sample: 1,
    ...partial,
  }
}

describe('studioFormat', () => {
  it('maps success and cache rates onto 0–100 rings', () => {
    expect(metricRingProgress('success', metric({ error_rate: 0.02 }))).toBeCloseTo(98)
    expect(metricRingProgress('cache', metric({ cache_rate: 0.4 }))).toBeCloseTo(40)
    expect(metricRingProgress('tps', metric({ tpm: 1200 }))).toBeNull()
  })

  it('uses ttft score for the latency ring and skips missing scores', () => {
    expect(metricRingProgress('ttft', metric(), health({ ttft_score: 72 }))).toBeCloseTo(72)
    expect(metricRingProgress('ttft', metric(), health())).toBeNull()
  })

  it('builds a sparkline polyline from trend points', () => {
    const values = sparklineValues(
      [{ metrics: metric({ error_rate: 0.2 }) }, { metrics: metric({ error_rate: 0.1 }) }, { metrics: metric({ error_rate: 0 }) }],
      (item) => 1 - item.error_rate,
    )
    const points = sparklinePoints(values)
    expect(values).toEqual([0.8, 0.9, 1])
    expect(points.split(' ')).toHaveLength(3)
  })

  it('places a chart dot on every time slot including empty ones', () => {
    const dots = studioChartDots([0.8, null, 1])
    expect(dots).toHaveLength(3)
    expect(dots[0].value).toBe(0.8)
    expect(dots[1].value).toBeNull()
    expect(dots[2].value).toBe(1)
    expect(dots[0].x).toBeLessThan(dots[1].x)
    expect(dots[1].x).toBeLessThan(dots[2].x)
  })

  it('maps health scores onto status faces without treating missing samples as critical', () => {
    expect(statusFace(95)).toEqual({ mood: 'joy', tone: 'healthy' })
    expect(statusFace(82)).toEqual({ mood: 'happy', tone: 'healthy' })
    expect(statusFace(66)).toEqual({ mood: 'neutral', tone: 'warning' })
    expect(statusFace(66, 'healthy')).toEqual({ mood: 'smile', tone: 'healthy' })
    expect(statusFace(50)).toEqual({ mood: 'neutral', tone: 'warning' })
    expect(statusFace(40)).toEqual({ mood: 'sad', tone: 'critical' })
    expect(statusFace(40, 'warning')).toEqual({ mood: 'worried', tone: 'warning' })
    expect(statusFace(10)).toEqual({ mood: 'sad', tone: 'critical' })
    expect(statusFace(null)).toEqual({ mood: 'blank', tone: 'unknown' })
    expect(statusFace(Number.NaN)).toEqual({ mood: 'blank', tone: 'unknown' })
    expect(statusFace(96, 'critical')).toEqual({ mood: 'sad', tone: 'critical' })
    expect(statusFace(10, 'healthy')).toEqual({ mood: 'smile', tone: 'healthy' })
  })

  it('colors success / TTFT / cache from V2 health thresholds', () => {
    expect(errorRateTone(0)).toBe('healthy')
    expect(errorRateTone(0.05)).toBe('warning')
    expect(errorRateTone(0.2)).toBe('critical')
    expect(cacheTone(0.9)).toBe('healthy')
    expect(cacheTone(0.7)).toBe('warning')
    expect(cacheTone(0)).toBe('critical')
    expect(ttftTone(400)).toBe('healthy')
    expect(ttftTone(4500)).toBe('warning')
    expect(ttftTone(12000)).toBe('critical')
    expect(ttftTone(null, null, { p50_ms: null, sample_count: 0 })).toBe('unknown')
  })

  it('dashes success, TTFT, and cache when overall is 样本不足', () => {
    const unknown = health({ overall: 'unknown', error_rate: 'unknown', ttft: 'unknown', cache: 'unknown' })
    const live = metric({
      rpm: 4,
      success_rate: 0.667,
      error_rate: 0.333,
      cache_rate: 0.9,
      cache_rate_denominator: 10,
      ttft: { sample_count: 8, p50_ms: 400, p95_ms: 800, avg_ms: 500 },
    })
    expect(studioSampleInsufficient(unknown)).toBe(true)
    expect(formatStudioSuccessRate(live, unknown)).toBe('-')
    expect(formatStudioTtft(live, unknown)).toBe('-')
    expect(formatStudioCacheRate(live, unknown)).toBe('-')
    expect(studioSuccessTone(live, unknown)).toBe('unknown')
    expect(studioTtftTone(live, null, unknown)).toBe('unknown')
    expect(studioCacheTone(live, unknown)).toBe('unknown')
  })

  it('colors printed success and TTFT from metrics even when API sub-health is unknown', () => {
    const scored = health({ overall: 'healthy', error_rate: 'unknown', ttft: 'unknown', cache: 'unknown' })
    const live = metric({
      rpm: 4,
      success_rate: 0.98,
      error_rate: 0,
      cache_rate: 0.9,
      cache_rate_denominator: 10,
      ttft: { sample_count: 8, p50_ms: 400, p95_ms: 800, avg_ms: 500 },
    })
    expect(formatStudioSuccessRate(live, scored)).toBe('98.0%')
    expect(formatStudioTtft(live, scored)).toBe('400ms')
    expect(formatStudioCacheRate(live, scored)).toBe('90.0%')
    expect(studioSuccessTone(live, scored)).toBe('healthy')
    expect(studioTtftTone(live, null, scored)).toBe('healthy')
    expect(studioCacheTone(live, scored)).toBe('healthy')
    expect(studioSuccessTone(metric({ rpm: 2, success_rate: 0.5 }), scored)).toBe('critical')
    expect(studioTtftTone(metric({ ttft: { sample_count: 4, p50_ms: 4500, p95_ms: 8000, avg_ms: 5000 } }))).toBe('warning')
    expect(studioTtftTone(metric())).toBe('unknown')
  })

  it('darkens healthy skin as the score rises and warning or critical skin as it falls', () => {
    const low = studioFacePalette('healthy', 20)
    const high = studioFacePalette('healthy', 96)
    const warnLow = studioFacePalette('warning', 50)
    const warnHigh = studioFacePalette('warning', 69)
    const critLow = studioFacePalette('critical', 8)
    const critHigh = studioFacePalette('critical', 40)
    expect(hexLuminance(high.skin)).toBeLessThan(hexLuminance(low.skin))
    expect(hexLuminance(warnLow.skin)).toBeLessThan(hexLuminance(warnHigh.skin))
    expect(hexLuminance(critLow.skin)).toBeLessThan(hexLuminance(critHigh.skin))
    expect(studioFacePalette('healthy').skin).toBe('#67E8F9')
    expect(studioFaceDepth('healthy', 70)).toBeLessThan(studioFaceDepth('healthy', 100))
    expect(studioFaceDepth('warning', 50)).toBeGreaterThan(studioFaceDepth('warning', 69))
    expect(studioFaceDepth('critical', 0)).toBeGreaterThan(studioFaceDepth('critical', 49))
    expect(studioValueShade(1, 0, 1)).toBeGreaterThan(studioValueShade(0, 0, 1))
    expect(hexLuminance(studioFacePalette('healthy', 100).skin)).toBeGreaterThan(0.5)
    expect(hexLuminance(studioFacePalette('healthy', 100).skin)).toBeLessThan(0.7)
    expect(
      hexLuminance(studioFacePalette('healthy', 70).skin) - hexLuminance(studioFacePalette('healthy', 100).skin),
    ).toBeGreaterThan(0.18)
    expect(
      hexLuminance(studioFacePalette('critical', 49).skin) - hexLuminance(studioFacePalette('critical', 0).skin),
    ).toBeGreaterThan(0.18)
  })

  it('widens the K-line track so dots keep a minimum gap', () => {
    expect(studioChartTrackWidth(2, 240, 40, 14)).toBe(240)
    expect(studioChartTrackWidth(12, 240, 40, 14)).toBe(14 * 2 + 11 * 40)
  })

  it('extends the K-line fill to both track edges so side fades have color to blend', () => {
    const dots = studioChartDots([0.4, 0.9], 200, 44, 14, 8)
    const area = studioChartArea(dots, 44, 200)
    expect(area.startsWith('0,44 0,')).toBe(true)
    expect(area.endsWith(',200.00,44') || area.endsWith(' 200.00,44')).toBe(true)
    expect(area).toContain('200.00,')
  })

  it('shrinks K-line gap on a short card so five dots fit, and keeps 40px on a wide card', () => {
    expect(studioChartGap(160, 40, 14, 5)).toBe((160 - 28) / 4)
    expect(studioChartGap(400, 40, 14, 5)).toBe(40)
  })

  it('formats a group multiplier next to the brand name', () => {
    expect(formatStudioMultiplier(0.08)).toBe('用户倍率0.08x')
    expect(formatStudioMultiplier(1)).toBe('用户倍率1x')
    expect(formatStudioMultiplier('0.1')).toBe('用户倍率0.1x')
    expect(formatStudioMultiplier(0.08, '用户倍率{n}x')).toBe('用户倍率0.08x')
    expect(formatStudioMultiplier(null)).toBe('')
  })

  it('looks up a group multiplier by id, custom override, then name', () => {
    const rates = collectStudioGroupRates(
      [
        { id: '2', name: 'GPT 标准', rate_multiplier: '1' },
        { id: 5, name: 'Claude Code 标准', rate_multiplier: 1 },
      ],
      { 5: 0.1 },
    )
    expect(lookupStudioGroupRate(rates, 2)).toBe(1)
    expect(lookupStudioGroupRate(rates, 5)).toBe(0.1)
    expect(lookupStudioGroupRate(rates, undefined, 'GPT 标准')).toBe(1)
    expect(lookupStudioGroupRate(rates, undefined, '示例 · 正常', 0.08)).toBe(0.08)
    expect(lookupStudioGroupRate(rates, 99)).toBeUndefined()
  })

  it('keeps every selected monitor group even when the matrix omitted idle rows', () => {
    const live = {
      platform: 'openai',
      group_id: 2,
      group_name: 'GPT 标准',
      metrics: metric({ rpm: 4, request_count: 10 }),
      health: health({ overall: 'healthy' }),
      buckets: [{ bucket_start: '2026-09-10T10:00:00.000Z', metrics: metric({ request_count: 1 }), health: health() }],
    }
    const rows = mergeSelectedStudioGroups(
      [live],
      [2, 5, 7, 9, 11, 13],
      [
        { id: 2, name: 'GPT 标准', platform: 'openai' },
        { id: 5, name: 'Claude 标准', platform: 'anthropic' },
        { id: 7, name: 'Grok 线路', platform: 'grok' },
      ],
      true,
    )
    expect(rows.map((row) => row.group_id)).toEqual([2, 5, 7])
    expect(rows[0]).toEqual(live)
    expect(rows[1]).toMatchObject({ group_id: 5, group_name: 'Claude 标准', platform: 'anthropic', buckets: [] })
    expect(rows[2]?.group_name).toBe('Grok 线路')
  })

  it('groups cards by model brand and keeps first-seen brand order', () => {
    const sections = groupStudioCardsByBrand([
      { key: 'a', platform: 'openai', brandLabel: 'OpenAI' },
      { key: 'b', platform: 'anthropic', brandLabel: 'Anthropic' },
      { key: 'c', platform: 'openai', brandLabel: 'OpenAI' },
    ])
    expect(sections.map((section) => section.key)).toEqual(['openai', 'anthropic'])
    expect(sections[0]?.cards.map((card) => card.key)).toEqual(['a', 'c'])
    expect(sections[1]?.cards.map((card) => card.key)).toEqual(['b'])
    expect(sections[0]?.brandLabel).toBe('OpenAI')
  })

  it('sorts brand cards 健康 → 波动 → 异常 → 未知', () => {
    expect(
      sortStudioCardsByStatus([
        { key: 'idle', state: 'unknown' },
        { key: 'bad', state: 'critical' },
        { key: 'ok', state: 'healthy' },
        { key: 'warn', state: 'warning' },
        { key: 'ok-2', state: 'healthy' },
      ]).map((card) => card.key),
    ).toEqual(['ok', 'ok-2', 'warn', 'bad', 'idle'])
    const sections = groupStudioCardsByBrand([
      { key: 'idle', platform: 'openai', brandLabel: 'OpenAI', state: 'unknown' },
      { key: 'bad', platform: 'openai', brandLabel: 'OpenAI', state: 'critical' },
      { key: 'ok', platform: 'openai', brandLabel: 'OpenAI', state: 'healthy' },
      { key: 'warn', platform: 'anthropic', brandLabel: 'Anthropic', state: 'warning' },
    ])
    expect(sections[0]?.cards.map((card) => card.key)).toEqual(['ok', 'bad', 'idle'])
    expect(sections[1]?.cards.map((card) => card.key)).toEqual(['warn'])
    expect(
      sortStudioCardsByStatus([
        { key: 'normal', state: 'healthy' },
        { key: 'bad', state: 'critical' },
        { key: 'ok', state: 'healthy' },
      ]).map((card) => card.key),
    ).toEqual(['normal', 'ok', 'bad'])
  })

  it('paints each K-line from its own status accent', () => {
    expect(studioSparkPaint('teal').fill).toBe('#22d3ee')
    expect(studioSparkPaint('amber').fill).toBe('#d97706')
    expect(studioSparkPaint('coral').fill).toBe('#e11d48')
    expect(studioSparkPaint('slate').fill).toBe('#64748b')
    const a = allocStudioSparkIds()
    const b = allocStudioSparkIds()
    expect(a.fillId).not.toBe(b.fillId)
    expect(a.fadeId).not.toBe(b.fadeId)
  })

  it('maps card wash to status, not card index', () => {
    expect(studioAccentFromState('healthy')).toBe('teal')
    expect(studioAccentFromState('warning')).toBe('amber')
    expect(studioAccentFromState('critical')).toBe('coral')
    expect(studioAccentFromState('unknown')).toBe('slate')
    expect(studioAccentFromState(null)).toBe('teal')
  })

  it('excludes groups below 70% cache before ranking and limiting active groups', () => {
    const live = {
      state: 'healthy' as const,
      buckets: [{ metrics: metric({ rpm: 10, cache_rate: 0.99 }) }],
    }
    const cards = [
      { ...live, key: 'low', metrics: metric({ cache_rate: 0.6999 }) },
      { ...live, key: 'zero', metrics: metric({ cache_rate: 0 }) },
      { ...live, key: 'missing', metrics: null },
      { ...live, key: 'invalid', metrics: metric({ cache_rate: Number.NaN }) },
      { ...live, key: 'boundary', metrics: metric({ cache_rate: 0.7 }) },
      { ...live, key: 'above', metrics: metric({ cache_rate: 0.9 }) },
    ]

    expect(pickStudioActiveGroups(cards, 2).map((card) => card.key)).toEqual(['boundary', 'above'])
    expect(pickStudioActiveGroups(cards).map((card) => card.key)).toEqual(['boundary', 'above'])
    expect(pickStudioActiveGroups(cards.slice(0, 4))).toEqual([])
    const redacted = { ...live, metrics: metric({ cache_rate: undefined }), activeCacheEligible: true }
    expect(pickStudioActiveGroups([redacted])).toEqual([redacted])
    expect(pickStudioActiveGroups([{ ...redacted, activeCacheEligible: false }])).toEqual([])
  })

  it('picks the currently busiest groups for the active section', () => {
    const idle = {
      key: 'idle',
      metrics: metric({ cache_rate: 0.8 }),
      health: health(),
      buckets: [{ metrics: metric(), health: health() }],
    }
    const live = {
      key: 'live',
      metrics: metric({ cache_rate: 0.8, rpm: 4, request_count: 20 }),
      health: health({ overall: 'healthy', score: 90 }),
      buckets: [{ metrics: metric({ rpm: 4 }), health: health({ overall: 'healthy', score: 90 }) }],
    }
    const hot = {
      key: 'hot',
      metrics: metric({ cache_rate: 0.8, rpm: 40, request_count: 200 }),
      health: health({ overall: 'healthy', score: 80 }),
      buckets: [{ metrics: metric({ rpm: 40 }), health: health({ overall: 'healthy', score: 80 }) }],
    }
    expect(studioGroupActivityScore(idle)).toBe(0)
    expect(pickStudioActiveGroups([idle, live, hot]).map((card) => card.key)).toEqual(['hot', 'live'])
    const stale = {
      key: 'stale',
      metrics: metric({ cache_rate: 0.8, rpm: 90, request_count: 900 }),
      health: health({ overall: 'healthy', score: 95 }),
      buckets: [
        { metrics: metric({ rpm: 90, request_count: 90 }), health: health({ overall: 'healthy', score: 95 }) },
        { metrics: metric(), health: health() },
        { metrics: metric(), health: health() },
      ],
    }
    expect(studioGroupActivityScore(stale)).toBe(0)
    expect(pickStudioActiveGroups([stale, live, hot]).map((card) => card.key)).toEqual(['hot', 'live'])
    const filling = {
      key: 'filling',
      metrics: metric({ cache_rate: 0.8 }),
      health: health(),
      buckets: [
        { metrics: metric(), health: health() },
        { metrics: metric({ rpm: 6, request_count: 12 }), health: health({ overall: 'healthy', score: 88 }) },
        { metrics: metric(), health: health() },
      ],
    }
    expect(studioGroupActivityScore(filling)).toBeGreaterThan(0)
    expect(pickStudioActiveGroups([stale, filling]).map((card) => card.key)).toEqual(['filling'])
    expect(pickStudioActiveGroups([live, hot, idle, { ...live, key: 'live-2' }, { ...hot, key: 'hot-2' }, { ...live, key: 'live-3' }], 4).map((card) => card.key)).toEqual([
      'hot',
      'hot-2',
      'live',
      'live-2',
    ])
    const mixed = pickStudioActiveGroups([
      { ...hot, key: 'bad', state: 'critical' },
      { ...live, key: 'ok', state: 'healthy' },
      { ...live, key: 'warn', state: 'warning', metrics: metric({ cache_rate: 0.8, rpm: 12, request_count: 60 }) },
    ])
    expect(mixed.map((card) => card.key)).toEqual(['ok', 'warn', 'bad'])
    expect(sortStudioCardsByStatus(mixed).map((card) => card.key)).toEqual(['ok', 'warn', 'bad'])
  })

  it('fills leftover active slots with 异常 after 健康/波动', () => {
    const ok = {
      key: 'ok',
      state: 'healthy' as const,
      metrics: metric({ cache_rate: 0.8, rpm: 4, request_count: 20 }),
      health: health({ overall: 'healthy', score: 90 }),
      buckets: [{ metrics: metric({ rpm: 4 }), health: health({ overall: 'healthy', score: 90 }) }],
    }
    const badHot = {
      key: 'bad-hot',
      state: 'critical' as const,
      metrics: metric({ cache_rate: 0.8, rpm: 80, request_count: 400 }),
      health: health({ overall: 'critical', score: 20 }),
      buckets: [{ metrics: metric({ rpm: 80 }), health: health({ overall: 'critical', score: 20 }) }],
    }
    const badWarm = {
      key: 'bad-warm',
      state: 'critical' as const,
      metrics: metric({ cache_rate: 0.8, rpm: 8, request_count: 40 }),
      health: health({ overall: 'critical', score: 25 }),
      buckets: [{ metrics: metric({ rpm: 8 }), health: health({ overall: 'critical', score: 25 }) }],
    }
    expect(
      pickStudioActiveGroups([badHot, ok, badWarm, { ...ok, key: 'ok-2' }], 4).map((card) => card.key),
    ).toEqual(['ok', 'ok-2', 'bad-hot', 'bad-warm'])
  })

  it('sorts brand sections OpenAI → Anthropic → Grok even when cards arrive alphabetically', () => {
    const sections = groupStudioCardsByBrand([
      { key: 'a', platform: 'anthropic', brandLabel: 'Anthropic' },
      { key: 'g', platform: 'grok', brandLabel: 'Grok' },
      { key: 'o', platform: 'openai', brandLabel: 'OpenAI' },
    ])
    expect(sections.map((section) => section.key)).toEqual(['openai', 'anthropic', 'grok'])
  })

  it('reads success and error percents from success_rate after volume redaction', () => {
    const redacted = metric({
      request_count: 0,
      success_requests: 0,
      error_requests: 0,
      error_rate: 0,
      success_rate: 0.92,
      cache_rate: 0.4,
      cache_rate_denominator: 0,
      rpm: 3,
    })
    const live = health({ overall: 'healthy', score: 90 })
    expect(formatStudioSuccessRate(redacted, live)).toBe('92.0%')
    expect(formatStudioErrorRate(redacted, live)).toBe('0.00%')
    expect(formatStudioCacheRate(redacted, live)).toBe('40.0%')
    expect(formatStudioSuccessRate(metric(), health())).toBe('-')
    expect(formatStudioErrorRate(metric(), health())).toBe('-')
  })

  it('uses the API overall health state as the row tone', () => {
    const unknown = health({ overall: 'unknown', error_rate: 'unknown', ttft: 'unknown' })
    expect(overallToneFromRow(metric({ error_rate: 0, cache_rate: 0.9, ttft: { sample_count: 10, p50_ms: 200, p95_ms: 300, avg_ms: 220 } }), unknown)).toBe('unknown')
    expect(overallToneFromRow(metric({ error_rate: 0.08, cache_rate: 0.9 }), unknown)).toBe('unknown')
    expect(
      overallToneFromRow(
        metric({ error_rate: 0, success_rate: 0, rpm: 4 }),
        health({ overall: 'healthy', error_rate: 'healthy', score: 92 }),
      ),
    ).toBe('healthy')
    expect(
      overallToneFromRow(
        metric({ error_rate: 0.3 }),
        health({ overall: 'critical' }),
      ),
    ).toBe('critical')
  })
})


describe('split cache colors', () => {
  it('keeps sync below 70% gray while retaining stream thresholds', () => {
    for (const rate of [null, undefined, NaN, 0, .6999]) expect(splitCacheTone('sync', rate)).toBe('unknown')
    expect(splitCacheTone('sync', .7)).toBe('healthy')
    expect(splitCacheTone('sync', .9)).toBe('healthy')
    expect(splitCacheTone('stream', 0)).toBe('critical')
    expect(splitCacheTone('stream', .9)).toBe(cacheTone(.9))
  })
})
