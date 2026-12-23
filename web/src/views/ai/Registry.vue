<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'
import { isAction, actionNote } from '../../toolFields'

import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import {
  Plus,
  FileUp,
  Download,
  History,
  RotateCcw,
  Search,
  Blocks,
  Wrench,
  Cpu,
  PencilLine,
  Trash2,
  RadioTower,
  Lock,
  LoaderCircle,
} from '@lucide/vue'
import { useWorkspace } from '../../stores/workspace'
import {
  ai,
  definition,
  kinds,
  type Profile,
  type SkillVersion,
  type Skill,
  type Provider,
  type Tool,
  type Target,
  type Binding,
} from '../../ai'
import ModelOptions from './ModelOptions.vue'
import ModelPricing from './ModelPricing.vue'
import SkillMarket from './SkillMarket.vue'
import SkillLab from './SkillLab.vue'
const lab = ref(false)
import SkillFiles from './SkillFiles.vue'
const fileReading = ref(false)
import Lessons from './Lessons.vue'
import { api, message, confirmAction, success, notifyError } from '../../api'
import Modal from '../../components/Modal.vue'
import Empty from '../../components/Empty.vue'
import { dateTime } from '../../utils'
const ws = useWorkspace()
const file = ref<HTMLInputElement>()
import ServiceDirectory from './ServiceDirectory.vue'
import SkillCredential from './SkillCredential.vue'
const directory = ref(false),
  credential = ref<Skill>()
const pricing = ref(false)
function newProvider(p: Profile) {
  p.selected = ''
  p.tune = {}
  p.fallbacks = []
}
function savedPricing() {
  pricing.value = false
  void load()
}
const market = ref(false),
  reviewing = ref<Skill>(),
  filePath = ref(''),
  bundleHash = ref('')
