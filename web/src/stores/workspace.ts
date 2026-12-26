import { ui } from '../i18n'
import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import { system, type AccessSet } from '../access'
import type { Info, Source, Alias, Session, User } from '../types'
import { api, setSession } from '../api'
import { isBusy } from '../utils'
export const useWorkspace = defineStore('workspace', () => {
  const user = ref<User>(),
    info = ref<Info>(),
    sources = ref<Source[]>([]),
    aliases = ref<Alias[]>([])
  const setup = ref<Session['setup']>('')
  const question = ref('')
  const attention = ref(0)
  let readVersion = 0
  function setAttention(count: number) {
    readVersion++
    attention.value = count
  }
  async function refreshAttention() {
    if (!['bi:card:view', 'bi:report:view', 'bi:query:execute'].every((code) => can(code))) {
      setAttention(0)
      return
    }
    const version = ++readVersion
    try {
      const value = await api<{ count: number }>('/monitors?attention=1')
      if (version === readVersion) attention.value = value.count
    } catch {
      if (version === readVersion) attention.value = 0
    }
  }
  const access = ref<AccessSet>()
  const codeSet = computed(() => new Set(access.value?.codes))
  function can(...codes: string[]) {
    return codes.some((code) => codeSet.value.has(code))
  }
  const home = computed(() => access.value?.pages[0]?.path ?? '/')
  const scopeLabel = computed(() =>
    admin.value
      ? ui('全部部门')
      : access.value?.roles.some((c) => !['member', 'manager'].includes(c))
        ? ui('按授权范围')
        : user.value?.department,
  )
  async function loadAccess() {
    access.value = await system.access()
  }
  const selected = ref(0),
    members = ref<User[]>([])
  const admin = computed(() => user.value?.role === 'admin'),
    manager = computed(() => user.value?.role !== 'member' && !!user.value)
  const live = computed(() =>
      sources.value.filter((s) => s.currentId > 0 && (!s.spec || s.spec.metrics.length > 0)),
    ),
    source = computed(() => live.value.find((v) => v.id === selected.value) || live.value[0])
  const publishing = computed(() => sources.value.some((s) => isBusy(s.latest?.phase)))
  function clear() {
    setAttention(0)
    setup.value = ''
    question.value = ''
    setSession('')
    access.value = undefined
    user.value = undefined
    sources.value = []
    aliases.value = []
    members.value = []
    selected.value = 0
  }
  function accept(session: Session) {
    clear()
    setSession(session.csrf)
    user.value = session.user
    setup.value = session.setup || ''
  }
  async function loadSources() {
    const data = await api<{ items: Source[]; aliases: Alias[] }>('/sources')
    sources.value = data.items
    aliases.value = data.aliases
    if (!live.value.some((v) => v.id === selected.value)) selected.value = live.value[0]?.id || 0
  }
  async function loadPeople() {
    members.value = await api<User[]>('/users')
  }
  function person(id: number) {
    return members.value.find((u) => u.id === id)?.name || '成员 #' + id
  }
  async function reload() {
    if (!user.value || user.value.mustChange) return
    await loadAccess()
    void refreshAttention()
    await Promise.all([
      can('bi:query:execute', 'data:source:view', 'data:metric:view') ? loadSources() : undefined,
      can('system:user:view', 'system:policy:preview', 'task:task:view', 'bi:report:view')
        ? loadPeople()
        : undefined,
    ])
  }
  async function login(login: string, password = '', demo = false) {
    accept(await api<Session>('/login', { login, password, demo }))
    sessionStorage.removeItem('zh-out')
    await reload()
  }
  async function logout() {
    try {
      await api('/logout', {})
    } finally {
      clear()
      sessionStorage.setItem('zh-out', '1')
    }
  }
  return {
    attention,
    setAttention,
    access,
    setup,
    can,
    home,
    scopeLabel,
    loadAccess,
    question,
    user,
    info,
    sources,
    aliases,
    selected,
    members,
    admin,
    manager,
    live,
    source,
    publishing,
    clear,
    accept,
    loadSources,
    loadPeople,
    person,
    reload,
    login,
    logout,
  }
})
