<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, onMounted, ref, defineAsyncComponent } from 'vue'
import {
  Braces,
  KeyRound,
  Webhook,
  Copy,
  Send,
  History,
  RefreshCw,
  Plus,
  ShieldCheck,
  RotateCcw,
} from '@lucide/vue'
import { api, workspacePath, confirmAction, message, success } from '../../api'
import { dateTime } from '../../utils'
import { useWorkspace } from '../../stores/workspace'
import Modal from '../../components/Modal.vue'
import {
  scopes,
  paths,
  topics,
  states,
  draft,
  body,
  type Registry,
  type Hook,
  type Delivery,
  type Topic,
  type Token,
} from '../../developer'
const ApiExplorer = defineAsyncComponent(() => import('./ApiExplorer.vue'))
const ws = useWorkspace(),
  info = ref<Registry>(),
  tab = ref<'token' | 'hook' | 'docs'>(
    new URLSearchParams(location.search).get('docs') === '1' ? 'docs' : 'token',
  ),
  modal = ref<'token' | 'hook' | 'history' | 'secret'>(),
  waiting = ref(false),
  error = ref(''),
  base = '/developer',
  origin = location.origin + workspacePath()
const cred = ref(''),
  p = ref(draft()),
  alias = ref(''),
  picks = ref<Topic[]>([]),
  selected = ref<Hook>(),
  history = ref<Delivery[]>([])