function fromMarket(v: Skill) {
  market.value = false
  open(v)
}
function installed() {
  market.value = false
  void load()
}
async function publish(v: Skill) {
  if (
    !(await confirmAction(
      ui('请确认提示词、模板和附件不含敏感资料。将向组织内有权限的用户发布此版本。'),
      ui('发布技能'),
    ))
  )
    return
  try {
    await api('/ai/skills/' + v.id + '/publish', { revision: v.revision })
    success(ui('已发布到技能市场'))
  } catch (e) {
    notifyError(e)
  }
}
function addFile(v: Skill) {
  const name = filePath.value.trim()
  if (
    !/^(?:README\.md|LESSONS\.md|LICENSE(?:\.md)?|(?:references|templates)\/[\p{L}\p{N}_. -]+\.(?:md|txt|json))$/u.test(
      name,
    )
  ) {
    issue.value = ui('请使用说明文件或 references/、templates/ 下的文本文件')
    return
  }
  v.bundle ??= {}
  v.bundle.files ??= {}
  v.bundle.files[name] ??= ''
  filePath.value = ''
  issue.value = ''
}
const history = ref<{ skill: Skill; versions: SkillVersion[] }>()
async function importFile() {
  const f = file.value?.files?.[0]
  if (!f || !file.value) return
  file.value.value = ''
  const archive = f.name.toLowerCase().endsWith('.zip')
  if (f.size > (archive ? 7 * 1024 * 1024 : 32768)) {
    notifyError(new Error(ui('SKILL.md 上限 32 KB，ZIP 上限 7 MiB')))
    return
  }
  try {
    bundleHash.value = ''
    if (archive) {
      const bytes = new Uint8Array(await f.arrayBuffer())
      let binary = ''
      for (const x of bytes) binary += String.fromCharCode(x)
      const {
        skill,
        hash,
        issue: problem,
      } = await api<{ skill: Skill; hash: string; issue: string }>('/ai/skills/bundle', {
        archive: btoa(binary),
      })
      if (problem) throw new Error(problem + ' · ' + hash)
      open(skill)
      bundleHash.value = hash
      success(ui('预检通过，复核包内文件后保存'))
      return
    }
    const preview = await ai.preview(await f.text())
    issue.value = ''
    form.value = preview
    success(ui('已读取技能。请核对内容，默认停用。'))
  } catch (e) {
    notifyError(e)
  }
}
async function exportPackage(item: Skill) {
  try {
    if (
      item.bundle?.module ||
      Object.keys(item.bundle?.assets || {}).length ||
      Object.keys(item.bundle?.files || {}).length
    ) {
      const data = await api<{ archive: string }>('/ai/skills/' + item.id + '/bundle')
      const a = document.createElement('a')
      a.href = URL.createObjectURL(
        new Blob([Uint8Array.from(atob(data.archive), (c) => c.charCodeAt(0))], { type: 'application/zip' }),
      )
      a.download = item.code + '.zip'
      a.click()
      window.setTimeout(() => URL.revokeObjectURL(a.href), 1000)
      return
    }
    const { content } = await ai.package(item.id)
    const a = document.createElement('a')
    a.href = URL.createObjectURL(new Blob([content], { type: 'text/markdown;charset=utf-8' }))
    a.download = 'SKILL.md'
    a.click()
    window.setTimeout(() => URL.revokeObjectURL(a.href), 1000)
  } catch (e) {
    notifyError(e)
  }
}
async function openHistory(v: Skill) {
  try {
    history.value = { skill: v, versions: await ai.versions(v.id) }
  } catch (e) {
    notifyError(e)
  }
}
function changes(s: Skill, v: SkillVersion) {
  const map = uiLabels({
    name: '名称',
    template: '输入模板',
    prompt: '指令',
    note: '说明',
    active: '状态',
    bundle: '资料与扩展',
  })
  return (
    (Object.keys(map) as (keyof typeof map)[])
      .filter((k) => JSON.stringify(v[k]) !== JSON.stringify(s[k]))
      .map((k) => map[k])
      .join('、') || '经验或版本记录'
  )
}
function restore(v: SkillVersion) {
  const current = history.value?.skill
  if (!current) return
  open({
    ...current,
    bundle: v.bundle,
    name: v.name,
    note: v.note,
    template: v.template,
    prompt: v.prompt,
    active: v.active,
  })
  history.value = undefined
}
function chooseFallback(k: string, profile: Profile) {
  const values = profile.fallbacks
  if (values.includes(k)) profile.fallbacks = values.filter((v) => v !== k)
  else if (values.length < 3) profile.fallbacks = [...values, k]
}
const route = useRoute()
const kind = String(route.name)
const publicMarket = ref(false)
const publicOpen = ref(false)
function showMarket(external: boolean) {
  publicOpen.value = external
  market.value = true
}
async function loadMarket() {
  if (kind !== 'skills' || !ws.can('ai:skill:public')) return
  try {
    publicMarket.value = (await api<{ enabled: boolean }>('/ai/market/public/status')).enabled
    if (publicMarket.value && route.query.market === 'public') {
      publicOpen.value = true
      market.value = true
    }
  } catch (e) {
    notifyError(e)
  }
}
onMounted(loadMarket)
const model = kind === 'models',
  tool = kind === 'tools'
const label = computed(() => ui(model ? '模型' : tool ? '工具' : '技能'))
const can = (act: string) => ws.can('ai:' + kind.slice(0, -1) + ':' + act)
const bridge = ref(false)
async function bindExtension(item: Target) {
  if (
    !item.extension ||
    busy.value ||
    !(await confirmAction(
      ui('将同时创建同名工具、技能和员工「') + item.extension.name + ui('」。调用前必须经另一人审批。'),
      ui('创建扩展员工'),
    ))
  )
    return
  busy.value = true
  try {
    await api('/ai/extensions/bridge', { service: item.service })
    success(ui('已创建，请在数字员工中查看'))
    await load()
  } catch (e) {
    notifyError(e)
  } finally {
    busy.value = false
  }
}
import ToolPolicy from './ToolPolicy.vue'
const policy = ref(false),
  keys = ref<Record<string, string>>({})
const targets = ref<Target[]>([]),
  options = ref<{ id: number; name: string }[]>([])
