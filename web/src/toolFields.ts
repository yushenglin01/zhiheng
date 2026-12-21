import { ui } from './i18n'
import type { ToolParam } from './ai'
export function toolArguments(params: Record<string, ToolParam> = {}, raw: Record<string, string> = {}) {
  const out: Record<string, unknown> = {}
  for (const [k, p] of Object.entries(params)) {
    const v = raw[k] ?? '',
      label = p.label || k
    if (!v.trim()) {
      if (p.required) throw Error(ui('请填写') + label)
      continue
    }
    if (p.type === 'object' || p.type === 'array') {
      try {
        out[k] = JSON.parse(v)
      } catch {
        throw Error(label + ui(' 需要使用有效的 JSON 格式'))
      }
    } else if (p.type === 'number' || p.type === 'integer') {
      const n = Number(v)
      if (
        !Number.isFinite(n) ||
        (p.type === 'integer' && !Number.isSafeInteger(n)) ||
        (p.minimum !== undefined && n < p.minimum) ||
        (p.maximum !== undefined && n > p.maximum)
      )
        throw Error(ui('请检查') + label + ui('的数值范围'))
      out[k] = n
    } else if (p.type === 'boolean') {
      out[k] = v === 'true'
    } else {
      out[k] = v
    }
  }
  return out
}
