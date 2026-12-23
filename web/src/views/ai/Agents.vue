<script setup lang="ts">
import { ui } from '../../i18n'
import { useRoute } from 'vue-router'
const requestedEmployee = Number(useRoute().query.agent)

import { nextTick, computed, onMounted, onBeforeUnmount, ref, watch } from 'vue'
import {
  Bot,
  Route,
  BookCopy,
  NotebookPen,
  BookmarkPlus,
  ArrowUp,
  ArrowUpRight,
  ChartNoAxesCombined,
  BookOpenText,
  Search,
  Plus,
  History,
  ShieldCheck,
  Wrench,
  PencilLine,
  Trash2,
  RotateCcw,
  LoaderCircle,
} from '@lucide/vue'
import { useWorkspace } from '../../stores/workspace'
import {
  ai,
  kinds,
  key,
  waiting,
  type EmployeeView,
  type MemoryRef,
  type Selection,
  type EmployeeTemplate,
  type Employee,
  type RunDetail,
  type ThreadPage,
  type FileItem,
} from '../../ai'
import SandboxFiles from './SandboxFiles.vue'
import type { Sandbox } from '../../ai'
import { toolArguments, isAction, actionSummary } from '../../toolFields'
import ToolFields from './ToolFields.vue'
import Threads from './Threads.vue'
import MessageFiles from './MessageFiles.vue'
import { uploadData, type Creation, type Provider } from '../../media'
import ChatCreation from './ChatCreation.vue'
import ChatArtifact from './ChatArtifact.vue'
import VoicePanel from './VoicePanel.vue'
import { defineAsyncComponent } from 'vue'
const MediaStudio = defineAsyncComponent(() => import('./Media.vue'))
const linkedRun = ref<RunDetail>()
import { api, message, notifyError, success, confirmAction, workspacePath } from '../../api'
import { questionPeriod } from '../../utils'
import Empty from '../../components/Empty.vue'
import Modal from '../../components/Modal.vue'
import DefaultBindings from './DefaultBindings.vue'
import Lessons from './Lessons.vue'
import { useThreadQueue } from '../../threadQueue'
import type { InputPage } from '../../libraryPages'
import ChatPdf from './ChatPdf.vue'
import EmployeeFiles from './EmployeeFiles.vue'
import AgentEditor from './AgentEditor.vue'
import MemoryPanel from './Memory.vue'
const GrowthHub = defineAsyncComponent(() => import('./GrowthHub.vue'))
const Projects = defineAsyncComponent(() => import('./Projects.vue'))
const growthOpen = ref(false),
  projectsOpen = ref(false)
import AnswerDownload from './AnswerDownload.vue'
import RunResult from './RunResult.vue'
import { useActivity, type Mode } from '../../cooperation'
import InlineBoard from './InlineBoard.vue'
import GoalSuggestion from './GoalSuggestion.vue'
const ChatAssignment = defineAsyncComponent(() => import('./ChatAssignment.vue'))
const ActivityFeed = defineAsyncComponent(() => import('./ActivityFeed.vue'))

const ws = useWorkspace()
const creation = ref<Creation>(),
  providers = ref<Provider[]>([])
const voice = ref<InstanceType<typeof VoicePanel>>()
const voiceSession = ref(0),
  voiceBusy = ref(false)
const canSpeak = computed(
  () =>
    ws.can('ai:media:export') &&
    ws.can('ai:media:generate') &&
    providers.value.some((p) => ['tts', 'stt'].includes(p.kind)),
)
async function loadMedia() {
  if (!ws.can('ai:media:view') || !ws.can('ai:media:generate')) return
  try {
    providers.value = (await api<{ providers: Provider[] }>('/ai/media?providers=1')).providers
  } catch {
    providers.value = []
  }
}
const icons = { data: ChartNoAxesCombined, knowledge: BookOpenText, chat: Bot, tool: Wrench }
const busy = ref(true),
  error = ref(''),
  issue = ref(''),
  allowed = ref(false),
  list = ref<EmployeeView[]>([]),
  id = ref(0),
  search = ref('')
const teaching = ref<{ run?: RunDetail['run'] }>()
const desk = ref<{ seed?: string }>()
async function pickDesk(file: File) {
  desk.value = undefined
  await addFiles([file])
}
const editor = ref<{ current?: Employee }>()
const libraryTab = ref<'private' | 'shared' | 'builtin'>('private'),
  catalog = ref<EmployeeTemplate[]>([]),
  defaultsOpen = ref(false)
const publish = ref(false),
  includeGuides = ref(false),
  description = ref('')
const templateList = ref<EmployeeTemplate[]>(),
  savingTemplate = ref(false),
  templateTitle = ref(''),
  busyTemplate = ref(false),
  templateIssue = ref('')
const employeeBase = computed(() => list.value.find((v) => v.id === id.value))
const skillId = ref(0)
const fields = ref<Record<string, string>>({})
const sandbox = ref<Sandbox>({ files: [], writable: false })
const routing = ref(false),
  recommended = ref('')
