<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { computed, onMounted, ref, watch } from 'vue'
import { Cable, BadgeCheck, RefreshCw, Undo2 } from '@lucide/vue'
import Modal from '../../components/Modal.vue'
import { api, confirmAction, message, success } from '../../api'
import { dateTime } from '../../utils'
import type { ExtensionInfo } from '../../ai'
type Kind = 'model' | 'embedding' | 'mcp' | 'extension'
type Choice = {
  kind: Kind
  alias: string
  active: boolean
  model?: string
  version?: string
  timeout?: number
  tools?: string[]
  discovery?: string
  trust?: string
  stream?: boolean
  concurrency?: number
}
type Row = {
  choice: Choice
  protocol: string
  invalid: boolean
  versions?: { info: ExtensionInfo; timeout: number; digest: string }[]
  cap?: number
  timeout?: number
  streamable?: boolean
  tools?: string[]
  models?: string[]
}
type Change = Pick<Choice, 'kind' | 'alias' | 'active' | 'version'> & { revision: number; createdAt: string }
const props = defineProps<{ models: boolean }>()
const emit = defineEmits<{ saved: []; close: [] }>()
const directory = ref<{ revision: number; items: Row[]; history: Change[] }>()
const rows = computed(
  () =>
    directory.value?.items.filter((r) => props.models === ['embedding', 'model'].includes(r.choice.kind)) ??
    [],
)
const busy = ref(false),
  error = ref(''),
  filter = ref(''),
  result = ref(''),
  draft = ref<Choice>()
