import { uiLabels } from './i18n'
import type { Evidence, Result } from './types'
import type { Choice } from './access'
import { api } from './api'

export interface Definition extends Choice {
  code: string
  note: string
  revision: number
  active: boolean
  builtin: boolean
}
export const kinds = uiLabels({
  data: '指标问数',
  knowledge: '知识检索',
  chat: '文本对话',
  tool: '工具调用',
} as const)
export type Kind = keyof typeof kinds
export interface SkillAsset {
  ref?: string
  digest?: string
  size: number
  mime?: string
  data?: string
}
export interface SkillBundle {
  assets?: Record<string, SkillAsset>
  files?: Record<string, string>
  module?: string
}
export interface Skill extends Definition {
  bundle?: SkillBundle
  kind: Kind
  template: string
  prompt: string
  toolId?: number | null
}
export interface Binding {
  service: string
  remote: string
}
export interface Tool extends Definition, Binding {}
export interface ToolParam {
  type: 'string' | 'number' | 'integer' | 'boolean' | 'array' | 'object'
  label?: string
  required?: boolean
  enum?: string[]
  minimum?: number
  maximum?: number
  items?: ToolParam
  properties?: Record<string, ToolParam>
}
export type ExtensionInfo = {
  workspace?: import('./lab').WorkspacePolicy
  name: string
  version: string
  protocol: 'acp' | 'plugin' | 'web_search' | 'browser' | 'sandbox'
  hosts?: string[]
  runtime: string
  readFiles: boolean
  writeFiles: boolean
}
export type TextFile = { path: string; content: string }
export type Sandbox = { files: TextFile[]; writable: boolean }
export interface Target extends Binding {
  extension?: ExtensionInfo
  transport?: string
  timeout?: number
  keywords?: string[]
  params?: Record<string, ToolParam>
  input: string
  login: string
  department: string
  readOnly: boolean
}
export interface Tuning {
  temperature?: number
  topP?: number
  maxOutput?: number
}
export interface Tariff {
  revision: number
  enabled: boolean
  inputRate: number
  outputRate: number
}
export interface Profile extends Definition {
  selected: string
  tune: Tuning
  provider: string
  fallbacks: string[]
}
export interface Provider {
  health?: { state: string; detail: string; cooldown: number }
  protocol: string
  discover: boolean
  allowedModels: string[] | null
  modalities: string[] | null
  concurrency: number
  contextLimit: number
  outputLimit: number
  price?: { inputFenPerMillion: number; outputFenPerMillion: number }
  tariff?: Tariff
  alias: string
  stream: boolean
  dailyRequests: number
  dailyOutputTokens: number
  failoverTo: string[] | null
  name: string
  chat: boolean
  extract: boolean
}
export type ResourceMode = 'custom' | 'inherit' | 'off'
export interface Bindings {
  models?: number[]
  inheritModel?: boolean
  skills?: ResourceMode
  tools?: ResourceMode
  knowledge?: 'all' | 'off' | 'local' | 'remote' | 'inherit'
  scope?: string
  guides?: { title: string; body: string }[]
}
export interface Defaults {
  modelId: number
  revision: number
  skills: number[]
  knowledge: string
}
export interface Employee extends Definition {
  bindings: Bindings
  extraSkills: number[]
  goal: string
  persona: string
  skillId: number
  modelId: number
  sourceId: number | null
  requiresReview: boolean
  greeting: string
  instruction: string
}
export interface EmployeeSkill {
  discovery?: 'manual' | 'menu' | 'auto'
  guide?: boolean
  extension?: ExtensionInfo
  params?: Record<string, ToolParam>
  attach?: boolean
  canRoute?: boolean
  models?: { id: number; name: string; modalities: string[]; reasoning?: boolean }[]
  canLearn?: boolean
  skillId: number
  skill: string
  kind: Kind
  run: boolean
  available: boolean
  sources: number[]
}
export interface EmployeeTemplate {
  id: number
  name: string
  employee?: Employee
  description?: string
  issues?: string[]
  builtin?: boolean
  remove?: boolean
  createdAt: string
  available: boolean
}
export interface SkillVersion {
  bundle?: SkillBundle
  name: string
  note: string
  template: string
  prompt: string
  active: boolean
  revision: number
  createdAt: string
}
export interface MemoryRef {
  linkId?: number
  id: number
  revision: number
}
export interface Memory extends MemoryRef {
  recalls?: number
  agentId?: number
  lastRecall?: string
  body: string
  kind: 'question' | 'preference'
  pinned: boolean
  expiresAt?: string
}
export interface Selection {
  prompt?: string
  memories: MemoryRef[]
}
export interface EmployeeView extends Employee {
  workspace?: boolean
  canPlan?: boolean
  memory: boolean
  skills: EmployeeSkill[]
  kind: Kind
  skill: string
  model: string
  available: boolean
  run: boolean
  edit: boolean
  remove: boolean
  sources: number[]
}
export interface Options {
  remoteKnowledge?: boolean
  defaults: Defaults
  skills: (Choice & { kind: Kind })[]
  models: (Choice & { chat: boolean; extract: boolean })[]
}
export const states = uiLabels({
  pending: '待审批',
  queued: '排队中',
  running: '执行中',
  succeeded: '已完成',
  failed: '失败',
  denied: '权限变更',
  cancelled: '已取消',
  rejected: '已驳回',
  expired: '已过期',
} as const)
export interface Thread {
  id: number
  title: string
  revision: number
  state: 'open' | 'archive' | 'trash'
  pinned: boolean
  agentId: number
  skillId: number
  sourceId?: number
  overrideId?: number
  updatedAt: string
}
export interface ThreadPage {
  thread: Thread
  items: RunDetail[]
  memories: MemoryRef[]
  more: boolean
}
export interface Upload {
  name: string
  data: string
}
export interface FileItem extends Upload {
  mime: string
  text?: string
  size: number
  digest: string
}
export interface Run {
  artifactKind?: import('./media').Kind
  artifactVoice?: string
  artifactProvider?: string
  artifactId?: number
  artifactError?: string
  factCount?: number
  sharedCount?: number
  personalSkillId?: number
  studyId?: number
  transcriptUntil?: string
  drillGroup?: string
  drillRow?: number
  action?: ExtensionInfo['protocol']
  workspaceReview?: {
    workspace: boolean
    pins?: Record<string, string>
    sha256?: string
    source?: string
    size?: number
    count?: number
    stale?: boolean
  }
  arguments?: string
  threadId?: number
  overrideId?: number
  quoteId?: number
  quoteFragment?: string
  effort?: string
  fileCount?: number
  replacedId?: number
  memoryCount?: number
  id: number
  state: keyof typeof states
  userId: number
  userName?: string
  department?: string
  kind: Kind
  agentName: string
  agentId: number
  agentRevision: number
  skillName: string
  phase?: string
  skillId: number
  switched?: boolean
  serviceAlias?: string
  skillRevision: number
  modelName: string
  modelRevision: number
  sourceId?: number
  version?: number
  previousId?: number
  reviewBy?: number
  reviewedAt?: string
  reason?: string
  input?: string
  execution?: string
  login?: string
  toolName?: string
  toolRevision?: number
  canReview?: boolean
  canReuse?: boolean
  reuseId?: number
  detail?: string
  requestId: string
  createdAt: string
  startedAt?: string
  endedAt?: string
}
export interface Answer {
  brief?: {
    kind: 'heading' | 'title' | 'bullet' | 'paragraph' | 'table' | 'code' | 'quote'
    text?: string
    rows?: string[][]
  }[]
  goalTool?: {
    tool: 'setGoal' | 'addAcceptance' | 'requestCompletion'
    title?: string
    task?: string
    criterion?: string
  }
  context?: { summarized: number; recent: number; reused: boolean }
  route?: { service: string; model: string; count: number }
  files?: TextFile[]
  structured?: unknown
  text: string
  result?: Result
  evidence?: Evidence
}
export interface RuntimeStats {
  recent: RuntimeStats['active']
  checkedAt: string
  days: { day: string; total: number; completed: number; failed: number; switched: number }[]
  services: {
    service: string
    calls: number
    errors: number
    input: number
    output: number
    measured: number
    held: number
    incomplete: number
    inputCount: number
    outputCount: number
    outputQuota: number
    latency: number
    quota: number
    cooldown: number
  }[]
  active: (Pick<
    Run,
    'id' | 'agentId' | 'agentName' | 'skillName' | 'modelName' | 'phase' | 'state' | 'createdAt'
  > & { canStop: boolean; canTrace: boolean })[]
}
export interface RunDetail {
  draft?: string
  run: Run
  question: string
  answer?: Answer
}
export function definition(): Definition {
  return { id: 0, name: '', note: '', active: true, code: '', revision: 0, builtin: false }
}
export function employee(v?: Employee): Employee {
  if (!v)
    return {
      ...definition(),
      skillId: 0,
      extraSkills: [],
      bindings: { skills: 'custom', tools: 'custom', knowledge: 'all' },
      goal: '',
      persona: '',
      modelId: 0,
      sourceId: null,
      requiresReview: false,
      greeting: '',
      instruction: '',
    }
  const {
    id,
    name,
    code,
    note,
    builtin,
    active,
    revision,
    modelId,
    sourceId,
    skillId,
    extraSkills,
    persona,
    goal,
    greeting,
    instruction,
    requiresReview,
  } = v
  return {
    bindings: {
      ...v.bindings,
      models: v.bindings?.models ? [...v.bindings.models] : undefined,
      guides: v.bindings?.guides?.map((g) => ({ ...g })),
    },
    id,
    name,
    code,
    note,
    builtin,
    active,
    revision,
    modelId,
    sourceId,
    skillId,
    extraSkills: [...extraSkills],
    persona,
    goal,
    greeting,
    instruction,
    requiresReview,
  }
}
export const key = () =>
  Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('')
