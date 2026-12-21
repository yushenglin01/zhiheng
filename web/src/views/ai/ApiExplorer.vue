<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref, onMounted, onBeforeUnmount, watch } from 'vue'
import { Download, Play, Lock, Square, BookOpen } from '@lucide/vue'
import { api, message, saveDownload, workspacePath, confirmAction } from '../../api'
type Payload = { schema: Record<string, unknown>; example: Record<string, unknown> }
type Item = {
  operationId: string
  summary: string
  description: string
  'x-scope': string
  requestBody?: { content: { 'application/json': Payload } }
  responses: Record<string, unknown>
}
type Spec = { openapi: string; paths: Record<string, Record<'get' | 'post', Item>>; 'x-interactive': boolean }
const spec = ref<Spec>(),
  choice = ref('search'),
  token = ref(''),
  body = ref(''),
  id = ref(''),
  result = ref(''),
  error = ref(''),
  loading = ref(false),
  code = ref(''),
  query = ref('')
const entries = computed(() =>
  Object.entries(spec.value?.paths || {}).flatMap(([path, v]) =>
    Object.entries(v).map(([verb, item]) => ({ path, verb: verb.toUpperCase(), ...item })),
  ),
)
const filtered = computed(() =>
  entries.value.filter((v) =>
    (v.summary + ' ' + v.path + ' ' + v['x-scope']).toLowerCase().includes(query.value.trim().toLowerCase()),
  ),
)
const current = computed(() => entries.value.find((v) => v.operationId === choice.value))
const data = computed(() => current.value?.requestBody?.content['application/json'])
const hasId = computed(() => !!current.value?.path.includes('{id}'))
const enabled = computed(
  () =>
    !!spec.value?.['x-interactive'] &&
    /^zhp_[0-9a-f]{64}$/.test(token.value) &&
    (!hasId.value || /^[1-9]\d{0,17}$/.test(id.value)) &&
    !!current.value &&
    !loading.value,
)
const format = (v: unknown) => JSON.stringify(v, null, 2)
function download() {
  if (spec.value)
    saveDownload(new Blob([format(spec.value)], { type: 'application/json' }), 'zhiheng-openapi.json')
}
let controller: AbortController | undefined,
  closed = false
