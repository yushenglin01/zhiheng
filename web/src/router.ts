import { ui, siteTitle } from './i18n'
import { defineComponent, watch, watchEffect } from 'vue'
import { createRouter, createWebHistory } from 'vue-router'
import type { useWorkspace } from './stores/workspace'

// Only known, packaged Vue pages can become routes. Server metadata never names
// a URL to load or JavaScript to execute.
const pages = {
  overview: () => import('./views/Overview.vue'),
  ask: () => import('./views/Ask.vue'),
  explore: () => import('./views/Explore.vue'),
  cards: () => import('./views/Cards.vue'),
  reports: () => import('./views/Reports.vue'),
  tasks: () => import('./views/Tasks.vue'),
  knowledge: () => import('./views/Knowledge.vue'),
  sources: () => import('./views/Sources.vue'),
  metrics: () => import('./views/Metrics.vue'),
  agents: () => import('./views/ai/Agents.vue'),
  content: () => import('./views/content/Content.vue'),
  media: () => import('./views/ai/Media.vue'),
  developer: () => import('./views/ai/Developer.vue'),
  plans: () => import('./views/ai/Plans.vue'),
  goals: () => import('./views/ai/Goals.vue'),
  teams: () => import('./views/ai/Teams.vue'),
  embeds: () => import('./views/ai/Embeds.vue'),
  channels: () => import('./views/ai/Channels.vue'),
  triggers: () => import('./views/ai/Triggers.vue'),
  workflows: () => import('./views/ai/Workflows.vue'),
  runtime: () => import('./views/ai/Runtime.vue'),
  runs: () => import('./views/ai/Queue.vue'),
  reviews: () => import('./views/ai/Queue.vue'),
  tools: () => import('./views/ai/Registry.vue'),
  skills: () => import('./views/ai/Registry.vue'),
  models: () => import('./views/ai/Registry.vue'),
  people: () => import('./views/People.vue'),
  roles: () => import('./views/system/Roles.vue'),
  departments: () => import('./views/system/Organization.vue'),
  positions: () => import('./views/system/Organization.vue'),
  menus: () => import('./views/system/Menus.vue'),
  policies: () => import('./views/system/Policies.vue'),
  sessions: () => import('./views/system/Sessions.vue'),
  settings: () => import('./views/system/Settings.vue'),
  operations: () => import('./views/Operations.vue'),
  logins: () => import('./views/Audit.vue'),
  audit: () => import('./views/Audit.vue'),
}
export function createAppRouter(ws: ReturnType<typeof useWorkspace>) {
  const router = createRouter({
    history: createWebHistory(),
    routes: [
      { path: '/:pathMatch(.*)*', name: 'pending', component: defineComponent({ render: () => null }) },
    ],
    scrollBehavior: () => ({ top: 0 }),
  })
  let cleanup: (() => void)[] = []
  watch(
    () => JSON.stringify(ws.access?.pages),
    () => {
      cleanup.forEach((remove) => remove())
      cleanup = []
      if (!ws.access) return
      for (const p of ws.access.pages) {
        if (
          !Object.hasOwn(pages, p.key) ||
          p.path !== (p.key === 'overview' ? '/' : '/' + p.key) ||
          !ws.can(p.permission)
        )
          continue
        cleanup.push(
          router.addRoute({
            name: p.key,
            path: p.path,
            component: pages[p.key as keyof typeof pages],
            meta: { code: p.permission, title: p.name },
          }),
        )
      }
      const current = router.currentRoute.value
      const target = router.resolve(current.fullPath)
      void router.replace(target.name !== 'pending' ? current.fullPath : ws.home)
    },
    { flush: 'sync' },
  )
  router.beforeEach((to) => {
    if (!ws.access || !ws.access.pages.length) return true
    if (!ws.can(String(to.meta.code))) return to.path === ws.home ? false : ws.home
    return true
  })
  watchEffect(() => {
    document.title =
      ui(String(router.currentRoute.value.meta.title ?? '工作台')) + ' · ' + siteTitle(ws.access?.site.title)
  })
  return router
}