async function routeTool() {
  const base = selected.value,
    token = cycle,
    prompt = text.value.trim()
  if (!base || !prompt || processing.value || routing.value) return
  routing.value = true
  try {
    const v = await api<{ matched: boolean; choice?: { skillId: number; name: string; match: string } }>(
      '/ai/agents/' + base.id + '/route-tool',
      { question: prompt },
    )
    if (token !== cycle || text.value.trim() !== prompt) return
    if (!v.matched || !v.choice) {
      recommended.value = '没有唯一匹配，请手动选择工具。'
      return
    }
    if (base.skillId !== v.choice.skillId) {
      skillId.value = v.choice.skillId
      await nextTick()
      text.value = prompt
    }
    recommended.value = '命中「' + v.choice.match + '」，已选择 ' + v.choice.name + '。请核对参数后提交审批。'
  } catch (e) {
    if (token === cycle) issue.value = message(e)
  } finally {
    routing.value = false
  }
}
const selected = computed(() => {
  const u = employeeBase.value
  if (!u) return undefined
  const choice =
    u.skills.find((s) => s.skillId === skillId.value && s.run) ?? u.skills.find((s) => s.run) ?? u.skills[0]
  return { ...u, ...choice }
})
const guideAgent = ref(0)
const availableGuides = computed(() =>
  list.value.filter((v) =>
    v.skills.some(
      (s) =>
        s.guide && s.run && s.kind === 'tool' && !s.extension && (!s.discovery || s.discovery === 'auto'),
    ),
  ),
)
const skillMenu = computed(() => {
  const q = text.value.trim()
  if (!/^\/skill(?:\s|$)/i.test(q)) return
  const key = q.slice(6).trim().toLowerCase()
  return list.value
    .flatMap((emp) =>
      emp.skills
        .filter(
          (s) => s.run && s.discovery !== 'manual' && (emp.name + ' ' + s.skill).toLowerCase().includes(key),
        )
        .map((s) => ({ agent: emp.id, skill: s.skillId, title: emp.name + ' · ' + s.skill, kind: s.kind })),
    )
    .slice(0, 30)
})
async function useSkill(agent: number, skill: number, prompt = '', args: Record<string, unknown> = {}) {
  if (processing.value || pendingFile.value) return
  if (!list.value.find((e) => e.id === agent)?.skills.some((s) => s.skillId === skill && s.run)) return
  if (
    (uploads.value.length || last.value || sandbox.value.files.length) &&
    !(await confirmAction(ui('当前对话会保留在历史中。尚未发送的附件和参数将清空。'), ui('切换技能')))
  )
    return
  clear()
  search.value = ''
  id.value = agent
  await nextTick()
  skillId.value = skill
  await nextTick()
  fields.value = Object.fromEntries(
    Object.entries(args).map(([k, v]) => [k, typeof v === 'string' ? v : JSON.stringify(v)]),
  )
  text.value = prompt
  if (prompt) recommended.value = '模型仅提供参数草稿，请确认后提交审批。'
}
async function suggestTool() {
  const active = selected.value,
    ask = text.value.trim(),
    seq = cycle,
    toolId = guideAgent.value
  if (!active?.guide || !ask || routing.value || processing.value || !toolId) return
  routing.value = true
  try {
    if (
      !(await confirmAction(
        ui(
          '将本次问题和所选员工的工具目录交给当前员工的默认内网模型。选中后仅发送该工具的参数定义，最多计量两次推理。不会执行工具。',
        ),
        ui('生成参数草稿'),
      ))
    )
      return
    if (seq !== cycle || text.value.trim() !== ask) return
    const v = await api<{ agentId: number; skillId: number; arguments: Record<string, unknown> }>(
      '/ai/agents/' + active.id + '/skill-guide',
      { question: ask, chatSkillId: active.skillId, toolAgentId: toolId, consent: true },
    )
    if (seq === cycle && text.value.trim() === ask && guideAgent.value === toolId)
      await useSkill(v.agentId, v.skillId, ask, v.arguments)
  } catch (e) {
    if (seq === cycle) issue.value = message(e)
  } finally {
    routing.value = false
  }
}
const visibleTemplates = computed(() =>
  libraryTab.value === 'private'
    ? templateList.value || []
    : catalog.value.filter((t) => !!t.builtin === (libraryTab.value === 'builtin')),
)
function openTemplates() {
  libraryTab.value = ws.can('ai:agent:template') ? 'private' : 'builtin'
  void showTemplates()
}
function editDefaults() {
  templateList.value = undefined
  defaultsOpen.value = true
}
function updatedDefaults() {
  defaultsOpen.value = false
  void load(id.value)
}
async function showTemplates() {
  templateIssue.value = ''
  try {
    const [mine, all] = await Promise.all([
      ws.can('ai:agent:template') ? ai.templates() : Promise.resolve([]),
      ai.library(),
    ])
    templateList.value = mine
    catalog.value = all
    if (!ws.can('ai:agent:template')) libraryTab.value = 'builtin'
  } catch (e) {
    notifyError(e)
  }
}
function reuse(t: EmployeeTemplate) {
  if (!t.employee || !t.available) return
  editor.value = { current: { ...t.employee, extraSkills: [...t.employee.extraSkills] } }
  templateList.value = undefined
}
async function dropTemplate(t: EmployeeTemplate) {
  if (!(await confirmAction(ui('删除模板「') + t.name + ui('」？已创建的员工保持不变。'), ui('确认删除'))))
    return
  try {
    await ai.deleteTemplate(t.id)
    await showTemplates()
  } catch (e) {
    notifyError(e)
  }
}
async function saveTemplate() {
  if (!employeeBase.value || busyTemplate.value || !templateTitle.value.trim()) return
  busyTemplate.value = true
  try {
    await ai.snapshot(
      employeeBase.value,
      templateTitle.value.trim(),
      publish.value,
      description.value,
      includeGuides.value,
    )
    savingTemplate.value = false
    libraryTab.value = publish.value ? 'shared' : 'private'
    success(publish.value ? ui('已发布到组织模板') : ui('已保存到我的模板'))
  } catch (e) {
    templateIssue.value = message(e)
  } finally {
    busyTemplate.value = false
  }
}
const shown = computed(() =>
  list.value.filter((v) =>
    [v.name, v.note, v.skill, v.goal, ...v.skills.map((s) => s.skill)]
      .join(' ')
      .toLowerCase()
      .includes(search.value.toLowerCase()),
  ),
)
const sourceId = ref(0),
  sources = computed(() => ws.live.filter((s) => selected.value?.sources.includes(s.id)))
const source = computed(() => sources.value.find((s) => s.id === sourceId.value))
const turns = ref<RunDetail[]>([]),
  text = ref(''),
  sending = ref(false)
function composeGoal() {
  if (!text.value.startsWith('/目标 ')) text.value = '/目标 ' + text.value
}
const last = computed(() => turns.value.at(-1))
const assignment = ref<RunDetail>(),
  activityOpen = ref(false)
const availableModes = computed(() =>
  (['plan', 'team', 'goal'] as Mode[]).filter(
    (m) =>
      ws.can('ai:' + m + ':view') &&
      ws.can('ai:' + m + ':run') &&
      (m !== 'plan' || employeeBase.value?.canPlan),
  ),
)
const {
  rows: collaborations,
  error: activityError,
  reload: reloadActivity,
} = useActivity(() => {
  const tid = last.value?.run.threadId
  return availableModes.value.length && tid && id.value
    ? '/ai/agents/' + id.value + '/activity?threadId=' + tid
    : ''
})
function started(boardId: number) {
  assignment.value = undefined
  success(ui('已创建协作任务 #') + boardId)
  void reloadActivity()
}
watch(id, () => {
  assignment.value = undefined
  activityOpen.value = false
})
const threadOpen = ref(false),
  hasOlder = ref(false),
  pendingFile = ref(false),
  fileInput = ref<HTMLInputElement>(),
  preview = ref<FileItem>(),
  uploads = ref<FileItem[]>([]),
  consent = ref(false),
  overrideId = ref(0),
  quote = ref<number>(),
  fragment = ref(''),
  effort = ref(''),
  threadModel = ref(0)