function clear() {
  controller?.abort()
  controller = undefined
  loading.value = false
  token.value = ''
  result.value = ''
  code.value = ''
  error.value = ''
}
watch(current, () => {
  clear()
  id.value = ''
  body.value = data.value ? format(data.value.example) : ''
})
onMounted(async () => {
  try {
    spec.value = await api<Spec>('/openapi.json')
  } catch (e) {
    error.value = message(e)
  }
})
onBeforeUnmount(() => {
  closed = true
  clear()
})
async function execute() {
  const item = current.value
  if (!item || !enabled.value) return
  const url = workspacePath() + item.path.replace('{id}', id.value)
  if (!/^\/api\/(?:w\/[1-8]\/)?[a-zA-Z0-9/_-]+$/.test(url) || !['GET', 'POST'].includes(item.verb)) return
  const run = new AbortController()
  controller = run
  let timer = 0
  error.value = ''
  loading.value = true
  code.value = ''
  result.value = ''
  try {
    let raw: string | undefined
    if (item.verb === 'POST') {
      let parsed
      try {
        parsed = JSON.parse(body.value)
      } catch {
        throw Error(ui('请检查请求 JSON 格式。'))
      }
      if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed) || body.value.length > 64000)
        throw Error(ui('请求应为 JSON 对象且不超过 64000 字符。'))
      raw = JSON.stringify(parsed)
      if (
        !(await confirmAction(
          ui('将真实调用「') +
            item.summary +
            ui('」。可能生成任务、触发业务事件或消耗模型额度，请先核对参数和授权。'),
          ui('确认发送'),
        ))
      )
        return
    }
    if (closed || run.signal.aborted || controller !== run) return
    const secret = token.value
    token.value = ''
    timer = window.setTimeout(() => run.abort(), 75000)
    const res = await fetch(url, {
      method: item.verb,
      body: raw,
      headers: { Authorization: 'Bearer ' + secret, 'Content-Type': 'application/json' },
      credentials: 'omit',
      redirect: 'error',
      referrerPolicy: 'no-referrer',
      cache: 'no-store',
      signal: run.signal,
    })
    if (!res.body) throw Error(ui('接口未返回响应体'))
    const reader = res.body.getReader(),
      decoder = new TextDecoder()
    let total = 0,
      rawResult = ''
    while (true) {
      const v = await reader.read()
      if (v.done) break
      total += v.value.length
      if (total > 1024 * 1024) {
        await reader.cancel()
        throw Error(ui('响应超过 1 MiB，调试器已停止显示。'))
      }
      rawResult += decoder.decode(v.value, { stream: true })
    }
    if (controller !== run) return
    const text = (rawResult + decoder.decode()).replaceAll(secret, '[已隐藏]')
    code.value = 'HTTP ' + res.status + ' · ' + (res.headers.get('X-Request-ID') || '')
    result.value = res.headers.get('Content-Type')?.includes('application/json')
      ? format(JSON.parse(text))
      : text
  } catch (e) {
    if (controller === run)
      error.value = run.signal.aborted
        ? ui('已停止等待，请核对任务状态。')
        : e instanceof Error
          ? e.message
          : message(e)
  } finally {
    clearTimeout(timer)
    if (controller === run) {
      loading.value = false
      controller = undefined
    }
  }
}
</script>
<template>
  <div class="stack">
    <div class="spread wrap">
      <span class="row">
        <BookOpen />
        {{ ui('OpenAPI {0} · {1} 个操作', spec?.openapi, entries.length) }}
      </span>
      <button :disabled="!spec" @click="download">
        <Download />
        {{ ui('下载规范') }}
      </button>
    </div>
    <div v-if="error && !current" role="alert" class="alert bad">{{ error }}</div>
    <div v-if="spec" class="explorer">
      <nav class="panel pad stack tight" :aria-label="ui('接口列表')">
        <input
          type="search"
          v-model="query"
          :aria-label="ui('筛选接口')"
          :placeholder="ui('名称、路径或用途')"
        />
        <button
          v-for="v in filtered"
          :key="v.operationId"
          :disabled="loading"
          class="endpoint stack tight"
          :aria-pressed="v.operationId === choice"
          @click="choice = v.operationId"
        >
          <span>
            <b>{{ v.verb }}</b>
            {{ v.summary }}
          </span>
          <code>{{ v.path }}</code>
        </button>
        <small v-if="!filtered.length">{{ ui('没有匹配的接口') }}</small>
      </nav>
      <section v-if="current" class="panel pad stack">
        <div class="spread wrap">
          <h2>{{ current.summary }}</h2>
          <span class="tag">{{ current['x-scope'] }}</span>
        </div>
        <code dir="ltr">{{ current.verb }} {{ workspacePath() }}{{ current.path }}</code>
        <p>{{ current.description }}</p>
        <details v-if="data">
          <summary>{{ ui('请求结构') }}</summary>
          <pre dir="ltr">{{ format(data.schema) }}</pre>
        </details>
        <details>
          <summary>{{ ui('响应结构和错误码') }}</summary>
          <pre dir="ltr">{{ format(current.responses) }}</pre>
        </details>
        <label v-if="hasId">
          {{ ui('路径参数 id') }}
          <input inputmode="numeric" v-model.trim="id" :disabled="!spec['x-interactive'] || loading" />
        </label>
        <label v-if="data">
          {{ ui('请求示例') }}
          <textarea
            dir="ltr"
            rows="7"
            v-model="body"
            :readonly="!spec['x-interactive'] || loading"
            maxlength="64000"
          />
        </label>
        <template v-if="spec['x-interactive']">
          <label>
            {{ ui('个人令牌') }}
            <input
              type="password"
              autocomplete="off"
              v-model.trim="token"
              :disabled="loading"
              :placeholder="ui('输入专用令牌，仅本次发送')"
            />
          </label>
          <small>
            {{ ui('请求不携带登录 Cookie，发送后清空令牌。示例编号仅供参考，请替换为实际获准资源。') }}
          </small>
          <div class="row wrap">
            <button class="primary" :disabled="!enabled" @click="execute">
              <Play />
              {{ ui('发送请求') }}
            </button>
            <button v-if="loading" @click="controller?.abort()">
              <Square />
              {{ ui('停止等待') }}
            </button>
            <button v-else-if="result || token" @click="clear">{{ ui('清空调试信息') }}</button>
          </div>
          <div v-if="error" role="alert" class="alert bad">{{ error }}</div>
          <div v-if="result" aria-live="polite">
            <b>{{ code }}</b>
            <pre :aria-label="ui('调试响应')" dir="ltr">{{ result }}</pre>
          </div>
        </template>
        <small v-else class="row">
          <Lock />
          {{ ui('当前只开放接口说明') }}
        </small>
      </section>
    </div>
  </div>
</template>
<style scoped>
.explorer {
  display: grid;
  grid-template-columns: minmax(220px, 285px) minmax(0, 1fr);
  align-items: start;
  gap: 18px;
}
.endpoint {
  height: auto;
  align-items: flex-start;
  white-space: normal;
  padding: 12px;
  text-align: left;
}
.endpoint b {
  color: var(--brand);
  font-size: 12px;
  margin-right: 5px;
}
code,
pre,
textarea {
  font:
    13px/1.6 ui-monospace,
    monospace;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}
.endpoint code {
  color: var(--muted);
  font-size: 12px;
}
.endpoint[aria-pressed='true'],
pre {
  background: var(--tint);
}
pre {
  max-height: 360px;
  overflow: auto;
  padding: 14px;
  border-radius: 10px;
}
summary {
  cursor: pointer;
  font-weight: 600;
  padding: 4px 0;
}
section,
nav,
details {
  min-width: 0;
}
@media (max-width: 880px) {
  .explorer {
    grid-template-columns: minmax(0, 1fr);
  }
  nav {
    max-height: 250px;
    overflow-y: auto;
  }
}
</style>
