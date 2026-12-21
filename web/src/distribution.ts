import type { Metric, Result } from './types'
import { palette } from './chart'

// Shares are meaningful only if groups are disjoint and their values add up.
export function distribution(data: Result, metric: Metric) {
  if (data.limited || !['sum', 'count'].includes(metric.agg)) return
  const key = metric.key,
    total = Number(data.total[key])
  if (!Number.isFinite(total) || total <= 0 || !data.plan.group) return
  const parts = data.rows.map((row) => ({
    label: String(row[data.plan.group] ?? '未填写'),
    value: Number(row[key]),
    missing: row[key] == null,
  }))
  if (parts.some((item) => item.missing || !Number.isFinite(item.value) || item.value < 0)) return
  if (Math.abs(parts.reduce((s, r) => s + r.value, 0) - total) > 1e-8 * total) return
  parts.sort((a, b) => b.value - a.value)
  const visible = parts.length > 5 ? parts.slice(0, 4) : parts
  if (parts.length > 5)
    visible.push({
      label: '其余 ' + (parts.length - 4) + ' 项',
      value: parts.slice(4).reduce((s, v) => s + v.value, 0),
      missing: false,
    })
  let start = 0
  return visible.map((p, i) => {
    const percent = (p.value * 100) / total
    const gap = visible.length === 1 ? 0 : Math.min(0.66, percent * 0.22)
    const part = { ...p, percent, color: palette[i], length: percent - gap, offset: start + gap / 2 }
    start += percent
    return part
  })
}
