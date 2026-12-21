type Value = number | string | boolean | null
type Product = { name: string; sku?: string; price?: number; unit?: string; description?: string }
type Card = { title: string } & (
  | { type: 'table'; columns: string[]; rows: Value[][] }
  | { type: 'chart'; bars: { name: string; value: number }[]; min: number; max: number }
  | { type: 'products'; items: Product[] }
)
function record(x: unknown): x is Record<string, unknown> {
  return !!x && typeof x === 'object' && !Array.isArray(x)
}
function label(x: unknown): x is string {
  return typeof x === 'string' && x.trim().length > 0 && x.length <= 120
}
function value(x: unknown): x is Value {
  return (
    x === null ||
    typeof x === 'boolean' ||
    (typeof x === 'number' && Number.isFinite(x)) ||
    (typeof x === 'string' && x.length <= 1000)
  )
}
// Treat all strings as text. The tool never supplies markup, CSS or resource URLs.
export function parseToolResult(data: unknown): Card | undefined {
  if (!record(data)) return
  const title = label(data.title) ? data.title : '工具结果'
  const type = data.type || data.view
  if (type === 'table' || (!type && Array.isArray(data.rows))) {
    const rows = data.rows
    if (!Array.isArray(rows) || !rows.length || rows.length > 300) return
    const raw = data.columns ?? (record(rows[0]) ? Object.keys(rows[0]) : [])
    if (!Array.isArray(raw) || !raw.length || raw.length > 24) return
    const keys: string[] = [],
      columns: string[] = []
    for (const col of raw) {
      const k = record(col) ? col.key : col
      if (!label(k) || keys.includes(k) || ['__proto__', 'constructor', 'prototype'].includes(k)) return
      keys.push(k)
      columns.push(record(col) && label(col.label) ? col.label : k)
    }
    const values: Value[][] = []
    for (const row of rows) {
      const cells = Array.isArray(row)
        ? row
        : record(row)
          ? keys.map((k) => (Object.hasOwn(row, k) ? row[k] : null))
          : []
      if (cells.length !== keys.length || !cells.every(value)) return
      values.push(cells)
    }
    return { type: 'table', title, columns, rows: values }
  }
  if (type === 'chart' || type === 'bar') {
    const items = data.data ?? data.points
    if (!Array.isArray(items) || !items.length || items.length > 60) return
    const bars: { name: string; value: number }[] = []
    for (const item of items) {
      if (!record(item)) return
      const name = item.label ?? item.name
      if (
        !label(name) ||
        typeof item.value !== 'number' ||
        !Number.isFinite(item.value) ||
        Math.abs(item.value) > 1e16
      )
        return
      bars.push({ name, value: item.value })
    }
    const min = Math.min(0, ...bars.map((v) => v.value)),
      max = Math.max(0, ...bars.map((v) => v.value))
    return { type: 'chart', title, bars, min, max: min === max ? 1 : max }
  }
  if (type === 'products' || type === 'product') {
    const source = type === 'product' ? [data] : data.items
    if (!Array.isArray(source) || !source.length || source.length > 60) return
    const items: Product[] = []
    for (const item of source) {
      if (!record(item) || !label(item.name)) return
      const v: Product = { name: item.name }
      if (label(item.sku)) v.sku = item.sku
      if (typeof item.price === 'number' && Number.isFinite(item.price)) v.price = item.price
      if (label(item.unit)) v.unit = item.unit
      if (typeof item.description === 'string') v.description = item.description.slice(0, 240)
      items.push(v)
    }
    return { type: 'products', title, items }
  }
}