const targets = computed(() =>
  Object.entries(info.value?.hooks.targets || {}).filter(
    ([k]) => !info.value?.hooks.items.some((s) => s.enabled && s.alias === k),
  ),
)
const needsData = computed(() => p.value.scopes.some((x) => x === 'query' || x === 'ask'))
async function guarded(fn: () => Promise<void>) {
  if (waiting.value) return
  waiting.value = true
  error.value = ''
  try {
    await fn()
  } catch (e) {
    error.value = message(e)
  } finally {
    waiting.value = false
  }
}
async function load() {
  info.value = await api<Registry>(base)
  if (!info.value.docs && tab.value === 'docs') tab.value = 'token'
}
function open(type: 'token' | 'hook') {
  error.value = ''
  p.value = draft()
  alias.value = targets.value[0]?.[0] || ''
  picks.value = []
  modal.value = type
}
function close() {
  if (waiting.value) return
  modal.value = undefined
  cred.value = ''
  error.value = ''
}
async function copy(value: string) {
  try {
    await navigator.clipboard.writeText(value)
    success(ui('已复制'))
  } catch {
    error.value = ui('请选中内容后手动复制')
  }
}
function issue() {
  guarded(async () => {
    const result = await api<{ token: string }>(base + '/tokens', body(p.value))
    cred.value = result.token
    modal.value = 'secret'
    await load()
  })
}
function subscribe() {
  guarded(async () => {
    await api(base + '/hooks', { alias: alias.value, topics: picks.value })
    modal.value = undefined
    success(ui('已订阅'))
    await load()
  })
}
async function remove(v: Token | Hook) {
  const token = 'prefix' in v
  if (
    !(await confirmAction(
      token
        ? ui('撤销后，此令牌无法继续调用接口。未完成的员工请求将被取消。')
        : ui('取消订阅后将停止新的投递，已发出的通知无法收回。'),
      token ? ui('撤销令牌') : ui('取消订阅'),
    ))
  )
    return
  guarded(async () => {
    await api(base + (token ? '/tokens/' : '/hooks/') + v.id, {}, 'DELETE')
    await load()
  })
}
function logs(h: Hook, retry?: string) {
  guarded(async () => {
    selected.value = h
    if (retry) await api(base + retry, {})
    history.value = await api<Delivery[]>(base + '/hooks/' + h.id + '/history')
    modal.value = 'history'
  })
}
function hookName(h: Hook) {
  return info.value?.hooks.targets[h.alias] || h.alias
}
const pathHelp = computed(() =>
  Object.entries(paths).filter(([id]) => info.value?.options.scopes.some((x) => x === id)),
)
const canIssue = computed(() => ws.can('ai:developer:issue') && !!info.value?.options.scopes.length)
const canSubscribe = computed(() => ws.can('ai:developer:hook') && !!targets.value.length)
onMounted(() => guarded(load))
</script>
<template>
  <div class="page sys-page">
    <div class="title-row">
      <div>
        <h1>{{ ui('开发者中心') }}</h1>
        <p>{{ ui('让内网应用按你的权限取数，接收任务状态变化。') }}</p>
      </div>
      <div class="actions">
        <button :disabled="waiting" @click="guarded(load)">
          <RefreshCw />
          {{ ui('刷新') }}
        </button>
        <button class="primary" v-if="tab === 'token' && canIssue" @click="open('token')">
          <Plus />
          {{ ui('新建令牌') }}
        </button>
        <button class="primary" v-if="tab === 'hook' && canSubscribe" @click="open('hook')">
          <Plus />
          {{ ui('新建订阅') }}
        </button>
      </div>
    </div>
    <div v-if="error && !modal" role="alert" class="alert bad">{{ error }}</div>
    <div class="tabs">
      <button :class="{ selected: tab === 'token' }" @click="tab = 'token'">{{ ui('个人令牌') }}</button>
      <button :class="{ selected: tab === 'hook' }" @click="tab = 'hook'">{{ ui('出站通知') }}</button>
      <button v-if="info?.docs" :class="{ selected: tab === 'docs' }" @click="tab = 'docs'">
        {{ ui('接口文档') }}
      </button>
    </div>
    <ApiExplorer v-if="info?.docs && tab === 'docs'" />
    <div v-else-if="info" class="dev-grid">
      <section class="stack" v-if="tab === 'token'">
        <div class="panel pad empty-dev" v-if="!info.tokens.length">
          <span class="sys-symbol"><KeyRound /></span>
          <h2>{{ ui('还没有个人令牌') }}</h2>
          <p>
            {{
              canIssue
                ? ui('为每个系统单独签发，只授予它需要的接口和资源。')
                : ui('需要在同一个角色中授予签发权限与业务接口权限。')
            }}
          </p>
          <button v-if="canIssue" @click="open('token')">{{ ui('签发第一枚令牌') }}</button>
        </div>
        <article v-for="t in info.tokens" :key="t.id" class="panel pad stack">
          <div class="row wrap">
            <span class="sys-symbol"><KeyRound /></span>
            <div class="grow">
              <h2 class="break">{{ t.name }}</h2>
              <code>{{ t.prefix }}••••</code>
            </div>
            <span class="tag" :class="{ positive: t.status === 'active' }">{{ states[t.status] }}</span>
            <button
              class="flat"
              v-if="!t.revokedAt && t.status !== 'expired'"
              @click="remove(t)"
              :disabled="waiting"
            >
              {{ ui('撤销') }}
            </button>
          </div>
          <div class="row wrap">
            <span v-for="s in t.scopes" :key="s" class="tag">{{ scopes[s] }}</span>
          </div>
          <small v-if="t.sourceIds.length">
            {{ ui('数据源 {0}', t.sourceIds.map((i) => '#' + i).join('、')) }}
          </small>
          <small v-if="t.agentIds.length">
            {{ ui('员工 {0}', t.agentIds.map((i) => '#' + i).join('、')) }}
          </small>
          <div class="spread wrap bottom-rule">
            <small>{{ ui('最近使用 {0}', t.lastUsedAt ? dateTime(t.lastUsedAt) : ui('从未使用')) }}</small>
            <small>
              {{ t.revokedAt ? ui('撤销') : ui('过期') }} {{ dateTime(t.revokedAt || t.expiresAt) }}
            </small>
          </div>
        </article>
      </section>
      <section class="stack" v-else>
        <div class="panel pad empty-dev" v-if="!info.hooks.items.length">
          <span class="sys-symbol"><Webhook /></span>
          <h2>{{ canSubscribe ? ui('还没有订阅') : ui('暂无可用的接收端') }}</h2>
          <p>
            {{
              canSubscribe
                ? ui('选一个已登记的内网接收端，指定想要接收的事件。')
                : ui('需要运维登记内网 HTTPS 地址和签名密钥，并为当前空间授权。')
            }}
          </p>
        </div>
        <article v-for="h in info.hooks.items" :key="h.id" class="panel pad stack">
          <div class="row wrap">
            <span class="sys-symbol"><Webhook /></span>
            <h2 class="grow">{{ hookName(h) }}</h2>
            <span class="tag" :class="{ positive: h.available }">
              {{ h.available ? ui('已订阅') : h.enabled ? ui('授权已变更') : ui('已取消') }}
            </span>
          </div>
          <div class="row wrap">
            <span v-for="s in h.topics" :key="s" class="tag">{{ topics[s] }}</span>
          </div>
          <div class="row wrap bottom-rule">
            <button :disabled="waiting" @click="logs(h)">
              <History />
              {{ ui('投递记录') }}
            </button>
            <button v-if="h.available" :disabled="waiting" @click="logs(h, '/hooks/' + h.id + '/test')">
              <Send />
              {{ ui('测试通知') }}
            </button>
            <button v-if="h.enabled" class="flat" @click="remove(h)">{{ ui('取消订阅') }}</button>
          </div>
        </article>
      </section>
      <aside class="panel pad stack dev-hint" v-if="tab === 'token'">
        <h2 class="row">
          <Braces />
          {{ ui('当前空间接口') }}
        </h2>
        <div class="row">
          <code class="grow break">{{ origin }}</code>
          <button class="icon" :aria-label="ui('复制接口地址')" @click="copy(origin)"><Copy /></button>
        </div>
        <small>{{ ui('请求头使用 Authorization 和 Bearer 令牌。不要携带浏览器 Cookie。') }}</small>
        <div class="bottom-rule stack tight" v-for="[key, items] in pathHelp" :key="key">
          <b>{{ scopes[key as keyof typeof scopes] }}</b>
          <code v-for="item in items" :key="item">{{ item }}</code>
        </div>
      </aside>
      <aside class="panel pad stack dev-hint" v-else>
        <h2 class="row">
          <ShieldCheck />
          {{ ui('签名和数据范围') }}
        </h2>
        <p>
          {{ ui('通知只带事件类型、发生时间、空间编号、资源编号和状态。接收端需先验签，再按消息编号去重。') }}
        </p>
        <div class="bottom-rule stack tight">
          <b>{{ ui('签名请求头') }}</b>
          <code>webhook-id</code>
          <code>webhook-timestamp</code>
          <code>webhook-signature</code>
        </div>
        <small>{{ ui('符合条件的临时故障最多自动重试 4 次。投递记录中可人工重试。') }}</small>
      </aside>
    </div>
    <Modal
      v-if="modal && info"
      :title="
        modal === 'secret'
          ? ui('保存令牌')
          : modal === 'token'
            ? ui('新建个人令牌')
            : modal === 'history'
              ? ui('投递记录')
              : ui('新建订阅')
      "
      @close="close"
    >
      <form id="issue-dev" v-if="modal === 'token'" class="stack" @submit.prevent="issue">
        <div class="dev-form">
          <label>
            {{ ui('用途名称') }}
            <input v-model="p.name" required maxlength="48" :placeholder="ui('例如，财务日报核对')" />
          </label>
          <label>
            {{ ui('有效天数') }}
            <input type="number" min="1" max="90" v-model.number="p.days" required />
          </label>
        </div>
        <div class="stack tight">
          <b>{{ ui('允许调用') }}</b>
          <div class="choices">
            <label class="check" v-for="s in info.options.scopes" :key="s">
              <input type="checkbox" :value="s" v-model="p.scopes" />
              {{ scopes[s] }}
            </label>
          </div>
        </div>
        <div class="stack tight" v-if="needsData">
          <b>{{ ui('可用数据源') }}</b>
          <div class="choices">
            <label v-for="s in info.options.sources" :key="s.id" class="check">
              <input type="checkbox" :value="s.id" v-model="p.sourceIds" />
              {{ s.name }} #{{ s.id }}
            </label>
          </div>
        </div>
        <div class="stack tight" v-if="p.scopes.includes('agent')">
          <b>{{ ui('可用员工') }}</b>
          <small>
            {{
              ui('数据员工另需智能问数和对应数据源，知识员工另需检索知识。工具调用、历史会话和附件不开放。')
            }}
          </small>
          <div class="choices">
            <label v-for="v in info.options.agents" :key="v.id" class="check">
              <input type="checkbox" :value="v.id" v-model="p.agentIds" />
              {{ v.name }} #{{ v.id }}
            </label>
          </div>
        </div>
        <small>{{ ui('权限或身份变更会使令牌失效。令牌只在签发时完整显示一次。') }}</small>
      </form>
      <div v-if="modal === 'secret'" class="stack">
        <p>{{ ui('请立即保存到内网密钥管理系统。关闭窗口后无法再查看完整令牌。') }}</p>
        <label>
          {{ ui('仅本次显示') }}
          <input
            readonly
            autocomplete="off"
            :value="cred"
            @focus="($event.target as HTMLInputElement).select()"
          />
        </label>
      </div>
      <div v-if="modal === 'hook'" class="stack">
        <label>
          {{ ui('接收端') }}
          <select v-model="alias">
            <option v-for="[k, v] in targets" :key="k" :value="k">{{ v }} · {{ k }}</option>
          </select>
        </label>
        <b>{{ ui('订阅本人事件') }}</b>
        <div class="choices">
          <label class="check" v-for="s in info.hooks.topics" :key="s">
            <input type="checkbox" :value="s" v-model="picks" />
            {{ topics[s] }}
          </label>
        </div>
        <small>{{ ui('更换接收地址或签名密钥后需要重新订阅。') }}</small>
      </div>
      <div v-if="modal === 'history' && selected" class="stack">
        <div class="spread wrap">
          <b>{{ hookName(selected) }}</b>
          <button :disabled="waiting" @click="logs(selected)">
            <RefreshCw />
            {{ ui('刷新状态') }}
          </button>
        </div>
        <p v-if="!history.length">{{ ui('还没有投递记录。') }}</p>
        <div class="bottom-rule stack tight" v-for="n in history" :key="n.id">
          <div class="row wrap">
            <b class="grow">{{ topics[n.topic] }} {{ n.refId ? '#' + n.refId : '' }}</b>
            <span class="tag" :class="{ positive: n.state === 'delivered' }">{{ states[n.state] }}</span>
            <button
              v-if="n.state === 'failed' && selected.available"
              @click="logs(selected, '/deliveries/' + n.id + '/retry')"
              :disabled="waiting"
            >
              <RotateCcw />
              {{ ui('重试') }}
            </button>
          </div>
          <small>
            {{
              ui(
                '{0} · 第 {1} 次 {2}',
                dateTime(n.createdAt),
                n.attempts,
                n.httpCode ? ' · HTTP ' + n.httpCode : '',
              )
            }}
          </small>
          <small v-if="n.state === 'queued'">{{ ui('下次尝试 {0}', dateTime(n.nextAt)) }}</small>
        </div>
      </div>
      <p role="alert" class="alert bad" v-if="error">{{ error }}</p>
      <template #footer>
        <button :disabled="waiting" @click="close">
          {{ modal === 'secret' ? ui('已保存') : modal === 'history' ? ui('完成') : ui('取消') }}
        </button>
        <button
          v-if="modal === 'token'"
          class="primary"
          form="issue-dev"
          :disabled="
            waiting ||
            !p.scopes.length ||
            (needsData && !p.sourceIds.length) ||
            (p.scopes.includes('agent') && !p.agentIds.length)
          "
        >
          {{ ui('签发令牌') }}
        </button>
        <button
          v-if="modal === 'hook'"
          class="primary"
          @click="subscribe"
          :disabled="waiting || !alias || !picks.length"
        >
          {{ ui('确认订阅') }}
        </button>
        <button class="primary" v-if="modal === 'secret'" @click="copy(cred)">
          <Copy />
          {{ ui('复制令牌') }}
        </button>
      </template>
    </Modal>
  </div>
