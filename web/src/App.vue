<script setup lang="ts">
import { language } from './appearance'
import { ui, siteTitle } from './i18n'

import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import {
  LayoutDashboard,
  PanelsTopLeft,
  MessageCircleMore,
  MessagesSquare,
  PanelsRightBottom,
  FilePenLine,
  ChartNoAxesCombined,
  BookOpen,
  Target,
  Route,
  Unplug,
  GalleryVerticalEnd,
  Zap,
  CalendarClock,
  SquareCheckBig,
  Database,
  Layers3,
  UsersRound,
  ScrollText,
  Activity,
  PanelLeft,
  Bell,
  ChevronDown,
  ChevronRight,
  LogOut,
  Search,
  KeyRound,
  Check,
  CircleHelp,
  ShieldCheck,
  Command,
  Building2,
  Menu,
  LoaderCircle,
  X,
} from '@lucide/vue'
import {
  Shield,
  FolderTree,
  Network,
  BriefcaseBusiness,
  Key,
  Monitor,
  LogIn,
  Settings2,
  Star,
  Bot,
  Workflow,
  Wrench,
  Grid2x2,
  Folder,
  ChevronUp,
  Megaphone,
  Cpu,
  Blocks,
  ClipboardCheck,
  History,
} from '@lucide/vue'
import type { Component } from 'vue'
import type { Info, Session } from './types'
import { useWorkspace } from './stores/workspace'
import { api, ApiError, notifyError, message, enterSpace, forgetSpace, inWorkspace } from './api'
import { roles, loginRoles } from './utils'
import Modal from './components/Modal.vue'
import Appearance from './components/Appearance.vue'
import PasswordForm from './components/PasswordForm.vue'
import { defineAsyncComponent } from 'vue'
const SetupGuide = defineAsyncComponent(() => import('./components/SetupGuide.vue'))
const Identities = defineAsyncComponent(() => import('./components/Identities.vue'))
const Spaces = defineAsyncComponent(() => import('./components/Spaces.vue'))
const ws = useWorkspace(),
  router = useRouter(),
  route = useRoute()
const boot = ref(true),
  bootErr = ref(''),
  busy = ref(false),
  account = ref(false),
  compact = ref(false),
  mobile = ref(false),
  overlay = ref(''),
  keywords = ref('')
const name = ref('admin'),
  password = ref(''),
  issue = ref('')
