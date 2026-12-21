import { uiLabels } from './i18n'
import { api } from './api'
import { key } from './ai'
export const root = '/ai/triggers'
export const patterns = uiLabels({
  cron: '定时计划',
  webhook: '业务事件',
  channel_message: '渠道消息',
  agent_lifecycle: '员工变更',
  content_match: '内容匹配',
  workflow_completion: '工作流结束',
})
export const targets = uiLabels({
  agent: '数字员工',
  flow: '工作流',
  wiki: '更新专题',
  pipeline: '专题离线加工',
})
export const receiptLabels: Record<string, string> = uiLabels({
  queued: '等待派发',
  sent: '已提交',
  failed: '失败',
  stale: '规则已变更',
  limited: '已限速',
  cooldown: '冷却中',
  loop: '已阻断循环',
})
export type Pattern = keyof typeof patterns
export type Target = keyof typeof targets
export interface Filter {
  expression?: string
  zone?: string
  channel?: string
  sender?: string
  contains?: string
  refId?: number
  phase?: string
  rate: number
  cooldown: number
}
export interface Spec {
  filter: Filter
  target: Target
  targetId: number
  skillId?: number
  sourceId?: number
  question?: string
  version?: number
  inputs?: Record<string, string>
}
export interface RuleDraft {
  revision: number
  name: string
  enabled: boolean
  pattern: Pattern
  spec: Spec
}
export interface Rule extends RuleDraft {
  id: number
  hasToken: boolean
  nextAt?: string
  lastAt?: string
  issue?: string
}
export interface Receipt {
  id: number
  origin: string
  state: string
  target: Target
  resultId?: number
  issue: string
  createdAt: string
}
export function freshFilter(p: Pattern): Filter {
  const common = { rate: 10, cooldown: 0 }
  switch (p) {
    case 'cron':
      return { ...common, zone: 'Asia/Shanghai', expression: '0 9 * * 1-5' }
    case 'workflow_completion':
    case 'agent_lifecycle':
      return { ...common, refId: 0, phase: '' }
    case 'content_match':
      return { ...common, contains: '' }
    case 'channel_message':
      return { ...common, channel: '', sender: '' }
    default:
      return common
  }
}
export const rules = {
  list: () => api<Rule[]>(root),
  save: (draft: RuleDraft, v?: Rule) => api<Rule>(root + (v ? '/' + v.id : ''), draft, v ? 'PUT' : 'POST'),
  toggle: (v: Rule) =>
    api<Rule>(root + '/' + v.id + '/enable', { revision: v.revision, enabled: !v.enabled }),
  remove: (v: Rule) => api(root + '/' + v.id, { revision: v.revision }, 'DELETE'),
  token: (v: Rule, revoke = false) =>
    api<{ token: string; revision: number }>(root + '/' + v.id + '/token', { revision: v.revision, revoke }),
  history: (v: Rule) => api<Receipt[]>(root + '/' + v.id + '/events'),
  preview: (p: RuleDraft) =>
    api<{ times: string[] }>(root + '/preview', { pattern: p.pattern, filter: p.spec.filter }),
  emit: (topic: string, content: string, sender: string, channel: string) =>
    api<{ receipts: number[] }>('/ai/events', { eventId: key(), topic, content, sender, channel }),
}
