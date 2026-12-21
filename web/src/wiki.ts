import type { Doc } from './types'
export const wikiURL = '/knowledge/wiki'
export interface RefDoc {
  id: number
  revision: number
}
export interface Material extends RefDoc {
  title: string
  department: string
}
export interface Book extends RefDoc {
  title: string
  focus: string
  materials: RefDoc[]
  autoRefresh: boolean
  indexedAt: string
}
export interface Page {
  key: string
  title: string
  kind: 'template' | 'source' | 'entity'
  links: string[]
  incoming: string[]
  broken: string[]
  note?: string
  evidence: { quote: string; citation: number }[]
}
export interface Edge {
  from: string
  to: string
  label: string
  citation: number
}
export interface BookDetail {
  book: Book
  index: { pages: Page[]; edges: Edge[]; clipped: boolean }
  documents: Doc[]
  history: { revision: number; action: 'note' | 'automatic' | 'catalog' | 'refresh'; createdAt: string }[]
}
