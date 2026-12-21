import { toDisplayString } from 'vue'
import { language } from './appearance'
import { english } from './locale/en'

// Translate only product-owned messages at their display site. Values are
// interpolated after lookup and are never used as translation keys.
export function ui(key: string | null | undefined, ...values: unknown[]): string {
  if (!key) return ''
  const pattern = language.value === 'en' && Object.hasOwn(english, key) ? english[key] : key
  return values.length
    ? pattern.replace(/\{(\d+)\}/g, (token, n) => (+n < values.length ? toDisplayString(values[+n]) : token))
    : pattern
}

// Accessors let a component render the new language without replacing the
// option objects, their stored keys, or any unsaved editor state.
export function uiLabels<T extends Record<string, string>>(labels: T): { readonly [K in keyof T]: string } {
  const translated = {} as { [K in keyof T]: string }
  for (const key of Object.keys(labels)) {
    Object.defineProperty(translated, key, { enumerable: true, get: () => ui(labels[key]) })
  }
  return translated
}
export function siteTitle(title?: string) {
  return !title || title === '知衡' ? ui('知衡') : title
}
