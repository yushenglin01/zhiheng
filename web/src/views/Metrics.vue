<script setup lang="ts">
import { ui, uiLabels } from '../i18n'

import { computed, ref, watch, onBeforeUnmount, onMounted } from 'vue'
import { useRoute, useRouter, onBeforeRouteLeave } from 'vue-router'
import { Plus, Trash2, Save, CloudUpload, RotateCcw, RefreshCw, ShieldCheck } from '@lucide/vue'
import { useWorkspace } from '../stores/workspace'
import { api, confirmAction, message, success, notifyError } from '../api'
import { inferSpec, formula } from '../model'
import { isBusy, kinds, phases, dateTime, scopes } from '../utils'
import type { Detail, Spec, Metric } from '../types'
import MetricEditor from '../components/MetricEditor.vue'
import BIProposal from '../components/BIProposal.vue'
import HistoryCheck from '../components/HistoryCheck.vue'
import RelationshipCheck from '../components/RelationshipCheck.vue'
import { Sparkles, FileCheck2, Network, ChartNoAxesCombined } from '@lucide/vue'
import { aliases, termMatches } from '../bi'
import Empty from '../components/Empty.vue'
const ws = useWorkspace(),
  route = useRoute(),
  router = useRouter()
import { system } from '../access'
const managed = computed(() =>
  ws.sources.filter((s) => s.permissions?.includes('data:metric:view') ?? s.editable),
)
const orgNames = ref<string[]>([])
onMounted(async () => {
  try {
    orgNames.value = (await system.departments()).filter((d) => d.active).map((d) => d.key)
  } catch (e) {
    notifyError(e)
  }
})
const id = computed(
  () => managed.value.find((s) => s.id === Number(route.query.id))?.id || managed.value[0]?.id,
)
function can(code: string) {
  const source = managed.value.find((s) => s.id === id.value)
  return source?.permissions?.includes('data:metric:' + code) ?? ws.can('data:metric:' + code)
}
const detail = ref<Detail>(),
  spec = ref<Spec>(),
  baseline = ref(''),
  error = ref(''),
  loading = ref(false),
  saving = ref(false),
  edit = ref<number>()
const dirty = computed(() => !!spec.value && JSON.stringify(spec.value) !== baseline.value)
const modal = ref<'proposal' | 'history' | 'relationship'>()
const editable = computed(() => can('security') && (can('draft') || can('publish')))
const analyze = computed(
  () =>
    can('security') &&
    (managed.value.find((s) => s.id === id.value)?.permissions?.includes('data:source:preview') ??
      ws.can('data:source:preview')),
)
const active = computed(() =>
  ws.live.find((s) => s.id === id.value && s.currentId === detail.value?.source.currentId),
)
const compose = computed(() =>
  ['bi:ask:execute', 'bi:report:create', 'bi:report:view', 'bi:query:execute'].every((code) => ws.can(code)),
)
function applyDraft(next: Spec) {
  spec.value = { ...next, dimensions: next.dimensions || [] }
  add.value = ''
  modal.value = undefined
}
function addAlias(key: string, name: string) {
  const m = spec.value?.metrics.find((v) => v.key === key)
  const live = active.value?.spec.metrics.find((v) => v.key === key)
  const formulaFields = [
    'agg',
    'field',
    'denominator',
    'divisor',
    'whereField',
    'whereValue',
    'unit',
  ] as const
  if (!m || !live || formulaFields.some((k) => m[k] !== live[k])) {
    notifyError(new Error(ui('草稿与发布口径不同，请先核对指标。')))
    return
  }
  if (!termMatches(m, name)) {
    const terms = [...aliases(m.aliases), name]
    if (terms.length > 8 || terms.join(',').length > 240) {
      notifyError(new Error(ui('别名超出长度或数量限制，请先编辑指标。')))
      return
    }
    m.aliases = terms.join(',')
  }
  modal.value = undefined
  success(ui('别名已加入草稿，请复核后发布。'))
}
const uniqueKeys = computed({
  get: () => spec.value?.business?.uniqueBy || [],
  set: (keys: string[]) => {
    if (spec.value?.business) spec.value.business.uniqueBy = keys
  },
})
const latest = computed(() => detail.value?.history[0]),
  running = computed(() => isBusy(latest.value?.phase))
