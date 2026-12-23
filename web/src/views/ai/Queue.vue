<script setup lang="ts">
import { ui } from '../../i18n'
import { actionNote } from '../../toolFields'

import { ref, computed, onMounted, onBeforeUnmount, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { RefreshCw, Search, Check, ClipboardCheck, ShieldCheck, Workflow } from '@lucide/vue'
import { useWorkspace } from '../../stores/workspace'
import { ai, states, tone, waiting, type Run, type RunDetail } from '../../ai'
import { dateTime } from '../../utils'
import { confirmAction, message, success, notifyError } from '../../api'
import Empty from '../../components/Empty.vue'
import Modal from '../../components/Modal.vue'
import MessageFiles from './MessageFiles.vue'
import RunResult from './RunResult.vue'
import ToolApprovals from './ToolApprovals.vue'
const grants = ref(false),
  scope = ref(''),
  minutes = ref(10),
  count = ref(2)
const showFiles = ref(false)
const ws = useWorkspace(),
  router = useRouter(),
  review = useRoute().name === 'reviews'
const items = ref<Run[]>([]),
  current = ref<RunDetail>(),
  decision = ref<Run>(),
  reason = ref(''),
  busy = ref(true),
  saving = ref(false),
  error = ref(''),
  issue = ref(''),
  search = ref(''),
  state = ref(''),
  all = ref(false)
const reviewArgs = computed<Record<string, unknown>>(() =>
  decision.value?.arguments ? JSON.parse(decision.value.arguments) : {},
)
const list = computed(() =>
  items.value.filter((v) =>
    [v.agentName, v.userName, v.skillName, v.requestId, v.id]
      .join(' ')
      .toLowerCase()
      .includes(search.value.toLowerCase()),
  ),
)
let request = 0,
  timer = 0
async function load(quiet = false) {
  const t = ++request
  if (!quiet) busy.value = true
  clearTimeout(timer)
  try {
    const data = await (review
      ? ai.reviews()
      : ai.runs('?all=' + (all.value ? '1' : '0') + '&state=' + state.value))
    if (t !== request) return
    items.value = data
    if (review && decision.value) {
      const open = decision.value.id
      const latest = data.find((v) => v.id === open)
      if (latest?.workspaceReview) decision.value = latest
    }
    error.value = ''
    if (current.value && waiting(current.value.run)) {
      const id = current.value.run.id
      const detail = await ai.detail(id)
      if (current.value?.run.id === id && t === request) current.value = detail
    }
  } catch (e) {
    if (t === request) error.value = message(e)
  } finally {
    if (t === request) {
      busy.value = false
      if (!error.value && (review || items.value.some(waiting)))
        timer = window.setTimeout(() => load(true), review ? 8000 : 2500)
    }
  }
}
watch([state, all], () => load())
onMounted(async () => {
  const requested = Number(router.currentRoute.value.query.run)
  await load()
  const item = items.value.find((x) => x.id === requested)
  if (!review && item) await show(item)
})
onBeforeUnmount(() => {
  request++
  clearTimeout(timer)
})
function open(item: Run) {
  decision.value = item
  scope.value = ''
  minutes.value = 10
  count.value = 2
  reason.value = ''
  issue.value = ''
}
async function show(item: Run) {
  try {
    current.value = await ai.detail(item.id)
  } catch (e) {
    notifyError(e)
  }
}
async function decide(v: 'approve' | 'reject') {
  const d = decision.value
  if (!d || saving.value) return
  if (v === 'reject' && !reason.value) {
    issue.value = ui('请填写驳回原因。')
    return
  }
  saving.value = true
  try {
    await ai.decide(
      d.id,
      v,
      reason.value,
      v === 'approve' && scope.value
        ? { scope: scope.value, minutes: minutes.value, count: count.value }
        : undefined,
    )
    decision.value = undefined
    success(v === 'approve' ? ui('已批准，等待执行') : ui('已驳回'))
    await load()
  } catch (e) {
    issue.value = message(e)
  } finally {
    saving.value = false
  }
}
async function cancel(item: Run) {
  if (!(await confirmAction(ui('取消运行 #') + item.id + '？', ui('取消运行')))) return
  try {
    await ai.cancel(item.id)
    success(ui('已取消'))
    await load()
  } catch (e) {
    notifyError(e)
  }
}
</script>
<template>
  <div class="page sys-page">
    <div class="title-row">
      <div>
        <h1>{{ review ? ui('审批中心') : ui('运行记录') }}</h1>
        <p>
          {{
            review
              ? ui('核对数字员工、申请人和请求内容。发起人不能审批自己的请求。')
              : ui('查看最近 150 条运行记录。只有发起人能按当前权限打开结果。')
          }}
        </p>
      </div>
      <div class="actions">
        <ToolApprovals v-if="grants" @close="grants = false" />
        <button v-if="review && ws.can('ai:review:grant')" @click="grants = true">
          {{ ui('复用授权') }}
        </button>
        <button
          v-if="ws.can(review ? 'ai:flow:review' : 'ai:flow:run')"
          class="flat"
          @click="router.push('/workflows?tab=' + (review ? 'review' : 'mine'))"
        >
          <Workflow />
          {{ review ? ui('工作流审批') : ui('工作流记录') }}
        </button>
        <button :disabled="busy" @click="load()">
          <RefreshCw :class="{ spin: busy }" />
          {{ ui('刷新') }}
        </button>
      </div>
    </div>
    <section class="panel">
      <div class="panel-head wrap">
        <div v-if="!review && ws.can('ai:run:inspect')" class="pillset">
          <button :class="{ selected: !all }" @click="all = false">{{ ui('我的运行') }}</button>
          <button :class="{ selected: all }" @click="all = true">{{ ui('全局概况') }}</button>
        </div>
        <h2 v-else>
          {{ review ? ui('等待审批') : ui('我的运行') }}
          <small>{{ ui('{0} 条', list.length) }}</small>
        </h2>
        <div class="row wrap filters-ai">
          <select v-if="!review" v-model="state" :aria-label="ui('运行状态')">
            <option value="">{{ ui('全部状态') }}</option>
            <option v-for="(name, key) in states" :key="key" :value="key">{{ name }}</option>
          </select>
          <label class="input-icon">
            <Search />
            <input
              v-model.trim="search"
              :aria-label="ui('搜索记录')"
              :placeholder="ui('员工、申请人或请求编号')"
            />
          </label>
        </div>
      </div>
      <Empty
        v-if="busy || error || !list.length"
        :busy="busy"
        :error="error"
        :text="review ? ui('暂无待审批请求') : ui('没有匹配的运行记录')"
      />
      <div v-else class="scroll">
        <table>
          <thead>
            <tr>
              <th>{{ ui('运行 / 数字员工') }}</th>
              <th>{{ ui('技能与模型') }}</th>
              <th>{{ ui('发起人') }}</th>
              <th>{{ ui('提交时间') }}</th>
              <th>{{ ui('状态') }}</th>
              <th>{{ ui('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in list" :key="r.id">
              <td>
                <b>{{ r.agentName }}</b>
                <small class="sys-code">#{{ r.id }} · v{{ r.agentRevision }}</small>
              </td>
              <td>
                {{ r.skillName }}
                <small class="sys-code">{{ r.modelName }}</small>
              </td>
              <td>
                {{ r.userName }}
                <small class="sys-code">{{ r.department }}</small>
              </td>
              <td>
                {{ dateTime(r.createdAt) }}
                <small class="sys-code">
                  <code>{{ r.requestId }}</code>
                </small>
              </td>
              <td>
                <span :class="['tag', tone(r)]">{{ states[r.state] }}</span>
              </td>
              <td>
                <template v-if="review">
                  <button v-if="r.canReview" class="flat" @click="open(r)">
                    <ClipboardCheck />
                    {{ ui('处理申请') }}
                  </button>
                  <small v-else>{{ r.userId === ws.user?.id ? ui('本人发起') : ui('等待审批人') }}</small>
                </template>
                <div v-else-if="!all" class="actions">
                  <button v-if="ws.can('ai:agent:run')" class="link" @click="show(r)">
                    {{ ui('查看详情') }}
                  </button>
                  <button v-if="waiting(r) && ws.can('ai:run:cancel')" class="flat" @click="cancel(r)">
                    {{ ui('取消') }}
                  </button>
                  <small v-if="!ws.can('ai:agent:run')">{{ r.detail || '—' }}</small>
                </div>
                <small v-else>{{ ui('仅概况') }}</small>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
    <Modal v-if="current" wide :title="ui('运行详情 #') + current.run.id" @close="current = undefined">
      <div class="stack">
        <RunResult :data="current" />
        <small>
          {{
            ui(
              '{0} v{1} · {2} v{3} · 请求编号 {4}',
              current.run.modelName,
              current.run.modelRevision,
              current.run.skillName,
              current.run.skillRevision,
              current.run.requestId,
            )
          }}
        </small>
      </div>
    </Modal>
    <Modal v-if="decision" :title="ui('处理申请 #') + decision.id" @close="decision = undefined">
      <div class="stack">
        <h3>{{ decision.agentName }} · {{ decision.skillName }}</h3>
        <small>
          {{ decision.userName }} · {{ decision.department }} · {{ dateTime(decision.createdAt) }}
        </small>
        <div v-if="decision.artifactKind" class="alert">
          {{
            ui(
              '通过后将用回答调用一次内网创作服务 {0} {1}',
              decision.artifactProvider,
              decision.artifactVoice,
            )
          }}
        </div>
        <div v-if="decision.toolName" class="sys-box pad stack tight">
          <b>{{ ui('工具 · {0} · v{1}', decision.toolName, decision.toolRevision) }}</b>
          <small v-if="decision.action">{{ actionNote(decision.action, !!decision.workspaceReview) }}</small>
          <template v-if="decision.workspaceReview">
            <small v-if="decision.workspaceReview.stale" class="bad">
              {{ ui('资源版本已变化，请驳回后重新提交。') }}
            </small>
            <small v-if="reviewArgs.profile">{{ ui('登录会话') }} · {{ reviewArgs.profile }}</small>
            <small v-if="reviewArgs.project">{{ ui('项目与版本') }} · {{ reviewArgs.project }}</small>
            <small v-if="decision.workspaceReview.count !== undefined">
              {{ ui('项目共 {0} 个文件', decision.workspaceReview.count) }}
            </small>
            <template v-if="decision.workspaceReview.pins">
              <b>{{ ui('已固定的依赖') }}</b>
              <small
                v-for="(hash, spec) in decision.workspaceReview.pins"
                :key="spec"
                style="overflow-wrap: anywhere"
              >
                {{ spec }} · SHA-256 · {{ hash }}
              </small>
            </template>
            <small v-if="decision.workspaceReview.sha256" style="overflow-wrap: anywhere">
              <span v-if="decision.workspaceReview.size">{{ decision.workspaceReview.size }} B ·</span>
              SHA-256 · {{ decision.workspaceReview.sha256 }}
            </small>
            <details v-if="decision.workspaceReview.source">
              <summary>{{ ui('核对脚本源码') }}</summary>
              <pre class="answer">{{ decision.workspaceReview.source }}</pre>
            </details>
          </template>
          <small>{{ ui('登录账号 {0} · 所在部门 {1}', decision.login, decision.department) }}</small>
        </div>
        <button v-if="decision.fileCount" @click="showFiles = true">
          {{ ui('检查 {0} 份附件', decision.fileCount) }}
        </button>
        <MessageFiles v-if="showFiles" :id="decision.id" review @close="showFiles = false" />
        <small v-if="decision.quoteId">{{ ui('引用本人同一会话中的回答 #{0}', decision.quoteId) }}</small>
        <span v-if="decision.previousId">{{ ui('连续对话 · 上一条运行 #{0}', decision.previousId) }}</span>
        <div class="request">{{ decision.input }}</div>
        <p v-if="decision.drillGroup">
          {{
            ui(
              '使用结果 #{0} 第 {1} 行的分组值，按 {2} 再查询，沿用原指标、日期及权限。',
              decision.previousId,
              decision.drillRow,
              decision.drillGroup,
            )
          }}
        </p>
        <template v-if="decision.arguments">
          <b>{{ ui('提交参数') }}</b>
          <template v-if="decision.action === 'sandbox'">
            <template v-if="reviewArgs.script">
              <b>{{ ui('技能包脚本') }}</b>
              <code class="request" dir="ltr">{{ reviewArgs.script }}</code>
            </template>
            <template v-else>
              <b>{{ reviewArgs.language === 'sh' ? 'Shell' : 'Python' }}</b>
              <pre class="request" dir="ltr">{{ reviewArgs.code }}</pre>
            </template>
            <template v-if="reviewArgs.argv">
              <b>{{ ui('脚本参数') }}</b>
              <pre class="request" dir="ltr">{{ JSON.stringify(reviewArgs.argv, null, 2) }}</pre>
            </template>
            <template v-if="reviewArgs.stdin">
              <b>{{ ui('标准输入') }}</b>
              <pre class="request">{{ reviewArgs.stdin }}</pre>
            </template>
          </template>
          <template v-else-if="decision.action === 'web_search'">
            <div class="request">{{ reviewArgs.query }}</div>
            <small>{{ ui('结果条数') }} · {{ reviewArgs.limit ?? 4 }}</small>
          </template>
          <template v-else-if="decision.action === 'browser'">
            <div class="request">{{ reviewArgs.url }}</div>
            <pre v-if="reviewArgs.steps" class="request">{{ JSON.stringify(reviewArgs.steps, null, 2) }}</pre>
          </template>
          <pre v-else class="request">{{ JSON.stringify(reviewArgs, null, 2) }}</pre>
        </template>
        <template v-if="decision.execution && decision.execution !== decision.input">
          <b>{{ ui('套用模板后的内容') }}</b>
          <div class="request">{{ decision.execution }}</div>
        </template>
        <small class="row">
          <ShieldCheck />
          {{ ui('批准后由系统按申请人的最新权限执行，结果只返回申请人。') }}
        </small>
        <template v-if="decision.canReuse">
          <label>
            {{ ui('审批范围') }}
            <select v-model="scope">
              <option value="">{{ ui('仅此一次') }}</option>
              <option value="thread">{{ ui('本会话的相同请求') }}</option>
              <option value="employee">{{ ui('该申请人通过当前员工发起的相同请求') }}</option>
            </select>
          </label>
          <template v-if="scope">
            <small>
              {{
                ui('仅限同一申请人、员工、工具、版本和完整参数。变更权限或规则后重新审批。请填写批准理由。')
              }}
            </small>
            <div class="row wrap">
              <label>
                {{ ui('有效分钟') }}
                <input v-model.number="minutes" type="number" min="1" max="60" />
              </label>
              <label>
                {{ ui('额外次数') }}
                <input v-model.number="count" type="number" min="1" max="10" />
              </label>
            </div>
          </template>
        </template>
        <label>
          {{ ui('审批意见') }}
          <textarea v-model.trim="reason" rows="3" maxlength="240" :placeholder="ui('驳回时必填')" />
        </label>
        <div v-if="issue" role="alert" class="alert bad">{{ issue }}</div>
      </div>
      <template #footer>
        <button :disabled="saving" @click="decision = undefined">{{ ui('返回') }}</button>
        <button :disabled="saving" class="danger" @click="decide('reject')">{{ ui('驳回') }}</button>
        <button
          :disabled="saving || decision.workspaceReview?.stale"
          class="primary"
          @click="decide('approve')"
        >
          <Check />
          {{ ui('批准执行') }}
        </button>
      </template>
    </Modal>
  </div>
</template>
<style scoped>
.filters-ai select {
  width: auto;
  max-width: 100%;
}
.filters-ai,
.filters-ai label {
  max-width: 100%;
}
.request {
  border-radius: 12px;
  background: var(--lavender, #f6f7fd);
  color: var(--blue-ink, #263652);
  padding: 18px;
  line-height: 1.85;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
code {
  font-size: 11px;
}
</style>
