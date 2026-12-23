import { ui, uiLabels } from './i18n'
import { api } from './api'
import type { Board, WorkOrder } from './boards'
export const plansPath = '/ai/plans'
export interface Runtime {
  name: string
  model: boolean
}
export function runtimeName(key?: string) {
  return key === 'local' ? ui('本地规则') : key === 'model' ? ui('内网模型') : key || ui('未选择')
}
export const modes = uiLabels({ react: '逐轮选择', plan: '先规划后执行' })
export interface Choice {
  groups?: string[]
  task: WorkOrder
  required: boolean
  keywords: string[]
  fallback: boolean
}
export interface PlanRequest {
  parentRunId?: number
  key: string
  title: string
  goal: string
  mode: keyof typeof modes
  runtime: string
  share: boolean
  maxActions: number
  options: Choice[]
  criteria: string
  limits: string
  lead?: { agentId: number; skillId: number }
  review: boolean
  inspect: boolean
  summarize: boolean
}
export interface Plan extends Pick<
  PlanRequest,
  'lead' | 'review' | 'mode' | 'runtime' | 'maxActions' | 'summarize'
> {
  crew?: import('./boards').Crew
  options: (Choice & { kind: string; agent: string })[]
  round: number
  decisions: number
  phase: string
}
export const plans = {
  runtimes: () => api<Runtime[]>(plansPath + '/runtimes'),
  start: (v: PlanRequest) => api<Board>(plansPath, v),
}
