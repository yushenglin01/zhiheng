import { language } from './appearance'
import type { Row } from './types'

// Keep the horizontal distance proportional to business days. A missing date has
// no measures, so the renderer breaks the line and never suggests a zero.
export function calendarRows(rows: Row[]): Row[] {
  if (rows.length < 2 || rows.some((r) => typeof r.day !== 'string')) return rows
  const dates = new Map(rows.map((row) => [String(row.day), row]))
  const days = [...dates.keys()].sort()
  const first = Date.parse(days[0]),
    last = Date.parse(days[days.length - 1])
  const count = (last - first) / 86400000 + 1
  if (!Number.isInteger(count) || count < rows.length || count > 366 || rows.length !== dates.size)
    return rows
  return Array.from({ length: count }, (_, i) => {
    const day = new Date(first + 86400000 * i).toISOString().slice(0, 10)
    return dates.get(day) ?? { day }
  })
}

export function dayTicks(n: number, width: number) {
  if (n <= 0) return []
  if (n === 1) return [0]
  const step = Math.max(1, Math.ceil((n - 1) / Math.max(1, Math.floor(width / 65))))
  const ticks: number[] = []
  for (let i = 0; i < n; i += step) ticks.push(i)
  // Avoid collisions between the final two labels at narrow widths.
  if (ticks.at(-1) !== n - 1) {
    if (ticks.length > 1 && ((n - 1 - ticks.at(-1)!) * width) / (n - 1) < 50) ticks.pop()
    ticks.push(n - 1)
  }
  return ticks
}
export const palette = [
  '#5558e6',
  '#15b5ab',
  '#9270e9',
  '#f5aa55',
  '#6299f2',
  '#e97e9c',
  '#7c8aa5',
  '#93bf76',
]
export interface Point {
  x: number
  y: number
}
export function linePath(points: Point[]): string {
  if (!points.length) return ''
  let d = 'M' + points[0].x + ',' + points[0].y
  // Monotone Hermite interpolation, with flat tangents at local extrema.
  function slope(i: number) {
    const l = points[i - 1],
      p = points[i],
      r = points[i + 1]
    if (!l || !r) return 0
    const a = (p.y - l.y) / (p.x - l.x),
      b = (r.y - p.y) / (r.x - p.x)
    return a * b <= 0 ? 0 : (2 * a * b) / (a + b)
  }
  for (let i = 1; i < points.length; i++) {
    const p = points[i],
      l = points[i - 1],
      h = (p.x - l.x) / 3
    d +=
      ' C' +
      (l.x + h) +
      ' ' +
      (l.y + h * slope(i - 1)) +
      ' ' +
      (p.x - h) +
      ' ' +
      (p.y - h * slope(i)) +
      ' ' +
      p.x +
      ' ' +
      p.y
  }
  return d
}
export function niceScale(values: number[]) {
  const nonEmpty = values.length ? values : [0]
  const high = Math.max(0, ...nonEmpty),
    low = Math.min(0, ...nonEmpty),
    raw = (high - low || 1) / 4
  const factor = 10 ** Math.floor(Math.log10(raw))
  const inc = ([1, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10].find((step) => step * factor >= raw) ?? 10) * factor
  const min = Math.floor(low / inc) * inc,
    max = Math.ceil(high / inc) * inc || inc
  return {
    min,
    max,
    inc,
    ticks: Array.from({ length: 1 + Math.round((max - min) / inc) }, (_, i) => max - i * inc),
  }
}
const compactAxis = new Intl.NumberFormat('en', { notation: 'compact', maximumSignificantDigits: 4 })
export const axisLabel = (x: number) =>
  language.value === 'en' && Math.abs(x) >= 1000
    ? compactAxis.format(x)
    : Math.abs(x) >= 10000
      ? +(x / 10000).toFixed(2) + '万'
      : Math.abs(x) >= 1000
        ? x.toLocaleString('zh-CN')
        : String(+x.toPrecision(4))
