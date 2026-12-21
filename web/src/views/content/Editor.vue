<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref, onMounted, onBeforeUnmount, watch } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import {
  ArrowLeft,
  Save,
  BookOpen,
  ImagePlus,
  Sparkles,
  ShieldCheck,
  X,
  Search,
  Check,
  Undo2,
} from '@lucide/vue'
import { message, success, confirmAction } from '../../api'
import {
  articles,
  blank,
  lines,
  words,
  layouts,
  themes,
  imageURL,
  type Detail,
  type Story,
  type Graphic,
  type Illustration,
  type Report,
  type Material,
  type Idea,
} from '../../content'
import { useWorkspace } from '../../stores/workspace'
import Modal from '../../components/Modal.vue'
import Images from './Images.vue'
import Assist from './Assist.vue'
import Designs from './Designs.vue'
import StoryPreview from './StoryPreview.vue'
import StoryCheck from './StoryCheck.vue'
const props = defineProps<{ detail?: Detail; idea?: Idea }>()
const emit = defineEmits<{ back: []; saved: [id: number] }>()
const ws = useWorkspace()
const story = ref<Story>(props.detail ? JSON.parse(JSON.stringify(props.detail.spec)) : blank(props.idea))
const sources = ref<Material[]>([...(props.detail?.sources || [])]),
  images = ref<Graphic[]>([...(props.detail?.images || [])])
const tags = ref(story.value.tags.join('、')),
  issue = ref(''),
  busy = ref(false),
  report = ref<Report>(),
  search = ref(''),
  results = ref<Material[]>([]),
  failure = ref(''),
  previous = ref<Pick<Story, 'body' | 'layout' | 'theme' | 'images'>>(),
  loading = ref(false)
