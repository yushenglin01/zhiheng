<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, onMounted, watch, computed } from 'vue'
import { api, message, success, confirmAction } from '../../api'
import { dateTime } from '../../utils'
import Modal from '../../components/Modal.vue'
defineProps<{ tools: string[] }>()
const emit = defineEmits<{ close: [] }>()
interface Rule {
  name: string
  enabled: boolean
  tool?: string
  department?: string
  agentId?: number
  block?: boolean
  readOnly?: boolean
  denyFiles?: boolean
  denySuffixes?: string[]
  denyParameters?: string[]
  maxBytes?: number
}
interface Policy {
  id: number
  authorName: string
  createdAt: string
  rules: Rule[]
}
interface Preview {
  token: string
  count: number
  added: number
  blocked: number
  lifted: number
  expiresAt: string
}
const path = '/ai/tool-policy'
const rules = ref<Rule[]>([]),
  versions = ref<Policy[]>([]),
  preview = ref<Preview>(),
  busy = ref(false),
  error = ref(''),
  loaded = ref(false)
const base = computed(() => versions.value[0]?.id ?? 0)
watch(
  rules,
  () => {
    preview.value = undefined
  },
  { deep: true, flush: 'sync' },
)
function add() {
  rules.value.push({
    name: '限制 ' + (rules.value.length + 1),
    enabled: true,
    tool: '',
    department: '',
    readOnly: true,
  })
}
function csv(ev: Event) {
  return (ev.target as HTMLInputElement).value
    .split(/[，,\s]+/)
    .map((v) => v.trim())
    .filter(Boolean)
}
function exportRules() {
  const text = JSON.stringify({ format: 'zhiheng.tool-policy.v1', rules: rules.value }, null, 2)
  const url = URL.createObjectURL(new Blob([text], { type: 'application/json' }))
  const a = document.createElement('a')
  a.href = url
  a.download = '知衡-工具策略-v' + base.value + '.json'
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
async function importRules(ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  try {
    if (file.size > 65536) throw Error(ui('请选择小于 64 KiB 的策略文件'))
    const p = JSON.parse(await file.text())
    const keys = [
      'name',
      'enabled',
      'tool',
      'department',
      'agentId',
      'block',
      'readOnly',
      'denyFiles',
      'denySuffixes',
      'denyParameters',
      'maxBytes',
    ]
    if (
      p?.format !== 'zhiheng.tool-policy.v1' ||
      !Array.isArray(p.rules) ||
      p.rules.length > 48 ||
      p.rules.some(
        (r: Rule) =>
          !r ||
          typeof r.name !== 'string' ||
          typeof r.enabled !== 'boolean' ||
          Object.keys(r).some((k) => !keys.includes(k)) ||
          [r.denySuffixes, r.denyParameters].some(
            (a) => a !== undefined && (!Array.isArray(a) || a.some((v) => typeof v !== 'string')),
          ),
      )
    )
      throw Error(ui('策略文件中的格式、规则或字段无效'))
    if (!(await confirmAction(ui('导入会替换尚未发布的编辑内容。'), ui('导入规则')))) return
    error.value = ''
    rules.value = p.rules
  } catch (e) {
    error.value = message(e)
  }
}
async function update(action: 'read' | 'preview' | 'save') {
  if (busy.value) return
  if (
    action === 'save' &&
    (!preview.value || !(await confirmAction(ui('发布后立即检查新规则，原复用授权将失效。'), ui('发布策略'))))
  )
    return
  busy.value = true
  error.value = ''
  try {
    if (action === 'read') {
      versions.value = (await api<Policy[] | null>(path)) ?? []
      rules.value = structuredClone(JSON.parse(JSON.stringify(versions.value[0]?.rules ?? [])))
      loaded.value = true
    } else if (action === 'preview') {
      preview.value = undefined
      preview.value = await api<Preview>(path + '/preview', { base: base.value, rules: rules.value })
    } else {
      await api(path, { base: base.value, rules: rules.value, token: preview.value?.token }, 'PUT')
      success(ui('工具策略已发布'))
      emit('close')
    }
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
function recover(v: Policy) {
  rules.value = JSON.parse(JSON.stringify(v.rules))
}
onMounted(() => void update('read'))
</script>
<template>
  <Modal wide :title="ui('工具和文件策略')" @close="emit('close')">
    <div class="stack">
      <div class="spread wrap">
        <b>{{ ui('当前版本 {0}', base ? 'v' + base : ui('未发布')) }}</b>
        <div class="actions" v-if="loaded">
          <label class="import">
            {{ ui('导入 JSON') }}
            <input type="file" accept=".json,application/json" :disabled="busy" @change="importRules" />
          </label>
          <button :disabled="busy" @click="exportRules">{{ ui('导出 JSON') }}</button>
          <button :disabled="busy || rules.length >= 48" @click="add">{{ ui('新增规则') }}</button>
        </div>
      </div>
      <p>
        {{
          ui(
            '只有同时符合工具、部门和员工范围时才检查规则，留空匹配全部。任意一条限制命中即拒绝。停用规则仍保留角色、内网工具清单和沙箱限制。',
          )
        }}
      </p>
      <details v-if="versions.length">
        <summary>{{ ui('版本记录') }}</summary>
        <div v-for="v in versions" :key="v.id" class="spread wrap">
          <span>
            {{ ui('v{0} · {1} · {2} · {3} 条', v.id, v.authorName, dateTime(v.createdAt), v.rules.length) }}
          </span>
          <button :disabled="busy" @click="recover(v)">{{ ui('载入为草稿') }}</button>
        </div>
      </details>
      <p v-if="loaded && !rules.length">{{ ui('当前没有附加限制。') }}</p>
      <fieldset v-for="(r, i) in rules" :key="i" :disabled="busy" class="sys-box pad stack">
        <div class="spread wrap">
          <label class="row">
            <input type="checkbox" v-model="r.enabled" />
            {{ ui('启用规则 {0}', i + 1) }}
          </label>
          <button class="danger" @click="rules.splice(i, 1)">{{ ui('移除') }}</button>
        </div>
        <div class="inputs">
          <label>
            {{ ui('规则名称') }}
            <input v-model.trim="r.name" maxlength="48" />
          </label>
          <label>
            {{ ui('工具') }}
            <select v-model="r.tool">
              <option value="">{{ ui('全部工具') }}</option>
              <option v-if="r.tool && !tools.includes(r.tool)" :value="r.tool">
                {{ ui('{0} · 未登记', r.tool) }}
              </option>
              <option v-for="tool in tools" :key="tool">{{ tool }}</option>
            </select>
          </label>
          <label>
            {{ ui('部门') }}
            <input v-model.trim="r.department" :placeholder="ui('全部部门')" maxlength="48" />
          </label>
          <label>
            {{ ui('员工编号') }}
            <input
              type="number"
              :value="r.agentId"
              min="1"
              :placeholder="ui('全部员工')"
              @input="r.agentId = Number(($event.target as HTMLInputElement).value) || undefined"
            />
          </label>
        </div>
        <div class="row wrap">
          <label class="row">
            <input v-model="r.block" type="checkbox" />
            {{ ui('禁止调用') }}
          </label>
          <label class="row">
            <input v-model="r.readOnly" type="checkbox" />
            {{ ui('禁止写入文件') }}
          </label>
          <label class="row">
            <input v-model="r.denyFiles" type="checkbox" />
            {{ ui('禁止传递文件') }}
          </label>
        </div>
        <div class="inputs">
          <label>
            {{ ui('禁止后缀') }}
            <input
              :value="r.denySuffixes?.join(', ')"
              placeholder=".log, .csv"
              @change="r.denySuffixes = csv($event)"
            />
          </label>
          <label>
            {{ ui('禁止参数') }}
            <input
              :value="r.denyParameters?.join(', ')"
              :placeholder="ui('参数名，以逗号分隔')"
              @change="r.denyParameters = csv($event)"
            />
          </label>
          <label>
            {{ ui('文件合计上限（字节）') }}
            <input
              type="number"
              min="1"
              max="12288"
              :value="r.maxBytes"
              @input="r.maxBytes = Number(($event.target as HTMLInputElement).value) || undefined"
            />
          </label>
        </div>
      </fieldset>
      <div v-if="preview" class="sys-box pad stack tight" role="status">
        <b>{{ ui('预览结果 · 最近 {0} 次工具请求', preview.count) }}</b>
        <p>
          {{
            ui(
              '按当前部门和请求参数回看，会拦截 {0} 次，其中新增 {1} 次，解除 {2} 次。返回文件在实际调用时另行校验。',
              preview.blocked,
              preview.added,
              preview.lifted,
            )
          }}
        </p>
        <small>{{ ui('预览有效至 {0}，修改后需重新检查。', dateTime(preview.expiresAt)) }}</small>
      </div>
      <p role="alert" class="alert" v-if="error">{{ error }}</p>
    </div>
    <template #footer>
      <button :disabled="busy" @click="emit('close')">{{ ui('取消') }}</button>
      <button :disabled="busy || !loaded" @click="update('preview')">{{ ui('预览影响') }}</button>
      <button class="primary" :disabled="busy || !preview" @click="update('save')">
        {{ ui('发布策略') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
fieldset {
  min-width: 0;
}
.inputs {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 170px), 1fr));
  gap: 12px;
}
.inputs label {
  min-width: 0;
}
.import {
  position: relative;
  cursor: pointer;
  background: var(--faint);
  border-radius: 8px;
  padding: 9px 12px;
  overflow: hidden;
}
.import input {
  opacity: 0;
  position: absolute;
  inset: 0;
  width: 100%;
  cursor: pointer;
}
.import:focus-within {
  outline: 2px solid var(--active);
}
</style>