const alias = (p: Binding) => p.service + '/' + p.remote
const available = computed(() =>
  targets.value.filter((t) => !values.value.some((v) => 'remote' in v && alias(t) === alias(v))),
)
const target = (p: Binding) => targets.value.find((t) => alias(t) === alias(p))
function choose(event: Event) {
  const picked = targets.value.find((t) => alias(t) === (event.target as HTMLSelectElement).value)
  if (form.value && 'remote' in form.value && picked) {
    form.value.service = picked.service
    form.value.remote = picked.remote
  }
}
function resetTool() {
  const p = form.value
  if (!p || !('kind' in p)) return
  p.toolId = null
  p.prompt = ''
  if (p.kind === 'tool') {
    p.template = hint
    p.toolId = options.value[0]?.id ?? null
  }
}
const values = ref<(Profile | Skill | Tool)[]>([]),
  providers = ref<Provider[]>([])
const search = ref(''),
  busy = ref(true),
  error = ref(''),
  issue = ref(''),
  saving = ref(false),
  testing = ref(0)
const form = ref<Profile | Skill | Tool>()
const hint = '{{question}}'
const probe = ref<Record<number, string>>({})
const filtered = computed(() =>
  values.value.filter((v) =>
    [v.name, v.code, v.note].join(' ').toLowerCase().includes(search.value.toLowerCase()),
  ),
)
const provider = (p: Profile) => providers.value.find((v) => v.alias === p.provider)
async function load() {
  busy.value = true
  error.value = ''
  try {
    if (model) {
      const r = await ai.models()
      values.value = r.items
      providers.value = r.providers
    } else if (tool) {
      const data = await ai.tools()
      keys.value = data.verificationKeys
      targets.value = data.targets
      bridge.value = data.bridge
      values.value = data.items
    } else {
      values.value = await ai.skills()
      if (can('create') || can('update')) options.value = await ai.toolOptions()
    }
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(load)
function open(v?: Profile | Skill | Tool) {
  issue.value = ''
  filePath.value = ''
  bundleHash.value = ''
  form.value = v
    ? 'kind' in v
      ? { ...v, bundle: { ...v.bundle, assets: { ...v.bundle?.assets }, files: { ...v.bundle?.files } } }
      : 'provider' in v
        ? { ...v, tune: { ...v.tune }, fallbacks: [...v.fallbacks] }
        : { ...v }
    : model
      ? {
          ...definition(),
          selected: '',
          tune: {},
          fallbacks: [],
          provider: providers.value.find((p) => p.chat && p.health?.state !== 'down')?.alias || 'local',
        }
      : tool
        ? {
            ...definition(),
            service: available.value[0]?.service || '',
            remote: available.value[0]?.remote || '',
          }
        : { ...definition(), kind: 'data', template: hint, prompt: '' }
}
async function save() {
  const p = form.value
  if (!p || saving.value || fileReading.value) return
  issue.value = ''
  if (!p.name || !/^[a-z][a-z0-9_-]{1,47}$/.test(p.code)) {
    issue.value = ui('请填写名称和小写英文开头的 2 至 48 位编码。')
    return
  }
  if (
    p.id &&
    !(await confirmAction(
      ui('保存后引用此') + label.value + ui('的数字员工将使用新版本，旧版运行内容将不可再读。'),
      ui('保存变更'),
    ))
  )
    return
  saving.value = true
  try {
    await ai.save(kind, p)
    delete probe.value[p.id]
    form.value = undefined
    success(label.value + ui('已保存'))
    await load()
  } catch (e) {
    issue.value = message(e)
  } finally {
    saving.value = false
  }
}
async function remove(p: Profile | Skill | Tool) {
  if (
    !(await confirmAction(ui('确认删除「') + p.name + ui('」？被数字员工引用的配置将保留。'), ui('确认删除')))
  )
    return
  try {
    await ai.remove(kind, p)
    success(label.value + ui('已删除'))
    await load()
  } catch (e) {
    notifyError(e)
  }
}
async function test(p: Profile | Tool) {
  testing.value = p.id
  try {
    const res = await ai.test(p.id, kind)
    probe.value[p.id] = '测试通过 · ' + res.elapsedMs + ' ms'
    success(ui('测试通过'))
  } catch (e) {
    probe.value[p.id] = '测试失败'
    notifyError(e)
  } finally {
    testing.value = 0
  }
}
</script>
<template>
  <div class="page sys-page">
    <div class="title-row">
      <div>
        <h1>{{ ui('{0}管理', label) }}</h1>
        <p>
          {{
            model
              ? ui('从运维登记的内网服务中选择模型，使用固定测试内容验证连接。')
              : tool
                ? ui('管理 MCP、受控扩展和执行工具。工具申请由另一人审批。')
                : ui('配置数字员工可执行的任务类型和输入模板。')
          }}
        </p>
      </div>
      <div class="actions">
        <button v-if="(model || tool) && can('connections')" @click="directory = true">
          {{ model ? ui('模型服务接入') : ui('工具与运行时接入') }}
        </button>
        <ToolPolicy v-if="policy" :tools="targets.map(alias)" @close="policy = false" />
        <button v-if="tool && can('policy')" @click="policy = true">{{ ui('工具策略') }}</button>
        <button v-if="model && can('pricing')" @click="pricing = true">{{ ui('服务计价') }}</button>
        <button
          v-if="!model && !tool && (can('govern') || can('suggest') || can('review'))"
          @click="lab = true"
        >
          {{ ui('技能治理') }}
        </button>
        <SkillLab v-if="lab" @close="lab = false" @changed="load" />
        <button v-if="!model && !tool" @click="showMarket(false)">
          {{ ui('技能市场') }}
        </button>
        <button v-if="publicMarket" @click="showMarket(true)">
          {{ ui('公共技能市场') }}
        </button>
        <template v-if="!model && !tool && can('create')">
          <input hidden type="file" accept=".md,.zip" ref="file" @change="importFile" />
          <button :disabled="busy" @click="file?.click()">
            <FileUp />
            {{ ui('导入 SKILL.md / ZIP') }}
          </button>
        </template>
        <button
          v-if="can('create')"
          class="primary"
          :disabled="busy || !!error || (tool && !available.length)"
          @click="open()"
        >
          <Plus />
          {{ ui('新增{0}', label) }}
        </button>
      </div>
    </div>
    <details v-if="tool && Object.keys(keys).length" class="panel pad">
      <summary>{{ ui('下游验签公钥') }}</summary>
      <p>{{ ui('把对应服务的 Ed25519 公钥交给内网工具管理员。旧签名密钥轮换后需同步更新。') }}</p>
      <div v-for="(pub, service) in keys" :key="service" class="row wrap">
        <b>{{ service }}</b>
        <code style="overflow-wrap: anywhere">{{ pub }}</code>
      </div>
    </details>
    <section class="panel pad stack" v-if="tool && available.some((t) => t.extension)">
      <h2>{{ ui('可接入的扩展') }}</h2>
      <div class="spread wrap" v-for="v in available.filter((t) => t.extension)" :key="v.service">
        <div class="stack tight">
          <div class="row wrap">
            <b>{{ v.extension?.name }}</b>
            <span class="tag">
              {{
                isAction(v.extension) ? ui('执行工具') : v.extension?.protocol === 'acp' ? 'ACP' : ui('插件')
              }}
              · {{ v.extension?.runtime }}
            </span>
            <small>v{{ v.extension?.version }}</small>
          </div>
          <small v-if="isAction(v.extension)">
            {{ actionNote(v.extension?.protocol, !!v.extension?.workspace) }}
          </small>
          <small v-else>
            {{ v.service }} · {{ v.extension?.readFiles ? ui('可选择输入文件') : ui('仅文本问题') }} ·
            {{ v.extension?.writeFiles ? ui('允许生成文件副本') : ui('无文件输出') }}
          </small>
        </div>
        <button v-if="bridge" @click="bindExtension(v)" :disabled="busy">
          <Plus />
          {{ ui('创建扩展员工') }}
        </button>
      </div>
    </section>
    <section class="panel">
      <div class="panel-head">
        <h2>
          {{ ui('{0}列表', label) }}
          <small>{{ ui('{0} 项', filtered.length) }}</small>
        </h2>
        <label class="input-icon">
          <Search />
          <input
            v-model.trim="search"
            :aria-label="ui('搜索') + label"
            :placeholder="ui('搜索名称、编码或说明')"
          />
        </label>
      </div>
      <Empty
        v-if="busy || error || !filtered.length"
        :busy="busy"
        :error="error"
        :text="
          tool && !targets.length && !values.length
            ? ui('尚未接入工具。请在服务清单登记工具或扩展。')
            : tool && !values.length
              ? ui('已有可用服务，点击新增工具完成登记。')
              : ui('没有匹配的') + label
        "
      />
      <div class="scroll" v-else>
        <table>
          <thead>
            <tr>
              <th>{{ ui('{0}名称', label) }}</th>
              <th>
                {{
                  model
                    ? ui('内网服务 / 模型 ID')
                    : tool
                      ? ui('服务与工具 / 身份参数')
                      : ui('类型 / 输入模板')
                }}
              </th>
              <th>{{ ui('用途') }}</th>
              <th>{{ ui('状态') }}</th>
              <th>{{ ui('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="v in filtered" :key="v.id">
              <td>
                <div class="row">
                  <span class="sys-symbol">
                    <Cpu v-if="model" />
                    <Wrench v-else-if="tool" />
                    <Blocks v-else />
                  </span>
                  <div>
                    <b>{{ v.name }}</b>
                    <small class="sys-code">{{ v.code }} · v{{ v.revision }}</small>
                  </div>
                  <Lock v-if="v.builtin" class="muted" :aria-label="ui('内置')" />
                </div>
              </td>
              <td v-if="'provider' in v" class="wrap-cell">
                <b>{{ v.provider === 'local' ? ui('无需网络') : v.provider }}</b>
                <small class="sys-code break">
                  {{ v.selected || provider(v)?.name || ui('服务已撤下') }} {{ provider(v)?.protocol }}
                  <small v-if="provider(v)?.health" :class="{ alert: provider(v)?.health?.state === 'down' }">
                    {{ provider(v)?.health?.detail }}
                  </small>
                </small>
                <small v-if="v.fallbacks?.length">{{ ui('备用 · {0}', v.fallbacks.join(' → ')) }}</small>
              </td>
              <td v-else-if="'remote' in v" class="wrap-cell">
                <b class="break">{{ alias(v) }}</b>
                <small class="sys-code break">
                  {{
                    target(v)?.extension
                      ? target(v)?.extension?.protocol.toUpperCase() + ' · ' + target(v)?.extension?.runtime
                      : target(v)
                        ? target(v)?.login + ' · ' + target(v)?.department
                        : ui('服务已撤下')
                  }}
                </small>
              </td>
              <td v-else class="wrap-cell">
                <span class="tag">{{ kinds[v.kind] }}</span>
                <code class="example">
                  {{
                    v.kind === 'tool'
                      ? options.find((t) => t.id === v.toolId)?.name || ui('工具 · #') + v.toolId
                      : v.template
                  }}
                </code>
              </td>
              <td class="wrap-cell">{{ v.note || '—' }}</td>
              <td>
                <span class="sys-state" :class="{ off: !v.active }">
                  {{ v.active ? ui('已启用') : ui('已停用') }}
                </span>
                <small v-if="probe[v.id]" class="sys-code">{{ probe[v.id] }}</small>
              </td>
              <td>
                <div class="actions">
                  <button
                    v-if="('provider' in v || 'remote' in v) && can('test')"
                    class="flat"
                    :disabled="!!testing || !v.active || ('provider' in v ? !provider(v) : !target(v))"
                    @click="test(v)"
                  >
                    <LoaderCircle class="spin" v-if="testing === v.id" />
                    <RadioTower v-else />
                    {{ ui('测试') }}
                  </button>
                  <button
                    v-if="'kind' in v && v.kind !== 'tool' && v.active && can('publish')"
                    class="flat"
                    @click="publish(v)"
                  >
                    {{ ui('发布') }}
                  </button>
                  <button
                    v-if="'kind' in v && v.kind !== 'tool' && !v.builtin && can('review')"
                    class="flat"
                    @click="reviewing = v"
                  >
                    {{ ui('经验') }}
                  </button>
                  <button
                    v-if="'kind' in v && v.kind === 'tool' && can('credential')"
                    class="flat"
                    @click="credential = v"
                  >
                    {{ ui('技能凭据') }}
                  </button>
                  <button v-if="'kind' in v && !v.builtin" class="flat" @click="openHistory(v)">
                    <History />
                    {{ ui('版本') }}
                  </button>
                  <button
                    v-if="'kind' in v && v.kind !== 'tool'"
                    class="icon"
                    :aria-label="ui('导出技能包')"
                    :title="ui('导出 SKILL.md')"
                    @click="exportPackage(v)"
                  >
                    <Download />
                  </button>
                  <button v-if="!v.builtin && can('update')" class="flat" @click="open(v)">
                    <PencilLine />
                    {{ ui('编辑') }}
                  </button>
                  <button
                    v-if="!v.builtin && can('delete')"
                    :aria-label="ui('删除') + label"
                    class="icon"
                    @click="remove(v)"
                  >
                    <Trash2 />
                  </button>
                  <small v-if="v.builtin && !model">{{ ui('内置') }}</small>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
    <div class="row muted wrap">
      <Lock />
      {{
        model
          ? ui('服务地址和密钥仅保存在内网服务器上。测试不会发送业务数据。')
          : tool
            ? ui('测试只核对服务声明和参数结构，不会执行工具。服务端负责校验实际业务权限。')
            : ui('输入模板仅替换用户问题，不能执行脚本或直接访问数据库。')
      }}
    </div>
    <ServiceDirectory v-if="directory" :models="model" @close="directory = false" @saved="load()" />
    <SkillCredential v-if="credential" :skill="credential" @close="credential = undefined" @saved="load()" />
    <ModelPricing v-if="pricing" :providers="providers" @saved="savedPricing" @close="pricing = false" />
    <SkillMarket
      v-if="market"
      :public-enabled="publicMarket"
      :open-public="publicOpen"
      @close="market = false"
      @saved="installed"
      @draft="fromMarket"
    />
    <Lessons v-if="reviewing" :skill="reviewing" @close="reviewing = undefined" @changed="load" />
    <Modal v-if="history" :title="history.skill.name + ui(' · 技能版本')" @close="history = undefined">
      <div class="stack">
        <small>{{ ui('恢复操作会生成新版本，保存前可核对名称、模板和指令。') }}</small>
        <div v-for="v in history.versions" :key="v.revision" class="sys-box pad stack tight">
          <div class="row wrap">
            <b>v{{ v.revision }} · {{ v.name }}</b>
            <small class="grow">{{ dateTime(v.createdAt) }}</small>
            <span v-if="v.revision === history.skill.revision" class="tag">{{ ui('当前版本') }}</span>
            <button v-else-if="can('update')" class="flat" @click="restore(v)">
              <RotateCcw />
              {{ ui('恢复此版本') }}
            </button>
          </div>
          <code class="break">{{ v.template }}</code>
          <small class="break" v-if="v.prompt">{{ v.prompt }}</small>
          <small v-if="v.note">{{ v.note }}</small>
          <small v-if="v.revision !== history.skill.revision">
            {{ ui('变更项 · {0}', changes(history.skill, v)) }}
          </small>
        </div>
      </div>
    </Modal>
    <Modal v-if="form" :title="(form.id ? ui('编辑') : ui('新增')) + label" @close="form = undefined">
      <form id="registry" class="stack" @submit.prevent="save">
        <div class="grid">
          <label>
            {{ ui('{0}名称', label) }}
            <input v-model.trim="form.name" required maxlength="48" autofocus />
          </label>
          <label>
            {{ ui('{0}编码', label) }}
            <input
              v-model.trim="form.code"
              required
              :disabled="!!form.id"
              maxlength="48"
              :placeholder="ui('小写英文开头')"
            />
          </label>
        </div>
        <template v-if="'provider' in form">
          <label>
            {{ ui('服务别名') }}
            <select v-model="form.provider" @change="newProvider(form)" :disabled="!!form.id">
              <option
                v-for="p in providers"
                :key="p.alias"
                :value="p.alias"
                :disabled="p.health?.state === 'down'"
              >
                {{ p.name }} · {{ p.alias }}{{ p.health?.state === 'down' ? ui(' · 暂不可用') : '' }}
              </option>
            </select>
          </label>
          <small>{{ ui('可用服务来自内网配置。绑定后不可改，切换时请新建模型。') }}</small>
          <div class="sys-box pad stack tight">
            <b>{{ ui('可用能力') }}</b>
            <div v-if="provider(form)" class="row wrap tight">
              <span class="tag">{{ ui('指标问数') }}</span>
              <span v-if="provider(form)?.extract" class="tag">{{ ui('知识摘录') }}</span>
              <span v-if="provider(form)?.chat" class="tag">{{ ui('文本对话') }}</span>
              <span v-if="provider(form)?.stream" class="tag">{{ ui('流式输出') }}</span>
              <span v-if="provider(form)?.dailyRequests" class="tag">
                {{ ui('每日 {0} 次', provider(form)?.dailyRequests) }}
              </span>
              <span v-if="provider(form)?.dailyOutputTokens" class="tag">
                {{ ui('每日输出 {0} Token', provider(form)?.dailyOutputTokens?.toLocaleString('zh-CN')) }}
              </span>
            </div>
            <span v-else>{{ ui('服务不可用') }}</span>
          </div>
          <ModelOptions
            v-if="provider(form)?.chat"
            v-model="form"
            :key="form.provider"
            :service="provider(form)!"
            :can-test="can('test')"
          />
          <div class="stack tight" v-if="provider(form)?.failoverTo?.length">
            <b>{{ ui('备用模型') }}</b>
            <small>{{ ui('按选中先后顺序尝试，最多三个。鉴权失败和生成途中不会切换。') }}</small>
            <div class="row wrap">
              <button
                type="button"
                v-for="v in provider(form)?.failoverTo"
                :key="v"
                :class="{ primary: form.fallbacks.includes(v) }"
                @click="chooseFallback(v, form)"
              >
                {{ form.fallbacks.includes(v) ? form.fallbacks.indexOf(v) + 1 + ' · ' : '' }}{{ v }}
              </button>
            </div>
          </div>
          <button v-if="form.fallbacks?.length" type="button" class="flat" @click="form.fallbacks = []">
            {{ ui('清空备用顺序 · {0}', form.fallbacks.join(' → ')) }}
          </button>
        </template>
        <template v-else-if="'remote' in form">
          <label>
            {{ ui('已登记服务与工具') }}
            <select :value="alias(form)" :disabled="!!form.id" @change="choose" required>
              <option v-if="form.id" :value="alias(form)">{{ alias(form) }}</option>
              <option v-for="t in available" :key="alias(t)" :value="alias(t)">{{ alias(t) }}</option>
            </select>
          </label>
          <div v-if="target(form)" class="sys-box pad stack tight">
            <b>
              {{
                ui(
                  '逐次审批 · {0} · {1} 秒',
                  target(form)?.transport || 'streamable_http',
                  target(form)?.timeout || 30,
                )
              }}
            </b>
            <span v-if="target(form)?.keywords?.length">
              {{ ui('匹配词 {0}', target(form)?.keywords?.join('、')) }}
            </span>
            <span v-for="(field, name) in target(form)?.params" :key="name">
              {{ field.label || name }} · {{ field.type }} · {{ field.required ? ui('必填') : ui('可选') }}
            </span>
            <span v-if="!isAction(target(form)?.extension)">
              {{ ui('原始提问 → {0}', target(form)?.input) }}
            </span>
            <small v-if="isAction(target(form)?.extension)">
              {{ actionNote(target(form)?.extension?.protocol, !!target(form)?.extension?.workspace) }}
              {{ target(form)?.extension?.hosts?.join(' · ') }}
            </small>
            <small v-else-if="target(form)?.extension">
              {{ ui('按本次授权传递选定的文件，登录名和部门不发送给扩展。') }}
            </small>
            <template v-else>
              <span>{{ ui('登录账号 → {0}', target(form)?.login) }}</span>
              <span>{{ ui('所在部门 → {0}', target(form)?.department) }}</span>
              <small>{{ ui('账号和部门由平台填入。绑定服务后不可更改。') }}</small>
            </template>
          </div>
          <div v-else class="alert">{{ ui('该服务已撤下，请停用此工具。') }}</div>
        </template>
        <template v-else>
          <label>
            {{ ui('技能类型') }}
            <select v-model="form.kind" @change="resetTool" :disabled="!!form.id">
              <option value="data">{{ ui('指标问数') }}</option>
              <option value="knowledge">{{ ui('知识检索') }}</option>
              <option value="chat">{{ ui('文本对话') }}</option>
              <option value="tool">{{ ui('审批工具') }}</option>
            </select>
          </label>
          <template v-if="form.kind === 'tool'">
            <label>
              {{ ui('绑定工具') }}
              <select v-model="form.toolId" required :disabled="!!form.id">
                <option v-if="!options.length" :value="null" disabled>{{ ui('请先登记并启用工具') }}</option>
                <option v-for="p in options" :key="p.id" :value="p.id">{{ p.name }}</option>
              </select>
            </label>
            <small>{{ ui('逐次审批，通过后将原始提问、登录账号和部门提交至工具服务。') }}</small>
          </template>
          <template v-else>
            <label>
              {{ ui('输入模板') }}
              <input v-model.trim="form.template" required maxlength="500" />
            </label>
            <label v-if="form.kind === 'chat'">
              {{ ui('技能指令') }}
              <textarea
                v-model.trim="form.prompt"
                rows="5"
                maxlength="3000"
                :placeholder="ui('此段文本会随角色指令发给获准的内网模型。')"
              />
            </label>
            <details class="sys-box pad">
              <summary>
                {{
                  ui(
                    '包内资料与扩展 · {0} 份',
                    Object.keys(form.bundle?.files || {}).length +
                      Object.keys(form.bundle?.assets || {}).length,
                  )
                }}
              </summary>
              <div class="stack tight">
                <small>
                  {{ ui('可添加说明、参考资料或脚本。更新文件须先停用保存，再复核启用。') }}
                </small>
                <SkillFiles
                  :bundle="form.bundle"
                  @change="form.bundle = $event"
                  @busy="fileReading = $event"
                />
                <small v-if="form.bundle?.module" class="break">
                  {{ ui('含已登记的文本转换扩展 {0}', bundleHash) }}
                </small>
                <template v-if="form.bundle?.files">
                  <label v-for="(_, fileName) in form.bundle.files" :key="fileName">
                    {{ fileName }}
                    <textarea rows="3" v-model="form.bundle.files[fileName]" />
                    <button type="button" @click="delete form.bundle.files[fileName]">
                      {{ ui('移除此文件') }}
                    </button>
                  </label>
                </template>
                <label>
                  {{ ui('文件名') }}
                  <input v-model="filePath" :placeholder="ui('references/业务口径.md')" />
                </label>
                <button type="button" :disabled="!filePath" @click="addFile(form)">
                  {{ ui('添加文件') }}
                </button>
              </div>
            </details>
            <small>{{ ui('保留一个 {0} 占位符。例如固定昨日范围可填「昨天{1}」。', hint, hint) }}</small>
          </template>
        </template>
        <label>
          {{ ui('用途说明') }}
          <textarea
            v-model.trim="form.note"
            rows="3"
            maxlength="240"
            :placeholder="ui('简述使用场景和限制')"
          />
        </label>
        <label class="check">
          <input v-model="form.active" type="checkbox" />
          {{ ui('启用{0}', label) }}
        </label>
        <div v-if="issue" role="alert" class="alert bad">{{ issue }}</div>
      </form>
      <template #footer>
        <button @click="form = undefined">{{ ui('取消') }}</button>
        <button class="primary" form="registry" :disabled="saving || fileReading">
          {{ ui('保存{0}', label) }}
        </button>
      </template>
    </Modal>
  </div>
</template>
<style scoped>
.example {
  display: block;
  max-width: 260px;
  white-space: normal;
  overflow-wrap: anywhere;
  margin-top: 6px;
  color: var(--muted);
  font-size: 12px;
}
.panel-head .input-icon {
  max-width: 100%;
}
td.wrap-cell {
  max-width: 300px;
  min-width: 165px;
  white-space: normal;
  overflow-wrap: anywhere;
}
</style>
