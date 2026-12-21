<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, onMounted, onBeforeUnmount, ref, watch } from 'vue'
import {
  RefreshCw,
  Download,
  Image as Picture,
  Film,
  AudioLines,
  Box,
  WandSparkles,
  Archive,
  Music2,
  Mic,
  ShieldCheck,
} from '@lucide/vue'
import { useWorkspace } from '../../stores/workspace'
import { key, type Upload } from '../../ai'
import { dateTime } from '../../utils'
import { confirmAction, message, saveDownload, success } from '../../api'
import {
  active,
  generate,
  getAsset,
  kinds,
  labels,
  mediaList,
  removeMedia,
  uploadData,
  type Asset,
  type Provider,
  type Kind,
} from '../../media'
import MediaPreview from './MediaPreview.vue'
const props = defineProps<{ runId?: number; suggestion?: string; attach?: string[] }>()
const emit = defineEmits<{ pick: [file: File] }>()
const ws = useWorkspace()
const icons = {
  image: Picture,
  edit: WandSparkles,
  tts: AudioLines,
  stt: Mic,
  music: Music2,
  video: Film,
  model3d: Box,
}
const providers = ref<Provider[]>([]),
  items = ref<Asset[]>([]),
  before = ref(0),
  preview = ref<Asset>()
const busy = ref(false),
  error = ref(''),
  loaded = ref(false),
  provider = ref(''),
  kind = ref<Kind>(),
  prompt = ref(''),
  voice = ref(''),
  consent = ref(false),
  file = ref<Upload>(),
  filter = ref('')
const current = computed(() => providers.value.find((v) => v.alias === provider.value))
const available = computed(() => [...new Set(providers.value.map((v) => v.kind))])
const choices = computed(() => providers.value.filter((v) => v.kind === kind.value))
const source = computed(() => kind.value === 'edit' || kind.value === 'stt')
const canCreate = computed(() => ws.can('ai:media:generate') && available.value.length > 0)
const canRead = computed(() => ws.can('ai:media:export'))
const list = computed(() => items.value.filter((i) => !filter.value || filter.value === i.kind))
const pending = computed(() => items.value.filter(active).length)
let requestKey = key(),
  timer: number | undefined,
  revision = 0