const profile = computed(() =>
  selected.value?.models?.find((m) => m.id === (overrideId.value || selected.value?.modelId)),
)
const changeModel = computed(() => !!last.value?.run.threadId && threadModel.value !== overrideId.value)
const {
  rows: followups,
  active: waitingQueue,
  busy: queuing,
  enqueue,
  cancel: cancelQueued,
} = useThreadQueue(turns, text, issue, (run) => observe(run, cycle))
const canQueue = computed(
  () =>
    !!last.value?.run.threadId &&
    waiting(last.value.run) &&
    ['chat', 'data'].includes(last.value.run.kind) &&
    !sending.value &&
    !queuing.value &&
    !creation.value &&
    !voiceBusy.value &&
    !uploads.value.length &&
    !quote.value,
)
function updateModel() {
  effort.value = ''
  consent.value = false
}
function unquote() {
  quote.value = undefined
  fragment.value = ''
}
const primaryMedia = computed(
  () =>
    selected.value?.models?.find((m) => m.id === (overrideId.value || selected.value?.modelId))?.modalities ||
    [],
)
const eligible = computed(() => (selected.value?.canRoute ? selected.value.models || [] : []))
const media = computed(() => [
  ...new Set([...primaryMedia.value, ...eligible.value.flatMap((m) => m.modalities)]),
])
const needsRoute = computed(() =>
  uploads.value
    .map((v) => (v.mime === 'application/pdf' ? 'pdf' : v.mime.split('/')[0] || ''))
    .filter((k) => k !== 'text' && !primaryMedia.value.includes(k)),
)
const auxiliary = computed(() =>
  needsRoute.value.length
    ? eligible.value.find((m) => needsRoute.value.every((k) => m.modalities.includes(k)))
    : undefined,
)
const cannotSendFiles = computed(
  () => !!uploads.value.length && (!consent.value || (!!needsRoute.value.length && !auxiliary.value)),
)
const accepted = computed(() =>
  [
    '.txt,.md,.docx,.xlsx,.pptx,.html,.csv,.json',
    media.value.includes('image') ? '.png,.jpg,.jpeg' : '',
    '.pdf',
    media.value.includes('video') ? '.mp4' : '',
    media.value.includes('audio') ? '.mp3,.wav' : '',
  ]
    .filter(Boolean)
    .join(','),
)
async function pickFile() {
  const input = fileInput.value
  if (!input || pendingFile.value) return
  const files = Array.from(input.files || [])
  input.value = ''
  await addFiles(files)
}
async function attachWork(f: File) {
  linkedRun.value = undefined
  await addFiles([f])
}
const pdfCheck = ref<{ file: File; pages: InputPage[]; finish: (v?: File) => void }>()
const vision = computed(() =>
  !selected.value?.requiresReview ? eligible.value.find((x) => x.modalities.includes('image')) : undefined,
)
function finishPdf(file?: File) {
  pdfCheck.value?.finish(file)
  pdfCheck.value = undefined
}
async function readPdf(f: File, t: number) {
  const { extractPages } = await import('../../libraryPages')
  const pages = await extractPages(f)
  if (t !== cycle) return
  if (primaryMedia.value.includes('pdf') && pages.every((p) => !p.body)) return f
  return await new Promise<File | undefined>((finish) => {
    pdfCheck.value = { file: f, pages, finish }
  })
}
async function addFiles(files: File[]) {
  const t = cycle
  if (!files.length || pendingFile.value) return
  pendingFile.value = true
  issue.value = ''
  consent.value = false
  try {
    if (files.length + uploads.value.length > 4) throw new Error(ui('最多附加 4 个文件'))
    for (const source of files) {
      if (t !== cycle) return
      const file = /\.pdf$/i.test(source.name) ? await readPdf(source, t) : source
      if (!file || t !== cycle) continue
      if (file.size > 3 * 1024 * 1024) throw new Error(ui('单个文件上限为 3 MiB'))
      if (uploads.value.some((v) => v.name === file.name)) throw new Error(ui('同名文件已存在'))
      const data = await uploadData(file)
      const v = await api<FileItem>('/ai/files/preview', { name: file.name, data })
      if (t !== cycle) return
      uploads.value.push({ ...v, data })
    }
  } catch (e) {
    if (t === cycle) issue.value = message(e)
  } finally {
    if (t === cycle) pendingFile.value = false
  }
}
function discardFile(index: number) {
  uploads.value.splice(index, 1)
  consent.value = false
}
async function resumeThread(v: ThreadPage) {
  const t = v.thread
  if (t.agentId !== id.value) return
  const s = employeeBase.value?.skills.find((s) => s.skillId === t.skillId && s.run)
  if (!s) {
    notifyError(new Error(ui('原技能已不可用')))
    return
  }
  if (t.sourceId && !s.sources.includes(t.sourceId)) {
    notifyError(new Error(ui('原数据源已不可用')))
    return
  }
  threadOpen.value = false
  clear()
  skillId.value = t.skillId
  await nextTick()
  if (t.agentId !== id.value) return
  if (t.sourceId) sourceId.value = t.sourceId
  await nextTick()
  if (t.agentId !== id.value) return
  overrideId.value = t.overrideId || 0
  threadModel.value = overrideId.value
  effort.value = v.items.at(-1)?.run.effort || ''
  turns.value = v.items
  hasOlder.value = v.more
  memoryRefs.value = v.memories || []
  const current = v.items.at(-1)
  if (current && waiting(current.run)) observe(current.run.id, cycle)
}
async function earlier() {
  const t = cycle,
    current = last.value?.run.threadId
  if (!current || processing.value) return
  try {
    const v = await api<ThreadPage>('/ai/threads/' + current + '?before=' + turns.value[0].run.id)
    if (t !== cycle) return
    turns.value = [...v.items, ...turns.value]
    hasOlder.value = v.more
  } catch (e) {
    notifyError(e)
  }
}
async function rewind(d: RunDetail) {
  const thread = d.run.threadId
  if (
    !thread ||
    processing.value ||
    !(await confirmAction(ui('后续问答将退出当前会话，原运行仍可在运行记录中查阅。'), ui('回到此处')))
  )
    return
  const t = cycle
  try {
    const url = '/ai/threads/' + thread,
      v = await api<ThreadPage>(url)
    if (t !== cycle || v.items.at(-1)?.run.id !== last.value?.run.id)
      throw new Error(ui('会话发生变化，请重新打开'))
    await api(url + '/rewind', { revision: v.thread.revision, runId: d.run.id })
    const next = await api<ThreadPage>(url)
    if (t === cycle) await resumeThread(next)
  } catch (e) {
    notifyError(e)
  }
}
function cite(d: RunDetail, part = '') {
  fragment.value = part
  quote.value = d.run.id
}
async function retry(d: RunDetail) {
  if (
    !(await confirmAction(
      d.run.fileCount
        ? ui('同意将原附件重新交给相同的内网模型和获授权的审批人读取，并重新审批和计量。')
        : ui('这会保留原有引用并按当前权限重新审批和计量。'),
      ui('重新生成'),
    ))
  )
    return
  await send(d.question, d)
}
const processing = computed(
  () => sending.value || waitingQueue.value || queuing.value || (!!last.value && waiting(last.value.run)),
)
const lastSuccess = computed(() =>
  turns.value
    .slice()
    .reverse()
    .find((t) => t.run.state === 'succeeded'),
)
let stream: EventSource | undefined
let cycle = 0,
  timer = 0
const prompts = computed(() => {
  const s = source.value
  if (selected.value?.kind === 'data' && s) {
    const first = s.spec.metrics[0],
      dim = s.spec.dimensions[0]
    if (!first) return []
    return [
      questionPeriod(7, s.to) + '的' + first.name,
      s.to + (dim ? ' 按' + dim.name + '查看' : ' ') + first.name,
      questionPeriod(14, s.to) + (s.spec.metrics[1] || first).name + '趋势',
    ]
  }
  if (selected.value?.kind === 'knowledge') return ['指标口径', '复核流程', '投放 ROI 如何计算？']
  return []
})
const memoryOpen = ref(false),
  memoryRefs = ref<MemoryRef[]>([])
