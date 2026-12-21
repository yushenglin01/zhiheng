import { beforeEach, describe, test, expect, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { useWorkspace } from '../../src/stores/workspace'
import { createAppRouter } from '../../src/router'
import { clone, toggleCode, departmentTree, draftRole, type Department } from '../../src/access'

vi.mock('../../src/api', () => ({ api: vi.fn(), setSession: vi.fn() }))

describe('access', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })
  test('transitive grant dependencies are visible, removal prunes dependent actions', () => {
    const graph = { export: ['query'], submit: ['export', 'create'], create: ['query'], view: ['query'] }
    const original = ['status']
    const added = toggleCode(original, 'submit', true, graph)
    expect(original).toEqual(['status'])
    expect(new Set(added)).toEqual(new Set(['status', 'query', 'submit', 'export', 'create']))
    expect(toggleCode(added, 'query', false, graph)).toEqual(['status'])
    expect(toggleCode(added, 'export', false, graph).sort()).toEqual(['create', 'query', 'status'])
  })
  test('a cloned role cannot broaden the original selected resources', () => {
    const original = draftRole()
    original.grant.selected = true
    original.grant.sources = [{ id: 1, metrics: [], dimensions: null }]
    const next = clone(original)
    next.grant.sources![0].metrics = null
    expect(original.grant.sources[0].metrics).toEqual([])
  })
  test('department order is stable even if a child is returned first', () => {
    const node = (id: number, parentId: number | null): Department => ({
      id,
      parentId,
      name: String(id),
      key: 'key' + id,
      count: 0,
      revision: 1,
      active: true,
      sort: 0,
    })
    const tree = departmentTree([node(3, 2), node(2, 1), node(4, null), node(1, null), node(5, 5)])
    expect(tree.map((v) => [v.id, v.depth])).toEqual([
      [4, 0],
      [1, 0],
      [2, 1],
      [3, 2],
    ])
  })
  test('server menu metadata can only activate authorized local pages; logout removes routes', () => {
    const ws = useWorkspace()
    const router = createAppRouter(ws)
    const p = {
      key: 'roles',
      name: '角色管理',
      path: '/roles',
      permission: 'system:role:view',
      actions: null,
    }
    ws.access = {
      codes: [p.permission],
      roles: ['ops'],
      menus: [],
      pages: [
        p,
        { ...p, key: '__proto__', path: '/__proto__' },
        { ...p, key: 'people', path: '//test.local' },
        { ...p, key: 'audit', path: '/audit', permission: 'system:audit:view' },
      ],
      site: { title: '知衡', notice: '', help: '', revision: 0 },
    }
    expect(router.hasRoute('roles')).toBeTruthy()
    for (const key of ['__proto__', 'people', 'audit']) expect(router.hasRoute(key)).toBeFalsy()
    ws.clear()
    expect(router.hasRoute('roles')).toBeFalsy()
    expect(ws.can(p.permission)).toBeFalsy()
  })
})
