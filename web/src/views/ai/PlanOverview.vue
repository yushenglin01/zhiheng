<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, onMounted, onBeforeUnmount, ref } from 'vue'
import { activities, boardLink, finished, type Activity } from '../../cooperation'
import { api, message } from '../../api'
import { labels, tone } from '../../boards'
import { dateTime } from '../../utils'
const columns = ['执行中', '需要处理', '已结束']
const rows = ref<Activity[]>([]),
  issue = ref(''),
  next = ref(0),
  busy = ref(false)
const lists = computed(() =>
  columns.map((label, i) => ({
    label,
    items: rows.value.filter(
      (x) =>
        (finished(x.state)
          ? 2
          : x.state === 'working' &&
              !x.pending.some((s) => ['pending', 'blocked', 'inspect'].includes(s.state))
            ? 0
            : 1) === i,
    ),
  })),
)
let timer = 0,
  open = true
async function load(more = false) {
  if (busy.value) return
  window.clearTimeout(timer)
  busy.value = true
  try {
    const v = await api<{ items: Activity[]; next: number }>(
      '/ai/plans/overview' + (more ? '?before=' + next.value : ''),
    )
    rows.value = more ? [...rows.value, ...v.items] : v.items
    next.value = v.next
    issue.value = ''
    if (open && !more) timer = window.setTimeout(load, 20000)
  } catch (e) {
    issue.value = message(e)
    rows.value = []
    next.value = 0
  } finally {
    busy.value = false
  }
}
onMounted(() => load())
onBeforeUnmount(() => {
  open = false
  window.clearTimeout(timer)
})
</script>
<template>
  <div class="stack">
    <div class="spread wrap">
      <small>{{ ui('当前空间内授权员工的协作进度，隐藏他人的任务说明与产物') }}</small>
      <button :disabled="busy" @click="load()">{{ ui('刷新进度') }}</button>
    </div>
    <p v-if="issue" class="alert bad">{{ issue }}</p>
    <div class="lanes">
      <section v-for="col in lists" :key="col.label">
        <h3>{{ col.label }} · {{ col.items.length }}</h3>
        <article v-for="x in col.items" :key="x.id" class="panel pad stack tight">
          <div class="spread">
            <b>{{ activities[x.kind] }} #{{ x.id }}</b>
            <span class="tag" :class="tone(x.state)">{{ labels[x.state] }}</span>
          </div>
          <progress :value="x.done" :max="x.total || 1" />
          <small>{{ ui('完成 {0} / {1} · {2}', x.done, x.total, dateTime(x.updatedAt)) }}</small>
          <div v-for="p in x.pending" :key="p.step" class="spread">
            <span>{{ ui('第 {0} 步 · {1}', p.step, p.agent) }}</span>
            <small>{{ labels[p.state] }}</small>
          </div>
          <RouterLink v-if="x.mine" :to="boardLink(x)">{{ ui('查看我的任务') }}</RouterLink>
        </article>
        <small v-if="!col.items.length">{{ ui('暂无任务') }}</small>
      </section>
    </div>
    <button v-if="next" :disabled="busy" @click="load(true)">{{ ui('查看更多历史进度') }}</button>
  </div>
</template>
<style scoped>
.lanes {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(260px, 100%), 1fr));
  gap: 16px;
}
.lanes section {
  min-width: 0;
  max-height: 70vh;
  overflow: auto;
}
.lanes article,
.lanes h3 {
  margin: 0 0 12px;
}
progress {
  width: 100%;
  height: 6px;
  accent-color: var(--brand);
}
.lanes a {
  font-size: 13px;
  color: var(--brand);
}
</style>
