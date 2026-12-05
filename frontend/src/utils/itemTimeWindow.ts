import type { ItemTimeWindow, ItemUsageScope, ItemDeductionLimit } from '@/api/pointsShop'

export function itemDeductionLimits(scope?: ItemUsageScope): ItemDeductionLimit[] {
  return scope?.deduction_limits ?? (scope?.deduction_limit ? [scope.deduction_limit] : [])
}

export function isItemDeductionLimitValid(limit?: ItemDeductionLimit): boolean {
  if (!limit) return true
  return ['hour', 'day'].includes(limit.unit) && Number.isInteger(limit.duration) && limit.duration >= 1 &&
    limit.duration <= (limit.unit === 'hour' ? 87600 : 3650) &&
    /^(0|[1-9][0-9]{0,6})(\.[0-9]{1,8})?$/.test(limit.amount) && Number(limit.amount) > 0 && Number(limit.amount) <= 1_000_000
}

export function isItemUsageScopeValid(scope: ItemUsageScope): boolean {
  const limits = itemDeductionLimits(scope)
  return isItemTimeWindowValid(scope.time_window) && limits.length <= 20 && limits.every(isItemDeductionLimitValid) &&
    (scope.cache_rate_below === undefined || (Number.isFinite(scope.cache_rate_below) && scope.cache_rate_below >= 0 && scope.cache_rate_below <= 100)) &&
    (scope.first_token_above_ms === undefined || (Number.isInteger(scope.first_token_above_ms) && scope.first_token_above_ms >= 0 && scope.first_token_above_ms <= 2147483647))
}

export function isItemTimeWindowValid(window?: ItemTimeWindow | null): boolean {
  if (!window) return true
  if (![window.start_time, window.end_time].every(value => /^([01]\d|2[0-3]):[0-5]\d$/.test(value))) return false
  const validDate = (value?: string) => {
    if (!value || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return false
    const date = new Date(value + 'T00:00:00Z')
    return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value
  }
  if (window.mode === 'daily') return !window.start_date && !window.end_date
  if (window.mode === 'date') return validDate(window.start_date) && !window.end_date
  if (window.mode === 'date_range') return validDate(window.start_date) && validDate(window.end_date) && window.start_date! <= window.end_date!
  return false
}