</template>
<style scoped>
.dev-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(274px, 31%);
  gap: 20px;
  align-items: start;
}
.dev-hint h2 svg {
  color: var(--brand);
}
.empty-dev {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  min-height: 270px;
  gap: 12px;
  text-align: center;
}
.empty-dev p,
.dev-hint p {
  color: var(--muted);
  font-size: 13px;
  line-height: 1.85;
}
.empty-dev p {
  max-width: 26em;
}
.bottom-rule {
  border-top: 1px solid var(--line);
  padding-top: 13px;
}
.dev-form {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 120px;
  gap: 16px;
}
.choices {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(200px, 100%), 1fr));
  gap: 10px;
  max-height: 215px;
  overflow: auto;
  padding: 2px;
}
.choices label {
  padding: 10px;
  border: 1px solid var(--line);
  border-radius: 8px;
  overflow-wrap: anywhere;
}
.choices label:has(:checked) {
  border-color: var(--stroke, #aab3fd);
  color: var(--violet-ink, #4147cc);
  background: var(--lavender, #f6f7ff);
}
code {
  overflow-wrap: anywhere;
  color: var(--body-ink, #4e5c7b);
  font-size: 12px;
  line-height: 1.7;
}
.dev-grid > *,
.dev-grid article,
.dev-grid .grow {
  min-width: 0;
}
@media (max-width: 1010px) {
  .dev-grid,
  .dev-form {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
