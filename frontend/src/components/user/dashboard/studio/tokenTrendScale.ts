import { niceNum } from 'chart.js/helpers'

// Use Chart.js's linear spacing and equal-value range rules for the 3D axis.
export function tokenTrendScale(values: number[]) {
  const valid = values.filter(Number.isFinite)
  let min = valid.length ? Math.min(...valid) : 0
  let max = valid.length ? Math.max(...valid) : 1
  if (min === max) {
    const offset = max === 0 ? 1 : Math.abs(max * .05)
    min -= offset
    max += offset
  }
  const step = niceNum((max - min) / 6)
  min = Math.floor(min / step) * step
  max = Math.ceil(max / step) * step
  const ticks = Array.from({ length: Math.round((max - min) / step) + 1 }, (_, index) => Number((min + index * step).toPrecision(12)))
  return { min, max, ticks }
}
