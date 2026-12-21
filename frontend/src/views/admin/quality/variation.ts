import type { SampleRange, VariationKey } from '@/api/admin/quality'

export const variationMetrics = [
  { key: 'First', label: '有效首字', unit: 'ms', digits: 0 },
  { key: 'Visible', label: '可见首字', unit: 'ms', digits: 0 },
  { key: 'Cache', label: '续轮缓存率', unit: '百分点', digits: 2 },
  { key: 'Reuse', label: '历史复用率', unit: '百分点', digits: 2 },
  { key: 'Speed', label: '输出速度', unit: 't/s', digits: 1 },
] as const

export const liveMetrics = variationMetrics.filter((m) => m.key !== 'Visible')
export const isCache = (key: VariationKey) => key === 'Cache' || key === 'Reuse'
export const spread = (s?: SampleRange) => s && s.N >= 2 ? s.Max - s.Min : undefined
export type Limits = Partial<Record<VariationKey, number | ''>>