const icons: Record<string, Component> = {
  overview: LayoutDashboard,
  ask: MessageCircleMore,
  explore: ChartNoAxesCombined,
  cards: PanelsTopLeft,
  reports: CalendarClock,
  knowledge: BookOpen,
  tasks: SquareCheckBig,
  sources: Database,
  metrics: Layers3,
  agents: Bot,
  goals: Target,
  plans: Route,
  developer: Unplug,
  content: FilePenLine,
  media: GalleryVerticalEnd,
  teams: Network,
  triggers: Zap,
  channels: MessagesSquare,
  embeds: PanelsRightBottom,
  workflows: Workflow,
  runs: History,
  runtime: Activity,
  reviews: ClipboardCheck,
  models: Cpu,
  skills: Blocks,
  people: UsersRound,
  operations: Activity,
  audit: ScrollText,
  roles: Shield,
  menus: FolderTree,
  departments: Network,
  positions: BriefcaseBusiness,
  policies: Key,
  sessions: Monitor,
  logins: LogIn,
  settings: Settings2,
  home: LayoutDashboard,
  chart: ChartNoAxesCombined,
  folder: Folder,
  star: Star,
  book: BookOpen,
  database: Database,
  shield: Shield,
  users: UsersRound,
  grid: Grid2x2,
  bot: Bot,
  tools: Wrench,
}
const navigation = ref<HTMLElement>()
const collapsed = ref<number[]>([])
const visible = computed(() => {
  const menus = ws.access?.menus ?? []
  return menus
    .filter((g) => !g.page && g.visible)
    .map((g) => ({
      id: g.id,
      name: ['工作空间', '数据管理', '智能中心', '系统管理'].includes(g.name) ? ui(g.name) : g.name,
      items: menus
        .filter((m) => m.visible && m.parentId === g.id && m.page)
        .flatMap((m) => {
          const p = ws.access?.pages.find((p) => p.key === m.page)
          return p
            ? [
                {
                  to: p.path,
                  title: m.name === p.name ? ui(p.name) : m.name,
                  icon: icons[m.icon] || icons[p.key] || Folder,
                },
              ]
            : []
        }),
    }))
    .filter((s) => s.items.length)
})
const guideLinks = computed(() => {
  const items = visible.value.flatMap((group) => group.items)
  return [
    {
      title: '协作与创作',
      hint: '团队用于分工复核，持续目标会保留进度。稿件由另一人复核后在内网专栏发布。',
      paths: ['/teams', '/goals', '/plans', '/triggers', '/media', '/content'],
    },
    {
      title: '内网应用接入',
      hint: '个人令牌、私聊和门户授权使用当前空间的权限。可以在相应入口撤销。',
      paths: ['/developer', '/channels', '/embeds'],
    },
  ]
    .map((group) => ({ ...group, links: items.filter((i) => group.paths.includes(i.to)) }))
    .filter((group) => group.links.length)
})
const section = computed(() => visible.value.find((s) => s.items.some((i) => i.to === route.path)))
const currentTitle = computed(
  () =>
    section.value?.items.find((i) => i.to === route.path)?.title ?? ui(String(route.meta.title ?? '工作区')),
)
function fold(id: number) {
  collapsed.value = collapsed.value.includes(id)
    ? collapsed.value.filter((i) => i !== id)
    : [...collapsed.value, id]
}
const match = computed(() =>
  visible.value
    .flatMap((s) => s.items)
    .filter((i) => i.title.toLowerCase().includes(keywords.value.trim().toLowerCase())),
)
function signedOut() {
  forgetSpace()
  sessionStorage.setItem('zh-out', '1')
  ws.clear()
  account.value = false
  mobile.value = false
  overlay.value = ''
}
function openSetup() {
  account.value = false
  overlay.value = 'setup'
}
function remindSetup() {
  if (
    !overlay.value &&
    ws.setup === 'guide' &&
    ws.admin &&
    !ws.user?.mustChange &&
    ws.can('system:setting:view')
  )
    openSetup()
}
async function start() {
  boot.value = true
  bootErr.value = ''
  try {
    ws.info = await api<Info>('/info')
    const loginResult = new URLSearchParams(window.location.search).get('sso')
    if (loginResult === 'confirm') {
      history.replaceState(history.state, '', '/' + window.location.hash)
      overlay.value = 'identities'
    }
    if (loginResult === 'denied') {
      issue.value = ui('企业登录未成功，请核对账号绑定或重新登录。')
      history.replaceState(history.state, '', '/' + window.location.hash)
    }
    if (ws.info.hasSession) {
      try {
        ws.accept(await api<Session>('/me'))
        await ws.reload()
        if (route.path === '/') remindSetup()
      } catch (e) {
        if (!(e instanceof ApiError && e.status === 401)) throw e
      }
    } else if (ws.info.demo && !sessionStorage.getItem('zh-out')) await ws.login('admin', '', true)
  } catch (e) {
    bootErr.value = message(e)
  } finally {
    boot.value = false
  }
}
async function login(id?: string) {
  if (busy.value) return
  busy.value = true
  issue.value = ''
  account.value = false
  try {
    const entry = !ws.user && ['/ask', '/agents'].includes(route.path) ? route.path : ''
    await ws.login(id || name.value, password.value, !!id)
    password.value = ''
    const granted = ws.access?.pages.some((p) => p.path === entry && ws.can(p.permission))
    await router.replace(granted ? entry : ws.home)
    remindSetup()
  } catch (e) {
    issue.value = message(e)
    if (ws.user) notifyError(e)
  } finally {
    busy.value = false
  }
}
async function enterpriseLogin(provider: string) {
  if (busy.value) return
  busy.value = true
  issue.value = ''
  try {
    const response = await api<{ url: string }>('/sso/start', { provider })
    window.location.assign(response.url)
  } catch (e) {
    issue.value = message(e)
    busy.value = false
  }
}
function keys(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    account.value = false
    mobile.value = false
  }
  if (
    (e.metaKey || e.ctrlKey) &&
    e.key.toLowerCase() === 'k' &&
    ws.user &&
    !document.querySelector('dialog[open]')
  ) {
    e.preventDefault()
    openSearch()
  }
}
function openSearch() {
  keywords.value = ''
  overlay.value = 'search'
  account.value = false
}
function navigate(path: string) {
  overlay.value = ''
  router.push(path)
}
function submitSearch() {
  if (match.value[0]) navigate(match.value[0].to)
  else if (keywords.value.trim() && ws.can('bi:ask:execute')) {
    overlay.value = ''
    ws.question = keywords.value
    router.push('/ask')
  }
}
let poll: number,
  lastReload = Date.now(),
  refreshing = false
