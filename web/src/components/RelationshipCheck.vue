<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { bi, type KeyCheck } from '../bi'
import { checkedLinks, relationshipPairs } from '../dashboards'
import { message } from '../api'
import type { Detail } from '../types'
import { ui } from '../i18n'
import { useWorkspace } from '../stores/workspace'
import Modal from './Modal.vue'
const p = defineProps<{ left: Detail }>()
const emit = defineEmits<{ close: [] }>()
const ws = useWorkspace()
const sources = computed(() =>
  ws.sources.filter(
    (s) =>
      s.id !== p.left.source.id &&
      ['data:metric:view', 'data:source:preview', 'data:metric:security'].every(
        (code) => s.permissions?.includes(code) ?? ws.can(code),
      ),
  ),
)
const id = ref(0),
  right = ref<Detail>()
const pairs = ref<[string, string][]>([])
const published = computed(() =>
  [p.left.source, right.value?.source].flatMap((s) =>
    ws.live.filter((v) => v.id === s?.id && v.currentId === s.currentId),
  ),
)
const keys = computed(() =>
  checkedLinks(published.value, pairs.value.map((v) => v.join('-')).join(','))
    .map((l) => l.fields.join('-'))
    .join(','),
)
const result = ref<KeyCheck>(),
  busy = ref(false),
  error = ref('')
watch(
  pairs,
  () => {
    result.value = undefined
    error.value = ''
  },
  { deep: true },
)
async function load() {
  right.value = undefined
  result.value = undefined
  busy.value = true
  error.value = ''
  try {
    const next = await bi.detail(id.value)
    right.value = next
    pairs.value = relationshipPairs(p.left, next, ws.live)
    if (!pairs.value.length) pairs.value.push(['', ''])
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
async function run() {
  if (!right.value || busy.value) return
  busy.value = true
  error.value = ''
  result.value = undefined
  try {
    result.value = await bi.relationship(p.left.source, right.value.source, pairs.value)
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal :title="ui('检查表关联')" wide @close="emit('close')">
    <form class="stack" id="association" @submit.prevent="run">
      <div class="grid">
        <label>
          {{ ui('当前快照') }}
          <input readonly :value="left.source.name" />
        </label>
        <label>
          {{ ui('另一份快照') }}
          <select v-model="id" required :disabled="busy || !sources.length" @change="load">
            <option :value="0" disabled>{{ ui('请选择数据源') }}</option>
            <option v-for="s in sources" :key="s.id" :value="s.id">{{ s.name }}</option>
          </select>
        </label>
      </div>
      <small v-if="!sources.length">{{ ui('暂无可同时预览和管理的其他数据源。') }}</small>
      <template v-if="right">
        <small>
          {{
            ui(
              '已发布来源优先按业务日期、部门和维度别名推荐，其他来源按同名字段推荐。请核对粒度，仅检查快照，不合并明细。',
            )
          }}
        </small>
        <div v-for="(pair, i) in pairs" :key="i" class="pair">
          <select v-model="pair[0]" required :aria-label="ui('左表字段 {0}', i + 1)" :disabled="busy">
            <option disabled value="">{{ ui('选择字段') }}</option>
            <option v-for="c in left.columns" :key="c.key" :value="c.key">{{ c.name }} · {{ c.type }}</option>
          </select>
          <span>=</span>
          <select v-model="pair[1]" required :aria-label="ui('右表字段 {0}', i + 1)" :disabled="busy">
            <option disabled value="">{{ ui('选择字段') }}</option>
            <option v-for="c in right.columns" :key="c.key" :value="c.key">
              {{ c.name }} · {{ c.type }}
            </option>
          </select>
          <button type="button" :disabled="busy" class="link" @click="pairs.splice(i, 1)">
            {{ ui('移除') }}
          </button>
        </div>
        <div class="row">
          <button
            type="button"
            class="btn-sm"
            :disabled="pairs.length >= 12 || busy"
            @click="pairs.push(['', ''])"
          >
            {{ ui('添加关联列') }}
          </button>
        </div>
      </template>
      <section v-if="result" class="stack tight" aria-live="polite">
        <div class="alert" :class="{ bad: result.multiplying }">
          <b>
            {{
              ui(
                '预计内连接产生 {0} 行，{1} 组键存在多对多关系。',
                result.joined.toLocaleString(),
                result.multiplying.toLocaleString(),
              )
            }}
          </b>
          <div v-if="result.leftRepeats || result.rightRepeats">
            {{ ui('存在重复键，直接拼接可能重复计数。请先分别按相同粒度汇总，再使用审核过的视图。') }}
          </div>
        </div>
        <div class="scroll">
          <table>
            <thead>
              <tr>
                <th>{{ ui('数据源') }}</th>
                <th>{{ ui('不同键') }}</th>
                <th>{{ ui('重复键') }}</th>
                <th>{{ ui('未匹配键') }}</th>
                <th>{{ ui('缺键行') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>{{ left.source.name }}</td>
                <td>{{ result.leftKeys }}</td>
                <td>{{ result.leftRepeats }}</td>
                <td>{{ result.leftOnly }}</td>
                <td>{{ result.missingLeft }}</td>
              </tr>
              <tr>
                <td>{{ right?.source.name }}</td>
                <td>{{ result.rightKeys }}</td>
                <td>{{ result.rightRepeats }}</td>
                <td>{{ result.rightOnly }}</td>
                <td>{{ result.missingRight }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </form>
    <template #footer>
      <div v-if="error" class="alert bad" role="alert">
        {{ error }}
        <button type="button" v-if="!right" @click="load">{{ ui('重试') }}</button>
      </div>
      <button @click="emit('close')">{{ ui('关闭') }}</button>
      <button
        v-if="
          result &&
          right &&
          published.length === 2 &&
          ['bi:card:view', 'bi:card:create', 'bi:pivot:execute'].every((c) => ws.can(c))
        "
        @click="
          $router.push({
            path: '/cards',
            query: {
              tab: 'smart',
              sources: [left.source.id, right.source.id].join(','),
              ...(keys ? { keys, versions: published.map((s) => s.currentId).join(',') } : {}),
            },
          })
        "
      >
        {{ ui('用这两张表建看板') }}
      </button>
      <button class="primary" form="association" :disabled="busy || !right || !pairs.length">
        {{ busy ? ui('读取中…') : ui('检查关联风险') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.pair {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr) auto;
  align-items: center;
  gap: 10px;
}
</style>
