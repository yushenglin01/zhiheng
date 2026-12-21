<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  Workflow,
  Plus,
  RefreshCw,
  CalendarClock,
  ArrowUpRight,
  Play,
  Upload,
  History,
  Pause,
  Trash2,
  PencilLine,
  Webhook,
  Copy,
  ShieldCheck,
  LockKeyhole,
  FileChartColumn,
  Inbox,
  ListChecks,
  Blocks,
  ClipboardCheck,
  ZoomIn,
} from '@lucide/vue'
import { useWorkspace } from '../../stores/workspace'
import { success, message, confirmAction, notifyError, workspacePath } from '../../api'
import { ai, key, type EmployeeView } from '../../ai'
import { dateTime } from '../../utils'
import {
  flows,
  weekly,
  availableStaff,
  makeNode,
  clean,
  cadence,
  phases,
  triggers,
  active,
  tag,
  type Definition,
  type Flow,
  type Tab,
  type Execution,
  type Parameter,
  type Publication,
} from '../../workflow'
import Empty from '../../components/Empty.vue'
import Modal from '../../components/Modal.vue'
import FlowMap from './FlowMap.vue'
import ReportPrompt from './ReportPrompt.vue'
import FlowEditor from './FlowEditor.vue'
const drafting = ref(false)
import FlowDetail from './FlowDetail.vue'
const ws = useWorkspace()
const can = (name: string) => ws.can('ai:flow:' + name)
const tabs = computed(() =>
  [
    { key: 'library' as const, label: ui('流程库'), icon: Blocks, show: can('edit') || can('run') },
    { key: 'mine' as const, label: ui('运行记录'), icon: ListChecks, show: can('run') },
    { key: 'review' as const, label: ui('待我审批'), icon: ClipboardCheck, show: can('review') },
    { key: 'inbox' as const, label: ui('我的收件箱'), icon: Inbox, show: can('receive') },
  ].filter((v) => v.show),
)
const route = useRoute(),
  router = useRouter()
const tab = computed<Tab>(
  () => tabs.value.find((v) => v.key === route.query.tab)?.key ?? tabs.value[0]?.key ?? 'library',
)
const staff = ref<EmployeeView[]>([]),
  records = ref<Flow[]>([]),
  runs = ref<Execution[]>([])
const editor = ref<{ initial: Definition; record?: Flow }>(),
  current = ref<Execution>()
const versions = ref<{ flow: Flow; items: Publication[] }>(),
  hook = ref<Flow>(),
  token = ref(''),
  issue = ref('')
const error = ref(''),
  saving = ref(false),
  busy = ref(false),
  template = ref(false)
const sample = computed(() => weekly(staff.value, ws.live))
const triggerURL = computed(() => window.location.origin + workspacePath() + '/triggers/' + hook.value?.id)
const empty = computed(
  () =>
    ({
      mine: '暂无运行记录。先发布工作流，再发起运行。',
      review: '当前没有需要你审批的工作流。',
      library: '暂无可用工作流。',
      inbox: '暂无站内投递。收件结果会按你的权限重新计算。',
    })[tab.value],
)
const keys = new Map<string, string>()
let timer = 0,
  seq = 0
