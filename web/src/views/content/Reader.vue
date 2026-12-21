<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { computed, ref } from 'vue'
import {
  ArrowLeft,
  ArrowUpRight,
  PencilLine,
  Check,
  Download,
  RotateCcw,
  History,
  Archive,
  CalendarClock,
  X,
  Send,
} from '@lucide/vue'
import { articles, editable, events, states, type Detail, layouts } from '../../content'
import { confirmAction, message, success } from '../../api'
import { dateTime, dayISO } from '../../utils'
import { useWorkspace } from '../../stores/workspace'
import StoryPreview from './StoryPreview.vue'
import StoryCheck from './StoryCheck.vue'
import Modal from '../../components/Modal.vue'
const props = defineProps<{ detail: Detail }>()
const emit = defineEmits<{ back: []; edit: []; reload: [id: number] }>()
const ws = useWorkspace(),
  p = computed(() => props.detail.post)
const busy = ref(false),
  issue = ref(''),
  note = ref(''),
  schedule = ref(false),
  when = ref(dayISO(1) + 'T09:00')
const action = ref<'submit' | 'reject' | 'approve'>(),
  version = ref<number>(),
  prior = ref<Detail>()
const canEdit = computed(() => props.detail.own && editable(p.value) && ws.can('ai:content:edit'))
const canWithdraw = computed(
  () =>
    (props.detail.own &&
      ws.can('ai:content:submit') &&
      ['pending', 'scheduled', 'published'].includes(p.value.state)) ||
    (props.detail.review && ['scheduled', 'published'].includes(p.value.state)),
)
const canRestore = computed(
  () => props.detail.own && (editable(p.value) || p.value.state === 'archived') && ws.can('ai:content:edit'),
)
const names = uiLabels({ submit: '提交审核', reject: '退回修订', approve: '确认通过' })
function open(which: 'submit' | 'reject' | 'approve') {
  issue.value = ''
  note.value = ''
  action.value = which
  schedule.value = false
}
async function transact(op: string, body: Record<string, unknown> = {}) {
  busy.value = true
  issue.value = ''
  try {
    const saved = await articles.action(p.value, op, body)
    success(ui('稿件已更新 · ') + states[saved.state])
    action.value = undefined
    version.value = undefined
    if (props.detail.own || saved.state === 'published' || saved.state === 'scheduled')
      emit('reload', saved.id)
    else emit('back')
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
function decide() {
  if (!action.value) return
  const data: Record<string, unknown> = { note: note.value }
  if (action.value === 'submit' && schedule.value) {
    const time = new Date(when.value + ':00+08:00')
    if (!Number.isFinite(+time) || +time <= Date.now()) {
      issue.value = ui('请选择未来的北京时间')
      return
    }
    data.at = time.toISOString()
  }
  return transact(action.value, data)
}
async function change(op: 'withdraw' | 'archive' | 'restore', n?: number) {
  const title = {
    withdraw: p.value.state === 'published' ? '下架稿件' : '撤回稿件',
    archive: '归档稿件',
    restore: '恢复为草稿',
  }[op]
  const text = {
    withdraw: '稿件将停止展示与排期，已下载的副本不能撤回。',
    archive: '此稿将移到归档，可恢复为草稿。',
    restore: '将以所选版本创建新的草稿修订，需重新提交审核。',
  }[op]
  if (await confirmAction(ui(text), ui(title))) await transact(op, n ? { version: n } : {})
}
async function history(n: number) {
  busy.value = true
  issue.value = ''
  try {
    prior.value = await articles.read(p.value.id, n)
    version.value = n
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
async function download() {
  busy.value = true
  issue.value = ''
  try {
    const { exportContent } = await import('../../contentExport')
    await exportContent(await articles.export(p.value))
    success(ui('已生成发布素材'))
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="page sys-page">
    <div class="title-row">
      <div class="row">
        <button class="icon" :aria-label="ui('返回工作室')" @click="emit('back')"><ArrowLeft /></button>
        <h1>{{ ui('稿件详情') }}</h1>
        <span class="tag" :class="{ positive: p.state === 'published' }">{{ states[p.state] }}</span>
        <small>v{{ p.revision }}</small>
      </div>
      <div class="actions">
        <button v-if="canEdit" :disabled="busy" @click="change('archive')">
          <Archive />
          {{ ui('归档') }}
        </button>
        <button v-if="canEdit" :disabled="busy" @click="emit('edit')">
          <PencilLine />
          {{ ui('编辑稿件') }}
        </button>
        <button
          v-if="canRestore && p.state === 'archived'"
          :disabled="busy"
          @click="change('restore', p.revision)"
        >
          <RotateCcw />
          {{ ui('恢复为草稿') }}
        </button>
        <button v-if="canWithdraw" :disabled="busy" @click="change('withdraw')">
          <RotateCcw />
          {{ p.state === 'published' ? ui('下架稿件') : ui('撤回稿件') }}
        </button>
        <button
          v-if="p.state === 'published' && ws.can('ai:content:export')"
          class="primary"
          :disabled="busy || detail.stale"
          @click="download"
        >
          <Download />
          {{ detail.spec.layout === 'cards' ? ui('导出卡片素材') : ui('导出图文') }}
        </button>
        <button
          v-if="canEdit && ws.can('ai:content:submit')"
          class="primary"
          :disabled="busy || detail.stale || !!detail.report.blocks.length"
          @click="open('submit')"
        >
          <Send />
          {{ ui('提交审核') }}
        </button>
        <template v-if="p.state === 'pending' && detail.review">
          <button :disabled="busy" @click="open('reject')">
            <X />
            {{ ui('退回修订') }}
          </button>
          <button
            class="primary"
            :disabled="busy || detail.stale || !!detail.report.blocks.length"
            @click="open('approve')"
          >
            <Check />
            {{ p.scheduledAt ? ui('批准排期') : ui('批准发布') }}
          </button>
        </template>
      </div>
    </div>
    <div class="alert" v-if="detail.stale">
      {{ ui('来源已更新，请核对最新资料后修订。已发布或已送审的稿件需先撤回。') }}
    </div>
    <div v-if="issue && !action && !version" class="alert bad" role="alert">{{ issue }}</div>
    <div class="columns">
      <section class="panel manuscript">
        <StoryPreview :spec="detail.spec" :images="detail.images" :sources="detail.sources" />
      </section>
      <aside class="stack">
        <section class="panel pad stack">
          <h2>{{ ui('发布信息') }}</h2>
          <div class="spread">
            <small>{{ ui('发布范围') }}</small>
            <b>{{ p.audience === 'workspace' ? ui('整个工作空间') : p.department }}</b>
          </div>
          <div class="spread">
            <small>{{ ui('稿件类型') }}</small>
            <span>{{ layouts[detail.spec.layout] }}</span>
          </div>
          <div class="spread">
            <small>{{ ui('作者') }}</small>
            <span>{{ detail.own ? ui('我') : ws.person(p.ownerId) }}</span>
          </div>
          <div class="spread" v-if="p.reviewerId">
            <small>{{ ui('复核人') }}</small>
            <span>{{ ws.person(p.reviewerId) }}</span>
          </div>
          <div class="spread">
            <small>{{ ui('最后修改') }}</small>
            <span>{{ dateTime(p.updatedAt) }}</span>
          </div>
          <div class="row schedule" v-if="p.publishedAt || p.scheduledAt">
            <CalendarClock />
            {{ p.publishedAt ? ui('已发布') : ui('计划发布') }} ·
            {{ dateTime(p.publishedAt || p.scheduledAt) }}
          </div>
          <p class="remark" v-if="p.detail">{{ p.detail }}</p>
        </section>
        <section class="panel pad stack" v-if="detail.own || (detail.review && p.state !== 'published')">
          <h2>{{ ui('稿件检查') }}</h2>
          <StoryCheck :report="detail.report" />
        </section>
        <section class="panel pad stack" v-if="detail.own && detail.history.length">
          <h2 class="row">
            <History />
            {{ ui('版本记录') }}
          </h2>
          <div class="versions">
            <button
              class="history"
              v-for="v in detail.history"
              :key="v.revision"
              :disabled="busy || p.revision === v.revision"
              @click="history(v.revision)"
            >
              <span class="stack tight">
                <b>v{{ v.revision }} · {{ events[v.action] || v.action }}</b>
                <small>{{ dateTime(v.createdAt) }}</small>
                <small v-if="v.detail">{{ v.detail }}</small>
              </span>
              <ArrowUpRight v-if="p.revision !== v.revision" />
            </button>
          </div>
        </section>
      </aside>
    </div>
    <Modal v-if="action" :title="names[action]" @close="action = undefined">
      <div class="stack">
        <h3>{{ p.title }}</h3>
        <p>
          {{
            ui(
              'v{0} · {1}可见',
              p.revision,
              p.audience === 'workspace' ? ui('全空间授权成员') : ui('本部门授权成员'),
            )
          }}
        </p>
        <template v-if="action === 'submit'">
          <label class="check" v-if="ws.can('ai:content:schedule')">
            <input v-model="schedule" type="checkbox" />
            {{ ui('审核通过后定时发布') }}
          </label>
          <label v-if="schedule">
            {{ ui('发布时间（北京时间）') }}
            <input type="datetime-local" v-model="when" />
          </label>
          <small v-else>{{ ui('由另一位审核人批准后立即在内网专栏发布。送审期间不能编辑。') }}</small>
        </template>
        <p class="alert" v-if="action === 'approve'">
          {{
            ui(
              '{0}请先核实原文、图片使用权和发布范围。',
              p.scheduledAt
                ? ui('将在 ') + dateTime(p.scheduledAt) + ui(' 按北京时间发布。')
                : ui('确认后会立即发布到内网专栏。'),
            )
          }}
        </p>
        <label>
          {{ action === 'reject' ? ui('退回原因') : ui('备注（可选）') }}
          <textarea rows="3" v-model.trim="note" maxlength="240"></textarea>
        </label>
        <div role="alert" class="alert bad" v-if="issue">{{ issue }}</div>
      </div>
      <template #footer>
        <button @click="action = undefined">{{ ui('取消') }}</button>
        <button class="primary" :disabled="busy || (action === 'reject' && !note)" @click="decide">
          {{ names[action] }}
        </button>
      </template>
    </Modal>
    <Modal v-if="version && prior" :title="ui('稿件版本 v') + version" @close="version = undefined">
      <StoryPreview :spec="prior.spec" :images="prior.images" :sources="prior.sources" />
      <div v-if="issue" role="alert" class="alert bad">{{ issue }}</div>
      <template #footer>
        <button
          v-if="canRestore"
          class="primary"
          :disabled="busy || prior.stale"
          @click="change('restore', version)"
        >
          {{ ui('恢复为草稿') }}
        </button>
        <small v-if="prior.stale">{{ ui('该版本的资料发生变化，无法直接恢复。') }}</small>
      </template>
    </Modal>
  </div>
</template>
<style scoped>
.columns {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 315px;
  align-items: start;
  gap: 20px;
}
.manuscript {
  padding: clamp(22px, 3.5vw, 52px);
  min-height: 580px;
}
.versions {
  max-height: 302px;
  overflow: auto;
}
.history {
  display: flex;
  justify-content: space-between;
  border: 0;
  border-radius: 0;
  border-top: 1px solid var(--line);
  text-align: left;
  padding: 13px 3px;
  width: 100%;
  white-space: normal;
  overflow-wrap: anywhere;
}
.history:disabled {
  opacity: 0.85;
}
.history b {
  font-size: 13px;
}
.schedule {
  font-size: 13px;
  color: var(--brand);
}
.check {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-direction: row;
}
.remark {
  padding: 12px;
  background: var(--wash, #f4f6fb);
  border-radius: 9px;
  line-height: 1.6;
  overflow-wrap: anywhere;
}
.spread {
  font-size: 13px;
}
.spread b {
  overflow-wrap: anywhere;
}
@media (max-width: 1010px) {
  .columns {
    grid-template-columns: 1fr;
  }
  .manuscript {
    min-height: 300px;
  }
}
</style>
