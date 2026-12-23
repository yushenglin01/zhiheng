<script setup lang="ts">
import { computed } from 'vue'
import { ArrowUp, ArrowDown, Minus, Plus, Globe, Terminal, Search } from '@lucide/vue'
import type { ExtensionInfo } from '../../ai'
import LabFields from './LabFields.vue'
import { ui, uiLabels } from '../../i18n'
import { actionNote } from '../../toolFields'

const props = defineProps<{ extension: ExtensionInfo }>()
const fields = defineModel<Record<string, string>>({ required: true })
const actions = uiLabels({
  read: '读取文字',
  click: '点击',
  fill: '填写',
  press: '按键',
  wait: '等待可见',
  open: '跨站打开',
  upload: '上传并提交',
})
type Step = { action: keyof typeof actions; selector?: string; value?: string; destination?: string }
const keys = ['Enter', 'Escape', 'Tab', 'ArrowDown', 'ArrowUp']
const protocol = computed(() => props.extension.protocol)
const steps = computed<Step[]>(() => {
  if (!fields.value.steps) return []
  try {
    const list = JSON.parse(fields.value.steps)
    return Array.isArray(list) ? list : []
  } catch {
    return []
  }
})
function update(patch: Record<string, string>) {
  fields.value = { ...fields.value, ...patch }
}
function change(event: Event) {
  const target = event.target as HTMLInputElement
  update({ [target.name]: target.value })
}
function save(next: Step[]) {
  update({
    steps: JSON.stringify(next),
    ...(!next.some((s) => s.action === 'upload') ? { project: '' } : {}),
  })
}
function stepChanged(i: number, event: Event) {
  const target = event.target as HTMLInputElement
  const next = steps.value.slice()
  const row = next[i]
  if (target.name === 'action') {
    const action = target.value as Step['action']
    next[i] = {
      action,
      selector: action === 'open' ? undefined : row.selector || '',
      value: action === 'press' ? 'Enter' : action === 'fill' ? '' : undefined,
    }
  } else next[i] = { ...row, [target.name]: target.value }
  save(next)
}
function move(i: number, delta: number) {
  const next = steps.value.slice()
  const [row] = next.splice(i, 1)
  if (delta) next.splice(i + delta, 0, row)
  save(next)
}
function example() {
  if (protocol.value === 'browser') {
    if (props.extension.hosts?.includes('playwright.dev')) {
      update({
        url: 'https://playwright.dev/',
        steps: JSON.stringify([
          { action: 'click', selector: 'a[href="/docs/intro"]' },
          { action: 'read', selector: 'h1' },
        ]),
      })
    } else
      update({
        url: 'https://' + props.extension.hosts?.[0] + '/',
        steps: JSON.stringify([{ action: 'read', selector: 'title' }]),
      })
  } else if (protocol.value === 'web_search')
    update({ query: 'Playwright installation site:playwright.dev', limit: '3' })
  else if (fields.value.language === 'sh')
    update({ language: 'sh', code: "printf 'Rows: '\nwc -l", stdin: 'one\ntwo\nthree\n' })
  else
    update({
      language: 'python',
      code: 'import sys\nvalues = [int(n) for n in sys.stdin.read().split()]\nprint(sum(values))',
      stdin: '12 15 18',
    })
}
</script>
<template>
  <section class="action-fields stack tight" :aria-label="extension.name">
    <div class="spread wrap">
      <b class="row">
        <Globe v-if="protocol === 'browser'" />
        <Terminal v-else-if="protocol === 'sandbox'" />
        <Search v-else />
        {{ extension.runtime }}
        <small>{{ ui('逐次审批') }}</small>
      </b>
      <button
        v-if="
          !fields.script && !fields.code && !fields.stdin && !fields.url && !fields.query && !steps.length
        "
        type="button"
        class="flat"
        @click="example"
      >
        {{ ui('填入示例') }}
      </button>
    </div>
    <small v-if="extension.workspace && protocol === 'browser'">
      {{ ui('每次跨站都使用独立页面。仅可向已批准的表单提交选定的项目文件。') }}
    </small>
    <small v-else>{{ actionNote(protocol, !!extension.workspace) }}</small>
    <LabFields
      v-if="extension.workspace"
      v-model="fields"
      :sandbox="protocol === 'sandbox' ? extension.workspace : undefined"
      :browser="protocol === 'browser' ? extension.workspace : undefined"
      :upload="steps.some((x) => x.action === 'upload')"
    />
    <div v-if="protocol === 'web_search'" class="row wrap">
      <label class="grow">
        {{ ui('公开搜索词') }}
        <input
          name="query"
          type="search"
          maxlength="300"
          :value="fields.query"
          @input="change"
          placeholder="Playwright installation"
        />
      </label>
      <label>
        {{ ui('结果条数') }}
        <select name="limit" :value="fields.limit || '4'" @change="change">
          <option v-for="n in 6" :key="n">{{ n }}</option>
        </select>
      </label>
    </div>
    <template v-else-if="protocol === 'browser'">
      <label>
        {{ ui('网页地址') }}
        <input
          name="url"
          type="url"
          autocomplete="off"
          :placeholder="'https://' + extension.hosts?.[0] + '/'"
          :value="fields.url"
          maxlength="2000"
          @input="change"
        />
      </label>
      <details>
        <summary>{{ ui('可访问站点（{0}）', extension.hosts?.length) }}</summary>
        <div class="row wrap">
          <button
            v-for="host in extension.hosts"
            :key="host"
            type="button"
            class="flat"
            @click="update({ url: 'https://' + host + '/' })"
          >
            {{ host }}
          </button>
        </div>
      </details>
      <div class="step row wrap" v-for="(s, i) in steps" :key="i">
        <small>{{ i + 1 }}</small>
        <select
          name="action"
          :aria-label="ui('操作 {0}', i + 1)"
          :value="s.action"
          @change="stepChanged(i, $event)"
        >
          <template v-for="(title, name) in actions" :key="name">
            <option
              v-if="
                name === 'open'
                  ? !!extension.workspace
                  : name === 'upload'
                    ? !!extension.workspace?.uploadTargets?.length
                    : true
              "
              :value="name"
            >
              {{ title }}
            </option>
          </template>
        </select>
        <input
          class="grow selector"
          v-if="s.action !== 'open'"
          name="selector"
          :aria-label="ui('选择器 {0}', i + 1)"
          :value="s.selector"
          :placeholder="ui('CSS 选择器，如 h1')"
          maxlength="240"
          @input="stepChanged(i, $event)"
        />
        <input
          class="grow selector"
          v-if="s.action === 'open'"
          type="url"
          name="value"
          :value="s.value"
          :aria-label="ui('目标网址 {0}', i + 1)"
          placeholder="https://"
          @input="stepChanged(i, $event)"
        />
        <template v-if="s.action === 'upload'">
          <input
            required
            class="grow selector"
            name="value"
            :value="s.value"
            :aria-label="ui('项目文件 {0}', i + 1)"
            placeholder="report.txt"
            @input="stepChanged(i, $event)"
          />
          <select
            required
            name="destination"
            :value="s.destination || ''"
            :aria-label="ui('提交地址 {0}', i + 1)"
            @change="stepChanged(i, $event)"
          >
            <option value="">{{ ui('允许提交到') }}</option>
            <option v-for="dest in extension.workspace?.uploadTargets" :key="dest">{{ dest }}</option>
          </select>
        </template>
        <input
          class="grow selector"
          v-if="s.action === 'fill'"
          name="value"
          :value="s.value"
          :aria-label="ui('输入内容 {0}', i + 1)"
          :placeholder="ui('公开文本')"
          maxlength="500"
          @input="stepChanged(i, $event)"
        />
        <select
          v-if="s.action === 'press'"
          name="value"
          :value="s.value"
          :aria-label="ui('按键 {0}', i + 1)"
          @change="stepChanged(i, $event)"
        >
          <option v-for="k in keys" :key="k">{{ k }}</option>
        </select>
        <div class="row tight">
          <button
            type="button"
            class="icon flat"
            :disabled="!i"
            :aria-label="ui('上移第 {0} 步', i + 1)"
            @click="move(i, -1)"
          >
            <ArrowUp />
          </button>
          <button
            type="button"
            class="icon flat"
            :disabled="i === steps.length - 1"
            :aria-label="ui('下移第 {0} 步', i + 1)"
            @click="move(i, 1)"
          >
            <ArrowDown />
          </button>
          <button
            type="button"
            class="icon flat"
            :aria-label="ui('移除第 {0} 步', i + 1)"
            @click="move(i, 0)"
          >
            <Minus />
          </button>
        </div>
      </div>
      <div class="row wrap">
        <button
          type="button"
          :disabled="steps.length >= 8"
          @click="save([...steps, { action: 'read', selector: '' }])"
        >
          <Plus />
          {{ ui('添加操作') }} · {{ steps.length }}/8
        </button>
        <small v-if="!steps.length">{{ ui('不加操作时读取页面正文。') }}</small>
      </div>
    </template>
    <template v-else>
      <label v-if="!fields.script">
        {{ ui('运行环境') }}
        <select name="language" :value="fields.language || ''" @change="change">
          <option value="">{{ ui('请选择') }}</option>
          <option value="sh">Shell · /bin/sh</option>
          <option value="python">Python 3.13</option>
        </select>
      </label>
      <label v-if="!fields.script">
        {{ ui('命令或脚本') }}
        <textarea
          class="code"
          name="code"
          :value="fields.code"
          @input="change"
          rows="4"
          spellcheck="false"
          autocapitalize="off"
          autocomplete="off"
          maxlength="2000"
          :placeholder="fields.language === 'sh' ? 'echo hello' : 'print(2 + 3)'"
        />
      </label>
      <label>
        {{ ui('标准输入（选填）') }}
        <textarea
          class="code"
          name="stdin"
          :value="fields.stdin"
          @input="change"
          rows="2"
          spellcheck="false"
          maxlength="2000"
        />
      </label>
    </template>
  </section>
</template>
<style scoped>
.action-fields {
  min-width: 0;
  padding: 12px;
  border: 1px solid var(--line);
  border-radius: 10px;
  max-height: min(46vh, 480px);
  overflow: auto;
  overscroll-behavior: contain;
}
.action-fields label {
  min-width: 0;
}
.action-fields .code,
.selector {
  font-family: ui-monospace, SFMono-Regular, Consolas, monospace;
  font-size: 13px;
  line-height: 1.5;
}
.action-fields textarea {
  min-height: 48px;
  resize: vertical;
}
.step select {
  width: auto;
  max-width: 100%;
}
.selector {
  min-width: min(100%, 145px);
  flex: 1 1 145px;
}
summary {
  font-size: 13px;
  cursor: pointer;
}
</style>
