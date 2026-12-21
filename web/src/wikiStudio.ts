import { uiLabels } from './i18n'
import type { Book, Edge, Page } from './wiki'
export const categoryNames = uiLabels({
  overview: '概览',
  glossary: '术语口径',
  procedure: '操作流程',
  risk: '风险与例外',
  figures: '关键数据',
  decisions: '决策纪要',
  faq: '常见问题',
  source: '来源页',
  entity: '实体页',
})
export const uses = uiLabels({
  search: '分块搜索',
  graph: '关系遍历',
  source: '原文溯源',
  changes: '增量记录',
  research: '提交和读取研究',
})
export const kinds = uiLabels({
  rebuild: '重建缓存',
  overview: '更新概览',
  process: '流水线',
  research: '研究',
})
export const origins = uiLabels({
  cron: '定时规则',
  arrival: '资料更新',
  daily: '每日计划',
  api: '接口',
  manual: '手动',
})
export const states = uiLabels({
  queued: '排队中',
  running: '运行中',
  failed: '未完成',
  succeeded: '已完成',
  cancelled: '已取消',
})
type Reference = { chunk: number; quote: string }
export type Recipe = {
  agentId: number
  skillId: number
  auto: boolean
  daily: boolean
  hour: number
  templates: { name: string; scope: string; category: keyof typeof categoryNames; prompt: string }[]
  entities: { kind: string; name: string; aliases: string[] }[]
}
export type Article = {
  id: number
  title: string
  revision: number
  body: string
  category: keyof typeof categoryNames
  archived: boolean
  privatePage: boolean
  edited: boolean
  needsReview: boolean
  evidence?: Reference[]
}
export type Job = {
  id: number
  state: keyof typeof states
  kind: keyof typeof kinds
  phase: string
  origin: keyof typeof origins
  question?: string
  createdAt: string
  progress: number
  events: string[]
  result?: { body: string; evidence: Reference[] }
}
export type Folder = {
  alias: string
  name: string
  revision: number
  minutes: number
  issue: string
  enabled: boolean
  files: { path: string; state: string; issue: string; attempts: number }[]
}
export type Studio = {
  jobsEnabled: boolean
  book: Book
  plan: { revision: number; recipe: Recipe; nextAt?: string }
  choices: { id: number; skillId: number; name: string }[]
  articles: Article[]
  stale: number
  jobs: Job[]
  chunks: number
  reused: number
  entities: { kind: string; name: string; mentions: string[] }[]
  broken: string[]
  keys: {
    id: number
    prefix: string
    name: string
    expiresAt: string
    revokedAt?: string
    scopes: (keyof typeof uses)[]
  }[]
  graph: { pages?: Page[]; edges?: Edge[] }
  cacheAt: string
}
