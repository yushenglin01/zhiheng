import { uiLabels } from './i18n'
import { api } from './api'
import type { EmployeeView } from './ai'
export const desk = '/ai/content'
export const states = uiLabels({
  draft: '草稿',
  pending: '待审核',
  scheduled: '已排期',
  published: '已发布',
  rejected: '已退回',
  withdrawn: '已撤回',
  blocked: '暂停发布',
  archived: '已归档',
})
export const events: Record<string, string> = uiLabels({
  save: '保存草稿',
  submit: '提交审核',
  approve: '审核通过',
  reject: '退回修订',
  publish: '按时发布',
  block: '排期暂停',
  withdraw: '撤回',
  archive: '归档',
  restore: '恢复为草稿',
  recovery: '恢复后暂停',
})
export const views = uiLabels({
  mine: '我的稿件',
  review: '审核队列',
  published: '内网专栏',
  calendar: '内容日历',
  archive: '归档',
})
export type Tab = keyof typeof views
export const layouts = uiLabels({ article: '简洁图文', bulletin: '商务简报', cards: '竖版笔记' })
export const themes = {
  indigo: { name: '靛蓝', ink: '#484ad0', tint: '#eef0ff' },
  pine: { name: '松绿', ink: '#10776a', tint: '#e7f6f2' },
  amber: { name: '陶棕', ink: '#a75423', tint: '#fff3e8' },
}
export type Layout = keyof typeof layouts
export type Theme = keyof typeof themes
export interface Citation {
  id: number
  revision: number
}
export interface Material extends Citation {
  title: string
  excerpt?: string
}
export interface Idea extends Citation {
  title: string
  origin: string
}
export interface Illustration {
  id: number
  after: number
  alt: string
}
export interface Graphic {
  id: number
  width: number
  height: number
  body: string
}
export interface Story {
  topic: string
  title: string
  summary: string
  body: string
  audience: 'department' | 'workspace'
  layout: Layout
  theme: Theme
  tags: string[]
  images: Illustration[]
  sources: Citation[]
}
export interface Preferences {
  revision: number
  style: { voice: string; reader: string; topics: string[]; avoid: string[] }
}
export interface Report {
  score: number
  signals: { code: string; count: number; penalty: number; advice: string }[]
  blocks: string[]
  warnings: string[]
  characters: number
  paragraphs: number
  repeated: number
  fillers: number
  longLines: number
}
export interface Post extends Citation {
  ownerId: number
  department: string
  reviewerId?: number
  state: keyof typeof states
  title: string
  audience: Story['audience']
  scheduledAt?: string
  publishedAt?: string
  detail?: string
  createdAt: string
  updatedAt: string
}
export interface Summary {
  post: Post
  own: boolean
  review: boolean
  stale: boolean
  layout: Layout
  theme: Theme
  illustrated: boolean
}
export interface History {
  revision: number
  action: string
  createdAt: string
  actorId: number
  detail?: string
  state: Post['state']
}
export interface Detail {
  post: Post
  own: boolean
  review: boolean
  stale: boolean
  spec: Story
  images: Graphic[]
  sources: Material[]
  history: History[]
  report: Report
}
export const lines = (body: string) =>
  body
    .split('\n')
    .map((x) => x.trim())
    .filter(Boolean)
export const words = (text: string) =>
  text
    .split(/[、,，\n]/)
    .map((x) => x.trim())
    .filter(Boolean)
export const editable = (p: Post) => ['draft', 'rejected', 'withdrawn', 'blocked'].includes(p.state)
export const at = (p: Post) => p.publishedAt || p.scheduledAt || p.updatedAt
export const day = (date: string) =>
  new Date(new Date(date).getTime() + 8 * 3600000).toISOString().slice(0, 10)
export function calendar(month: string) {
  const start = new Date(month + '-01T00:00:00Z')
  const n = new Date(Date.UTC(start.getUTCFullYear(), start.getUTCMonth() + 1, 0)).getUTCDate()
  return [
    ...Array<number>((start.getUTCDay() + 6) % 7).fill(0),
    ...Array.from({ length: n }, (_, i) => i + 1),
  ]
}
export function moveMonth(month: string, offset: number) {
  const d = new Date(month + '-01T00:00:00Z')
  d.setUTCMonth(d.getUTCMonth() + offset)
  return d.toISOString().slice(0, 7)
}
export const imageURL = (v: Graphic) => 'data:image/jpeg;base64,' + v.body
export function blank(idea?: Idea): Story {
  return {
    title: idea?.title || '',
    topic: idea?.title || '',
    summary: '',
    body: '',
    layout: 'article',
    theme: 'indigo',
    audience: 'department',
    images: [],
    tags: [],
    sources: [],
  }
}
export const articles = {
  async list(tab: Tab, month: string, q: string, before: number) {
    const params = new URLSearchParams({ view: tab, month, q })
    if (before) params.set('before', String(before))
    return api<{ items: Summary[]; before: number }>(desk + '?' + params)
  },
  read: (id: number, version?: number) =>
    api<Detail>(desk + '/' + id + (version ? '?version=' + version : '')),
  save: (spec: Story, post?: Post) =>
    api<Post>(
      desk + (post ? '/' + post.id : ''),
      { spec, revision: post?.revision || 0 },
      post ? 'PUT' : 'POST',
    ),
  action: (p: Post, op: string, extra: Record<string, unknown> = {}) =>
    api<Post>(desk + '/' + p.id + '/' + op, { revision: p.revision, ...extra }),
  export: (p: Post) => api<Detail>(desk + '/' + p.id + '/export', { revision: p.revision }),
  check: (spec: Story, id = 0) => api<Report>(desk + '/check', { spec, id }),
  ideas: () => api<Idea[]>(desk + '/ideas'),
  materials: (q: string) => api<Material[]>(desk + '/materials?q=' + encodeURIComponent(q)),
  writers: () => api<{ items: EmployeeView[] }>(desk + '/options'),
  image: (mediaId: number, data: string) => api<Graphic>(desk + '/images', { mediaId, data, consent: true }),
  prefs: (policy: boolean) => api<Preferences>(desk + (policy ? '/policy' : '/preferences')),
  savePrefs: (policy: boolean, p: Preferences) =>
    api<Preferences>(
      desk + (policy ? '/policy' : '/preferences'),
      { style: p.style, revision: p.revision },
      'PUT',
    ),
}