async function load(quiet = false) {
  const t = ++seq
  clearTimeout(timer)
  if (!quiet) busy.value = true
  error.value = ''
  try {
    if (tab.value === 'library') {
      const [list, agents] = await Promise.all([flows.list(), can('edit') ? ai.agents() : undefined])
      if (t !== seq) return
      records.value = list
      if (agents) staff.value = availableStaff(agents.items)
    } else {
      const items = await flows.runs(tab.value)
      if (t !== seq) return
      runs.value = items
      const run = route.query.run
      if (typeof run === 'string' && run) {
        if (
          route.query.space != null &&
          workspacePath() !== (route.query.space === '0' ? '/api' : '/api/w/' + route.query.space)
        ) {
          error.value = ui('请切换到与报告对应的工作空间后重新打开此链接。')
          return
        }
        const match = items.find((x) => String(x.id) === run)
        if (match) {
          current.value = match
          return
        }
        error.value = ui('当前列表中没有这份报告，请检查账号、审批状态和报告编号。')
        return
      }
      if (items.some(active) || tab.value !== 'mine')
        timer = window.setTimeout(() => load(true), tab.value === 'mine' ? 3000 : 12000)
    }
  } catch (e) {
    if (t === seq) error.value = message(e)
  } finally {
    if (t === seq) busy.value = false
  }
}
function reloadTab() {
  current.value = undefined
  editor.value = undefined
  template.value = false
  drafting.value = false
  runs.value = []
  void load()
}
function switchTo(k: Tab) {
  if (k === tab.value && !route.query.run) {
    reloadTab()
    return
  }
  void router.replace({ path: '/workflows', query: { tab: k } })
}
watch(
  () => route.fullPath,
  () => {
    if (route.name === 'workflows') reloadTab()
  },
  { immediate: true },
)
onBeforeUnmount(() => {
  clearTimeout(timer)
  seq++
})
function useProposal(spec: Definition) {
  drafting.value = false
  open(spec)
}
function open(v?: Definition, f?: Flow) {
  versions.value = undefined
  const first = makeNode('agent')
  const employee = staff.value[0],
    s = employee?.skills[0]
  if (employee && s) {
    first.agentId = employee.id
    first.skillId = s.skillId
    first.sourceId = s.sources[0]
    first.name = employee.name
  }
  editor.value = { initial: v ? clean(v) : { name: '', note: '', nodes: [first], recipients: [] }, record: f }
}
function show(x: Execution, k: Tab = tab.value) {
  void router.push({ path: '/workflows', query: { tab: k, run: x.id } })
}
const runForm = ref<{ flow: Flow; params: Parameter[]; values: Record<string, string> }>()
async function act(
  f: Flow,
  action: 'publish' | 'pause' | 'remove' | 'start' | 'versions',
  inputs?: Record<string, string>,
) {
  if (saving.value) return
  if (
    action === 'publish' &&
    !(await confirmAction(
      ui('发布「') +
        f.draft.name +
        ui('」为 v') +
        (f.version + 1) +
        '。' +
        (f.version ? ui('旧版触发令牌和未完成的运行会失效。') : '') +
        (f.draft.schedule ? ui('将同时启用定时执行。') : ''),
      ui('确认发布'),
    ))
  )
    return
  if (
    action === 'pause' &&
    !(await confirmAction(ui('停用将停止后续执行、未完成的运行和内网触发。'), ui('确认停用')))
  )
    return
  if (
    action === 'remove' &&
    !(await confirmAction(ui('删除未发布的草稿「') + f.draft.name + '」？', ui('删除草稿')))
  )
    return
  if (
    action === 'start' &&
    f.dirty &&
    !inputs &&
    !(await confirmAction(
      ui('本次执行已发布的 v') + f.version + ui('，当前草稿尚未生效。'),
      ui('运行已发布版'),
    ))
  )
    return
  saving.value = true
  try {
    if (action === 'start') {
      if (!inputs) {
        const params = f.dirty ? await flows.parameters(f) : f.draft.inputs
        if (params?.length) {
          runForm.value = {
            flow: f,
            params,
            values: Object.fromEntries(params.map((p) => [p.key, p.default])),
          }
          return
        }
      }
      const id = f.id + '-' + f.version + '-' + JSON.stringify(inputs || {})
      const nonce = keys.get(id) ?? key()
      keys.set(id, nonce)
      const x = await flows.start(f, nonce, inputs)
      runForm.value = undefined
      keys.delete(id)
      show(x, 'mine')
      return
    }
    if (action === 'versions') {
      versions.value = { flow: f, items: await flows.versions(f.id) }
      return
    }
    if (action === 'publish') await flows.publish(f)
    if (action === 'pause') await flows.pause(f)
    if (action === 'remove') await flows.remove(f)
    success(action === 'publish' ? ui('工作流已发布') : action === 'pause' ? ui('已停用') : ui('已删除草稿'))
    await load(true)
  } catch (e) {
    notifyError(e)
  } finally {
    saving.value = false
  }
}
function openHook(f?: Flow) {
  hook.value = f
  token.value = ''
  issue.value = ''
}
async function rotate(revoke = false) {
  const f = hook.value
  if (!f || saving.value) return
  if (
    f.hasHook &&
    !(await confirmAction(ui('原有令牌会立即失效。'), revoke ? ui('撤销令牌') : ui('更换令牌')))
  )
    return
  saving.value = true
  issue.value = ''
  try {
    const res = await flows.token(f, revoke)
    f.hasHook = !revoke
    f.revision = res.revision
    token.value = res.token
    if (revoke) openHook()
  } catch (e) {
    issue.value = message(e)
  } finally {
    saving.value = false
  }
}
async function copyToken() {
  try {
    await navigator.clipboard.writeText(token.value)
    issue.value = ui('已复制，请妥善保管。')
  } catch {
    issue.value = ui('请选中文字手动复制。')
  }
}
</script>
<template>
  <FlowEditor
    v-if="editor"
    :record="editor.record"
    :initial="editor.initial"
    :staff="staff"
    @close="editor = undefined"
    @saved="switchTo('library')"
  />
  <FlowDetail v-else-if="current" :item="current" :review="tab === 'review'" @close="switchTo(tab)" />
  <div v-else class="page sys-page">
    <div class="title-row">
      <div>
        <h1>{{ ui('工作流') }}</h1>
        <p>{{ ui('安排数字员工协作，把指标和资料汇成报告，按权限交付给同事。') }}</p>
      </div>
      <div class="actions">
        <button :disabled="busy" @click="load()">
          <RefreshCw :class="{ spin: busy }" />
          {{ ui('刷新') }}
        </button>
        <button v-if="tab === 'library' && can('edit')" :disabled="busy || !!error" @click="drafting = true">
          <FileChartColumn />
          {{ ui('一句话生成') }}
        </button>
        <button class="primary" v-if="can('edit')" :disabled="busy || !!error" @click="open()">
          <Plus />
          {{ ui('新建工作流') }}
        </button>
      </div>
    </div>
    <div class="tabs" v-if="tabs.length">
      <button v-for="t in tabs" :key="t.key" @click="switchTo(t.key)" :class="{ selected: t.key === tab }">
        <component :is="t.icon" />
        {{ t.label }}
      </button>
    </div>
    <Empty v-if="busy || error" :busy="busy" :error="error" :text="ui('正在读取')" />
    <template v-else-if="tab === 'library'">
      <ReportPrompt
        v-if="drafting && can('edit')"
        :staff="staff"
        @use="useProposal"
        @close="drafting = false"
      />
      <section v-if="can('edit') && (!records.length || template)" class="panel showcase">
        <div class="panel-head">
          <div class="row">
            <span class="tile"><FileChartColumn /></span>
            <div>
              <div class="row wrap">
                <h2>{{ ui('经营周报') }}</h2>
                <span class="tag">{{ ui('示例模板') }}</span>
              </div>
              <p>{{ ui('两位员工同时工作，先查近七天数据和指标口径，再汇总报告。') }}</p>
            </div>
          </div>
          <button @click="open(sample)" class="primary">
            {{ ui('使用周报模板') }}
            <ArrowUpRight />
          </button>
        </div>
        <FlowMap :staff="staff" :nodes="sample.nodes" />
        <div class="bottom row">
          <ShieldCheck />
          {{ ui('执行时使用你的业务权限。需要发送给同事时，在编排页加入审批与投递。') }}
        </div>
      </section>
      <div v-if="can('edit') || records.length" class="spread wrap">
        <div class="row">
          <h2>{{ ui('我的工作流') }}</h2>
          <small>{{ ui('{0} 个', records.length) }}</small>
        </div>
        <button v-if="records.length && can('edit')" class="flat" @click="template = !template">
          {{ template ? ui('收起周报模板') : ui('查看周报模板') }}
        </button>
      </div>
      <div class="library" v-if="records.length">
        <section class="panel stack flow-card" v-for="f in records" :key="f.id">
          <div class="row">
            <span class="tile"><Workflow /></span>
            <div class="grow">
              <div class="row wrap">
                <h2>{{ f.draft.name }}</h2>
                <span class="tag" :class="{ positive: f.enabled }">
                  {{ f.enabled ? ui('已发布 v') + f.version : f.version ? ui('已停用') : ui('草稿') }}
                </span>
                <span v-if="f.dirty && f.version" class="tag warn">{{ ui('有未发布修改') }}</span>
              </div>
              <small>
                {{
                  ui(
                    '{0} 个节点 · {1} 个执行步骤 · {2} 更新',
                    f.draft.nodes.length,
                    f.draft.nodes.filter((x) => x.kind === 'agent').length,
                    dateTime(f.updatedAt),
                  )
                }}
              </small>
            </div>
          </div>
          <p v-if="f.draft.note">{{ f.draft.note }}</p>
          <div class="line row wrap">
            <CalendarClock />
            {{ cadence(f.draft.schedule) }}{{ f.dirty && f.version ? ui('（草稿）') : '' }}
            <small v-if="f.nextAt">{{ ui('下次执行 {0}', dateTime(f.nextAt)) }}</small>
            <small v-if="f.hasHook">{{ ui('已连接内网触发') }}</small>
          </div>
          <div class="alert bad" v-if="f.issue">{{ f.issue }}</div>
          <div class="actions">
            <button
              v-if="can('run') && f.enabled"
              class="primary"
              :disabled="saving"
              @click="act(f, 'start')"
            >
              <Play />
              {{ ui('运行') }}
            </button>
            <button
              v-if="can('publish') && can('run')"
              :class="{ primary: !f.enabled }"
              :disabled="saving"
              @click="act(f, 'publish')"
            >
              <Upload />
              {{ f.version ? ui('重新发布') : ui('发布') }}
            </button>
            <button v-if="can('edit')" @click="open(f.draft, f)">
              <PencilLine />
              {{ ui('编排') }}
            </button>
            <button v-if="can('edit') && f.version" class="flat" @click="act(f, 'versions')">
              <History />
              {{ ui('版本') }}
            </button>
            <button v-if="can('hook') && f.enabled" class="flat" @click="openHook(f)">
              <Webhook />
              {{ ui('触发') }}
            </button>
            <button
              class="icon"
              :title="ui('停用')"
              :aria-label="ui('停用')"
              v-if="can('publish') && f.enabled"
              @click="act(f, 'pause')"
            >
              <Pause />
            </button>
            <button
              class="icon"
              v-if="can('edit') && !f.version"
              :title="ui('删除草稿')"
              :aria-label="ui('删除草稿')"
              @click="act(f, 'remove')"
            >
              <Trash2 />
            </button>
          </div>
        </section>
      </div>
      <div v-else class="panel blank row">
        <div class="tile dim"><Workflow /></div>
        <div>
          <h3>{{ ui('尚未创建工作流') }}</h3>
          <p>
            {{
              can('edit')
                ? ui('使用上方示例或新建空白流程，发布后即可运行。')
                : ui('请联系管理员分配编排权限。')
            }}
          </p>
        </div>
      </div>
    </template>
    <section v-else class="panel">
      <div class="panel-head">
        <h2>{{ tabs.find((t) => t.key === tab)?.label }}</h2>
        <small>{{ ui('最近 {0} 条', runs.length) }}</small>
      </div>
      <Empty v-if="!runs.length" :text="ui(empty)" />
      <div v-else class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>{{ ui('工作流') }}</th>
              <th>{{ tab === 'review' ? ui('发起人') : ui('触发方式') }}</th>
              <th>{{ ui('状态') }}</th>
              <th>{{ ui('发起时间') }}</th>
              <th>{{ ui('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="x in runs" :key="x.id">
              <td>
                <b>{{ x.title }}</b>
                <small class="sys-code">#{{ x.id }} · v{{ x.version }}</small>
              </td>
              <td>
                {{ x.applicant || triggers[x.trigger] }}
                <small class="sys-code" v-if="x.department">{{ x.department }}</small>
              </td>
              <td>
                <span class="tag" :class="tag(x)">{{ phases[x.state] }}</span>
              </td>
              <td>{{ dateTime(x.createdAt) }}</td>
              <td>
                <button class="flat" @click="show(x)">
                  <ZoomIn />
                  {{ x.canReview ? ui('处理申请') : ui('查看详情') }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
    <Modal v-if="runForm" :title="ui('设置本次输入')" @close="!saving && (runForm = undefined)">
      <form id="wf-inputs" class="stack" @submit.prevent="act(runForm.flow, 'start', runForm.values)">
        <small>
          {{
            ui('仅用于本次运行 · 已发布 v{0}。有审批或投递节点时，输入对相关人员可见。', runForm.flow.version)
          }}
        </small>
        <label v-for="p in runForm.params" :key="p.key">
          {{ p.name }}
          <select v-if="p.type === 'choice' || p.type === 'bool'" v-model="runForm.values[p.key]" required>
            <option v-for="v in p.type === 'bool' ? ['true', 'false'] : p.choices" :key="v">{{ v }}</option>
          </select>
          <input
            v-else
            :type="p.type"
            step="any"
            :value="runForm.values[p.key]"
            @input="runForm.values[p.key] = ($event.target as HTMLInputElement).value"
            required
            maxlength="100"
          />
        </label>
      </form>
      <template #footer>
        <button class="primary" form="wf-inputs" :disabled="saving">{{ ui('确认运行') }}</button>
      </template>
    </Modal>
    <Modal v-if="versions" :title="ui('发布历史')" @close="versions = undefined">
      <div class="stack">
        <small>{{ ui('从历史版本恢复到编辑器，保存为草稿。已发布的版本会保留。') }}</small>
        <div class="row wrap sys-box pad" v-for="v in versions.items" :key="v.version">
          <div class="grow">
            <b>v{{ v.version }} · {{ v.spec.name }}</b>
            <small class="sys-code">
              {{ ui('{0} · {1} 个节点', dateTime(v.createdAt), v.spec.nodes.length) }}
            </small>
          </div>
          <button class="flat" @click="open(v.spec, versions.flow)">{{ ui('载入编辑器') }}</button>
        </div>
      </div>
    </Modal>
    <Modal v-if="hook" :title="ui('内网触发')" @close="openHook()">
      <div class="stack">
        <div class="row">
          <Webhook />
          <b>{{ hook.draft.name }} · v{{ hook.version }}</b>
        </div>
        <p>{{ ui('使用固定的发布配置。请求使用 POST 和 JSON，同一事件编号只触发一次。') }}</p>
        <code class="sample">{{ triggerURL }}</code>
        <code class="sample">
          {{ ui('Authorization: Bearer <令牌>') }}
          <br />
          Content-Type: application/json
          <br />
          <br />
          {"eventId":"report_demo_0001"}
        </code>
        <div v-if="token" class="stack tight">
          <div class="row">
            <LockKeyhole />
            <b>{{ ui('仅本次可见') }}</b>
            <button class="flat" @click="copyToken">
              <Copy />
              {{ ui('复制令牌') }}
            </button>
          </div>
          <code class="sample secret">{{ token }}</code>
        </div>
        <small>
          {{ ui('请通过内网 HTTPS 调用。令牌可以触发任务，不能读取结果。重新发布或停用后原令牌失效。') }}
        </small>
        <div v-if="issue" role="status">{{ issue }}</div>
        <div class="actions">
          <button class="primary" :disabled="saving" @click="rotate()">
            {{ hook.hasHook ? ui('更换令牌') : ui('生成令牌') }}
          </button>
          <button v-if="hook.hasHook" :disabled="saving" @click="rotate(true)">{{ ui('撤销令牌') }}</button>
        </div>
      </div>
    </Modal>
  </div>
</template>
<style scoped>
.showcase {
  overflow: hidden;
}
.tile {
  width: 44px;
  height: 44px;
  flex: none;
  display: grid;
  place-items: center;
  border-radius: 13px;
  background: linear-gradient(147deg, var(--lavender, #e9eaff), var(--lavender, #eff2ff));
  color: var(--brand);
}
.tile svg {
  width: 22px;
  height: 22px;
}
.tile.dim {
  color: var(--body-ink, #637093);
  background: var(--wash, #eef1f9);
}
.showcase .panel-head {
  padding: 24px;
  gap: 16px;
}
.showcase p,
.blank p,
.flow-card p {
  color: var(--muted);
  font-size: 13px;
  margin-top: 4px;
}
.bottom {
  font-size: 13px;
  color: var(--body-ink, #5d6682);
  padding: 17px 24px;
}
.bottom svg {
  color: var(--brand);
}
.blank {
  padding: 24px;
  gap: 14px;
}
.library {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 490px), 1fr));
  gap: 18px;
  align-items: start;
}
.flow-card {
  padding: 21px 23px;
  gap: 14px;
}
.flow-card h2,
.flow-card p,
.showcase p {
  overflow-wrap: anywhere;
}
.flow-card .line {
  padding: 11px 13px;
  background: var(--faint);
  font-size: 13px;
  border-radius: 9px;
  color: var(--body-ink, #535c7b);
}
.flow-card .actions {
  margin-top: auto;
}
.flow-card .actions button {
  font-size: 13px;
  min-height: 33px;
  padding: 6px 10px;
}
.table-wrap {
  overflow: auto;
}
.sample {
  padding: 14px;
  background: var(--lavender, #f3f5fc);
  color: var(--body-ink, #373f65);
  border-radius: 9px;
  overflow-wrap: anywhere;
  user-select: all;
  font-size: 13px;
}
.sample.secret {
  background: var(--tint);
  color: var(--brand);
}
@media (max-width: 560px) {
  .showcase .panel-head,
  .flow-card,
  .blank,
  .bottom {
    padding: 16px;
  }
  .tabs {
    gap: 15px;
  }
}
</style>
