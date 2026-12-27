import { ref, watchEffect } from 'vue'

export type Language = 'zh-CN' | 'en'
export type Theme = 'light' | 'dark' | 'system'
const langKey = 'zh.language',
  themeKey = 'zh.theme'
const read = (key: string) => {
  try {
    return localStorage.getItem(key)
  } catch {
    return null
  }
}
const validLang = (v: unknown): Language => (v === 'en' ? 'en' : 'zh-CN')
const validTheme = (v: unknown): Theme => (v === 'dark' || v === 'system' ? v : 'light')
export const language = ref<Language>('zh-CN')
export const languageError = ref(false)
export let english: Readonly<Record<string, string>> | undefined
let languageRequest = 0
export const theme = ref<Theme>(validTheme(read(themeKey)))
function write(key: string, value: string) {
  try {
    localStorage.setItem(key, value)
  } catch {
    /* Preferences still apply to this tab. */
  }
}
// Commit the locale only after its dictionary is available. A later local
// choice or storage event wins even when the first import finishes last.
export async function setLanguage(value: Language, persist = true) {
  const request = ++languageRequest
  const next = validLang(value)
  languageError.value = false
  if (next === 'en' && !english) {
    try {
      english = (await import('./locale/en')).english
    } catch {
      if (request === languageRequest) languageError.value = true
      return
    }
  }
  if (request !== languageRequest) return
  language.value = next
  if (persist) write(langKey, next)
}
export const languageReady = setLanguage(validLang(read(langKey)), false)
export function setTheme(value: Theme) {
  theme.value = validTheme(value)
  write(themeKey, theme.value)
}

export function applyAppearance() {
  const preference = window.matchMedia?.('(prefers-color-scheme: dark)')
  const dark = ref(!!preference?.matches)
  const update = (e: MediaQueryListEvent) => {
    dark.value = e.matches
  }
  const sync = (e: StorageEvent) => {
    if (e.key === langKey || e.key === null) void setLanguage(validLang(e.newValue), false)
    if (e.key === themeKey || e.key === null) theme.value = validTheme(e.newValue)
  }
  preference?.addEventListener('change', update)
  window.addEventListener('storage', sync)
  const stop = watchEffect(
    () => {
      const mode = theme.value === 'system' ? (dark.value ? 'dark' : 'light') : theme.value
      const html = document.documentElement
      html.dataset.theme = mode
      html.lang = language.value
      document
        .querySelector('meta[name=theme-color]')
        ?.setAttribute('content', mode === 'dark' ? '#101422' : '#4c50db')
    },
    { flush: 'sync' },
  )
  return () => {
    stop()
    window.removeEventListener('storage', sync)
    preference?.removeEventListener('change', update)
  }
}
