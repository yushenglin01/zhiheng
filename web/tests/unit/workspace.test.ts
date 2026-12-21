import { beforeEach, describe, test, expect, vi } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useWorkspace } from '../../src/stores/workspace'
import { api } from '../../src/api'
import type { Session } from '../../src/types'
vi.mock('../../src/api', () => ({ api: vi.fn(), setSession: vi.fn() }))
const session: Session = {
  user: {
    id: 1,
    name: '王',
    role: 'admin',
    department: '技术',
    revision: 1,
    login: 'wang',
    active: true,
    mustChange: false,
  },
  csrf: 'token',
}
describe('workspace', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })
  test('account change clears cached documents, sources and pending prompts', async () => {
    const ws = useWorkspace()
    ws.accept(session)
    vi.mocked(api).mockResolvedValueOnce({
      items: [
        { id: 1, currentId: 0 },
        { id: 2, currentId: 54 },
      ],
      aliases: [{ key: 'fixtures', name: 'fixture' }],
    })
    await ws.loadSources()
    ws.members = [session.user]
    ws.question = '未发送的私密问题'
    expect(ws.source?.id).toBe(2)
    expect(ws.selected).toBe(2)
    expect(ws.admin).toBeTruthy()
    ws.accept({ ...session, user: { ...session.user, id: 2, role: 'member' } })
    expect(ws.admin).toBeFalsy()
    expect(ws.manager).toBeFalsy()
    expect(ws.sources).toHaveLength(0)
    expect(ws.aliases).toHaveLength(0)
    expect(ws.members).toHaveLength(0)
    expect(ws.question).toBe('')
  })
  test('password change blocks catalog loading', async () => {
    const ws = useWorkspace()
    ws.accept({ ...session, user: { ...session.user, mustChange: true } })
    await ws.reload()
    expect(api).not.toHaveBeenCalled()
  })
  test('logout clears local state even on request failure', async () => {
    const ws = useWorkspace()
    ws.accept(session)
    vi.mocked(api).mockRejectedValueOnce(new Error('network'))
    await expect(ws.logout()).rejects.toThrow('network')
    expect(ws.user).toBeUndefined()
    expect(sessionStorage.getItem('zh-out')).toBe('1')
  })
})
