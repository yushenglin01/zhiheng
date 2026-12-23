<script setup lang="ts">
import { computed, ref, nextTick } from 'vue'
import { Search, Globe, ChevronLeft, PackageCheck, ExternalLink, LoaderCircle } from '@lucide/vue'
import { ui } from '../../i18n'
import { message, success } from '../../api'
import { useWorkspace } from '../../stores/workspace'
import { marketAPI, sourceURL, type PublicListing, type PublicPreview } from '../../publicMarket'

const emit = defineEmits<{ saved: [] }>()
const ws = useWorkspace()
const query = ref(''),
  rows = ref<PublicListing[]>(),
  selected = ref<PublicPreview>()
const busy = ref(false),
  issue = ref(''),
  code = ref(''),
  name = ref(''),
  reviewed = ref(false)
const excerpt = ref(''),
  source = ref<HTMLTextAreaElement>(),
  panel = ref<HTMLElement>()
const refs = ref<string[]>([])
const scripts = ref<string[]>([]),
  checkedScripts = ref(false)
const executables = computed(() => selected.value?.files.filter((f) => f.script && f.content) || [])
const extras = computed(() => selected.value?.files.filter((f) => !!f.content && !f.script) || [])
const extraSize = computed(() =>
  extras.value
    .filter((f) => refs.value.includes(f.path))
    .reduce((n, f) => n + Array.from('\n资料 ' + f.path + '\n' + f.content).length, 0),
)
const selectedSize = computed(() => Array.from(excerpt.value).length)
const long = computed(() => Array.from(selected.value?.prompt ?? '').length > 3000)
const canInstall = computed(
  () =>
    extraSize.value <= 4000 &&
    (!scripts.value.length || checkedScripts.value) &&
    reviewed.value &&
    name.value &&
    /^[a-z][a-z0-9_-]{1,47}$/.test(code.value) &&
    selectedSize.value > 0 &&
    selectedSize.value <= 3000,
)
async function search(term: string) {
  if (busy.value) return
  busy.value = true
  issue.value = ''
  query.value = term.trim()
  rows.value = undefined
  try {
    rows.value = await marketAPI.search(query.value)
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
async function preview(v: PublicListing) {
  if (busy.value) return
  busy.value = true
  issue.value = ''
  try {
    const doc = await marketAPI.preview(v)
    selected.value = doc
    refs.value = []
    scripts.value = []
    checkedScripts.value = false
    name.value = Array.from(doc.name.trim()).slice(0, 48).join('')
    code.value = ('hub_' + doc.slug.toLowerCase().replace(/[^a-z0-9_-]/g, '_')).slice(0, 48)
    reviewed.value = false
    excerpt.value = long.value ? '' : doc.prompt
    await nextTick()
    panel.value?.scrollIntoView({ block: 'start' })
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
function resetChecks() {
  checkedScripts.value = false
  reviewed.value = false
}
function chooseText() {
  const el = source.value
  if (!el) return
  excerpt.value = el.value.slice(el.selectionStart, el.selectionEnd).trim()
  reviewed.value = false
}
function back() {
  selected.value = undefined
  issue.value = ''
}
async function install() {
  const v = selected.value
  if (!v || busy.value || !canInstall.value) return
  busy.value = true
  issue.value = ''
  try {
    await marketAPI.install(
      v,
      name.value,
      code.value,
      excerpt.value,
      reviewed.value,
      refs.value,
      scripts.value,
      checkedScripts.value,
    )
    success(ui('已保存停用副本，请在技能列表复核后启用。'))
    emit('saved')
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <section class="stack public-market" ref="panel" :aria-busy="busy">
    <template v-if="!selected">
      <div class="sys-box pad stack tight">
        <b class="row">
          <Globe />
          ClawHub
        </b>
        <small>{{ ui('仅将搜索词发往公共目录。请勿输入内部项目名或敏感信息。') }}</small>
        <form class="row wrap" @submit.prevent="search(query)">
          <input
            type="search"
            class="grow"
            maxlength="100"
            v-model="query"
            :aria-label="ui('搜索公共技能')"
            :placeholder="ui('输入关键词，如翻译、摘要或写作')"
          />
          <button type="submit" class="primary" :disabled="busy">
            <Search />
            {{ ui('搜索') }}
          </button>
          <button type="button" @click="search('')" :disabled="busy">{{ ui('浏览热门') }}</button>
        </form>
      </div>
      <p v-if="!rows && !busy && !issue" class="muted">
        {{ ui('先核对发布者、版本和正文。资料和脚本按需勾选，安装后默认停用。') }}
      </p>
      <small v-if="rows" role="status">
        {{ rows.length ? ui('找到 {0} 项公共技能', rows.length) : ui('暂无匹配技能，请更换搜索词。') }}
      </small>
      <div v-if="busy" role="status" class="row">
        <LoaderCircle class="spin" />
        {{ ui('正在连接 ClawHub…') }}
      </div>
      <div v-if="issue" role="alert" class="alert bad">{{ issue }}</div>
      <div class="catalog">
        <button
          type="button"
          class="listing"
          v-for="item in rows"
          :key="item.owner + '/' + item.slug"
          :disabled="busy"
          @click="preview(item)"
        >
          <span class="spread wrap">
            <b>{{ item.name }}</b>
            <span v-if="item.version" class="tag">v{{ item.version }}</span>
          </span>
          <small>@{{ item.owner }} / {{ item.slug }}</small>
          <span class="desc">{{ item.summary }}</span>
          <span class="spread wrap">
            <small>{{ ui('下载 {0} 次', item.downloads.toLocaleString()) }}</small>
            <strong>{{ ui('预览版本') }}</strong>
          </span>
        </button>
      </div>
    </template>
    <template v-else>
      <div class="spread wrap">
        <button :disabled="busy" @click="back">
          <ChevronLeft />
          {{ ui('返回搜索结果') }}
        </button>
        <a :href="sourceURL(selected)" rel="noopener noreferrer" target="_blank" class="row">
          {{ ui('查看原始页面') }}
          <ExternalLink />
        </a>
      </div>
      <div class="stack tight">
        <h3>{{ selected.name }} · v{{ selected.version }}</h3>
        <div class="row wrap">
          <b>@{{ selected.owner }} / {{ selected.slug }}</b>
          <span class="tag">{{ selected.license || ui('未标明许可') }}</span>
          <span class="tag">ClawHub · {{ selected.status }}</span>
        </div>
        <small class="hash">SHA-256 · {{ selected.digest }}</small>
        <div class="alert" v-if="selected.warnings">
          {{ ui('该版本的扫描报告含提示，请先查看原始页面并检查指令。') }}
        </div>
        <small>
          {{ ui('导入所选正文、资料和单独核对的脚本。安装时不会运行代码。请核对许可和第三方指令。') }}
        </small>
      </div>
      <details>
        <summary>{{ ui('文件清单（{0}）', selected.files.length) }}</summary>
        <div class="entry" v-for="file in selected.files" :key="file.path">
          <div class="spread wrap">
            <b>{{ file.path }}</b>
            <small>
              {{ file.size }} B ·
              {{
                file.path === 'SKILL.md'
                  ? ui('仅正文')
                  : file.script
                    ? ui('可选脚本')
                    : file.content
                      ? ui('可选参考文本')
                      : ui('跳过')
              }}
            </small>
          </div>
          <small class="hash">{{ file.sha256 }}</small>
        </div>
      </details>
      <details>
        <summary>{{ ui('查看原始文档') }}</summary>
        <pre>{{ selected.document }}</pre>
      </details>
      <label>
        {{ ui('技能指令') }}
        <textarea ref="source" readonly :value="selected.prompt" :rows="long ? 12 : 8" spellcheck="false" />
      </label>
      <template v-if="ws.can('ai:skill:create')">
        <template v-if="long">
          <div class="row wrap">
            <button @click="chooseText" :disabled="busy">{{ ui('使用选中文字') }}</button>
            <small>{{ ui('正文超过 3000 字。请在上方选中一段完整指令，再点击使用。') }}</small>
          </div>
          <pre v-if="excerpt">{{ excerpt }}</pre>
        </template>
        <small :class="{ bad: selectedSize > 3000 }">{{ ui('将导入 {0} / 3000 字', selectedSize) }}</small>
        <div class="stack tight" v-if="extras.length">
          <b>{{ ui('配套资料（选填）') }}</b>
          <div v-for="file in extras" :key="file.path">
            <label class="check">
              <input
                type="checkbox"
                v-model="refs"
                :disabled="busy"
                @change="reviewed = false"
                :value="file.path"
              />
              {{ file.path }}
            </label>
            <details>
              <summary>{{ ui('预览参考文本') }}</summary>
              <pre>{{ file.content }}</pre>
            </details>
          </div>
          <small :class="{ bad: extraSize > 4000 }">
            {{ ui('资料共 {0} / 4000 字，含文件名', extraSize) }}
          </small>
        </div>
        <div class="stack tight" v-if="executables.length">
          <b>{{ ui('技能包脚本') }}</b>
          <small>{{ ui('默认不导入。启用后，项目执行员可以单独提交脚本审批。') }}</small>
          <details v-for="file in executables" :key="file.path">
            <summary>{{ file.path }} · {{ file.size }} B</summary>
            <small class="hash">SHA-256 · {{ file.sha256 }}</small>
            <pre>{{ file.content }}</pre>
            <label class="check">
              <input
                type="checkbox"
                v-model="scripts"
                :value="file.path"
                @change="resetChecks"
                :disabled="busy"
              />
              {{ ui('保存此脚本') }} · {{ file.path }}
            </label>
          </details>
          <label class="check" v-if="scripts.length">
            <input type="checkbox" v-model="checkedScripts" :disabled="busy" />
            {{ ui('我已逐份核对所选脚本的源码及用途。') }}
          </label>
        </div>
        <div class="grid">
          <label>
            {{ ui('安装名称') }}
            <input v-model.trim="name" maxlength="48" :disabled="busy" />
          </label>
          <label>
            {{ ui('新技能编码') }}
            <input v-model.trim="code" maxlength="48" :disabled="busy" />
          </label>
        </div>
        <label class="check">
          <input type="checkbox" v-model="reviewed" :disabled="busy" />
          {{ ui('我已核对来源和指令，确认保存所选内容。') }}
        </label>
        <div class="row wrap">
          <button class="primary" :disabled="busy || !canInstall" @click="install">
            <LoaderCircle v-if="busy" class="spin" />
            <PackageCheck v-else />
            {{ busy ? ui('正在复核版本…') : ui('安装为停用副本') }}
          </button>
        </div>
      </template>
      <div v-if="issue" class="alert bad" role="alert">{{ issue }}</div>
    </template>
  </section>
</template>
<style scoped>
.public-market {
  min-width: 0;
  overflow-wrap: anywhere;
}
.public-market input.grow {
  width: auto;
  min-width: min(100%, 180px);
  flex: 1;
}
.catalog {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 285px), 1fr));
  gap: 12px;
}
.listing {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  text-align: left;
  white-space: normal;
  gap: 8px;
  min-width: 0;
  height: auto;
  padding: 16px;
  border-radius: 12px;
}
.listing b {
  font-size: 15px;
}
.listing strong {
  color: var(--brand);
  font-weight: 600;
}
.desc {
  line-height: 1.6;
  font-weight: 400;
  display: -webkit-box;
  -webkit-line-clamp: 3;
  -webkit-box-orient: vertical;
  overflow: hidden;
  margin-bottom: auto;
}
.hash,
pre,
textarea {
  font-family: ui-monospace, SFMono-Regular, Consolas, monospace;
  font-size: 12px;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}
pre {
  max-height: 300px;
  overflow: auto;
}
.entry {
  border-bottom: 1px solid var(--line);
  padding: 10px 0;
}
summary {
  cursor: pointer;
  font-size: 13px;
}
</style>
