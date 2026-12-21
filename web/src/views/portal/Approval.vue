<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, onMounted, computed, watch } from 'vue'
import { ShieldCheck, LogIn, ArrowRight } from '@lucide/vue'
import { selectPortalSpace, api, message, ApiError } from '../../api'
import { widgetPath, siteId, endpoint, type Site, type Permission, type Registry } from '../../embedded'
import PrivateTarget from '../ai/PrivateTarget.vue'
import type { EmployeeView } from '../../ai'
import type { Session } from '../../types'
import { useWorkspace } from '../../stores/workspace'
const ws = useWorkspace(),
  employees = ref<EmployeeView[]>([]),
  credentials = ref({ agentId: 0, skillId: 0 }),
  busy = ref(false),
  issue = ref(''),
  login = ref(false),
  site = ref<Site>()
const alias = new URLSearchParams(location.search).get('site') || '',
  nonce = location.hash.slice(1)
const review = Number(new URLSearchParams(location.search).get('review') || '0')
const attachments = ref(false),
  reviews = ref(false),
  toolConsent = ref(false)
const current = computed(() =>
  employees.value
    .find((a) => a.id === credentials.value.agentId)
    ?.skills.find((s) => s.skillId === credentials.value.skillId),
)
watch(
  () => [credentials.value.agentId, credentials.value.skillId],
  () => {
    attachments.value = false
    reviews.value = false
    toolConsent.value = false
  },
)
type Pending = {
  id: number
  name: string
  login: string
  department: string
  agent: string
  input: string
  arguments: string
  tool: string
}
const pending = ref<Pending[]>([])
const reason = ref<Record<number, string>>({})
async function reloadQueue() {
  pending.value = await api<Pending[]>(endpoint + '/' + review + '/reviews?site=' + alias)
}
async function decide(item: Pending, decision: 'approve' | 'reject') {
  if (!valid() || !reason.value[item.id]?.trim() || busy.value) return
  busy.value = true
  issue.value = ''
  try {
    await api(endpoint + '/' + review + '/reviews/' + item.id + '?site=' + alias, {
      decision,
      reason: reason.value[item.id].trim(),
    })
    await reloadQueue()
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
function valid() {
  try {
    const src = window.opener as Window | null
    return (
      siteId.test(alias) &&
      /^[a-f0-9-]{36}$/.test(nonce) &&
      src &&
      !src.closed &&
      src.parent !== src &&
      src.location.origin === location.origin &&
      src.location.pathname === widgetPath + alias
    )
  } catch {
    return false
  }
}
async function load() {
  if (!valid()) {
    issue.value = ui('请从已登记的门户对话窗口发起授权。')
    return
  }
  busy.value = true
  issue.value = ''
  login.value = false
  site.value = undefined
  try {
    const res = await fetch('/api/embedded-chat/' + alias, { credentials: 'omit', redirect: 'error' })
    if (!res.ok) throw new Error(ui('该门户尚未登记'))
    const info: Site = await res.json()
    selectPortalSpace(info.spaceId)
    const session = await api<Session>('/me')
    if (session.user.mustChange) {
      login.value = true
      return
    }
    ws.accept(session)
    await ws.reload()
    if (!ws.can('ai:embed:connect')) throw new Error(ui('当前账号没有嵌入对话权限。'))
    const registry = await api<Registry>(endpoint)
    const choice = registry.sites.find((s) => s.alias === alias && s.origin === info.origin)
    if (!choice) throw new Error(ui('当前账号无法向该门户授权。'))
    if (review) {
      if (
        !ws.can('ai:embed:review') ||
        !registry.grants.some((g) => g.active && g.alias === alias && g.id === review)
      )
        throw Error(ui('本次审批授权不可用，请重新授权。'))
      await reloadQueue()
    } else employees.value = (await api<{ items: EmployeeView[] }>(endpoint + '/options')).items
    site.value = choice
  } catch (e) {
    if (e instanceof ApiError && e.status === 401) login.value = true
    else issue.value = message(e)
  } finally {
    busy.value = false
  }
}
function cancel() {
  window.close()
}
async function grant() {
  if (review) return
  if (!valid() || !site.value) {
    issue.value = ui('原对话已关闭，请重新发起。')
    return
  }
  busy.value = true
  try {
    const response = await api<Permission>(endpoint, {
      alias,
      ...credentials.value,
      attachments: attachments.value,
      tools: current.value?.kind === 'tool' && toolConsent.value,
      reviews: reviews.value,
    })
    if (!valid()) throw new Error(ui('原对话已关闭，请在嵌入授权中结束此次授权。'))
    window.opener.postMessage({ type: 'zh-access', site: alias, nonce, grant: response }, location.origin)
    window.close()
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(() => {
  document.title = review ? '工具审批 · 知衡' : '确认授权 · 知衡'
  load()
})
</script>
<template>
  <main class="approval">
    <div class="row logo">
      <img src="/mark.svg" alt="" width="28" />
      {{ ui('知衡') }}
    </div>
    <h1>{{ review ? ui('工具审批') : ui('确认对话授权') }}</h1>
    <form v-if="site" @submit.prevent="grant" class="stack">
      <div class="identity stack tight">
        <strong>{{ site.name }}</strong>
        <span>{{ site.origin }}</span>
        <small>
          {{ ws.user?.name }} · {{ ws.user?.department }} · {{ ws.user?.spaceName || ui('默认工作空间') }}
        </small>
      </div>
      <template v-if="review">
        <p>{{ ui('只展示同一门户、员工与技能下他人发起的申请。批准后将以申请人的权限执行一次。') }}</p>
        <p v-if="!pending.length">{{ ui('暂无待处理申请。') }}</p>
        <article class="identity stack" v-for="item in pending" :key="item.id">
          <strong>{{ item.name }}（{{ item.login }}） · {{ item.department }}</strong>
          <span>{{ item.agent }} · {{ item.tool }} · #{{ item.id }}</span>
          <p>{{ item.input }}</p>
          <code v-if="item.arguments">{{ item.arguments }}</code>
          <label>
            {{ ui('审批意见') }}
            <input v-model="reason[item.id]" maxlength="240" autocomplete="off" />
          </label>
          <div class="actions">
            <button
              type="button"
              @click="decide(item, 'reject')"
              :disabled="busy || !reason[item.id]?.trim()"
            >
              {{ ui('驳回') }}
            </button>
            <button
              type="button"
              class="primary"
              @click="decide(item, 'approve')"
              :disabled="busy || !reason[item.id]?.trim()"
            >
              {{ ui('仅本次批准') }}
            </button>
          </div>
        </article>
        <div class="actions">
          <button type="button" @click="load" :disabled="busy">{{ ui('刷新') }}</button>
          <button type="button" @click="cancel">{{ ui('关闭') }}</button>
        </div>
        <p role="alert" v-if="issue" class="alert bad">{{ issue }}</p>
      </template>
      <template v-else>
        <PrivateTarget v-model="credentials" :employees="employees" :tools="ws.can('ai:embed:tool')" />
        <label class="tick" v-if="current?.kind === 'chat' && current.attach && ws.can('ai:embed:files')">
          <input type="checkbox" v-model="attachments" />
          {{ ui('允许本次会话上传和下载自己的附件') }}
        </label>
        <template v-if="current?.kind === 'tool'">
          <label class="tick">
            <input type="checkbox" v-model="toolConsent" />
            {{ ui('允许提交工具申请，每次由另一位授权人审批') }}
          </label>
          <label v-if="ws.can('ai:embed:review')" class="tick">
            <input type="checkbox" v-model="reviews" />
            {{ ui('允许在知衡确认窗处理他人的同类申请') }}
          </label>
        </template>
        <div class="row note">
          <ShieldCheck />
          <small>
            {{
              ui(
                '仅开放选定的员工、技能与本次勾选的能力。15 分钟内有效，内容会记入本人的运行记录。请核对门户地址。',
              )
            }}
          </small>
        </div>
        <div role="alert" v-if="issue" class="alert bad">{{ issue }}</div>
        <div class="actions">
          <button type="button" @click="cancel" :disabled="busy">{{ ui('取消') }}</button>
          <button
            class="primary"
            :disabled="!credentials.skillId || busy || (current?.kind === 'tool' && !toolConsent)"
          >
            {{ ui('授权本次对话') }}
            <ArrowRight />
          </button>
        </div>
      </template>
    </form>
    <div v-else-if="login" class="stack">
      <p>{{ ui('请先在知衡完成登录和首次密码修改，随后回到此窗口继续。') }}</p>
      <div class="row">
        <a href="/" target="_blank" rel="noreferrer noopener">{{ ui('打开知衡') }}</a>
        <button class="primary" @click="load">
          <LogIn />
          {{ ui('我已登录') }}
        </button>
      </div>
    </div>
    <div v-else-if="issue" class="alert bad" role="alert">{{ issue }}</div>
    <p v-else>{{ ui('正在读取可用员工…') }}</p>
  </main>
</template>
<style scoped>
.approval {
  max-width: 520px;
  margin: auto;
  padding: 28px;
  background: var(--surface, white);
  min-height: 100dvh;
  overflow-wrap: anywhere;
}
.logo {
  font-size: 19px;
  font-weight: 700;
}
.approval h1 {
  font-size: 22px;
  margin: 26px 0 18px;
}
.identity {
  background: var(--lavender, #f4f6ff);
  padding: 16px;
  border-radius: 12px;
}
.identity span,
.note svg {
  color: var(--brand);
  flex: none;
}
.actions {
  justify-content: flex-end;
}
.approval p {
  line-height: 1.7;
}
</style>
