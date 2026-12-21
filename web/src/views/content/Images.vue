<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { ref, onMounted, onBeforeUnmount, watch, computed } from 'vue'
import { ImagePlus, Upload, Sparkles, RefreshCw } from '@lucide/vue'
import { message } from '../../api'
import { articles, lines, type Story, type Graphic, type Illustration } from '../../content'
import { key } from '../../ai'
import Modal from '../../components/Modal.vue'
import { useWorkspace } from '../../stores/workspace'
import { generate, mediaList, uploadData, active, type Asset, type Provider } from '../../media'
const props = defineProps<{ spec: Story }>()
const emit = defineEmits<{ close: []; pick: [image: Graphic, ref: Illustration] }>()
const ws = useWorkspace()
const modes = uiLabels({ upload: '上传图片', media: '我的作品', generate: '内网生成' })
const choices = ref<Asset[]>([]),
  providers = ref<Provider[]>([]),
  selected = ref<number>(),
  service = ref(''),
  mode = ref<keyof typeof modes>('upload')
const issue = ref(''),
  busy = ref(false),
  alt = ref(''),
  file = ref<File>(),
  consent = ref(false),
  phase = ref(''),
  prompt = ref(props.spec.title)
const positions = computed(() =>
  [0, ...lines(props.spec.body).map((_, i) => i + 1)].filter(
    (i) => !props.spec.images.some((v) => v.after === i),
  ),
)
const after = ref(positions.value[0]),
  available = computed(() => props.spec.images.length < 4 && after.value !== undefined)
let timer = 0,
  closed = false,
  nonce = key()
const canExport = ws.can('ai:media:export')
async function load() {
  if (!canExport) return
  try {
    const v = await mediaList()
    providers.value = v.providers.filter((x) => x.kind === 'image')
    if (!service.value) service.value = providers.value[0]?.alias || ''
    choices.value = v.items.filter((x) => x.state === 'succeeded' && ['image', 'edit'].includes(x.kind))
  } catch (e) {
    issue.value = message(e)
  }
}
onMounted(load)
onBeforeUnmount(() => {
  closed = true
  window.clearTimeout(timer)
})
watch([mode, prompt, service], () => {
  issue.value = ''
  consent.value = false
  nonce = key()
})
async function generated(id: number) {
  if (closed) return
  try {
    const v = (await mediaList()).items.find((m) => m.id === id)
    if (!v) throw new Error(ui('未找到生成任务，请在多媒体页面检查。'))
    if (active(v)) {
      phase.value = '任务 #' + id + ' 正在生成，请稍候…'
      timer = window.setTimeout(() => generated(id), 2400)
      return
    }
    if (v.state !== 'succeeded') throw new Error(ui('内网生成未完成，请在多媒体查看详细状态。'))
    await load()
    mode.value = 'media'
    selected.value = id
    busy.value = false
    phase.value = ''
  } catch (e) {
    issue.value = message(e)
    busy.value = false
    phase.value = ''
  }
}
async function make() {
  try {
    busy.value = true
    const out = await generate({
      key: nonce,
      prompt: prompt.value,
      provider: service.value,
      consent: consent.value,
    })
    await generated(out.id)
  } catch (e) {
    issue.value = message(e)
    busy.value = false
  }
}
function choose(ev: Event) {
  file.value = (ev.target as HTMLInputElement).files?.[0]
  consent.value = false
}
async function add() {
  if (!available.value || !consent.value || !alt.value) return
  busy.value = true
  try {
    const img = await articles.image(
      mode.value === 'media' ? selected.value || 0 : 0,
      file.value && mode.value === 'upload' ? await uploadData(file.value) : '',
    )
    if (props.spec.images.some((x) => x.id === img.id)) throw new Error(ui('该图片已加入稿件'))
    emit('pick', img, { id: img.id, alt: alt.value, after: after.value })
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal :title="ui('添加配图')" @close="emit('close')">
    <div class="stack">
      <div v-if="canExport" class="sys-tabs">
        <template v-for="(name, k) in modes" :key="k">
          <button
            v-if="k !== 'generate' || (providers.length && ws.can('ai:media:generate'))"
            :disabled="busy"
            :aria-pressed="mode === k"
            @click="mode = k"
          >
            {{ name }}
          </button>
        </template>
      </div>
      <template v-if="mode === 'generate'">
        <label>
          {{ ui('图像服务') }}
          <select v-model="service" :disabled="busy">
            <option v-for="v in providers" :key="v.alias" :value="v.alias">{{ v.name }}</option>
          </select>
        </label>
        <label>
          {{ ui('画面描述') }}
          <textarea v-model.trim="prompt" rows="4" :disabled="busy" maxlength="800" />
        </label>
        <label class="row">
          <input type="checkbox" v-model="consent" />
          {{ ui('将画面描述提交给所选内网服务，使用本人的生成额度') }}
        </label>
      </template>
      <template v-else>
        <label v-if="mode === 'upload'">
          {{ ui('选择图片') }}
          <input type="file" accept="image/jpeg,image/png" @change="choose" />
          <small>{{ ui('PNG 或 JPEG，最多 3 MiB，600 万像素以内。') }}</small>
        </label>
        <template v-else>
          <label>
            {{ ui('图片作品') }}
            <select v-model="selected">
              <option v-for="i in choices" :key="i.id" :value="i.id">
                #{{ i.id }} · {{ i.prompt.slice(0, 50) }}
              </option>
            </select>
          </label>
          <div class="spread">
            <small>{{ choices.length ? ui('最近任务中已生成的图片') : ui('还没有可用图片') }}</small>
            <button @click="load">
              <RefreshCw />
              {{ ui('刷新') }}
            </button>
          </div>
        </template>
        <div class="alert" v-if="!available">
          {{ ui('没有可用位置。每稿最多四张配图，可先添加正文或移除已用图片。') }}
        </div>
        <label>
          {{ ui('插入位置') }}
          <select v-model="after">
            <option v-for="n in positions" :key="n" :value="n">
              {{ n ? ui('第 ') + n + ui(' 段之后') : ui('封面') }}
            </option>
          </select>
        </label>
        <label>
          {{ ui('配图说明') }}
          <input v-model.trim="alt" maxlength="100" :placeholder="ui('简短描述图片内容')" />
        </label>
        <label class="row">
          <input v-model="consent" type="checkbox" />
          {{ ui('确认有权使用此图，并同意将副本保留在稿件版本中') }}
        </label>
      </template>
      <small role="status" v-if="phase">{{ phase }}</small>
      <div v-if="issue" class="alert bad" role="alert">{{ issue }}</div>
    </div>
    <template #footer>
      <button @click="emit('close')">{{ ui('取消') }}</button>
      <button
        v-if="mode === 'generate'"
        class="primary"
        :disabled="busy || !consent || !service || !prompt"
        @click="make"
      >
        <Sparkles />
        {{ ui('生成图片') }}
      </button>
      <button
        v-else
        class="primary"
        :disabled="busy || !available || !consent || !alt || (mode === 'upload' ? !file : !selected)"
        @click="add"
      >
        <Upload v-if="mode === 'upload'" />
        <ImagePlus v-else />
        {{ ui('加入稿件') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.row {
  display: flex;
  flex-direction: row;
  align-items: center;
  gap: 9px;
  line-height: 1.6;
}
.row input {
  flex: none;
}
</style>