function resetMemory() {
  const input = text.value
  clear()
  text.value = input
}
function applyMemory(v: Selection) {
  if (JSON.stringify(v.memories) !== JSON.stringify(memoryRefs.value)) resetMemory()
  memoryRefs.value = v.memories
  if (v.prompt) text.value = v.prompt
  memoryOpen.value = false
}
function clear() {
  creation.value = undefined
  voiceSession.value++
  voiceBusy.value = false
  finishPdf()
  pendingFile.value = false
  desk.value = undefined
  linkedRun.value = undefined
  fields.value = {}
  sandbox.value = { files: [], writable: false }
  recommended.value = ''
  memoryRefs.value = []
  uploads.value = []
  unquote()
  effort.value = ''
  threadModel.value = 0
  overrideId.value = 0
  consent.value = false
  preview.value = undefined
  hasOlder.value = false
  cycle++
  clearTimeout(timer)
  stream?.close()
  turns.value = []
  sending.value = false
  issue.value = ''
  text.value = ''
}
function resetSource() {
  sourceId.value = sources.value.find((s) => s.id === ws.selected)?.id || sources.value[0]?.id || 0
  clear()
}
watch(id, () => {
  skillId.value = 0
  resetSource()
})
watch(skillId, resetSource)
watch(sourceId, clear)
onBeforeUnmount(clear)
async function load(active = 0) {
  busy.value = true
  error.value = ''
  try {
    const data = await ai.agents()
    list.value = data.items
    allowed.value = data.create
    id.value = data.items.find((v) => v.id === active)?.id ?? data.items[0]?.id ?? 0
    resetSource()
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(() => {
  void load(requestedEmployee)
  void loadMedia()
})
async function saved(id: number) {
  editor.value = undefined
  search.value = ''
  await load(id)
}
async function remove(v: EmployeeView) {
  if (
    !(await confirmAction(
      ui('删除「') + v.name + ui('」？仍有关联配置或历史记录的员工将保留。'),
      ui('确认删除'),
    ))
  )
    return
  try {
    await ai.remove('agents', v)
    success(ui('数字员工已删除'))
    await load()
  } catch (e) {
    notifyError(e)
  }
}
async function refresh(runId: number, token: number) {
  if (token !== cycle) return
  clearTimeout(timer)
  issue.value = ''
  try {
    const data = await ai.detail(runId)
    if (token !== cycle || last.value?.run.id !== runId) return
    turns.value.splice(-1, 1, data)
    if (waiting(data.run))
      timer = window.setTimeout(() => refresh(runId, token), data.run.state === 'pending' ? 4000 : 850)
  } catch (e) {
    if (token === cycle) issue.value = message(e)
  }
}
function observe(runId: number, token: number) {
  stream?.close()
  if (!window.EventSource) {
    void refresh(runId, token)
    return
  }
  const events = new EventSource(workspacePath() + '/ai/runs/' + runId + '/stream')
  stream = events
  const finish = () => {
    events.close()
    if (stream !== events || token !== cycle) return
    stream = undefined
    void refresh(runId, token)
  }
  events.addEventListener('progress', (e) => {
    const item = last.value
    if (token !== cycle || !item || item.run.id !== runId || events !== stream) return
    const state = JSON.parse(e.data)
    if (!waiting(state)) {
      finish()
      return
    }
    item.run.state = state.state
    item.run.phase = state.phase
    item.run.switched = state.switched
    item.draft = state.draft
  })
  events.addEventListener('expired', () => {
    if (events === stream) {
      clear()
      issue.value = ui('授权或配置已变化，请刷新后重试。')
    }
  })
  events.onerror = finish
}
async function voiceSubmit(transcript: string) {
  if (
    text.value.trim() ||
    processing.value ||
    uploads.value.length ||
    quote.value ||
    creation.value ||
    pendingFile.value ||
    selected.value?.kind !== 'chat' ||
    transcript.startsWith('/')
  )
    return
  return (await send(transcript, undefined, true))?.id
}
async function send(prompt = text.value, replace?: RunDetail, voiceRequest = false) {
  if (voiceBusy.value && !voiceRequest) return
  const p = selected.value,
    q = prompt.trim() || actionSummary(p?.extension, fields.value)
  if (!replace && skillMenu.value) return
  if (!replace && q && canQueue.value) {
    await enqueue()
    return
  }
  if (!q || processing.value || !p?.run || pendingFile.value || cannotSendFiles.value) return
  const t = cycle
  sending.value = true
  issue.value = ''
  try {
    if (
      changeModel.value &&
      !(await confirmAction(
        ui('新模型将接收授权范围内的历史问答、摘要和本次选择的材料。之前的附件原件不会再次发送。'),
        ui('切换模型并发送'),
      ))
    )
      return
    if (t !== cycle) return
    const intent = replace ? undefined : creation.value
    if (intent) {
      const service = providers.value.find((x) => x.alias === intent.provider)
      if (
        !service ||
        !(await confirmAction(
          ui('本轮回答将交给内网服务「') +
            service.name +
            ui('」生成作品，计入你的创作额度。') +
            (service.kind === 'edit' ? ui('同时发送本轮原图。') : ''),
          ui('确认创作'),
        ))
      )
        return
      if (t !== cycle) return
    }
    const previousId = replace
      ? replace.run.previousId
      : p.kind === 'data' || p.kind === 'chat'
        ? lastSuccess.value?.run.id
        : undefined
    const run = await ai.start(p.id, {
      creation: intent ? { ...intent, confirm: true } : undefined,
      arguments:
        p.extension && !isAction(p.extension)
          ? sandbox.value.files.length || sandbox.value.writable
            ? { ...sandbox.value }
            : undefined
          : p.kind === 'tool'
            ? toolArguments(p.params, fields.value, p.extension)
            : undefined,
      question: q,
      threadId: last.value?.run.threadId,
      quoteId: replace?.run.quoteId || quote.value,
      quoteFragment: replace?.run.quoteFragment || fragment.value || undefined,
      reuseFiles: !!replace?.run.fileCount,
      effort: effort.value || undefined,
      changeModel: changeModel.value,
      replaceId: replace?.run.id,
      overrideId: overrideId.value || undefined,
      files: uploads.value.map(({ name, data }) => ({ name, data })),
      consent: consent.value || !!replace?.run.fileCount,
      routeFiles: !!auxiliary.value,
      routeModelId: auxiliary.value?.id,
      memories: p.kind === 'chat' ? memoryRefs.value : undefined,
      key: key(),
      skillId: p.skillId,
      sourceId: p.kind === 'data' ? sourceId.value : undefined,
      previousId,
    })
    if (t !== cycle) return
    if (replace) turns.value.pop()
    creation.value = undefined
    fields.value = {}
    sandbox.value = { files: [], writable: false }
    recommended.value = ''
    uploads.value = []
    consent.value = false
    unquote()
    threadModel.value = overrideId.value
    turns.value.push({ question: q, run })
    text.value = ''
    if (turns.value.length > 12) {
      turns.value.shift()
      hasOlder.value = true
    }
    observe(run.id, t)
    return run
  } catch (e) {
    if (t === cycle) issue.value = message(e)
  } finally {
    if (t === cycle) sending.value = false
  }
}
async function cancel() {
  const p = last.value?.run,
    t = cycle
  if (!p || !waiting(p) || !(await confirmAction(ui('确认取消当前运行？'), ui('取消运行')))) return
  try {
    await ai.cancel(p.id)
    stream?.close()
  } catch (e) {
    notifyError(e)
  }
  await refresh(p.id, t)
}
function reloadRun() {
  if (last.value) void refresh(last.value.run.id, cycle)
}
function beginTemplate(name: string) {
  publish.value = false
  includeGuides.value = false
  description.value = ''
  savingTemplate.value = true
  templateTitle.value = name
  templateIssue.value = ''
}
</script>

<template>
  <div class="page sys-page">
    <div class="title-row">
      <div>
        <h1>{{ ui('数字员工') }}</h1>
        <p>{{ ui('选择一位员工开始对话，数据和文档按你的权限读取。') }}</p>
      </div>
      <div class="actions">
        <button v-if="ws.can('ai:agent:memory') || ws.can('ai:agent:evolve')" @click="growthOpen = true">
          <NotebookPen />
          {{ ui('记忆与技能') }}
        </button>
        <button
          v-if="ws.can('ai:tool:project') && list.some((x) => x.skills.some((s) => s.extension?.workspace))"
          @click="projectsOpen = true"
        >
          {{ ui('我的项目') }}
        </button>
        <RouterLink
          v-if="selected?.canPlan && selected.run"
          :to="{ path: '/plans', query: { agent: selected.id } }"
          class="btn"
        >
          <Route />
          {{ ui('用当前员工规划') }}
        </RouterLink>
        <RouterLink v-if="ws.can('ai:run:view')" class="btn" to="/runs">
          <History />
          {{ ui('运行记录') }}
        </RouterLink>
        <button v-if="allowed" @click="openTemplates">
          <BookCopy />
          {{ ws.can('ai:agent:template') ? ui('我的模板') : ui('员工模板') }}
        </button>
        <button v-if="allowed" class="primary" @click="editor = {}">
          <Plus />
          {{ ui('新增数字员工') }}
        </button>
      </div>
    </div>
    <Empty
      v-if="busy || error || !selected"
      class="panel"
      :text="ui('没有可用的数字员工，请联系管理员分配角色。')"
      :busy="busy"
      :error="error"
    />
    <div v-else class="sys-layout employees">
      <section class="panel sys-directory">
        <div class="panel-head">
          <h2>
            {{ ui('员工目录') }}
            <small>{{ ui('{0} 位', list.length) }}</small>
          </h2>
        </div>
        <div class="dir-search">
          <label class="input-icon">
            <Search />
            <input v-model.trim="search" :aria-label="ui('搜索员工')" :placeholder="ui('搜索名称或技能')" />
          </label>
        </div>
        <div class="sys-dir-list">
          <button
            v-for="v in shown"
            :key="v.id"
            class="dir-item"
            :aria-pressed="id === v.id"
            @click="id = v.id"
          >
            <span class="sys-symbol" :class="v.kind"><component :is="icons[v.kind]" /></span>
            <span class="grow">
              <b>{{ v.name }}</b>
              <small>
                {{
                  v.active
                    ? v.skills.length > 1
                      ? v.skills.length + ui(' 项技能')
                      : kinds[v.kind]
                    : ui('已停用')
                }}{{ v.requiresReview ? ui(' · 需审批') : '' }}
              </small>
            </span>
          </button>
          <small v-if="!shown.length" class="pad">{{ ui('没有匹配的员工。') }}</small>
        </div>
      </section>
      <section class="panel workroom" :class="{ actionRoom: isAction(selected.extension) }">
        <div class="panel-head">
          <div class="row">
            <span class="sys-symbol large" :class="selected.kind">
              <component :is="icons[selected.kind]" />
            </span>
            <div class="stack tight">
              <h2>{{ selected.name }}</h2>
              <small>{{ selected.skill }} · {{ selected.model }}</small>
            </div>
          </div>
          <div class="actions">
            <button class="flat" v-if="turns.length" @click="clear">
              <RotateCcw />
              {{ ui('新对话') }}
            </button>
            <button
              v-if="allowed && ws.can('ai:agent:template')"
              :aria-label="ui('保存为模板')"
              :title="ui('保存为模板')"
              class="icon"
              @click="beginTemplate(selected.name)"
            >
              <BookmarkPlus />
            </button>
            <button v-if="selected.edit" class="flat" @click="editor = { current: employeeBase }">
              <PencilLine />
              {{ ui('编辑') }}
            </button>
            <button
              v-if="selected.remove"
              :aria-label="ui('删除数字员工')"
              class="icon"
              @click="remove(selected)"
            >
              <Trash2 />
            </button>
          </div>
        </div>
        <div class="skillbar" v-if="selected.skills.length > 1">
          <button
            v-for="s in selected.skills"
            :key="s.skillId"
            :disabled="!s.run || processing"
            :aria-pressed="s.skillId === selected.skillId"
            class="flat"
            @click="skillId = s.skillId"
          >
            <component :is="icons[s.kind]" />
            {{ s.skill }}
          </button>
        </div>
        <div v-if="!selected.run" class="pad">
          <Empty
            :text="
              selected.available
                ? ui('没有同时授予员工和对应业务操作的角色，或当前没有可用数据源。')
                : ui('员工、模型或技能未启用，请核对配置。')
            "
          />
        </div>
        <template v-else>
          <div class="toolbar-area">
            <button
              v-if="selected.kind === 'chat' && availableModes.includes('goal')"
              class="flat"
              :disabled="processing"
              @click="composeGoal"
            >
              {{ ui('目标指令') }}
            </button>
            <button v-if="availableModes.length" class="flat" @click="activityOpen = true">
              {{ ui('员工协作记录') }}
            </button>
            <button class="flat" @click="threadOpen = true">
              <History />
              {{ ui('历史会话') }}
            </button>
            <select
              v-if="(selected.models?.length || 0) > 1"
              v-model="overrideId"
              :aria-label="ui('会话模型')"
              @change="updateModel"
              :disabled="!!uploads.length || processing"
            >
              <option v-for="(m, i) in selected.models" :key="m.id" :value="i ? m.id : 0">
                {{ m.name }}{{ i ? '' : ui(' · 默认') }}
              </option>
            </select>
            <select
              v-if="profile?.reasoning"
              v-model="effort"
              :disabled="processing"
              :aria-label="ui('推理强度')"
            >
              <option value="">{{ ui('默认推理') }}</option>
              <option value="low">{{ ui('轻量推理') }}</option>
              <option value="medium">{{ ui('标准推理') }}</option>
              <option value="high">{{ ui('深入推理') }}</option>
            </select>
            <button v-if="selected.workspace" class="flat" @click="desk = {}">{{ ui('个人工作区') }}</button>
            <button class="flat" v-if="selected.memory" :disabled="processing" @click="memoryOpen = true">
              <NotebookPen />
              {{ ui('个人记忆{0}', memoryRefs.length ? ' · ' + memoryRefs.length : '') }}
            </button>
            <select v-if="selected.kind === 'data'" :aria-label="ui('问数数据源')" v-model="sourceId">
              <option v-for="s in sources" :value="s.id" :key="s.id">{{ s.name }}</option>
            </select>
            <span class="tag" :class="{ warn: selected.requiresReview }">
              <ShieldCheck />
              {{ selected.requiresReview ? ui('提交后需审批') : ui('按本人权限执行') }}
            </span>
          </div>
          <div v-if="!turns.length && !isAction(selected.extension)" class="welcome">
            <div class="emblem" :class="selected.kind"><component :is="icons[selected.kind]" /></div>
            <h2>{{ selected.greeting || selected.name }}</h2>
            <p v-if="selected.goal || selected.note">{{ selected.goal || selected.note }}</p>
            <div class="suggestions">
              <button v-for="p in prompts" :key="p" @click="text = p">
                {{ p }}
                <ArrowUpRight />
              </button>
            </div>
          </div>
          <div v-else-if="turns.length" class="timeline">
            <button v-if="hasOlder" @click="earlier" :disabled="processing">
              {{ ui('展开之前的问答') }}
            </button>
            <p v-if="activityError" class="alert bad">{{ activityError }}</p>
            <template v-for="t in turns" :key="t.run.id">
              <RunResult
                :data="t"
                :selectable="!processing && t.run.kind === 'chat'"
                @fragment="cite(t, $event)"
              />
              <ChatArtifact v-if="t.run.artifactKind && ws.can('ai:media:view')" :run="t.run" />
              <GoalSuggestion
                v-if="t.answer?.goalTool && availableModes.includes('goal')"
                :run="t.run"
                :tool="t.answer.goalTool"
                :activities="collaborations"
                @changed="started"
              />
              <InlineBoard
                v-for="x in collaborations.filter((x) => x.parentRunId === t.run.id)"
                :key="x.id"
                :item="x"
                @changed="reloadActivity"
              />
              <AnswerDownload
                v-if="
                  t.answer &&
                  t.run.threadId &&
                  t.run.kind !== 'tool' &&
                  ws.can('ai:agent:export') &&
                  (t.run.kind !== 'data' || ws.can('bi:query:export'))
                "
                :id="t.run.id"
                :can-share="
                  t.run.kind === 'chat' &&
                  !t.run.fileCount &&
                  !t.run.quoteId &&
                  !t.run.memoryCount &&
                  !t.run.factCount
                "
                :until="t.run.transcriptUntil"
              />
              <div v-if="!processing && t.run.threadId" class="row wrap turn-actions">
                <button
                  v-if="
                    canSpeak &&
                    t.answer?.text &&
                    t.run.kind === 'chat' &&
                    providers.some((p) => p.kind === 'tts')
                  "
                  class="flat"
                  :disabled="voiceBusy"
                  @click="voice?.read(t)"
                >
                  {{ ui('朗读回答') }}
                </button>
                <button v-if="t.answer && availableModes.length" class="flat" @click="assignment = t">
                  {{ ui('发起协作') }}
                </button>
                <button
                  v-if="selected.workspace && t.answer?.text && t.run.kind === 'chat'"
                  class="flat"
                  @click="desk = { seed: t.answer.text }"
                >
                  {{ ui('另存工作区') }}
                </button>
                <button v-if="t.run.kind === 'chat' && t.answer" class="flat" @click="cite(t)">
                  {{ ui('引用回答') }}
                </button>
                <button
                  v-if="t.run.kind === 'chat' && t.answer && ws.can('ai:media:view')"
                  class="flat"
                  @click="linkedRun = t"
                >
                  {{ ui('创作与作品') }}
                </button>
                <button v-if="t.answer && t.run.id !== last?.run.id" class="flat" @click="rewind(t)">
                  {{ ui('回到此处') }}
                </button>
                <button
                  v-if="
                    t.run.id === last?.run.id &&
                    t.run.kind !== 'tool' &&
                    !changeModel &&
                    !quote &&
                    !uploads.length &&
                    ['succeeded', 'failed'].includes(t.run.state)
                  "
                  class="flat"
                  @click="retry(t)"
                >
                  {{ ui('重新生成') }}
                </button>
              </div>
            </template>
            <div
              v-if="last && selected.canLearn && ['failed', 'succeeded'].includes(last.run.state)"
              class="actions"
            >
              <button class="flat" @click="teaching = { run: last.run }">{{ ui('提炼技能经验') }}</button>
            </div>
            <div v-if="last && waiting(last.run)" class="actions">
              <button v-if="issue" @click="reloadRun">{{ ui('重新获取') }}</button>
              <button v-if="ws.can('ai:run:cancel')" @click="cancel">{{ ui('取消运行') }}</button>
            </div>
          </div>
          <div class="compose">
            <div class="alert bad" v-if="issue" role="alert">{{ issue }}</div>
            <small v-if="text.startsWith('/目标 ') && selected.kind === 'chat'">
              {{ ui('说明要创建的目标、追加的验收条件或完成申请。员工先提出建议，确认后才执行。') }}
            </small>
            <div v-if="followups.length" class="stack tight" aria-live="polite">
              <div v-for="x in followups" :key="x.id" class="row tight">
                <small class="break">
                  {{ x.state === 'blocked' ? ui('上轮未成功，已停止') : ui('排队中') }} · {{ x.question }}
                </small>
                <button class="flat" :disabled="queuing" @click="cancelQueued(x.id)">{{ ui('移除') }}</button>
              </div>
            </div>
            <div class="row wrap" v-if="quote">
              <small class="break">
                {{ ui('引用回答 #{0} · {1}', quote, fragment || ui('最多 2000 字')) }}
              </small>
              <button class="flat" @click="unquote">{{ ui('取消引用') }}</button>
            </div>
            <div v-if="uploads.length" class="stack tight upload-area">
              <div class="row wrap">
                <span v-for="(u, i) in uploads" :key="u.digest + u.name" class="row tight">
                  <button class="flat break" @click="preview = u">{{ u.name }}</button>
                  <button class="flat" @click="discardFile(i)">{{ ui('移除') }}</button>
                </span>
              </div>
              <small v-if="needsRoute.length && !auxiliary" class="alert bad">
                {{ ui('没有获准处理这些附件的专用模型，请移除不支持的文件或分批提交。') }}
              </small>
              <label v-else class="check">
                <input type="checkbox" v-model="consent" />
                <span v-if="auxiliary">
                  {{
                    ui(
                      '同意将 {0} 份附件交给内网的「{1}」识别，主模型读取转录结果和其余附件。获授权的审批人可查看附件。',
                      needsRoute.length,
                      auxiliary.name,
                    )
                  }}
                </span>
                <span v-else>{{ ui('同意本轮内网模型及获授权的审批人读取所选附件') }}</span>
              </label>
            </div>
            <div class="skill-finder" v-if="skillMenu" role="group" :aria-label="ui('技能菜单')">
              <small>{{ ui('选择获准使用的技能，继续输入可筛选') }}</small>
              <button
                v-for="v in skillMenu"
                class="flat"
                :disabled="processing || pendingFile"
                :key="v.agent + '-' + v.skill"
                @click="useSkill(v.agent, v.skill)"
              >
                {{ v.title }}
                <small>{{ kinds[v.kind] }}</small>
              </button>
              <span v-if="!skillMenu.length">{{ ui('没有匹配的技能') }}</span>
            </div>
            <div
              v-else-if="selected.kind === 'chat' && selected.guide && availableGuides.length && !overrideId"
              class="row wrap"
            >
              <select :aria-label="ui('查找工具的员工')" v-model.number="guideAgent">
                <option :value="0">{{ ui('选择工具员工') }}</option>
                <option v-for="v in availableGuides" :key="v.id" :value="v.id">{{ v.name }}</option>
              </select>
              <button
                class="flat"
                :disabled="
                  !guideAgent || processing || routing || !text.trim() || Array.from(text).length > 700
                "
                @click="suggestTool"
              >
                <Wrench />
                {{ ui('推荐工具参数') }}
              </button>
            </div>
            <template v-if="selected.kind === 'tool'">
              <div
                class="row wrap"
                v-if="selected.skills.filter((s) => s.kind === 'tool' && s.run).length > 1"
              >
                <button class="flat" @click="routeTool" :disabled="!text.trim() || processing || routing">
                  <Wrench />
                  {{ ui('按问题匹配工具') }}
                </button>
              </div>
              <small v-if="recommended" role="status">{{ recommended }}</small>
              <SandboxFiles
                v-if="selected.extension && (selected.extension.readFiles || selected.extension.writeFiles)"
                v-model="sandbox"
                :extension="selected.extension"
                :disabled="processing"
              />
              <ToolFields
                v-else-if="selected.params"
                v-model="fields"
                :params="selected.params"
                :extension="selected.extension"
              />
            </template>
            <div class="row wrap tight" v-if="selected.kind === 'chat' && providers.length">
              <ChatCreation
                v-if="ws.can('ai:media:chat') && ws.access?.features?.chatCreation"
                :providers="providers"
                :disabled="!!processing || voiceBusy"
                v-model="creation"
              />
              <VoicePanel
                v-if="canSpeak"
                :key="voiceSession"
                ref="voice"
                :providers="providers"
                :last="last"
                :busy="!!processing"
                :submit="voiceSubmit"
                :can-auto="
                  !text.trim() &&
                  !uploads.length &&
                  !quote &&
                  !creation &&
                  !pendingFile &&
                  !selected.requiresReview
                "
                v-model="text"
                @active="voiceBusy = $event"
              />
            </div>
            <div class="row editor">
              <button
                v-if="!isAction(selected.extension)"
                class="icon"
                :disabled="processing || pendingFile"
                :aria-label="ui('查找技能')"
                :title="ui('查找技能 /skill')"
                @click="text = skillMenu ? '' : '/skill ' + text"
              >
                <BookOpenText />
              </button>
              <template v-if="selected.attach">
                <input hidden type="file" ref="fileInput" multiple :accept="accepted" @change="pickFile" />
                <button
                  class="icon"
                  :aria-label="ui('添加附件')"
                  :title="ui('文件上限 3 MiB · ') + accepted"
                  :disabled="processing || pendingFile || uploads.length >= 4"
                  @click="fileInput?.click()"
                >
                  <Plus />
                </button>
              </template>
              <textarea
                :aria-label="ui('发给数字员工')"
                rows="2"
                :placeholder="
                  isAction(selected.extension)
                    ? ui('补充审批说明（选填）')
                    : ui('向') + selected.name + ui('提问…')
                "
                v-model="text"
                :maxlength="selected.kind === 'chat' ? 4000 : selected.kind === 'knowledge' ? 500 : 700"
                @keydown.enter.exact.prevent="!$event.isComposing && send()"
              />
              <button
                class="primary"
                :class="isAction(selected.extension) ? 'submit-action' : 'icon'"
                :disabled="
                  voiceBusy ||
                  !!skillMenu ||
                  (processing && !canQueue) ||
                  (!text.trim() && !isAction(selected.extension)) ||
                  pendingFile ||
                  cannotSendFiles
                "
                :aria-label="
                  isAction(selected.extension) ? ui('提交审批') : canQueue ? ui('追问排队') : ui('发送问题')
                "
                @click="send()"
              >
                <span v-if="isAction(selected.extension)">{{ ui('提交审批') }}</span>
                <Plus v-else-if="canQueue" />
                <LoaderCircle v-else-if="processing" class="spin" />
                <ArrowUp v-else />
              </button>
            </div>
            <small>
              {{
                selected.requiresReview
                  ? isAction(selected.extension)
                    ? ui('参数和说明将交给另一人审批。请勿填写密码、令牌或业务机密。')
                    : ui('提交的问题会展示给获授权的审批人。')
                  : selected.kind === 'chat'
                    ? ui('文本由内网模型生成，重要结论请核实。')
                    : ui('运行结果仅对发起人可见。')
              }}
              <button class="flat" v-if="ws.can('ai:agent:teach')" @click="teaching = {}">
                {{ ui('我的经验') }}
              </button>
              {{ ui('Enter 发送') }}
            </small>
          </div>
        </template>
      </section>
    </div>
    <GrowthHub v-if="growthOpen" @close="growthOpen = false" />
    <Projects v-if="projectsOpen" @close="projectsOpen = false" />
    <MemoryPanel
      v-if="memoryOpen && selected"
      :employee="selected"
      :selection="memoryRefs"
      :prompt="text"
      @apply="applyMemory"
      @invalidate="resetMemory"
      @close="memoryOpen = false"
    />
    <Modal v-if="savingTemplate" :title="ui('保存为模板')" @close="savingTemplate = false">
      <div class="stack">
        <label>
          {{ ui('模板名称') }}
          <input v-model.trim="templateTitle" maxlength="48" autofocus />
        </label>
        <label>
          {{ ui('用途说明') }}
          <input v-model.trim="description" maxlength="240" :placeholder="ui('例如 适用于区域经营复盘')" />
        </label>
        <label class="check" v-if="ws.can('ai:agent:publish')">
          <input type="checkbox" v-model="publish" />
          {{ ui('发布为组织模板') }}
        </label>
        <label class="check" v-if="employeeBase?.bindings.guides?.length">
          <input type="checkbox" v-model="includeGuides" />
          {{ ui('包含工作手册原文') }}
        </label>
        <div v-if="publish" class="alert">
          {{ ui('配置中的提示词和所选手册将向有创建权限的同事公开，请确认不含敏感资料。') }}
        </div>
        <small>{{ ui('只复制当前配置。技能和模型保留引用，不含运行历史、记忆或人员授权。') }}</small>
        <div v-if="templateIssue" class="alert bad">{{ templateIssue }}</div>
      </div>
      <template #footer>
        <button @click="savingTemplate = false">{{ ui('取消') }}</button>
        <button class="primary" :disabled="!templateTitle || busyTemplate" @click="saveTemplate">
          {{ ui('保存模板') }}
        </button>
      </template>
    </Modal>
    <Modal v-if="templateList" :title="ui('员工模板')" wide @close="templateList = undefined">
      <div class="row wrap" style="margin-bottom: 16px">
        <button
          v-if="ws.can('ai:agent:template')"
          :class="{ primary: libraryTab === 'private' }"
          @click="libraryTab = 'private'"
        >
          {{ ui('个人模板') }}
        </button>
        <button :class="{ primary: libraryTab === 'shared' }" @click="libraryTab = 'shared'">
          {{ ui('组织模板') }}
        </button>
        <button :class="{ primary: libraryTab === 'builtin' }" @click="libraryTab = 'builtin'">
          {{ ui('内置岗位') }}
        </button>
        <span class="grow" />
        <button v-if="ws.can('ai:agent:defaults')" @click="editDefaults">{{ ui('组织默认配置') }}</button>
      </div>
      <Empty
        v-if="!visibleTemplates.length"
        :text="ui('暂无模板。点击数字员工右上角的书签，保存可复用配置。')"
      />
      <div class="stack" v-else>
        <div v-for="t in visibleTemplates" :key="t.id" class="sys-box row wrap pad">
          <BookCopy />
          <div class="grow stack tight">
            <b>{{ t.name }}</b>
            <small>
              {{
                t.available
                  ? t.description || t.employee?.goal || t.employee?.note || ui('可复用配置')
                  : t.issues?.join('，') || ui('关联配置不可用')
              }}
            </small>
          </div>
          <button class="flat" :disabled="!t.available" @click="reuse(t)">{{ ui('从模板创建') }}</button>
          <button
            v-if="!t.builtin && (t.remove || libraryTab === 'private')"
            class="icon"
            :aria-label="ui('删除模板')"
            @click="dropTemplate(t)"
          >
            <Trash2 />
          </button>
        </div>
      </div>
    </Modal>
    <DefaultBindings v-if="defaultsOpen" @close="defaultsOpen = false" @saved="updatedDefaults" />
    <Lessons v-if="teaching" :run="teaching.run" @changed="load(id)" @close="teaching = undefined" />
    <Threads
      v-if="threadOpen && employeeBase"
      :employee="employeeBase"
      :active="last?.run.threadId"
      @close="threadOpen = false"
      @reset="clear"
      @resume="resumeThread"
    />
    <ChatAssignment
      v-if="assignment"
      :turn="assignment"
      :modes="availableModes"
      :team-staff="list"
      @close="assignment = undefined"
      @started="started"
    />
    <ActivityFeed v-if="activityOpen && id" :agent-id="id" @close="activityOpen = false" />
    <Modal v-if="linkedRun" :title="ui('创作与作品')" wide @close="linkedRun = undefined">
      <MediaStudio
        :run-id="linkedRun.run.id"
        :suggestion="linkedRun.answer?.text"
        :attach="selected?.attach ? media : undefined"
        @pick="attachWork"
      />
    </Modal>
    <MessageFiles v-if="preview" :item="preview" @close="preview = undefined" />
    <ChatPdf
      v-if="pdfCheck && selected"
      :file="pdfCheck.file"
      :pages="pdfCheck.pages"
      :vision="vision"
      :employee="selected"
      :direct="media.includes('pdf')"
      @finish="finishPdf"
    />
    <EmployeeFiles
      v-if="desk && selected?.workspace"
      :agent-id="selected.id"
      :seed="desk.seed"
      :attach="!!selected.attach && !processing"
      @close="desk = undefined"
      @pick="pickDesk"
    />
    <AgentEditor v-if="editor" :current="editor.current" @close="editor = undefined" @saved="saved" />
  </div>
</template>
<style scoped>
.skill-finder {
  display: grid;
  gap: 4px;
  max-height: 200px;
  overflow: auto;
  padding: 10px;
  border: 1px solid var(--line);
  border-radius: 10px;
}
.skill-finder button {
  justify-content: space-between;
  text-align: left;
  height: auto;
  white-space: normal;
  overflow-wrap: anywhere;
}
.toolbar-area {
  flex-wrap: wrap;
}
.turn-actions {
  margin-top: -8px;
}
.upload-area {
  margin-bottom: 12px;
}
.upload-area button {
  white-space: normal;
  height: auto;
  max-width: 220px;
}
.skillbar {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  padding: 14px 22px 0;
}
.skillbar button {
  border: 1px solid var(--line);
  border-radius: 20px;
  font-size: 13px;
  padding: 6px 14px;
  color: var(--muted);
}
.skillbar button[aria-pressed='true'] {
  background: var(--lavender, #eef0ff);
  color: var(--violet-ink, #4741db);
  border-color: var(--stroke, #c6cbff);
}

.workroom {
  display: flex;
  flex-direction: column;
  min-height: min(700px, calc(100dvh - 205px));
}
.workroom.actionRoom {
  min-height: 0;
  align-self: start;
  width: 100%;
}
.actionRoom .compose {
  padding-top: 0;
}
.actionRoom .editor textarea {
  min-height: 38px;
  line-height: 1.4;
}
.actionRoom .editor .submit-action {
  width: auto;
  padding: 0 13px;
  height: 38px;
}
.workroom > .panel-head {
  border-bottom: 1px solid var(--line);
  flex-wrap: wrap;
}
.toolbar-area {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  padding: 17px 22px;
}
.toolbar-area select {
  max-width: 315px;
  width: auto;
  min-width: 0;
}
.toolbar-area .tag {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}
.toolbar-area svg {
  width: 14px;
  height: 14px;
}
.welcome {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 40px 24px;
  text-align: center;
  gap: 12px;
  min-height: 340px;
}
.welcome h2 {
  font-size: 20px;
  max-width: 600px;
  line-height: 1.6;
  overflow-wrap: anywhere;
}
.welcome p {
  max-width: 460px;
  color: var(--muted);
  line-height: 1.7;
  font-size: 13px;
  overflow-wrap: anywhere;
}
.emblem {
  width: 60px;
  height: 60px;
  border-radius: 20px;
  background: var(--lavender, #eceeff);
  color: var(--brand);
  display: grid;
  place-items: center;
  margin-bottom: 6px;
}
.emblem svg {
  width: 29px;
  height: 29px;
  stroke-width: 1.8;
}
.knowledge {
  background: var(--soft, #e3f7f2);
  color: var(--green-ink, #038674);
}
.chat {
  background: var(--purple-wash, #f1eafe);
  color: var(--purple-ink, #7d47c4);
}
.tool {
  background: var(--amber-wash, #fdf0dd);
  color: var(--amber-ink, #ab640d);
}
.suggestions {
  display: flex;
  justify-content: center;
  gap: 9px;
  margin-top: 14px;
  flex-wrap: wrap;
}
.suggestions button {
  font-size: 13px;
  color: var(--body-ink, #444d72);
  border-color: var(--stroke, #e1e4f2);
  white-space: normal;
  text-align: left;
  overflow-wrap: anywhere;
}
.suggestions svg {
  width: 14px;
  height: 14px;
  color: var(--muted);
  flex-shrink: 0;
}
.timeline {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 25px;
  padding: 14px 24px;
  flex: 1;
  align-content: start;
}
.compose {
  padding: 20px 24px 16px;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 10px;
}
.compose > small {
  text-align: center;
}
.editor {
  border-radius: 15px;
  border: 1px solid var(--stroke, #cdd4ea);
  box-shadow: 0 4px 14px #19276609;
  padding: 12px;
  align-items: end;
}
.editor:focus-within {
  border-color: var(--brand);
  box-shadow: 0 0 0 3px #5356dd15;
}
.editor textarea {
  border: 0;
  box-shadow: none;
  resize: vertical;
  min-height: 60px;
  max-height: 185px;
  flex: 1;
  min-width: 0;
  line-height: 1.7;
  padding: 3px 6px;
}
.editor button {
  width: 36px;
  height: 36px;
  border-radius: 11px;
  flex-shrink: 0;
}
@media (max-width: 640px) {
  .toolbar-area select {
    max-width: 100%;
  }
  .compose,
  .timeline,
  .toolbar-area {
    padding: 13px;
  }
  .welcome {
    padding: 24px 14px;
  }
  .welcome h2 {
    font-size: 17px;
  }
}
</style>