const available = computed(
  () =>
    detail.value?.columns.filter(
      (c) => c.key !== spec.value?.dateField && !spec.value?.dimensions.some((d) => d.key === c.key),
    ) || [],
)
const departments = computed(() => [
  ...new Set([...orgNames.value, ...ws.members.map((v) => v.department), ...(spec.value?.departments || [])]),
])
function audience(e: Event) {
  if (!spec.value) return
  spec.value.audience = (e.target as HTMLSelectElement).value as Spec['audience']
  spec.value.departments = []
}
const add = ref(''),
  types = uiLabels({ date: '日期', number: '数值', text: '文本' })
let timer: number,
  epoch = 0
function preventLeave(e: BeforeUnloadEvent) {
  if (dirty.value) {
    e.preventDefault()
    e.returnValue = true
  }
}
onMounted(() => window.addEventListener('beforeunload', preventLeave))
onBeforeUnmount(() => {
  epoch++
  clearTimeout(timer)
  window.removeEventListener('beforeunload', preventLeave)
})
const canLeave = async () =>
  !dirty.value || (await confirmAction(ui('尚未保存的指标修改会丢失。'), ui('放弃修改')))
onBeforeRouteLeave(() => canLeave())
async function choose(e: Event) {
  const el = e.target as HTMLSelectElement
  const next = el.value
  el.value = String(id.value)
  if (await canLeave()) await router.replace({ path: '/metrics', query: { id: next } })
}
async function load(quiet = false) {
  const t = ++epoch
  clearTimeout(timer)
  if (!id.value) return
  error.value = ''
  if (!quiet) loading.value = true
  try {
    const r = await api<Detail>('/sources/' + id.value)
    if (t !== epoch) return
    const was = running.value
    detail.value = r
    const d = r.draft
    spec.value = d.metrics?.length ? { ...d, dimensions: d.dimensions || [] } : inferSpec(r.columns)
    baseline.value = JSON.stringify(spec.value)
    add.value = ''
    if (running.value) timer = window.setTimeout(() => load(true), 1600)
    else if (was) {
      await ws.loadSources()
      if (r.history[0]?.phase === 'ready') {
        ws.selected = r.source.id
        success(ui('已同步到 Rill，当前版本 v') + r.source.currentId)
      }
    }
  } catch (e) {
    if (t === epoch) error.value = message(e)
  } finally {
    if (t === epoch) loading.value = false
  }
}
watch(
  id,
  () => {
    modal.value = undefined
    edit.value = undefined
    detail.value = undefined
    spec.value = undefined
    void load()
  },
  { immediate: true },
)
function dimension() {
  const c = available.value.find((c) => c.key === add.value)
  if (c && spec.value) spec.value.dimensions.push({ key: c.key, name: c.name.slice(0, 40), level: 'admin' })
  add.value = ''
}
function apply(m: Metric) {
  if (!spec.value || edit.value == null) return
  if (edit.value < 0) spec.value.metrics.push(m)
  else spec.value.metrics[edit.value] = m
  edit.value = undefined
}
async function save(action: 'draft' | 'publish' | 'rollback', releaseId?: number) {
  const s = detail.value?.source
  if (!s || !spec.value || saving.value || running.value) return
  if (
    action === 'rollback' &&
    !(await confirmAction(
      ui('回退到 v') +
        releaseId +
        ui(' 的指标口径，覆盖草稿。保留当前数据、日期与部门映射，采用更严格的可见范围。'),
      ui('回退口径'),
    ))
  )
    return
  if (
    action === 'publish' &&
    !(await confirmAction(
      ui('将当前指标和权限发布到内网 Rill，校验成功后生效。请确认部门字段与可见范围。'),
      ui('确认发布'),
    ))
  )
    return
  saving.value = true
  try {
    await api(
      '/sources/' + s.id + '/' + action,
      { revision: s.revision, ...(releaseId ? { releaseId } : { spec: spec.value }) },
      action === 'draft' ? 'PUT' : 'POST',
    )
    baseline.value = JSON.stringify(spec.value)
    success(action === 'draft' ? ui('草稿已保存') : ui('已提交发布'))
    await Promise.all([load(), ws.loadSources()])
  } catch (e) {
    notifyError(e)
  } finally {
    saving.value = false
  }
}
async function refresh() {
  if (await canLeave()) await load()
}
</script>
<template>
  <div class="page">
    <div class="title-row">
      <div>
        <h1>{{ ui('指标模型') }}</h1>
        <p>{{ ui('映射业务字段，定义计算规则与访问范围。发布后同步到内网 Rill。') }}</p>
      </div>
      <div v-if="id" class="actions">
        <select class="source" :aria-label="ui('选择数据源')" :value="id" :disabled="saving" @change="choose">
          <option v-for="s in managed" :key="s.id" :value="s.id">{{ s.name }}</option>
        </select>
        <button :aria-label="ui('刷新配置')" :disabled="saving" @click="refresh">
          <RefreshCw :class="{ spin: loading || running }" />
        </button>
      </div>
    </div>
    <Empty v-if="!id || loading || error || !detail || !spec" class="panel" :error="error" :busy="loading" />
    <template v-else>
      <div v-if="running" class="alert" role="status">
        {{
          ui(
            '正在构建 v{0}，完成后会自动刷新。{1}',
            latest?.id,
            detail.source.currentId ? ui('期间原版本继续提供查询。') : '',
          )
        }}
      </div>
      <div v-else-if="latest?.phase === 'failed'" role="alert" class="alert bad">
        {{
          ui(
            'v{0} 发布失败 · {1} {2}',
            latest.id,
            latest.detail,
            detail.source.currentId ? ui('已保留生效版本。') : '',
          )
        }}
      </div>
      <div v-else-if="!detail.draft.metrics?.length" class="alert">
        {{ ui('已按字段类型预填草稿。新指标和维度默认仅管理员可见，发布前请核对部门列并按需开放。') }}
      </div>
      <div v-if="!can('security')" class="alert">
        {{ ui('字段映射、计算口径和可见范围已锁定。需要「修改映射与可见范围」权限才能修改。') }}
      </div>
      <div v-if="analyze || active" class="actions">
        <button
          class="secondary"
          v-if="analyze && editable"
          :disabled="saving || running"
          @click="modal = 'proposal'"
        >
          <Sparkles />
          {{ ui('用 AI 理解数据') }}
        </button>
        <button v-if="analyze" :disabled="saving || running" @click="modal = 'relationship'">
          <Network />
          {{ ui('检查表关联') }}
        </button>
        <button v-if="active && can('security')" :disabled="saving || running" @click="modal = 'history'">
          <FileCheck2 />
          {{ ui('历史报表对账') }}
        </button>
        <button
          v-if="active && compose"
          :disabled="saving || running"
          @click="router.push({ path: '/reports', query: { tab: 'compose', source: id } })"
        >
          <ChartNoAxesCombined />
          {{ ui('一句话生成报表') }}
        </button>
      </div>
      <fieldset
        :disabled="running || saving || !can('security') || (!can('draft') && !can('publish'))"
        class="stack"
      >
        <section class="panel pad stack">
          <div class="panel-head">
            <div class="row wrap">
              <h2 class="break">{{ detail.source.name }}</h2>
              <span class="tag positive">
                {{ detail.source.currentId ? ui('当前 v') + detail.source.currentId : ui('尚未发布') }}
              </span>
            </div>
            <small>
              {{
                ui(
                  '{0} 行 · {1} 列 · 采集于 {2}',
                  detail.rowCount.toLocaleString(),
                  detail.columns.length,
                  dateTime(detail.asOf),
                )
              }}
            </small>
          </div>
          <small v-if="detail.source.kind !== 'csv'">
            {{
              ui(
                '连接 {0} · {1}.{2}',
                detail.connection.alias,
                detail.connection.schema,
                detail.connection.table,
              )
            }}
          </small>
          <div class="grid">
            <label>
              {{ ui('业务日期列') }}
              <select v-model="spec.dateField">
                <option disabled value="">{{ ui('选择日期列') }}</option>
                <option
                  v-for="c in detail.columns.filter((v) => v.type === 'date')"
                  :key="c.key"
                  :value="c.key"
                >
                  {{ c.name }}
                </option>
              </select>
            </label>
            <label>
              {{ ui('部门权限列') }}
              <select v-model="spec.deptField">
                <option disabled value="">{{ ui('选择部门列') }}</option>
                <option
                  v-for="c in detail.columns.filter((v) => v.key !== spec?.dateField)"
                  :key="c.key"
                  :value="c.key"
                >
                  {{ c.name }} · {{ types[c.type] }}
                </option>
              </select>
            </label>
          </div>
          <label>
            {{ ui('本人账号列（可选）') }}
            <select
              :value="spec.ownerField || ''"
              @change="spec.ownerField = ($event.target as HTMLSelectElement).value"
            >
              <option value="">{{ ui('未配置 · 仅本人角色不可取数') }}</option>
              <option
                v-for="c in detail.columns.filter((c) => c.type === 'text' && c.key !== spec?.deptField)"
                :key="c.key"
                :value="c.key"
              >
                {{ c.name }}
              </option>
            </select>
          </label>
          <label>
            {{ ui('数据源可见范围') }}
            <select :value="spec.audience || ''" @change="audience">
              <option value="">{{ ui('所有部门，按角色范围取数') }}</option>
              <option value="selected">{{ ui('仅指定部门') }}</option>
              <option value="admin">{{ ui('仅管理员') }}</option>
            </select>
          </label>
          <div v-if="spec.audience === 'selected'" class="choices">
            <label v-for="dept in departments" :key="dept" class="check">
              <input v-model="spec.departments" type="checkbox" :value="dept" />
              {{ dept }}
            </label>
          </div>
          <small class="row">
            <ShieldCheck />
            {{
              ui('部门列匹配部门的数据匹配值，本人账号列匹配登录账号。实际取数范围还受用户与角色授权限制。')
            }}
          </small>
        </section>
        <section class="panel pad stack">
          <div class="spread wrap">
            <h2>{{ ui('业务语义') }}</h2>
            <button
              v-if="!spec.business"
              class="btn-sm"
              @click="spec.business = { topic: '', grain: '', calendar: '' }"
            >
              {{ ui('补充业务说明') }}
            </button>
            <small v-else>{{ ui('随指标版本保存') }}</small>
          </div>
          <template v-if="spec.business">
            <label>
              {{ ui('业务主题') }}
              <input v-model.trim="spec.business.topic" maxlength="200" />
            </label>
            <div class="grid">
              <label>
                {{ ui('行粒度') }}
                <input v-model.trim="spec.business.grain" maxlength="200" :placeholder="ui('每行代表什么')" />
              </label>
              <label>
                {{ ui('时间口径') }}
                <input
                  v-model.trim="spec.business.calendar"
                  maxlength="200"
                  :placeholder="ui('例如，按支付成功日归属')"
                />
              </label>
            </div>
            <div class="stack tight">
              <h3>
                {{ ui('唯一键') }}
                <small>{{ ui('可选，最多 12 列') }}</small>
              </h3>
              <div class="choices">
                <label class="check" v-for="c in detail.columns" :key="c.key">
                  <input
                    type="checkbox"
                    v-model="uniqueKeys"
                    :value="c.key"
                    :disabled="uniqueKeys.length >= 12 && !uniqueKeys.includes(c.key)"
                  />
                  {{ c.name }}
                </label>
              </div>
              <small>{{ ui('选定后会在发布和刷新时检查组合键。有空值或重复时，保留原版本。') }}</small>
            </div>
          </template>
          <small v-else>{{ ui('补充一行代表的业务、归属时间和唯一键，帮助团队复核统计范围。') }}</small>
        </section>
        <section class="panel">
          <div class="panel-head">
            <h2>
              {{ ui('业务指标') }}
              <small>{{ spec.metrics.length }} / 40</small>
            </h2>
            <button class="btn-sm" :disabled="spec.metrics.length >= 40" @click="edit = -1">
              <Plus />
              {{ ui('新增指标') }}
            </button>
          </div>
          <div class="scroll">
            <table>
              <thead>
                <tr>
                  <th>{{ ui('指标名称 / 编码') }}</th>
                  <th>{{ ui('计算规则') }}</th>
                  <th>{{ ui('单位') }}</th>
                  <th>{{ ui('可见范围') }}</th>
                  <th>{{ ui('操作') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="(m, i) in spec.metrics" :key="i">
                  <td class="wrap-cell">
                    <b>{{ m.name }}</b>
                    <br />
                    <small>{{ m.key }}</small>
                    <div v-if="m.aliases">
                      <small>{{ ui('别名') }} · {{ m.aliases }}</small>
                    </div>
                  </td>
                  <td class="wrap-cell">
                    {{ formula(m, detail.columns) }}
                    <template v-if="m.note">
                      <br />
                      <small>{{ m.note }}</small>
                    </template>
                  </td>
                  <td>{{ m.unit || '—' }}</td>
                  <td>
                    <select v-model="m.level" :aria-label="m.name + ui('可见范围')">
                      <option v-for="(label, k) in scopes" :key="k" :value="k">{{ label }}</option>
                    </select>
                  </td>
                  <td>
                    <div class="row">
                      <button class="link" @click="edit = i">{{ ui('编辑') }}</button>
                      <button
                        class="icon danger-text"
                        :aria-label="ui('移除') + m.name"
                        @click="spec.metrics.splice(i, 1)"
                      >
                        <Trash2 />
                      </button>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <small v-if="!spec.metrics.length" class="empty">{{ ui('至少需要一个指标才能保存。') }}</small>
        </section>
        <section class="panel">
          <div class="panel-head">
            <h2>
              {{ ui('分组与筛选维度') }}
              <small>{{ spec.dimensions.length }} / 20</small>
            </h2>
            <div class="row">
              <select v-model="add" :aria-label="ui('选择维度字段')">
                <option value="">{{ ui('选择字段') }}</option>
                <option v-for="c in available" :key="c.key" :value="c.key">{{ c.name }}</option>
              </select>
              <button class="btn-sm" :disabled="!add || spec.dimensions.length >= 20" @click="dimension">
                <Plus />
                {{ ui('添加维度') }}
              </button>
            </div>
          </div>
          <div v-if="spec.dimensions.length" class="scroll">
            <table>
              <thead>
                <tr>
                  <th>{{ ui('原始字段') }}</th>
                  <th>{{ ui('维度名称') }}</th>
                  <th>{{ ui('别名') }}</th>
                  <th>{{ ui('可见范围') }}</th>
                  <th>{{ ui('操作') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="(d, i) in spec.dimensions" :key="d.key">
                  <td>{{ detail.columns.find((c) => c.key === d.key)?.name }}</td>
                  <td><input v-model.trim="d.name" :aria-label="ui('维度名称')" maxlength="40" /></td>
                  <td>
                    <input
                      v-model.trim="d.aliases"
                      :aria-label="d.name + ui('别名')"
                      maxlength="240"
                      :placeholder="ui('用逗号分隔')"
                    />
                  </td>
                  <td>
                    <select v-model="d.level" :aria-label="d.name + ui('可见范围')">
                      <option v-for="(label, k) in scopes" :key="k" :value="k">{{ label }}</option>
                    </select>
                  </td>
                  <td>
                    <button
                      class="icon danger-text"
                      :aria-label="ui('移除') + d.name"
                      @click="spec.dimensions.splice(i, 1)"
                    >
                      <Trash2 />
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
      </fieldset>
      <section class="panel">
        <div class="panel-head">
          <h2>{{ ui('版本记录') }}</h2>
          <small>{{ ui('保留最近 40 次操作的展示记录') }}</small>
        </div>
        <div v-if="detail.history.length" class="scroll">
          <table>
            <thead>
              <tr>
                <th>{{ ui('版本') }}</th>
                <th>{{ ui('操作') }}</th>
                <th>{{ ui('状态') }}</th>
                <th>{{ ui('创建时间') }}</th>
                <th>{{ ui('操作') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="v in detail.history" :key="v.id">
                <td>
                  v{{ v.id }}
                  <span v-if="v.id === detail.source.currentId" class="tag positive">{{ ui('当前') }}</span>
                </td>
                <td>{{ kinds[v.kind] || v.kind }}</td>
                <td class="wrap-cell">
                  {{ phases[v.phase] }}
                  <small>{{ v.detail }}</small>
                </td>
                <td>{{ dateTime(v.createdAt) }}</td>
                <td>
                  <button
                    v-if="can('rollback') && v.phase === 'ready' && v.id !== detail.source.currentId"
                    class="link"
                    :disabled="running || saving"
                    @click="save('rollback', v.id)"
                  >
                    <RotateCcw />
                    {{ ui('回退口径') }}
                  </button>
                  <span v-else>—</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <small v-else class="empty">{{ ui('暂无发布记录') }}</small>
      </section>
      <div class="spread wrap panel toolbar">
        <small>
          {{
            running
              ? ui('发布中')
              : dirty
                ? ui('有未保存的更改')
                : detail.draft.metrics?.length
                  ? ui('已载入草稿')
                  : ui('请核对预填字段')
          }}
        </small>
        <div class="actions">
          <button
            v-if="can('draft') && can('security')"
            :disabled="running || saving || !spec.metrics.length"
            @click="save('draft')"
          >
            <Save />
            {{ ui('保存草稿') }}
          </button>
          <button
            class="primary"
            :disabled="running || saving || !spec.metrics.length"
            v-if="can('publish') && (can('security') || detail.draft.metrics?.length)"
            @click="save('publish')"
          >
            <CloudUpload />
            {{ ui('发布到 Rill') }}
          </button>
        </div>
      </div>
      <BIProposal
        v-if="modal === 'proposal'"
        :detail="detail"
        :dirty="dirty"
        @apply="applyDraft"
        @close="modal = undefined"
      />
      <HistoryCheck
        v-if="modal === 'history' && active"
        :source="active"
        :editable="editable"
        @alias="addAlias"
        @close="modal = undefined"
      />
      <RelationshipCheck v-if="modal === 'relationship'" :left="detail" @close="modal = undefined" />
      <MetricEditor
        v-if="edit != null"
        :index="edit"
        :items="spec.metrics"
        :cols="detail.columns"
        :dept="spec.deptField"
        :owner="spec.ownerField"
        @close="edit = undefined"
        @save="apply"
      />
    </template>
  </div>
</template>
<style scoped>
.source {
  width: 220px;
  max-width: 72vw;
}
fieldset {
  margin: 0;
  padding: 0;
  border: 0;
}
fieldset[disabled] {
  opacity: 0.72;
}
.toolbar {
  position: sticky;
  bottom: 14px;
  padding: 12px 17px;
  box-shadow: 0 4px 20px #1719420a;
}
td select,
.panel-head select,
td input:not([type='checkbox']) {
  width: auto;
  max-width: 190px;
  min-height: 32px;
  font-size: 13px;
  padding: 6px 8px;
}
@media (max-width: 650px) {
  .toolbar {
    padding: 10px;
  }
  .toolbar small {
    display: none;
  }
  .toolbar .actions {
    flex: 1;
  }
  .toolbar button {
    flex: 1;
    padding: 7px 6px;
  }
}
</style>
