<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import type { Entry } from '../dashboards'
import {
  amount,
  deltaUnit,
  insights,
  reviewable,
  type Analysis,
  type Breakdown,
  type GroupResult,
} from '../insights'
import { message } from '../api'
import { ui } from '../i18n'
import Modal from './Modal.vue'

const props = defineProps<{ entry: Entry; report: Analysis; by: Breakdown; index: number }>()
const emit = defineEmits<{ close: [] }>()
const selected = ref(props.index)
const result = ref<GroupResult>()
const dimension = ref('')
const error = ref('')
const options = computed(() =>
  props.by.rows.map((row, index) => ({ row, index })).filter((o) => reviewable(props.by, o.index)),
)
const b = computed(
  () => result.value?.drivers.find((d) => d.key === dimension.value) || result.value?.drivers[0],
)
const period = computed(() => props.report.insight)
async function load() {
  error.value = ''
  result.value = undefined
  try {
    result.value = await insights.group(props.entry, props.report, props.by.key, selected.value)
  } catch (e) {
    error.value = message(e)
  }
}
onMounted(load)
</script>
<template>
  <Modal :title="ui('核对分组') + ' · ' + by.name" wide @close="emit('close')">
    <div class="stack group-view" data-testid="group-check">
      <div class="spread wrap">
        <select
          :aria-label="ui('选择待核对的分组')"
          v-model="selected"
          :disabled="!result && !error"
          @change="load"
        >
          <option v-for="o in options" :key="o.index" :value="o.index">{{ o.row.label }}</option>
        </select>
        <small>
          {{ ui('前期') }} {{ period.priorFrom }} — {{ period.priorTo }} · {{ ui('本期') }}
          {{ period.from }} — {{ period.to }}
        </small>
      </div>
      <div v-if="error" class="alert bad" role="alert">
        {{ error }}
        <button @click="load">{{ ui('重试') }}</button>
      </div>
      <p v-else-if="!result" role="status">{{ ui('正在核对该组与原看板的两期合计…') }}</p>
      <template v-else>
        <div class="stack tight totals">
          <small class="break">{{ result.scope }} · {{ result.label }} · {{ result.main.name }}</small>
          <div class="row wrap num">
            <strong>
              {{ amount(result.main.previous, result.main.unit) }} →
              {{ amount(result.main.current, result.main.unit) }}
            </strong>
            <b>{{ amount(result.main.delta, deltaUnit(result.main), true) }}</b>
          </div>
          <small>{{ ui('两期合计与原分组一致。本次复算不会调整巡检规则或派发任务。') }}</small>
        </div>
        <template v-if="b">
          <div class="pillset wrap">
            <button
              v-for="v in result.drivers"
              :key="v.key"
              :class="{ selected: b.key === v.key }"
              :aria-pressed="b.key === v.key"
              @click="dimension = v.key"
            >
              {{ v.name }}
            </button>
          </div>
          <p v-if="b.fixed != null && b.count > 1" class="break">
            {{ ui('保持前期的{0}占比，用本期各组表现重算，{1}为', b.weightName, result.main.name) }}
            <b>{{ amount(b.fixed, result.main.unit) }}</b>
            {{ ui('，本期实际为') }}
            <b>{{ amount(result.main.current, result.main.unit) }}</b>
          </p>
          <p v-if="b.reason" class="alert">{{ ui(b.reason) }}</p>
          <div class="scroll">
            <table class="insight-groups">
              <thead>
                <tr>
                  <th>{{ b.name }}</th>
                  <template v-if="b.mode === 'rate'">
                    <th class="right">{{ b.weightName }}</th>
                    <th class="right">{{ ui('占比变化') }}</th>
                  </template>
                  <th class="right">{{ result.main.name }}</th>
                  <th class="right">{{ b.mode === 'compare' ? ui('组内差额') : ui('对整体变化的贡献') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="(r, j) in b.rows" :key="j">
                  <td class="break">
                    {{ r.presence === 'rest' ? ui('其他分组合计') : r.label }}
                    <span v-if="r.presence === 'new' || r.presence === 'lost'" class="tag">
                      {{ r.presence === 'new' ? ui('新增') : ui('退出') }}
                    </span>
                  </td>
                  <template v-if="b.mode === 'rate'">
                    <td class="right" :data-field="b.weightName">
                      {{ amount(r.previousBase, b.weightUnit) }} → {{ amount(r.currentBase, b.weightUnit) }}
                    </td>
                    <td class="right" :data-field="ui('占比变化')">
                      {{ amount(r.previousWeight, '%') }} → {{ amount(r.currentWeight, '%') }}
                    </td>
                  </template>
                  <td class="right" :data-field="result.main.name">
                    {{ amount(r.previous, result.main.unit) }} → {{ amount(r.current, result.main.unit) }}
                  </td>
                  <td
                    class="right"
                    :data-field="b.mode === 'compare' ? ui('组内差额') : ui('对整体变化的贡献')"
                  >
                    {{ amount(b.mode === 'compare' ? r.delta : r.effect, deltaUnit(result.main), true) }}
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <small>{{ ui('箭头左侧为前期，右侧为本期。固定占比试算只用于核对结构变化。') }}</small>
        </template>
      </template>
    </div>
    <template #footer>
      <button @click="emit('close')">{{ ui('关闭') }}</button>
    </template>
  </Modal>
</template>
<style scoped>
.group-view {
  container-type: inline-size;
  min-width: 0;
}
.group-view > * {
  min-width: 0;
  max-width: 100%;
}
select {
  width: auto;
  max-width: 100%;
  min-width: 145px;
}
.pillset {
  width: fit-content;
}
.pillset button {
  white-space: normal;
  overflow-wrap: anywhere;
}
.totals {
  background: var(--faint);
  border-radius: 10px;
  padding: 15px;
}
.totals strong {
  font-size: 21px;
  overflow-wrap: anywhere;
}
.totals b {
  color: var(--brand);
}
td.break {
  white-space: normal;
  min-width: 98px;
  max-width: 180px;
}
th,
td {
  padding: 12px 10px;
}
</style>