const modal = ref<'sources' | 'assist' | 'images' | 'designs'>()
const srcStale = computed(() =>
  story.value.sources.some((x) => sources.value.find((m) => m.id === x.id)?.revision !== x.revision),
)
const valid = computed(() => !!story.value.title.trim() && !srcStale.value && !busy.value)
const baseline = ref(JSON.stringify(story.value))
const dirty = computed(() => JSON.stringify(story.value) !== baseline.value)
watch(tags, (t) => (story.value.tags = words(t)))
watch(
  story,
  () => {
    report.value = undefined
  },
  { deep: true },
)
function attach(m: Material) {
  if (sources.value.some((x) => x.id === m.id)) return
  sources.value.push(m)
  story.value.sources.push({ id: m.id, revision: m.revision })
}
function remove(m: Material) {
  story.value.sources = story.value.sources.filter((x) => x.id !== m.id)
  sources.value = sources.value.filter((x) => x.id !== m.id)
}
function renew() {
  story.value.sources = sources.value.map((m) => ({ id: m.id, revision: m.revision }))
}
async function materials() {
  loading.value = true
  failure.value = ''
  try {
    results.value = await articles.materials(search.value)
  } catch (e) {
    failure.value = message(e)
  } finally {
    loading.value = false
  }
}
function chooseMaterials() {
  modal.value = 'sources'
  materials()
}
function addImage(g: Graphic, ref: Illustration) {
  images.value = images.value.filter((x) => x.id !== g.id)
  images.value.push(g)
  story.value.images.push(ref)
  modal.value = undefined
}
function previewImage(id: number) {
  const graphic = images.value.find((g) => g.id === id)
  return graphic ? imageURL(graphic) : undefined
}
function chooseWords(body: string) {
  acceptDesign({ ...story.value, body })
}
function acceptDesign(next: Story) {
  const { body, layout, theme, images } = story.value
  previous.value = { body, layout, theme, images: images.map((x) => ({ ...x })) }
  story.value = {
    ...story.value,
    body: next.body,
    layout: next.layout,
    theme: next.theme,
    images: next.images,
  }
  modal.value = undefined
}
function undo() {
  if (previous.value === undefined) return
  Object.assign(story.value, previous.value)
  previous.value = undefined
}
async function persist(check = false) {
  if (!valid.value) return
  busy.value = true
  issue.value = ''
  try {
    if (check) report.value = await articles.check(story.value, props.detail?.post.id)
    else {
      const p = await articles.save(story.value, props.detail?.post)
      baseline.value = JSON.stringify(story.value)
      success(ui('已保存草稿 v') + p.revision)
      emit('saved', p.id)
    }
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
async function leave() {
  return (
    !busy.value && (!dirty.value || (await confirmAction(ui('未保存的稿件修改会丢失。'), ui('放弃修改'))))
  )
}
async function back() {
  if (await leave()) emit('back')
}
function beforeUnload(e: BeforeUnloadEvent) {
  if (dirty.value) {
    e.preventDefault()
    e.returnValue = true
  }
}
onBeforeRouteLeave(leave)
onMounted(async () => {
  window.addEventListener('beforeunload', beforeUnload)
  if (props.idea?.id) {
    busy.value = true
    try {
      const v = (await articles.materials('')).find((x) => x.id === props.idea?.id)
      if (v && v.revision === props.idea?.revision) {
        attach(v)
        baseline.value = JSON.stringify(story.value)
      } else issue.value = ui('选题资料发生变化，请重新选择参考资料。')
    } catch (e) {
      issue.value = message(e)
    } finally {
      busy.value = false
    }
  }
})
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))
</script>
<template>
  <div class="page sys-page">
    <div class="title-row">
      <div class="row">
        <button class="icon" @click="back" :aria-label="ui('返回工作室')"><ArrowLeft /></button>
        <h1>{{ detail ? ui('修订稿件') : ui('新建稿件') }}</h1>
        <small v-if="dirty">{{ ui('有未保存修改') }}</small>
      </div>
      <div class="actions">
        <button :disabled="!valid" @click="persist(true)">
          <ShieldCheck />
          {{ ui('检查稿件') }}
        </button>
        <button class="primary" :disabled="!valid" @click="persist()">
          <Save />
          {{ ui('保存草稿') }}
        </button>
      </div>
    </div>
    <p v-if="issue" class="alert bad" role="alert">{{ issue }}</p>
    <div class="alert spread wrap" v-if="srcStale">
      <span>{{ ui('引用资料已有新版本。核实变化后更新引用并修订正文。') }}</span>
      <button @click="renew">{{ ui('更新引用版本') }}</button>
    </div>
    <StoryCheck class="panel pad" v-if="report" :report="report" />
    <div class="desk" :inert="busy">
      <section class="panel pad stack">
        <label>
          {{ ui('稿件标题') }}
          <input
            class="headline"
            v-model="story.title"
            maxlength="80"
            :placeholder="ui('输入一个清晰的标题')"
          />
        </label>
        <div class="grid">
          <label>
            {{ ui('选题方向') }}
            <input v-model="story.topic" maxlength="100" :placeholder="ui('例如渠道复盘')" />
          </label>
          <label>
            {{ ui('发布范围') }}
            <select v-model="story.audience">
              <option value="department">{{ ui('本部门') }}</option>
              <option value="workspace" v-if="ws.can('ai:content:workspace')">
                {{ ui('整个工作空间') }}
              </option>
            </select>
          </label>
        </div>
        <label>
          {{ ui('摘要') }}
          <textarea
            rows="2"
            v-model="story.summary"
            maxlength="240"
            :placeholder="ui('读者首先需要知道什么？')"
          />
        </label>
        <div class="actions">
          <button :disabled="!valid" @click="modal = 'assist'">
            <Sparkles />
            {{ ui('写作助手') }}
          </button>
          <button :disabled="busy" @click="modal = 'designs'">{{ ui('排版模板') }}</button>
          <button v-if="ws.can('knowledge:document:view')" @click="chooseMaterials">
            <BookOpen />
            {{ ui('参考资料') }}
          </button>
          <button :disabled="story.images.length >= 4" @click="modal = 'images'">
            <ImagePlus />
            {{ ui('添加配图') }}
          </button>
          <button v-if="previous !== undefined" @click="undo">
            <Undo2 />
            {{ ui('撤销采纳') }}
          </button>
        </div>
        <label>
          {{ ui('正文') }}
          <textarea
            class="manuscript-text"
            v-model="story.body"
            :readonly="busy"
            rows="12"
            maxlength="12000"
            :placeholder="ui('每段单独一行。输入 ## 和空格可创建小标题。')"
          />
        </label>
        <div class="spread wrap">
          <small>
            {{
              story.layout === 'cards'
                ? ui('每段生成一张卡片，正文需 2–8 段，每段最多 120 字。')
                : ui('小标题用 ## 开头，图片按非空段落编号定位。')
            }}
          </small>
          <small>{{ ui('{0} 字 · {1} 段', Array.from(story.body).length, lines(story.body).length) }}</small>
        </div>
        <div class="row wrap" v-if="sources.length">
          <button
            v-for="m in sources"
            :key="m.id"
            class="source"
            @click="remove(m)"
            :aria-label="ui('移除资料 ') + m.title"
          >
            {{ m.title }} · v{{ m.revision }}
            <X />
          </button>
        </div>
        <div class="row" v-for="im in story.images" :key="im.id">
          <img width="54" height="46" class="thumb" :src="previewImage(im.id)" :alt="im.alt" />
          <label class="grow">
            {{ im.after ? ui('第 ') + im.after + ui(' 段后') : ui('封面') }}
            <input maxlength="100" v-model.trim="im.alt" />
          </label>
          <button
            class="icon"
            :aria-label="ui('移除配图')"
            @click="story.images = story.images.filter((i) => i.id !== im.id)"
          >
            <X />
          </button>
        </div>
        <label>
          {{ ui('标签') }}
          <input v-model="tags" :placeholder="ui('用顿号分隔，最多 8 个')" />
        </label>
      </section>
      <section class="panel stack proof">
        <div class="format">
          <div class="row wrap">
            <h2>{{ ui('排版预览') }}</h2>
            <select :aria-label="ui('排版样式')" v-model="story.layout">
              <option v-for="(label, k) in layouts" :key="k" :value="k">{{ label }}</option>
            </select>
          </div>
          <div class="row tight">
            <button
              class="colour"
              v-for="(c, k) in themes"
              :key="k"
              :aria-label="c.name"
              :aria-pressed="story.theme === k"
              @click="story.theme = k"
              :style="{ background: c.ink }"
            >
              <Check v-if="story.theme === k" />
            </button>
          </div>
        </div>
        <div class="paper"><StoryPreview :spec="story" :images="images" :sources="sources" /></div>
      </section>
    </div>
    <Modal :title="ui('添加参考资料')" v-if="modal === 'sources'" @close="modal = undefined">
      <div class="stack">
        <form class="row" @submit.prevent="materials">
          <input
            v-model.trim="search"
            maxlength="80"
            :aria-label="ui('搜索资料')"
            :placeholder="ui('检索有权查看的内部文档')"
          />
          <button :disabled="loading">
            <Search />
            {{ ui('搜索') }}
          </button>
        </form>
        <div v-if="failure" class="alert bad" role="alert">{{ failure }}</div>
        <div v-if="!loading && !results.length" class="empty">{{ ui('没有匹配的资料') }}</div>
        <div class="row material" v-for="v in results" :key="v.id">
          <div class="grow">
            <h3>{{ v.title }}</h3>
            <small>{{ v.excerpt }}</small>
          </div>
          <button :disabled="sources.length >= 8 || sources.some((x) => x.id === v.id)" @click="attach(v)">
            {{ sources.some((x) => x.id === v.id) ? ui('已添加') : ui('添加') }}
          </button>
        </div>
      </div>
      <template #footer>
        <button class="primary" @click="modal = undefined">{{ ui('完成选择') }}</button>
      </template>
    </Modal>
    <Designs
      v-if="modal === 'designs'"
      :spec="story"
      :images="images"
      :sources="sources"
      @pick="acceptDesign"
      @close="modal = undefined"
    />
    <Assist v-if="modal === 'assist'" :spec="story" @pick="chooseWords" @close="modal = undefined" />
    <Images v-if="modal === 'images'" :spec="story" @pick="addImage" @close="modal = undefined" />
  </div>
