<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, computed, onMounted } from 'vue'
import Modal from '../../components/Modal.vue'
import { useWorkspace } from '../../stores/workspace'
import { api, success, message } from '../../api'
import { scopes } from '../../utils'
import { key, ai } from '../../ai'
import { extractPages, type InputPage } from '../../libraryPages'
import type { Doc } from '../../types'
const ws = useWorkspace()
const emit = defineEmits<{ close: []; saved: [] }>()
const props = defineProps<{ departments: string[] }>()
interface Batch {
  key: string
  title: string
  pages: InputPage[]
  issue: string
  id?: number
}
interface Choice {
  agentId: number
  skillId: number
  overrideId?: number
  name: string
}
const items = ref<Batch[]>([]),
  active = ref(0),
  number = ref(0),
  busy = ref(false),
  status = ref(''),
  error = ref('')
const confirmed = ref(false),
  consent = ref(false),
  opt = ref(0),
  options = ref<Choice[]>([])
const dept = ref(ws.user!.department),
  level = ref(ws.admin ? 'admin' : ws.manager ? 'manager' : 'member')
const current = computed(() => items.value[active.value])
const page = computed(() => current.value?.pages[number.value])
const waiting = computed(() => items.value.filter((f) => !f.id))
const ready = computed(() =>
  waiting.value.some((f) => f.pages.length && f.title.trim() && f.pages.every((p) => p.body.trim())),
)
onMounted(async () => {
  if (!ws.can('ai:library:ocr')) return
  try {
    const staff = (await ai.agents()).items
    options.value = staff.flatMap((e) =>
      e.skills
        .filter((s) => s.kind === 'chat' && s.run && s.attach && !e.requiresReview)
        .flatMap((s) =>
          (s.models ?? []).flatMap((m, i) =>
            m.modalities?.includes('image')
              ? [
                  {
                    agentId: e.id,
                    skillId: s.skillId,
                    overrideId: i ? m.id : undefined,
                    name: e.name + ' / ' + m.name,
                  },
                ]
              : [],
          ),
        ),
    )
  } catch (e) {
    error.value = message(e)
  }
})
function select(i: number) {
  active.value = i
  number.value = 0
}
function drop() {
  if (!current.value) return
  items.value.splice(active.value, 1)
  select(Math.max(0, active.value - 1))
  confirmed.value = false
}
async function files(ev: Event) {
  const input = ev.target as HTMLInputElement
  const files = Array.from(input.files ?? [])
  input.value = ''
  if (!files.length) return
  if (items.value.length + files.length > 12 || files.reduce((s, f) => s + f.size, 0) > 40 << 20) {
    error.value = ui('每批最多 12 份文件，每次选择合计不超过 40 MiB。')
    return
  }
  error.value = ''
  busy.value = true
  confirmed.value = false
  try {
    for (const file of files) {
      status.value = '正在读取 ' + file.name
      const item: Batch = {
        key: key(),
        title: file.name.replace(/\.[^.]+$/, '').slice(0, 100),
        pages: [],
        issue: '',
      }
      try {
        item.pages = await extractPages(file)
        if (items.value.reduce((n, f) => n + f.pages.length, 0) + item.pages.length > 100) {
          item.pages = []
          item.issue = '当前批次超过 100 页，请分批导入。'
        }
      } catch (e) {
        item.issue = message(e)
      }
      items.value.push(item)
    }
  } finally {
    busy.value = false
    status.value = ''
  }
}
async function ocr(all: boolean) {
  const choice = options.value[opt.value]
  if (!choice || !consent.value || !page.value || busy.value) return
  const targets = all
    ? waiting.value.flatMap((f) => f.pages.filter((p) => p.image && !p.body.trim()))
    : [page.value]
  busy.value = true
  confirmed.value = false
  error.value = ''
  try {
    let i = 0
    for (const p of targets) {
      status.value = '正在转录 ' + ++i + ' / ' + targets.length
      const r = await api<{ body: string; model: string }>('/knowledge/ocr', {
        agentId: choice.agentId,
        skillId: choice.skillId,
        overrideId: choice.overrideId,
        image: p.image,
        consent: true,
      })
      p.body = p.body.trim() ? p.body.trim() + '\n' + r.body : r.body
      p.model = r.model
    }
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
    status.value = ''
  }
}
async function save() {
  if (!confirmed.value || busy.value) return
  busy.value = true
  error.value = ''
  let done = 0
  try {
    for (const f of waiting.value) {
      if (!f.pages.length) continue
      if (!f.title.trim() || !f.pages.every((p) => p.body.trim())) {
        f.issue = '请补齐标题和各页正文。'
        continue
      }
      status.value = '正在导入 ' + f.title
      try {
        const d = await api<Doc>('/knowledge/import', {
          key: f.key,
          title: f.title.trim(),
          department: dept.value,
          level: level.value,
          pages: f.pages.map((p) => ({ body: p.body, image: p.image })),
          confirm: true,
        })
        f.id = d.id
        done++
        f.issue = ''
      } catch (e) {
        f.issue = message(e)
      }
    }
    if (done) {
      success(ui('已导入 ') + done + ui(' 份资料'))
      emit('saved')
    }
    if (!waiting.value.length) emit('close')
    else {
      select(items.value.findIndex((x) => !x.id))
      error.value = ui('部分资料尚未导入，请核对后重试。')
    }
  } finally {
    busy.value = false
    status.value = ''
    confirmed.value = false
  }
}
</script>
<template>
  <Modal wide :title="ui('批量导入资料')" @close="!busy && emit('close')">
    <div class="stack">
      <p>
        {{
          ui(
            '支持 PDF、图片、Word 正文、TXT、Markdown 和 CSV。先逐页核对，空白或扫描页可手工补录。保存后，将按所选部门和密级开放正文与页图。',
          )
        }}
      </p>
      <label>
        {{ ui('选择文件（最多 12 份）') }}
        <input
          type="file"
          multiple
          accept=".pdf,.jpg,.jpeg,.png,.docx,.md,.txt,.csv"
          :disabled="busy"
          @change="files"
        />
      </label>
      <div v-if="current" class="stack">
        <div class="row wrap">
          <button
            v-for="(f, i) in items"
            :key="f.key"
            :disabled="busy"
            :class="{ primary: i === active }"
            @click="select(i)"
          >
            {{ f.title.slice(0, 21) }} ·
            {{ f.id ? ui('已入库') : f.issue ? ui('需处理') : f.pages.length + ui(' 页') }}
          </button>
        </div>
        <div class="row wrap">
          <label class="grow">
            {{ ui('资料标题') }}
            <input
              maxlength="100"
              :disabled="busy || !!current.id"
              v-model="current.title"
              @input="confirmed = false"
            />
          </label>
          <button :disabled="busy" @click="drop">{{ ui('移出列表') }}</button>
        </div>
        <p v-if="current.issue" class="alert">{{ current.issue }}</p>
        <template v-if="page">
          <div class="spread wrap">
            <label>
              {{ ui('核对页面') }}
              <select v-model.number="number" :disabled="busy">
                <option v-for="(p, i) in current.pages" :value="i" :key="i">
                  {{ ui('第 {0} 页{1}', i + 1, p.body.trim() ? '' : ui(' · 缺少正文')) }}
                </option>
              </select>
            </label>
            <span v-if="page.model" class="tag">{{ ui('识别来源 · {0}', page.model) }}</span>
          </div>
          <div :class="{ spreadPages: page.image }">
            <img
              v-if="page.image"
              :src="'data:image/jpeg;base64,' + page.image.data"
              :alt="ui('原始页图 ') + (number + 1)"
            />
            <label>
              {{ ui('本页正文') }}
              <textarea
                :disabled="busy || !!current.id"
                v-model="page.body"
                rows="10"
                maxlength="50000"
                :placeholder="ui('请核对原文、图表数值和单位')"
                @input="confirmed = false"
              ></textarea>
            </label>
          </div>
          <template v-if="page.image && !current.id">
            <div v-if="options.length" class="stack tight">
              <label>
                {{ ui('视觉模型') }}
                <select :disabled="busy" v-model.number="opt" @change="consent = false">
                  <option v-for="(o, i) in options" :key="i" :value="i">{{ o.name }}</option>
                </select>
              </label>
              <label class="row">
                <input type="checkbox" v-model="consent" :disabled="busy" />
                {{ ui('已确认可向所选内网模型发送页图') }}
              </label>
              <div class="row wrap">
                <button :disabled="busy || !consent" @click="ocr(false)">
                  {{ ui('识别并追加本页文字') }}
                </button>
                <button :disabled="busy || !consent" @click="ocr(true)">
                  {{ ui('识别所有缺少正文的页图') }}
                </button>
              </div>
            </div>
            <small v-else>{{ ui('暂无获准的内网视觉模型。可直接核对页图并录入文字。') }}</small>
          </template>
        </template>
        <div class="grid">
          <label>
            {{ ui('可见部门') }}
            <select v-model="dept" :disabled="!ws.admin || busy" @change="confirmed = false">
              <option v-if="ws.admin" value="*">{{ ui('全部部门') }}</option>
              <option v-for="d in new Set([ws.user!.department, ...props.departments])" :key="d">
                {{ d }}
              </option>
            </select>
          </label>
          <label>
            {{ ui('密级') }}
            <select v-model="level" :disabled="busy" @change="confirmed = false">
              <option v-for="(label, v) in scopes" :disabled="v === 'admin' && !ws.admin" :value="v" :key="v">
                {{ label }}
              </option>
            </select>
          </label>
        </div>
        <label class="row">
          <input type="checkbox" v-model="confirmed" :disabled="busy" />
          {{ ui('我已核对准备入库的资料正文、页图与可见范围') }}
        </label>
      </div>
      <p v-if="status" role="status">{{ status }}</p>
      <p v-if="error" role="alert" class="alert">{{ error }}</p>
    </div>
    <template #footer>
      <button :disabled="busy" @click="emit('close')">{{ ui('关闭') }}</button>
      <button class="primary" :disabled="!confirmed || busy || !ready" @click="save">
        {{ ui('导入已核对的资料') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.spreadPages {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 15px;
  align-items: start;
}
img {
  width: 100%;
  max-height: 370px;
  object-fit: contain;
  background: var(--faint);
  border: 1px solid var(--line);
}
.grow {
  flex: 1;
  min-width: 150px;
}
@media (max-width: 680px) {
  .spreadPages {
    grid-template-columns: 1fr;
  }
}
</style>
