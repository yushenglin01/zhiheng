import { api } from './api'
import type { Skill } from './ai'

export type PublicRef = { owner: string; slug: string; version: string }
export interface PublicListing extends PublicRef {
  name: string
  summary: string
  downloads: number
}
export interface PublicPreview extends PublicRef {
  name: string
  license: string
  warnings: boolean
  status: string
  files: { path: string; size: number; sha256: string; content?: string; script?: boolean }[]
  document: string
  prompt: string
  digest: string
}
export function sourceURL(v: PublicRef) {
  return 'https://clawhub.ai/' + encodeURIComponent(v.owner) + '/skills/' + encodeURIComponent(v.slug)
}
function refFor(v: PublicRef) {
  return { owner: v.owner, slug: v.slug, version: v.version }
}
export const marketAPI = {
  search: (query: string) => api<PublicListing[]>('/ai/market/public/search', { query }),
  preview: (row: PublicListing) => api<PublicPreview>('/ai/market/public/preview', refFor(row)),
  install: (
    v: PublicPreview,
    name: string,
    code: string,
    prompt: string,
    reviewed: boolean,
    references: string[],
    scripts: string[] = [],
    reviewScripts = false,
  ) =>
    api<Skill>('/ai/market/public/install', {
      ...refFor(v),
      name,
      code,
      prompt,
      reviewed,
      references,
      ...(scripts.length ? { scripts, reviewScripts } : {}),
      digest: v.digest,
    }),
}
