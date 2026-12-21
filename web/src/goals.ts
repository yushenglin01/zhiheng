import { uiLabels } from './i18n'
import { api } from './api'
import type { Board, WorkOrder } from './boards'
export const goalsPath = '/ai/goals'
export const checks = uiLabels({
  answer: '有效结果',
  manual: '人工验收',
  contains: '包含指定文本',
  json: 'JSON 必需字段',
})
export interface Check {
  revision?: number
  kind: keyof typeof checks
  contains?: string
  slot?: string
  fields?: string[]
}
export interface Budget {
  turns: number
  calls: number
  repairs: number
  cooldown: number
}
export interface Progress {
  budget: Budget
  checks: Check[]
  inputs?: { step: number; text: string; consumedBy?: number; slot?: string }[]
  used: number
  modelCalls: number
  after?: string
}
export interface Attempt {
  artifactId?: number
  id: number
  step: number
  generation: number
  runId: number
  slot?: string
  state: string
  detail?: string
  checkRevision: number
  createdAt: string
}
export interface GoalRequest {
  parentRunId?: number
  title: string
  goal: string
  criteria: string
  limits: string
  days: number
  share: boolean
  inspect: boolean
  budget: Budget
  key: string
  checks: Check[]
  tasks: WorkOrder[]
}
export const goals = {
  create: (p: GoalRequest) => api<Board>(goalsPath, p),
  queue: (id: number, params: { key: string; items: string[]; workerStep: number; slot: string }) =>
    api<Board>(goalsPath + '/' + id + '/inputs', params),
  attempts: (id: number) => api<Attempt[]>(goalsPath + '/' + id + '/attempts'),
}
export function defaultBudget(): Budget {
  return { turns: 12, calls: 24, cooldown: 0, repairs: 0 }
}
