export type Role = 'member' | 'manager' | 'admin'
export interface User {
  spaceId?: number
  spaceName?: string
  spaceRole?: string
  id: number
  sso?: boolean
  subject?: string
  provider?: string
  login: string
  name: string
  department: string
  role: Role
  active: boolean
  mustChange: boolean
  revision: number
}
export interface Info {
  oidc?: boolean
  providers?: { code: string; name: string; selfLink: boolean }[]
  hasSession: boolean
  demo: boolean
  publicNetwork?: boolean
  ready: boolean
  version: string
  model: boolean
  weknora: boolean
}
export interface Session {
  setup?: 'initialize' | 'guide' | ''
  user: User
  csrf: string
}
export type Agg = 'count' | 'sum' | 'avg' | 'min' | 'max' | 'distinct' | 'ratio' | 'difference'
export interface Dimension {
  aliases?: string
  key: string
  name: string
  level: Role
}
export interface Metric extends Dimension {
  divisor?: number
  whereField?: string
  whereValue?: string
  agg: Agg
  field: string
  denominator: string
  unit: string
  note: string
}
export interface Spec {
  business?: { topic: string; grain: string; calendar: string; uniqueBy?: string[] }
  audience?: '' | 'admin' | 'selected'
  departments?: string[]
  ownerField?: string
  dateField: string
  deptField: string
  metrics: Metric[]
  dimensions: Dimension[]
}
export const databaseNames = {
  postgres: 'PostgreSQL',
  mysql: 'MySQL',
  mariadb: 'MariaDB',
  clickhouse: 'ClickHouse',
} as const
export type DatabaseKind = keyof typeof databaseNames
export interface Source {
  editable?: boolean
  permissions?: string[]
  id: number
  name: string
  kind: 'csv' | DatabaseKind
  revision: number
  currentId: number
  refreshMinutes: number
  lastReadAt?: string | null
  warnHours?: number
  stopHours?: number
  updatedAt: string
  spec: Spec
  from: string
  to: string
  asOf: string
  rowCount?: number
  latest?: Release
}
export interface Alias {
  kind?: DatabaseKind
  database?: string
  key: string
  name: string
}
export interface Release {
  id: number
  sourceId: number
  phase: 'pending' | 'building' | 'ready' | 'failed'
  kind: string
  detail: string
  startDay: string
  endDay: string
  createdAt: string
  updatedAt: string
}
export interface Column {
  key: string
  name: string
  type: 'date' | 'text' | 'number'
}
export interface Connection {
  name: string
  kind: 'csv' | DatabaseKind
  alias: string
  schema: string
  table: string
  csv: string
  fields: string[]
}
export interface Detail {
  source: Source
  columns: Column[]
  draft: Spec
  history: Release[]
  rowCount: number
  asOf: string
  connection: Connection
}
export interface Preview {
  sample: string[][]
  columns: Column[]
  rows: number
}
export interface Plan {
  sourceId: number
  metrics: string[]
  group: string
  from: string
  to: string
  filterBy: string
  filterValue: string
}
export type Row = Record<string, string | number | null>
export interface Result {
  plan: Plan
  title: string
  sourceName: string
  scope: string
  version: number
  asOf: string
  metrics: Metric[]
  rows: Row[]
  total: Row
  limited: boolean
}
export interface Card {
  id: number
  title: string
  layout: 'chart' | 'totals' | 'table'
  days: number
  version: number
  query?: Plan
}
export interface Chat {
  id: number
  sourceId: number
  title: string
  updatedAt: string
}
export interface Message {
  id: number
  answer: string
  question: string
  createdAt: string
  version: number
}
export interface ResponseItem {
  message: Message
  result?: Result
  plan?: Plan
  conversation?: Chat
}
export interface Report {
  layout?: ReportLayout
  id: number
  name: string
  sourceId: number
  ownerId: number
  days: number
  frequency: 'daily' | 'weekly' | 'monthly'
  windowMode: 'rolling' | 'previous_week' | 'previous_month'
  runDay: number
  scheduled: boolean
  runTime: string
  targets: number[]
  query: Plan
  revision: number
  lastDate: string
}
export interface ReportLayout {
  more: string[] | null
  compare: boolean
}
export interface ReportResult extends Result {
  layout?: ReportLayout
  extra?: Result[]
  previous?: Result[]
  insights?: string[]
  changes?: Record<string, string>
}
export interface Delivery {
  id: number
  name: string
  recipient: string
  userId: number
  day: string
  status: 'queued' | 'running' | 'done' | 'failed' | 'denied'
  detail: string
  updatedAt: string
  attempts: number
}
export interface Doc {
  managed?: boolean
  pageCount?: number
  id: number
  title: string
  body: string
  department: string
  level: Role
  ownerId: number
  revision: number
  updatedAt: string
}
export interface Evidence {
  items: Hit[]
  warning: string
  quotes?: { citation: number; text: string }[] | null
}
export interface Hit {
  page?: number
  paragraph?: number
  match?: 'exact' | 'synonym' | 'vector'
  revision?: number
  id: string
  title: string
  content: string
  source: string
}
export interface Task {
  releaseId?: number
  documentId?: number
  id: number
  ownerId: number
  assigneeId: number
  title: string
  department: string
  stage: 'open' | 'review' | 'returned' | 'approved' | 'canceled'
  revision: number
  body: string
  result: string
  comment: string
  updatedAt: string
}
export interface TaskEvent {
  id: number
  actorId: number
  revision: number
  action: string
  body: string
  createdAt: string
}
export interface Audit {
  hasChange?: boolean
  id: number
  actorId: number
  actorName: string
  action: string
  target: string
  outcome: string
  requestId: string
  createdAt: string
}
