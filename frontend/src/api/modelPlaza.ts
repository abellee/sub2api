import { apiClient } from './client'
import { backgroundRequest } from './networkWorker'
import type { UserPricingInterval, UserSupportedModelPricing } from './channels'

export type PlazaPrice = number | string
type PlazaPriceValue = PlazaPrice | null
type PlazaIntervalPriceFields = 'input_price' | 'output_price' | 'cache_write_price' | 'cache_write_1h_price' | 'cache_write_12h_price' | 'cache_read_price' | 'per_request_price'
export type PlazaPricingInterval = Omit<UserPricingInterval, PlazaIntervalPriceFields> & {
  input_price: PlazaPriceValue
  output_price: PlazaPriceValue
  cache_write_price: PlazaPriceValue
  cache_write_1h_price?: PlazaPriceValue
  cache_write_12h_price?: PlazaPriceValue
  cache_read_price: PlazaPriceValue
  per_request_price: PlazaPriceValue
}
type PlazaPricingFields = 'input_price' | 'output_price' | 'cache_write_price' | 'cache_write_1h_price' | 'cache_write_12h_price' | 'cache_read_price' | 'image_input_price' | 'image_output_price' | 'per_request_price'
type PlazaModelPricing = Omit<UserSupportedModelPricing, PlazaPricingFields | 'intervals'> & {
  input_price: PlazaPriceValue
  output_price: PlazaPriceValue
  cache_write_price: PlazaPriceValue
  cache_write_1h_price?: PlazaPriceValue
  cache_write_12h_price?: PlazaPriceValue
  cache_read_price: PlazaPriceValue
  image_input_price: PlazaPriceValue
  image_output_price: PlazaPriceValue
  per_request_price: PlazaPriceValue
  intervals: PlazaPricingInterval[]
}

/** 官方参考价（USD per token，与计费目录同源；字段缺失 = 目录未覆盖）。 */
export interface PlazaOfficialPricing {
  input_price: PlazaPriceValue
  output_price: PlazaPriceValue
  cache_write_price: PlazaPriceValue
  cache_write_1h_price?: PlazaPriceValue
  cache_write_12h_price?: PlazaPriceValue
  cache_read_price: PlazaPriceValue
  intervals?: PlazaPricingInterval[]
}

/** 分时倍率时段：配置时区当天 [start_time, end_time) 内整单实付乘 multiplier。 */
export interface PlazaTimePricingPeriod {
  start_time: string
  end_time: string
  multiplier: number
}

/** 计费会生效的分时倍率（仅倍率 ≠ 1 的时段，已按开始时间升序）。 */
export interface PlazaTimePricing {
  /** IANA 时区名，如 Asia/Shanghai。 */
  timezone: string
  /** true 时时段仅周一至周五生效，周末整天按标准价计费。 */
  weekdays_only?: boolean
  periods: PlazaTimePricingPeriod[]
}

export interface PlazaModel {
  series?: string
  name: string
  platform: string
  /** 实收口径的展示定价：档位可提供绝对单价或相对基础价倍率；均为标准时段价。 */
  pricing: PlazaModelPricing | null
  official_pricing: PlazaOfficialPricing | null
  /** True only when the selected channel explicitly defines token intervals. */
  has_channel_context_pricing?: boolean
  long_context_basis?: 'whole_request' | 'marginal'
  /** 仅配置了分时倍率的模型返回。 */
  time_pricing?: PlazaTimePricing
}

export interface ModelPlazaGroup {
  id: number
  name: string
  created_at?: string
  sort_order?: number
  category_id?: string
  category_name?: string
  category_sort_order?: number
  description: string
  platform: string
  subscription_type: string
  rate_multiplier: number
  user_rate_multiplier?: number
  peak_rate_enabled: boolean
  peak_start: string
  peak_end: string
  peak_rate_multiplier: number
  is_exclusive: boolean
  image_rate_independent: boolean
  image_rate_multiplier: number
  /** 视频独立倍率开启时，覆盖视频模型的分组/用户专属倍率。 */
  video_rate_independent: boolean
  video_rate_multiplier: number
  /** 分组是否启用长上下文阶梯计费；false 时实付列只展示最低档，官方阶梯仅供参考。旧后端可能缺省。 */
  long_context_pricing_enabled?: boolean
  models: PlazaModel[]
}

export interface ModelPlazaResponse {
  description: string
  groups: ModelPlazaGroup[]
  /** Development-only fallback payload marker. */
  demo?: boolean
}

export async function getModelPlaza(options?: { signal?: AbortSignal }): Promise<ModelPlazaResponse> {
  const useLiveBackend = Boolean(import.meta.env.VITE_DEV_PROXY_TARGET)
  try {
    const { data } = await apiClient.get<ModelPlazaResponse>('/model-plaza/public', {
      ...backgroundRequest(options?.signal),
      responseType: 'text',
      transformResponse: [parseModelPlazaPriceResponse],
    })
    if (useLiveBackend || !import.meta.env.DEV || data.groups.length > 0) return data
  } catch (error) {
    if (useLiveBackend || !import.meta.env.DEV || options?.signal?.aborted) throw error
  }

  const { createDevModelPlazaResponse } = await import('./modelPlazaMock')
  return createDevModelPlazaResponse()
}

const priceValueFields = 'input_price|output_price|cache_write_price|cache_write_1h_price|cache_write_12h_price|cache_read_price|image_input_price|image_output_price|per_request_price'
const numericPriceField = new RegExp('("(?:' + priceValueFields + ')"\\s*:\\s*)' + '(-?(?:0|[1-9]\\d*)(?:\\.\\d+)?(?:[eE][+-]?\\d+)?)', 'g')

export function parseModelPlazaPriceResponse(response: unknown): unknown {
  if (typeof response !== 'string') return response
  return JSON.parse(response.replace(numericPriceField, (_, prefix: string, raw: string) => {
    // 仅去除可无损转回原文的浮点数中由运算产生的尾数，保留其余精确报价。
    const value = Number(raw)
    const rounded = Number(value.toPrecision(12))
    const noise = String(value) === raw && Math.abs(value - rounded) <= Math.abs(value) * Number.EPSILON
    return `${prefix}"${noise ? rounded : raw}"`
  }))
}

export const modelPlazaAPI = { getModelPlaza }

export default modelPlazaAPI