</template>
<style scoped>
.desk {
  display: grid;
  grid-template-columns: minmax(0, 1.17fr) minmax(370px, 1fr);
  gap: 20px;
  align-items: start;
}
.headline {
  font-size: 18px;
  font-weight: 600;
}
.manuscript-text {
  line-height: 1.9;
  font-size: 15px;
  resize: vertical;
}
.source {
  font-size: 12px;
  white-space: normal;
  overflow-wrap: anywhere;
  text-align: left;
}
.thumb {
  border-radius: 6px;
  object-fit: cover;
}
.proof {
  position: sticky;
  top: 78px;
  overflow: hidden;
  gap: 0;
}
.format {
  display: flex;
  gap: 12px;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  padding: 16px 20px;
  border-bottom: 1px solid var(--line);
}
.format select {
  width: auto;
  min-height: 32px;
  font-size: 13px;
}
.colour {
  display: grid;
  place-items: center;
  border: 0;
  border-radius: 50%;
  padding: 0;
  min-height: 24px;
  width: 24px;
  height: 24px;
  color: white;
}
.colour svg {
  width: 14px;
}
.paper {
  padding: 24px 28px;
  max-height: calc(100dvh - 180px);
  min-height: 470px;
  overflow: auto;
}
.material {
  border-top: 1px solid var(--line);
  padding-top: 12px;
  overflow-wrap: anywhere;
}
.material h3 {
  margin-bottom: 6px;
}
@media (max-width: 1140px) {
  .desk {
    grid-template-columns: minmax(0, 1fr);
  }
  .proof {
    position: static;
  }
  .paper {
    min-height: 240px;
    max-height: none;
    padding: 20px;
  }
}
</style>