const labels = uiLabels({
  model: '对话服务',
  embedding: '向量服务',
  mcp: 'MCP 服务',
  extension: '代理与插件',
})
const keyOf = (c: Choice) => c.kind + '/' + c.alias
const row = computed(() => rows.value.find((r) => draft.value && keyOf(r.choice) === keyOf(draft.value)))
const version = computed(() => row.value?.versions?.find((x) => x.info.version === draft.value?.version))
const changes = computed(() =>
  directory.value?.history
    .filter((x) => x.kind === draft.value?.kind && x.alias === draft.value?.alias)
    .slice(0, 8),
)
const filtered = computed(() =>
  rows.value.filter((r) =>
    (labels[r.choice.kind] + ' ' + r.choice.alias + ' ' + r.protocol + ' ' + (r.choice.model ?? ''))
      .toLowerCase()
      .includes(filter.value.trim().toLowerCase()),
  ),
)
function select(v?: Choice) {
  error.value = ''
  result.value = ''
  draft.value = v ? JSON.parse(JSON.stringify(v)) : undefined
}
async function load(refName = '') {
  busy.value = true
  try {
    directory.value = await api('/ai/services')
    select((rows.value.find((r) => keyOf(r.choice) === refName) ?? rows.value[0])?.choice)
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
function pickVersion(name: string) {
  const v = draft.value
  if (!v) return
  v.version = name
  v.timeout = version.value?.timeout || 0
  if (!version.value?.info.writeFiles && v.trust === 'copy') v.trust = 'text'
  if (!version.value?.info.readFiles && v.trust === 'read') v.trust = 'text'
}
watch(
  draft,
  () => {
    result.value = ''
    error.value = ''
  },
  { deep: true, flush: 'sync' },
)
async function submit(test: boolean) {
  if (!draft.value || busy.value || !row.value) return
  const p = { revision: directory.value?.revision, choice: JSON.parse(JSON.stringify(draft.value)) as Choice }
  busy.value = true
  error.value = ''
  result.value = ''
  try {
    if (test) {
      const v = await api<{ detail: string; elapsedMs: number }>('/ai/services/check', p)
      result.value = v.detail + ' · ' + v.elapsedMs + ' ms'
      return
    }
    const desc = !p.choice.active
      ? '停用后，引用此服务的任务可能无法继续。关联配置会保留。'
      : p.choice.kind === 'embedding'
        ? '只将用户已获准查看的本地片段发给该内网服务排序，替换当前默认向量服务。'
        : '该设置对本工作空间生效。依赖旧版本或旧参数的待审批任务可能需要重新提交。'
    if (!(await confirmAction(desc, ui('应用服务设置')))) return
    await api('/ai/services', p, 'PUT')
    success(ui('服务设置已更新'))
    emit('saved')
    await load(keyOf(p.choice))
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(() => load())
</script>
<template>
  <Modal :title="models ? ui('模型服务接入') : ui('工具与运行时接入')" wide @close="emit('close')">
    <p class="muted">{{ ui('仅可接入运维批准的内网端点，凭据由服务端保管。变更范围为当前工作空间。') }}</p>
    <div v-if="directory && !rows.length" class="empty">
      <Cable />
      {{ ui('尚未登记可用端点，请在内网配置中添加服务别名。') }}
    </div>
    <div v-else-if="directory" class="directory">
      <div class="stack tight">
        <input
          type="search"
          :aria-label="ui('查找服务')"
          :placeholder="ui('名称、别名或协议')"
          v-model="filter"
        />
        <div class="list">
          <button
            v-for="r in filtered"
            :key="keyOf(r.choice)"
            class="service-item"
            :aria-pressed="draft && keyOf(r.choice) === keyOf(draft)"
            :disabled="busy"
            @click="select(r.choice)"
          >
            <b>{{ r.choice.alias }}</b>
            <span :class="['tag', r.choice.active ? 'good' : '']">
              {{ r.invalid ? ui('待确认') : r.choice.active ? ui('已接入') : ui('未接入') }}
            </span>
            <small>
              {{ labels[r.choice.kind] }} · {{ r.protocol || (models ? ui('OpenAI 兼容') : 'HTTP') }}
            </small>
          </button>
          <small v-if="!filtered.length">{{ ui('没有匹配的服务') }}</small>
        </div>
      </div>
      <fieldset v-if="draft && row" :disabled="busy" class="stack settings">
        <div class="row wrap">
          <h3>{{ draft.alias }}</h3>
          <label class="check">
            <input type="checkbox" v-model="draft.active" />
            {{ draft.kind === 'embedding' ? ui('设为默认向量服务') : ui('启用服务') }}
          </label>
        </div>
        <p v-if="row.invalid" class="alert">{{ ui('运维登记发生变化，原选择已停用。请核对后重新接入。') }}</p>
        <template v-if="draft.kind === 'model'">
          <label>
            {{ ui('默认模型') }}
            <select v-model="draft.model">
              <option v-for="m in row.models" :key="m">{{ m }}</option>
            </select>
          </label>
          <label>
            {{ ui('并发上限') }}
            <input
              type="number"
              :min="row.cap ? 1 : 0"
              :max="row.cap || 256"
              :placeholder="String(row.cap || 0)"
              v-model.number="draft.concurrency"
            />
          </label>
          <small>
            {{ row.cap ? ui('运维允许至多 ') + row.cap + ui(' 个并发请求') : ui('0 表示采用服务本身的限制') }}
          </small>
          <label v-if="row.streamable" class="check">
            <input v-model="draft.stream" type="checkbox" />
            {{ ui('流式响应') }}
          </label>
        </template>
        <template v-else-if="draft.kind === 'embedding'">
          <b>{{ draft.model }}</b>
          <small>{{ ui('仅重排有权查看的本地候选片段。不可用时保留原始顺序。测试会发送固定样例。') }}</small>
        </template>
        <template v-else>
          <template v-if="draft.kind === 'extension'">
            <label>
              {{ ui('已批准版本') }}
              <select
                :value="draft.version"
                @change="pickVersion(($event.target as HTMLSelectElement).value)"
              >
                <option v-for="x in row.versions" :key="x.info.version" :value="x.info.version">
                  {{ x.info.name }} · {{ x.info.version }} · {{ x.info.runtime }}
                </option>
              </select>
            </label>
            <small class="fingerprint">SHA-256 {{ version?.digest }}</small>
            <label>
              {{ ui('文件权限') }}
              <select v-model="draft.trust">
                <option value="text">{{ ui('仅文本会话') }}</option>
                <option v-if="version?.info.readFiles" value="read">{{ ui('只读明确提供的文件') }}</option>
                <option v-if="version?.info.writeFiles" value="copy">{{ ui('允许生成文件副本') }}</option>
              </select>
            </label>
            <small v-if="row.protocol === 'acp' && (row.versions?.length || 0) > 1">
              {{ ui('安装、切换或回滚前将验证进程与协议，并发送固定测试问题。') }}
            </small>
          </template>
          <template v-else>
            <b>{{ ui('开放的只读工具') }}</b>
            <label v-for="k in row.tools" :key="k" class="check">
              <input type="checkbox" v-model="draft.tools" :value="k" />
              {{ k }}
            </label>
          </template>
          <label>
            {{ ui('展示方式') }}
            <select v-model="draft.discovery">
              <option value="auto">{{ ui('允许按问题推荐') }}</option>
              <option value="menu">{{ ui('仅在技能菜单中列出') }}</option>
              <option value="manual">{{ ui('仅手动指定') }}</option>
            </select>
          </label>
          <label>
            {{ ui('超时（秒）') }}
            <input
              type="number"
              :min="version?.timeout || row.timeout ? 1 : 0"
              :max="version?.timeout || row.timeout || 45"
              v-model.number="draft.timeout"
              :placeholder="String(version?.timeout || row.timeout || 0)"
            />
          </label>
          <small>{{ ui('0 使用系统默认值，运维指定上限后只能缩短等待时间。') }}</small>
        </template>
        <div class="row wrap">
          <button @click="submit(true)">
            <RefreshCw />
            {{ draft.kind === 'mcp' ? ui('刷新与核验工具') : ui('验证服务') }}
          </button>
          <button class="primary" @click="submit(false)">
            {{ !row.choice.active && draft.active ? ui('接入服务') : ui('应用设置') }}
          </button>
        </div>
        <p role="status" class="row wrap" v-if="result">
          <BadgeCheck />
          {{ result }}
        </p>
        <details v-if="changes?.length">
          <summary>{{ ui('近期变更') }}</summary>
          <div v-for="c in changes" :key="c.revision" class="row wrap">
            <small>
              {{ dateTime(c.createdAt) }} · {{ c.active ? ui('启用') : ui('停用') }} {{ c.version }}
            </small>
            <button
              class="flat"
              v-if="
                c.version &&
                c.version !== draft.version &&
                row.versions?.some((v) => v.info.version === c.version)
              "
              @click="pickVersion(c.version)"
            >
              <Undo2 />
              {{ ui('选回此版本') }}
            </button>
          </div>
        </details>
      </fieldset>
    </div>
    <div v-if="error" role="alert" class="alert bad">{{ error }}</div>
    <template #footer>
      <button :disabled="busy" @click="load(draft ? keyOf(draft) : '')">{{ ui('重新加载') }}</button>
      <button @click="emit('close')">{{ ui('完成') }}</button>
    </template>
  </Modal>
</template>
<style scoped>
.directory {
  display: grid;
  grid-template-columns: minmax(180px, 32%) minmax(0, 1fr);
  gap: 24px;
  margin-top: 20px;
}
.settings {
  border: 0;
  min-width: 0;
  margin: 0;
  padding: 0;
  overflow-wrap: anywhere;
}
.settings label:not(.check) {
  display: grid;
  gap: 6px;
}
.settings select,
.settings input:not([type='checkbox']) {
  width: 100%;
  min-width: 0;
}
.list {
  display: grid;
  gap: 6px;
  max-height: 410px;
  overflow: auto;
}
.service-item {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 5px;
  text-align: left;
  height: auto;
  width: 100%;
  padding: 12px;
  white-space: normal;
  overflow-wrap: anywhere;
}
.service-item small {
  grid-column: 1/-1;
}
.service-item[aria-pressed='true'] {
  border-color: var(--brand);
  background: color-mix(in srgb, var(--accent-solid, var(--brand)) 6%, transparent);
}
.fingerprint {
  font: 12px/1.6 monospace;
  overflow-wrap: anywhere;
}
@media (max-width: 680px) {
  .directory {
    grid-template-columns: minmax(0, 1fr);
    gap: 16px;
  }
  .list {
    max-height: 155px;
  }
}
</style>