function choose(k: Kind) {
  kind.value = k
  provider.value = choices.value[0]?.alias ?? ''
}
watch(provider, () => {
  consent.value = false
  file.value = undefined
  voice.value = current.value?.voices?.[0] ?? ''
})
watch([provider, prompt, voice, file], () => {
  requestKey = key()
})
async function load(more = false, quiet = false) {
  const token = ++revision
  clearTimeout(timer)
  try {
    const data = await mediaList(more ? before.value : 0, props.runId)
    if (token !== revision) return
    providers.value = data.providers
    if (!current.value && available.value[0]) choose(available.value[0])
    if (more) items.value.push(...data.items)
    else items.value = data.items
    before.value = data.before
    loaded.value = true
    if (!quiet) error.value = ''
    if (pending.value > 0) timer = window.setTimeout(() => void load(false, true), 3200)
  } catch (e) {
    if (token === revision) {
      error.value = message(e)
      items.value = []
      preview.value = undefined
    }
  }
}
onMounted(() => load())
onBeforeUnmount(() => {
  revision++
  clearTimeout(timer)
})
async function select(e: Event) {
  const input = e.target as HTMLInputElement,
    f = input.files?.[0]
  file.value = undefined
  consent.value = false
  if (!f) return
  busy.value = true
  try {
    file.value = { name: f.name, data: await uploadData(f) }
    error.value = ''
  } catch (e) {
    error.value = message(e)
    input.value = ''
  } finally {
    busy.value = false
  }
}
async function submit() {
  if (!current.value || !consent.value || busy.value) return
  busy.value = true
  try {
    const x = await generate({
      provider: provider.value,
      prompt: prompt.value.trim(),
      voice: voice.value,
      key: requestKey,
      runId: props.runId,
      file: file.value,
      consent: consent.value,
    })
    requestKey = key()
    consent.value = false
    prompt.value = ''
    file.value = undefined
    filter.value = ''
    const input = fileInput.value
    if (input) input.value = ''
    success(ui('已加入队列 · #') + x.id)
    await load()
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
const fileInput = ref<HTMLInputElement>()
async function change(i: Asset, remove: boolean) {
  if (
    busy.value ||
    !(await confirmAction(
      remove
        ? ui('删除后无法恢复，平台将清除作品与创作指令。')
        : ui('平台会停止接收结果，已提交的内网服务可能继续处理。'),
      remove ? ui('删除作品') : ui('停止接收'),
    ))
  )
    return
  busy.value = true
  try {
    await removeMedia(i, remove)
    await load()
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
function attachable(i: Asset) {
  return (
    props.attach &&
    (i.size ?? 0) <= 3 * 1024 * 1024 &&
    (i.mime === 'text/plain' || props.attach.includes(i.mime?.split('/')[0] ?? ''))
  )
}
async function download(i: Asset, send = false) {
  if (!i.filename) return
  busy.value = true
  try {
    const blob = await getAsset(i)
    if (send) emit('pick', new File([blob], i.filename, { type: blob.type }))
    else saveDownload(blob, i.filename)
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div :class="runId ? 'stack' : 'page sys-page'">
    <div class="title-row">
      <div>
        <h1 v-if="!runId">{{ ui('多媒体') }}</h1>
        <p>
          {{ ui('{0}保留 14 天。仅使用已获授权的内网服务。', runId ? ui('本条消息的作品') : ui('个人作品')) }}
        </p>
      </div>
      <button @click="load()" :disabled="busy">
        <RefreshCw />
        {{ ui('刷新') }}
      </button>
    </div>
    <div v-if="error" class="alert bad" role="alert">{{ error }}</div>
    <div v-if="!loaded && !error" role="status">{{ ui('正在加载创作服务…') }}</div>
    <div class="panel pad row wrap blank" v-else-if="loaded && !available.length">
      <span class="sys-symbol"><ShieldCheck /></span>
      <div class="stack tight">
        <b>{{ ui('暂无可用的内网创作服务') }}</b>
        <small>{{ ui('请联系管理员确认服务发布范围和多媒体权限。') }}</small>
      </div>
    </div>
    <form v-if="canCreate && current && kind" class="panel pad stack make" @submit.prevent="submit">
      <div class="row wrap tabs-media">
        <button
          v-for="k in available"
          :key="k"
          type="button"
          :aria-pressed="kind === k"
          :disabled="busy"
          @click="choose(k)"
        >
          <component :is="icons[k]" />
          {{ kinds[k] }}
        </button>
      </div>
      <div class="stack tight">
        <div class="spread wrap">
          <b>
            {{
              kind === 'tts' ? ui('朗读内容') : kind === 'stt' ? ui('专有名词提示（可选）') : ui('创作描述')
            }}
          </b>
          <button
            type="button"
            class="flat"
            v-if="suggestion && suggestion.length <= 4000"
            :disabled="busy"
            @click="prompt = suggestion"
          >
            {{ ui('填入本条回复') }}
          </button>
        </div>
        <textarea
          :disabled="busy"
          :aria-label="ui('创作指令')"
          maxlength="4000"
          rows="4"
          v-model="prompt"
          :placeholder="
            kind === 'tts'
              ? ui('输入需要合成语音的文字')
              : kind === 'stt'
                ? ui('例如产品名称、业务术语')
                : ui('描述主题、风格和希望突出展示的细节…')
          "
        />
        <small v-if="kind === 'tts'">{{ ui('输出为 AI 合成语音，对外使用时请明确标注。') }}</small>
      </div>
      <div class="row wrap config">
        <label>
          {{ ui('服务') }}
          <select :aria-label="ui('生成服务')" v-model="provider" :disabled="busy">
            <option v-for="s in choices" :value="s.alias" :key="s.alias">{{ s.name }}</option>
          </select>
        </label>
        <label v-if="kind === 'tts'">
          {{ ui('音色') }}
          <select v-model="voice" :disabled="busy">
            <option v-for="s in current.voices" :key="s">{{ s }}</option>
          </select>
        </label>
        <label v-if="source">
          {{ ui('{0} · 3 MiB 内', kind === 'edit' ? ui('参考图') : ui('录音')) }}
          <input
            :key="provider"
            ref="fileInput"
            type="file"
            :disabled="busy"
            @change="select"
            :accept="kind === 'edit' ? '.png,.jpg,.jpeg' : '.mp3,.wav'"
          />
        </label>
        <small>{{ ui('每 24 小时最多 {0} 次', current.daily) }}</small>
      </div>
      <div class="spread wrap">
        <label class="row">
          <input type="checkbox" v-model="consent" :disabled="busy" />
          {{ ui('同意将以上内容交给所选内网服务处理') }}
        </label>
        <button
          type="submit"
          class="primary"
          :disabled="busy || !consent || (kind !== 'stt' && !prompt.trim()) || (source && !file)"
        >
          <WandSparkles />
          {{ kind === 'stt' ? ui('开始转写') : ui('开始生成') }}
        </button>
      </div>
    </form>
    <section class="panel pad stack" v-if="loaded && (items.length || available.length)">
      <div class="spread wrap">
        <div class="row">
          <h2>{{ runId ? ui('关联作品') : ui('我的作品') }}</h2>
          <span class="tag" v-if="pending">{{ ui('{0} 项进行中', pending) }}</span>
        </div>
        <select v-if="items.length" v-model="filter" class="only-kind" :aria-label="ui('作品类型')">
          <option value="">{{ ui('全部类型') }}</option>
          <option v-for="k in available" :key="k" :value="k">{{ kinds[k] }}</option>
        </select>
      </div>
      <div class="row blank muted" v-if="!list.length">
        <Archive />
        {{ ui('暂无对应作品') }}
      </div>
      <article v-for="x in list" :key="x.id" class="asset">
        <span class="sys-symbol"><component :is="icons[x.kind]" /></span>
        <div class="stack tight">
          <div class="row wrap">
            <b>{{ kinds[x.kind] }} · #{{ x.id }}</b>
            <span
              :class="[
                'tag',
                x.state === 'succeeded'
                  ? 'positive'
                  : active(x)
                    ? 'warn'
                    : x.state === 'cancelled'
                      ? ''
                      : 'negative',
              ]"
            >
              {{ labels[x.state] }}
            </span>
            <small>{{ providers.find((p) => p.alias === x.provider)?.name }} {{ x.voice }}</small>
          </div>
          <p v-if="x.prompt">{{ x.prompt }}</p>
          <small :title="ui('保留至 ') + dateTime(x.expiredAt)">
            {{ dateTime(x.createdAt) }} {{ x.size ? ' · ' + Math.ceil(x.size / 1024) + ' KiB' : ''
            }}{{ x.runId ? ui(' · 来源消息 #') + x.runId : '' }}
          </small>
          <div v-if="x.detail" class="muted">{{ x.detail }}</div>
        </div>
        <div class="row wrap">
          <template v-if="x.state === 'succeeded' && canRead">
            <button v-if="attachable(x)" @click="download(x, true)" :disabled="busy">
              {{ ui('作为对话附件') }}
            </button>
            <button @click="preview = x">{{ ui('预览') }}</button>
            <button @click="download(x)" :disabled="busy">
              <Download />
              {{ ui('下载') }}
            </button>
          </template>
          <button v-if="active(x) && canCreate" :disabled="busy" @click="change(x, false)">
            {{ ui('取消生成') }}
          </button>
          <button
            v-if="!active(x) && ws.can('ai:media:remove')"
            class="flat"
            :disabled="busy"
            @click="change(x, true)"
          >
            {{ ui('删除') }}
          </button>
        </div>
      </article>
      <button v-if="before" @click="load(true)" :disabled="busy">{{ ui('查看更早作品') }}</button>
    </section>
    <MediaPreview v-if="preview" :item="preview" @close="preview = undefined" />
  </div>
</template>
<style scoped>
.make {
  gap: 20px;
}
.tabs-media button {
  border-color: transparent;
  box-shadow: none;
  color: var(--body-ink, #59657c);
}
.tabs-media button[aria-pressed='true'] {
  color: var(--brand);
  background: var(--lavender, #eff1ff);
  border-color: var(--stroke, #d8dbff);
}
.config label {
  display: flex;
  flex-direction: row;
  align-items: center;
  gap: 12px;
  max-width: 100%;
}
.config input,
.config select {
  min-width: 0;
  width: auto;
}
.config {
  gap: 18px;
}
.only-kind {
  width: auto;
}
.asset {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto;
  gap: 16px;
  align-items: center;
  border-top: 1px solid var(--stroke, #e9edf4);
  padding: 18px 0 0;
}
.asset p {
  color: var(--body-ink, #424f68);
  overflow-wrap: anywhere;
  white-space: pre-wrap;
  max-height: 9em;
  overflow: auto;
}
.blank {
  min-height: 110px;
  justify-content: center;
}
textarea {
  resize: vertical;
  line-height: 1.7;
}
@media (max-width: 800px) {
  .asset {
    grid-template-columns: auto minmax(0, 1fr);
    gap: 10px;
  }
  .asset > :last-child {
    grid-column: 1/-1;
  }
  .tabs-media {
    gap: 2px;
  }
  .config label {
    flex-wrap: wrap;
  }
  .config input {
    max-width: 100%;
  }
}
</style>
