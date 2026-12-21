import { uiLabels } from './i18n'
import type { Role, User, Dimension } from './types'
import { api } from './api'
export interface Permission {
  code: string
  title: string
  requires?: string[]
}
export interface PageDef {
  key: string
  path: string
  name: string
  permission: string
  actions: Permission[] | null
}
export interface MenuEntry {
  id: number
  parentId: number | null
  page: string | null
  name: string
  icon: string
  sort: number
  visible: boolean
  revision: number
}
export interface Site {
  title: string
  notice: string
  help: string
  revision: number
}
export interface AccessSet {
  features?: { chatCreation: boolean; designAssistant: boolean }
  codes: string[]
  roles: string[]
  menus: MenuEntry[]
  pages: PageDef[]
  site: Site
}
export interface Organization {
  id: number
  name: string
  active: boolean
  sort: number
  revision: number
  count: number
}
export interface Department extends Organization {
  key: string
  parentId: number | null
}
export interface Position extends Organization {
  code: string
}
export interface Choice {
  id: number
  name: string
}
export interface SourceOption extends Choice {
  metrics: Dimension[]
  dimensions: Dimension[]
}
export interface Catalog {
  pages: PageDef[]
  dependencies: Record<string, string[]>
  sources: SourceOption[]
  documents: Choice[]
  agents: Choice[]
}
export const scopes = uiLabels({
  department: '本部门',
  tree: '本部门及下级',
  selected: '指定部门',
  self: '仅本人',
  all: '全部授权部门',
} as const)
export type Scope = keyof typeof scopes
export interface SourceRule {
  id: number
  metrics: string[] | null
  dimensions: string[] | null
}
export interface Limits {
  selected: boolean
  sources: SourceRule[] | null
  documents: number[] | null
  agents: number[] | null
}
export interface Grant extends Limits {
  codes: string[]
  scope: Scope
  clearance: Role
  departments: string[] | null
  code?: string
}
export interface RoleEntry {
  delegable?: boolean
  id: number
  code: string
  name: string
  note: string
  active: boolean
  builtin: boolean
  revision: number
  grant: Grant
  count: number
}
export interface Member extends User {
  roleIds: number[]
  positionIds: number[]
  limits: Limits
  archived: boolean
}
export interface Effective {
  user: User
  codes: string[]
  grants: Grant[]
  limits?: Limits
  reason?: string
  sources: (SourceOption & { action: string })[]
}
export interface TimeSession extends Choice {
  login: string
  department: string
  last: string
  expires: string
  count: number
}
export function emptyLimits(): Limits {
  return { selected: false, sources: null, documents: null, agents: null }
}
export function clone<T>(obj: T): T {
  return JSON.parse(JSON.stringify(obj)) as T
}
export function draftRole(): RoleEntry {
  return {
    id: 0,
    name: '',
    note: '',
    active: true,
    builtin: false,
    revision: 0,
    count: 0,
    code: '',
    grant: { scope: 'department', clearance: 'member', departments: null, codes: [], ...emptyLimits() },
  }
}
export function toggleCode(
  list: string[],
  key: string,
  checked: boolean,
  dependencies: Record<string, string[]>,
) {
  const next = new Set(list)
  const add = (k: string) => {
    if (next.has(k)) return
    next.add(k)
    for (const dep of dependencies[k] ?? []) add(dep)
  }
  if (checked) add(key)
  else {
    next.delete(key)
    let changed = true
    while (changed) {
      changed = false
      for (const k of next) {
        if (dependencies[k]?.some((dep) => !next.has(dep))) {
          next.delete(k)
          changed = true
        }
      }
    }
  }
  return Array.from(next)
}
export function departmentTree(rows: Department[]) {
  const result: Array<Department & { depth: number }> = []
  const seen = new Set<number>()
  function walk(parent: number | null, depth = 0) {
    for (const d of rows) {
      if (d.parentId === parent && !seen.has(d.id)) {
        seen.add(d.id)
        result.push({ ...d, depth })
        walk(d.id, depth + 1)
      }
    }
  }
  walk(null)
  return result
}
export function displayScopes(grants: Grant[]) {
  return Array.from(new Set(grants.map((g) => scopes[g.scope]))).join('、')
}
export const system = {
  access: () => api<AccessSet>('/access'),
  catalog: () => api<Catalog>('/system/catalog'),
  roles: () => api<RoleEntry[]>('/system/roles'),
  departments: () => api<Department[]>('/system/departments'),
  positions: () => api<Position[]>('/system/positions'),
  menus: () => api<MenuEntry[]>('/system/menus'),
  users: () => api<Member[]>('/users'),
  effective: (id: number) => api<Effective>('/system/effective/' + id),
  archive: (u: Member) =>
    api('/system/users/' + u.id + '/archive', { revision: u.revision, restore: !u.archived }),
  sessions: () => api<TimeSession[]>('/system/sessions'),
  revoke: (id: number) => api('/system/sessions/' + id, {}, 'DELETE'),
  site: () => api<Site>('/system/settings'),
  updateSite: (site: Site) => api<Site>('/system/settings', site, 'PUT'),
  save: <T extends { id: number }>(path: string, data: T) =>
    api<T>(
      (path === 'users' ? '/' : '/system/') + path + (data.id ? '/' + data.id : ''),
      data,
      data.id ? 'PUT' : 'POST',
    ),
  remove: (path: string, item: { id: number; revision: number }) =>
    api('/system/' + path + '/' + item.id, { revision: item.revision }, 'DELETE'),
}