export const waiting = (r: Run) => ['queued', 'pending', 'running'].includes(r.state)
export const tone = (r: Run) =>
  waiting(r) ? 'warn' : r.state === 'succeeded' ? 'positive' : r.state === 'cancelled' ? '' : 'negative'
export const ai = {
  notes: (e: Employee) => api<Memory[]>('/ai/agents/' + e.id + '/memory?skillId=' + e.skillId),
  saveNote: (e: Employee, n: Partial<Memory> & { days: number }) =>
    api<Memory>('/ai/agents/' + e.id + '/memory', { ...n, skillId: e.skillId }),
  deleteNote: (n: Memory) => api('/ai/memory/' + n.id, { revision: n.revision }, 'DELETE'),
  runtime: () => api<RuntimeStats>('/ai/runtime'),
  stop: (id: number, reason: string) => api('/ai/runtime/' + id + '/stop', { reason }),
  templates: () => api<EmployeeTemplate[]>('/ai/templates'),
  library: () => api<EmployeeTemplate[]>('/ai/library'),
  defaults: (d: Defaults) => api<{ changed: number }>('/ai/defaults', d, 'PUT'),
  snapshot: (v: Employee, name: string, shared = false, description = '', includeGuides = false) =>
    api('/ai/agents/' + v.id + '/template', {
      name,
      revision: v.revision,
      shared,
      description,
      includeGuides,
    }),
  deleteTemplate: (id: number) => api('/ai/templates/' + id, {}, 'DELETE'),
  preview: (content: string) => api<Skill>('/ai/skills/preview', { content }),
  package: (id: number) => api<{ content: string }>('/ai/skills/' + id + '/package'),
  versions: (id: number) => api<SkillVersion[]>('/ai/skills/' + id + '/versions'),
  models: () => api<{ items: Profile[]; providers: Provider[] }>('/ai/models'),
  tools: () =>
    api<{ items: Tool[]; targets: Target[]; bridge: boolean; verificationKeys: Record<string, string> }>(
      '/ai/tools',
    ),
  toolOptions: () => api<Choice[]>('/ai/tool-options'),
  test: (id: number, kind = 'models') => api<{ elapsedMs: number }>('/ai/' + kind + '/' + id + '/test', {}),
  skills: () => api<Skill[]>('/ai/skills'),
  agents: () => api<{ items: EmployeeView[]; create: boolean }>('/ai/agents'),
  options: () => api<Options>('/ai/options'),
  save: <T extends Definition>(kind: string, item: T) =>
    api<T>('/ai/' + kind + (item.id ? '/' + item.id : ''), item, item.id ? 'PUT' : 'POST'),
  remove: (kind: string, item: Definition) =>
    api('/ai/' + kind + '/' + item.id, { revision: item.revision }, 'DELETE'),
  start: (
    agent: number,
    params: {
      creation?: import('./media').Creation
      key: string
      threadId?: number
      quoteId?: number
      quoteFragment?: string
      reuseFiles?: boolean
      changeModel?: boolean
      effort?: string
      replaceId?: number
      overrideId?: number
      arguments?: Record<string, unknown>
      files?: Upload[]
      consent?: boolean
      routeFiles?: boolean
      routeModelId?: number
      memories?: MemoryRef[]
      skillId?: number
      sourceId?: number
      question: string
      previousId?: number
    },
  ) => api<Run>('/ai/agents/' + agent + '/run', params),
  exportAnswer: (id: number, format: string) =>
    api<Blob>('/ai/runs/' + id + '/export?format=' + encodeURIComponent(format), undefined, 'GET', true),
  detail: (id: number) => api<RunDetail>('/ai/runs/' + id),
  cancel: (id: number) => api('/ai/runs/' + id + '/cancel', {}),
  runs: (q = '') => api<Run[]>('/ai/runs' + q),
  reviews: () => api<Run[]>('/ai/reviews'),
  decide: (
    id: number,
    decision: 'approve' | 'reject',
    reason: string,
    reuse?: { scope: string; minutes: number; count: number },
  ) => api('/ai/reviews/' + id, { decision, reason, reuse }),
}