function visibility() {
  lastReload = 0
  void refresh()
}
async function refresh() {
  if (refreshing || !ws.user || ws.user.mustChange || document.hidden) return
  refreshing = true
  try {
    const p = await api<Session>('/me')
    if (ws.user?.id !== p.user.id || ws.user?.revision !== p.user.revision) {
      signedOut()
      return
    }
    if (Date.now() - lastReload >= 30000) {
      await ws.reload()
      lastReload = Date.now()
    } else if (
      (ws.publishing || !ws.live.length) &&
      ws.can('bi:query:execute', 'data:source:view', 'data:metric:view')
    )
      await ws.loadSources()
  } catch (e) {
    if (e instanceof ApiError && e.status === 401) signedOut()
  } finally {
    refreshing = false
  }
}
onMounted(async () => {
  window.addEventListener('keydown', keys)
  await start()
  window.addEventListener('zh:signedout', signedOut)
  document.addEventListener('visibilitychange', visibility)
  poll = window.setInterval(refresh, 5000)
})
onUnmounted(() => {
  window.removeEventListener('keydown', keys)
  window.removeEventListener('zh:signedout', signedOut)
  document.removeEventListener('visibilitychange', visibility)
  clearInterval(poll)
})
watch(
  () => route.path,
  () => {
    if (section.value) collapsed.value = collapsed.value.filter((n) => n !== section.value?.id)
    mobile.value = false
    account.value = false
  },
)
// Deep links and search can select a page below the fold. Scroll only
// the navigation panel and leave the working area and keyboard focus alone.
watch(
  [navigation, () => route.path, mobile, compact, () => section.value?.id],
  () => {
    const nav = navigation.value
    const item = nav?.querySelector<HTMLElement>('a.active')
    if (!nav || !item) return
    const bounds = nav.getBoundingClientRect()
    const current = item.getBoundingClientRect()
    if (current.top < bounds.top || current.bottom > bounds.bottom) {
      nav.scrollTop += current.top - bounds.top - (nav.clientHeight - current.height) / 2
    }
  },
  { flush: 'post' },
)
</script>
<template>
  <div v-if="boot || bootErr || !ws.user || ws.user.mustChange" class="login-bg">
    <div v-if="boot" class="brand">
      <img src="/mark.svg" alt="" />
      {{ ui('知衡') }}
      <LoaderCircle class="spin" />
    </div>
    <div v-else class="login-box stack">
      <Appearance />
      <div class="brand">
        <img src="/mark.svg" alt="" />
        <span>
          {{ siteTitle(ws.access?.site.title) }}
          <em v-if="language === 'zh-CN' && (!ws.access || ws.access.site.title === '知衡')">ZhiHeng</em>
        </span>
      </div>
      <template v-if="bootErr">
        <p role="alert">{{ bootErr }}</p>
        <button v-if="inWorkspace()" @click="enterSpace(0)">{{ ui('返回默认空间') }}</button>
        <button class="primary" @click="start">{{ ui('重新连接') }}</button>
      </template>
      <template v-else-if="ws.user?.mustChange">
        <h1>{{ ws.setup === 'initialize' ? ui('初始化工作台') : ui('首次登录，请设置新密码') }}</h1>
        <PasswordForm :initial="ws.setup === 'initialize'" />
        <button @click="ws.logout()">{{ ui('退出登录') }}</button>
      </template>
      <template v-else>
        <h1>{{ ui('登录数据工作台') }}</h1>
        <small v-if="ws.info?.publicNetwork">
          {{ ui('公网部署，已授权的服务可能在外部处理数据。') }}
        </small>
        <button
          v-for="p in ws.info?.providers"
          :key="p.code"
          :disabled="busy"
          class="secondary"
          @click="enterpriseLogin(p.code)"
        >
          <Building2 />
          {{ p.code === 'default' && p.name === '企业身份' ? ui('企业单点登录') : p.name + ui('登录') }}
        </button>
        <form class="stack" @submit.prevent="login()">
          <label>
            {{ ui('账号') }}
            <input v-model.trim="name" autocomplete="username" required />
          </label>
          <label>
            {{ ui('密码') }}
            <input v-model="password" type="password" autocomplete="current-password" required />
          </label>
          <div v-if="issue" class="alert bad" role="alert">{{ issue }}</div>
          <button class="primary" :disabled="busy">{{ ui('登录') }}</button>
        </form>
        <div v-if="ws.info?.demo" class="stack tight">
          <small>{{ ui('或选择演示身份') }}</small>
          <button v-for="u in loginRoles" :key="u[0]" :disabled="busy" @click="login(u[0])">
            {{ u[0] === 'admin' ? ui(u[1]) : u[1] }}
            <small>{{ ui(u[2]) }}</small>
          </button>
        </div>
      </template>
    </div>
  </div>
  <div v-else :class="['shell', { compact, mobile }]">
    <button v-if="mobile" class="scrim" :aria-label="ui('关闭导航')" @click="mobile = false"></button>
    <aside class="sidebar">
      <RouterLink :to="ws.home" class="brand">
        <img src="/mark.svg" alt="" />
        <span>
          {{ siteTitle(ws.access?.site.title) }}
          <em v-if="language === 'zh-CN' && (!ws.access || ws.access.site.title === '知衡')">ZhiHeng</em>
        </span>
      </RouterLink>
      <nav ref="navigation" :aria-label="ui('主导航')">
        <section v-for="group in visible" :key="group.id" class="nav-group">
          <button
            class="nav-label group-toggle"
            :aria-expanded="!collapsed.includes(group.id)"
            @click="fold(group.id)"
          >
            {{ group.name }}
            <ChevronDown v-if="collapsed.includes(group.id)" />
            <ChevronUp v-else />
          </button>
          <RouterLink
            v-for="item in group.items"
            v-show="compact || !collapsed.includes(group.id)"
            :key="item.to"
            :to="item.to"
            :class="['nav-link', { active: route.path === item.to }]"
            :aria-label="item.title"
            :title="compact ? item.title : ''"
          >
            <component :is="item.icon" />
            <span>{{ item.title }}</span>
            <i v-if="item.to === '/ask'" class="new-ai">AI</i>
          </RouterLink>
        </section>
      </nav>
      <div class="side-tail">
        <button class="nav-link" :aria-label="ui('使用指南')" @click="overlay = 'help'">
          <CircleHelp />
          <span>{{ ui('使用指南') }}</span>
        </button>
        <button class="workspace switcher" :aria-label="ui('管理和切换工作空间')" @click="overlay = 'spaces'">
          <div class="org-icon"><Building2 /></div>
          <div>
            <strong>{{ ws.user.spaceName || (ws.info?.demo ? ui('星河互动') : ui('默认空间')) }}</strong>
            <small>
              {{
                ws.user.spaceId
                  ? ui('空间 ') + ws.user.spaceId
                  : ws.info?.demo
                    ? ui('演示空间')
                    : ws.info?.publicNetwork
                      ? ui('公网部署')
                      : ui('内网部署')
              }}
              · v{{ ws.info?.version }}
            </small>
          </div>
          <ChevronDown />
        </button>
      </div>
    </aside>
    <section class="app-body">
      <header class="topbar">
        <div class="row">
          <button
            class="icon desktop"
            :aria-label="compact ? ui('展开侧栏') : ui('收起侧栏')"
            @click="compact = !compact"
          >
            <PanelLeft />
          </button>
          <button :aria-label="ui('打开导航')" class="icon mobile-only" @click="mobile = true">
            <Menu />
          </button>
          <span class="crumb">{{ section?.name || ui('工作区') }}</span>
          <ChevronRight class="crumb chevron" />
          <b>{{ currentTitle }}</b>
        </div>
        <div class="row">
          <button class="search-btn" :aria-label="ui('搜索功能')" @click="openSearch">
            <Search />
            <span>{{ ui('搜索功能或问数') }}</span>
            <kbd>
              <Command />
              K
            </kbd>
          </button>
          <button
            v-if="ws.can('bi:report:view')"
            class="icon report-bell"
            :aria-label="ui('报表收件箱')"
            :title="ws.attention ? ui('{0} 条待关注', ws.attention) : ui('报表收件箱')"
            @click="router.push('/reports?tab=inbox')"
          >
            <Bell />
            <span v-if="ws.attention" class="badge" role="status">{{ ws.attention>99?'99+':ws.attention }}</span>
          </button>
          <i class="sep"></i>
          <button
            class="account-button"
            :aria-label="ws.user.name"
            :aria-expanded="account"
            @click="account = !account"
          >
            <span class="avatar">{{ ws.user.login === 'admin' ? ui('管') : ws.user.name[0] }}</span>
            <span>{{ ws.user.name }}</span>
            <ChevronDown />
          </button>
        </div>
        <template v-if="account">
          <button :aria-label="ui('关闭账号菜单')" class="account-scrim" @click="account = false"></button>
          <div class="account-pop panel">
            <div class="row spread">
              <b>{{ ws.user.name }}</b>
              <span class="tag">
                {{
                  ws.access?.roles.some((c) => !['admin', 'manager', 'member'].includes(c))
                    ? ws.access.roles.length + ui(' 个角色')
                    : roles[ws.user.role]
                }}
              </span>
            </div>
            <small>{{ ws.user.department }} · {{ ws.user.login }}</small>
            <hr />
            <Appearance />
            <template v-if="ws.info?.demo">
              <hr />
              <small>{{ ui('切换演示身份') }}</small>
              <button v-for="u in loginRoles" :key="u[0]" :disabled="busy" @click="login(u[0])">
                <span>{{ u[0] === 'admin' ? ui(u[1]) : u[1] }}</span>
                <small>{{ ui(u[2]) }}</small>
                <Check v-if="u[0] === ws.user.login" />
              </button>
            </template>
            <hr />
            <button
              v-if="ws.admin && !ws.user.sso && !inWorkspace() && ws.can('system:setting:view')"
              @click="openSetup"
            >
              <Check />
              {{ ui('配置引导') }}
            </button>
            <button
              v-if="!ws.info?.demo && !ws.user.sso && ws.info?.oidc && !inWorkspace()"
              @click="
                () => {
                  account = false
                  overlay = 'identities'
                }
              "
            >
              <Building2 />
              {{ ui('企业身份绑定') }}
            </button>
            <button
              v-if="!ws.info?.demo && !ws.user.sso"
              @click="
                () => {
                  account = false
                  overlay = 'password'
                }
              "
            >
              <KeyRound />
              {{ ui('修改密码') }}
            </button>
            <button
              @click="
                () => {
                  account = false
                  ws.logout().catch(notifyError)
                }
              "
            >
              <LogOut />
              {{ ui('退出登录') }}
            </button>
          </div>
        </template>
      </header>
      <main>
        <div v-if="ws.access?.site.notice" class="sys-notice">
          <Megaphone />
          {{ ws.access.site.notice }}
        </div>
        <RouterView v-if="ws.can(String(route.meta.code))" :key="ws.user.id + '-' + route.path" />
        <section v-else-if="ws.access && !ws.access.pages.length" class="panel pad stack">
          <h2>{{ ui('暂无可访问页面') }}</h2>
          <p>{{ ui('请联系管理员分配角色，或通过右上角退出账号。') }}</p>
        </section>
        <LoaderCircle v-else class="spin" />
      </main>
    </section>
    <SetupGuide
      v-if="overlay === 'setup' && ws.admin && !ws.user.sso && !inWorkspace()"
      @close="overlay = ''"
    />
    <Identities v-if="overlay === 'identities' && !ws.user.sso && !inWorkspace()" @close="overlay = ''" />
    <Spaces v-if="overlay === 'spaces'" @close="overlay = ''" />
    <Modal v-if="overlay === 'password'" :title="ui('修改密码')" @close="overlay = ''">
      <PasswordForm @done="overlay = ''" />
    </Modal>
    <Modal v-if="overlay === 'help'" :title="ui('使用指南')" @close="overlay = ''">
      <div class="stack guide">
        <div class="row">
          <ShieldCheck />
          <strong>{{ ui('当前可见范围') }}</strong>
          <span class="tag positive">{{ ws.scopeLabel }}</span>
        </div>
        <p v-if="ws.info?.demo">
          {{ ui('这里展示的是合成投放数据。通过右上角的账号菜单切换部门与角色，检查同一问题的不同结果。') }}
        </p>
        <p v-if="ws.access?.site.help">{{ ws.access.site.help }}</p>
        <template v-if="ws.can('data:source:view')">
          <h3>{{ ui('准备数据') }}</h3>
          <p>
            {{
              ui(
                '管理员在「数据源」选择 PostgreSQL、MySQL、MariaDB 或 ClickHouse 只读视图，或上传 UTF-8 CSV，再到「指标模型」指定日期、部门、维度和指标。发布成功后自动出现在工作区。',
              )
            }}
          </p>
        </template>
        <template v-if="ws.can('bi:query:execute') || ws.can('bi:ask:execute')">
          <h3>{{ ui('查询与分发') }}</h3>
          <p>
            {{
              ui(
                '在「智能问数」使用已发布的指标名提问，或在「数据探索」筛选日期与维度。可把探查结果保存为每日报表，按收件人的权限取数。',
              )
            }}
          </p>
        </template>
        <template v-if="ws.can('ai:flow:view')">
          <h3>{{ ui('工作流报告') }}</h3>
          <p>{{ ui('把指标问数和知识核对放进同一份周报。站内投递会重新按每位收件人的权限取数。') }}</p>
          <div class="row wrap">
            <button v-if="ws.can('ai:flow:run')" @click="navigate('/workflows?tab=mine')">
              <History />
              {{ ui('我的工作流记录') }}
            </button>
            <button v-if="ws.can('ai:flow:review')" @click="navigate('/workflows?tab=review')">
              <ClipboardCheck />
              {{ ui('待我审批的工作流') }}
            </button>
            <button v-if="ws.can('ai:flow:receive')" @click="navigate('/workflows?tab=inbox')">
              <Workflow />
              {{ ui('工作流收件箱') }}
            </button>
          </div>
        </template>
        <template v-if="ws.can('ai:library:curate')">
          <h3>{{ ui('核对多篇资料') }}</h3>
          <p>
            {{ ui('选择可读文档创建个人专题，查看共同术语、原文摘录和出处。原文更改后需要手动更新引用。') }}
          </p>
          <div class="row wrap">
            <button class="flat" @click="navigate('/knowledge?tab=wiki')">
              <Network />
              {{ ui('知识 Wiki') }}
            </button>
            <button class="flat" @click="navigate('/knowledge?tab=briefs')">
              <BookOpen />
              {{ ui('打开个人专题') }}
            </button>
          </div>
        </template>
        <template v-for="group in guideLinks" :key="group.title">
          <h3>{{ ui(group.title) }}</h3>
          <p>{{ ui(group.hint) }}</p>
          <div class="row wrap">
            <button class="flat" v-for="i in group.links" :key="i.to" @click="navigate(i.to)">
              <component :is="i.icon" />
              {{ i.title }}
            </button>
          </div>
        </template>
        <h3>{{ ui('数据边界') }}</h3>
        <p>
          {{
            ui(
              '日期按北京时间计算，默认取最近完整自然日。查询最多展示 500 个分组，未就绪的报表会延迟重试。管理员可在审计日志里追踪操作。',
            )
          }}
        </p>
      </div>
    </Modal>
    <Modal v-if="overlay === 'search'" :title="ui('快速访问')" @close="overlay = ''">
      <form class="stack tight" @submit.prevent="submitSearch">
        <label class="input-icon">
          <Search />
          <input
            v-model="keywords"
            :aria-label="ui('搜索功能或问数')"
            autofocus
            :placeholder="ui('搜索功能，或输入数据问题')"
          />
          <button type="button" :aria-label="ui('清空')" class="icon" @click="keywords = ''"><X /></button>
        </label>
        <button v-for="i in match" :key="i.to" type="button" class="flat" @click="navigate(i.to)">
          <component :is="i.icon" />
          {{ i.title }}
        </button>
        <button v-if="!match.length && ws.can('bi:ask:execute')" class="primary">
          {{ ui('在智能问数里提问') }}
        </button>
        <small v-else-if="!match.length">{{ ui('没有匹配的功能') }}</small>
      </form>
    </Modal>
  </div>
</template>
