<script setup lang="ts">
import { ui } from '../i18n'

import { ref, computed } from 'vue'
import { formula } from '../model'
import { aggs, scopes } from '../utils'
import type { Column, Metric } from '../types'
import Modal from './Modal.vue'
const p = defineProps<{ cols: Column[]; dept: string; owner?: string; items: Metric[]; index: number }>()
const emit = defineEmits<{ close: []; save: [metric: Metric] }>()
const businessFields = computed(() => p.cols.filter((c) => c.key !== p.dept && c.key !== p.owner))
const numbers = computed(() => businessFields.value.filter((c) => c.type === 'number'))
const metric = ref<Metric>(
  p.index >= 0
    ? { ...p.items[p.index] }
    : {
        name: '',
        key: '',
        agg: numbers.value.length ? 'sum' : 'count',
        level: 'admin',
        note: '',
        unit: '',
        field: numbers.value[0]?.key || '',
        denominator: '',
      },
)
const fields = computed(() => (metric.value.agg === 'distinct' ? businessFields.value : numbers.value))
const scalable = computed(() => !['count', 'distinct', 'ratio'].includes(metric.value.agg))
const two = computed(() => ['difference', 'ratio'].includes(metric.value.agg))
const error = ref('')
function reset() {
  const m = metric.value
  if (!scalable.value) delete m.divisor
  if (m.agg === 'count') m.field = ''
  else if (!fields.value.some((c) => c.key === m.field)) m.field = fields.value[0]?.key || ''
  if (!two.value) m.denominator = ''
  else if (!m.denominator || m.denominator === m.field)
    m.denominator = numbers.value.find((c) => c.key !== m.field)?.key || ''
}
function save() {
  const m = metric.value
  if (p.items.some((v, i) => i !== p.index && (v.name === m.name || v.key === m.key))) {
    error.value = ui('指标名称或编码重复')
    return
  }
  if (!/^[a-z][a-z0-9_]{0,38}$/.test(m.key) || /^c\d+$/.test(m.key)) {
    error.value = ui('编码请用小写字母开头，可含数字和下划线，不能用 c 加纯数字')
    return
  }
  emit('save', m)
}
</script>
<template>
  <Modal :title="index < 0 ? ui('新增指标') : ui('编辑指标')" @close="emit('close')">
    <form id="metric-editor" class="stack" @submit.prevent="save">
      <div class="grid">
        <label>
          {{ ui('指标名称') }}
          <input v-model.trim="metric.name" required maxlength="40" :placeholder="ui('例如，销售额')" />
        </label>
        <label>
          {{ ui('唯一编码') }}
          <input v-model.trim="metric.key" required maxlength="39" :placeholder="ui('例如，sales')" />
        </label>
        <label>
          {{ ui('聚合方式') }}
          <select v-model="metric.agg" @change="reset">
            <option
              v-for="(v, k) in aggs"
              :key="k"
              :value="k"
              :disabled="
                ['ratio', 'difference'].includes(k)
                  ? numbers.length < 2
                  : !['distinct', 'count'].includes(k) && !numbers.length
              "
            >
              {{ v }}
            </option>
          </select>
        </label>
        <label>
          {{ ui('单位') }}
          <input v-model.trim="metric.unit" maxlength="10" :placeholder="ui('元、次、%')" />
        </label>
        <label v-if="metric.agg !== 'count'" :class="{ full: !two }">
          {{ two ? ui('第一字段') : ui('数据字段') }}
          <select v-model="metric.field" required @change="reset">
            <option v-for="c in fields" :key="c.key" :value="c.key">{{ c.name }}</option>
          </select>
        </label>
        <label v-if="two">
          {{ metric.agg === 'ratio' ? ui('分母字段') : ui('减数字段') }}
          <select v-model="metric.denominator" required>
            <option v-for="c in numbers" :key="c.key" :disabled="c.key === metric.field" :value="c.key">
              {{ c.name }}
            </option>
          </select>
        </label>
        <label v-if="scalable">
          {{ ui('单位换算') }}
          <select
            :value="metric.divisor || 1"
            @change="metric.divisor = Number(($event.target as HTMLSelectElement).value)"
          >
            <option :value="1">{{ ui('不换算') }}</option>
            <option v-for="k in [10, 100, 1000, 10000, 1000000]" :key="k" :value="k">
              ÷ {{ k }} {{ k === 100 ? ui('分转元') : '' }}
            </option>
          </select>
        </label>
        <label :class="{ full: !scalable }">
          {{ ui('仅统计符合条件的行') }}
          <select
            :value="metric.whereField || ''"
            @change="
              (event) => {
                metric.whereField = (event.target as HTMLSelectElement).value
                metric.whereValue = ''
              }
            "
          >
            <option value="">{{ ui('不限制') }}</option>
            <option v-for="c in businessFields" :key="c.key" :value="c.key">{{ c.name }}</option>
          </select>
        </label>
        <label v-if="metric.whereField" class="full">
          {{ ui('字段值等于') }}
          <input
            v-model.trim="metric.whereValue"
            required
            maxlength="120"
            :placeholder="ui('例如，paid 或 支付成功')"
          />
        </label>
      </div>
      <div class="alert">
        {{ formula(metric, cols) }}
        <span v-if="metric.agg === 'ratio'">
          {{ ui('，分母为 0 时返回空值。单位设为 % 时自动乘 100。') }}
        </span>
      </div>
      <label>
        {{ ui('可见范围') }}
        <select v-model="metric.level">
          <option v-for="(v, k) in scopes" :key="k" :value="k">{{ v }}</option>
        </select>
      </label>
      <label>
        {{ ui('业务说明') }}
        <input v-model.trim="metric.note" maxlength="200" :placeholder="ui('用于指标字典和问题解析')" />
      </label>
      <label>
        {{ ui('业务别名') }}
        <input
          v-model.trim="metric.aliases"
          maxlength="240"
          :placeholder="ui('用逗号分隔，最多 8 个，如流水,收入')"
        />
      </label>
      <small>{{ ui('多个指标共用一个别名时，问数和报表会请使用者确认口径。') }}</small>
      <small v-if="index >= 0">{{ ui('修改编码会使依赖旧编码的报表失效。') }}</small>
    </form>
    <template #footer>
      <div v-if="error" class="alert bad" role="alert">{{ error }}</div>
      <button @click="emit('close')">{{ ui('取消') }}</button>
      <button class="primary" form="metric-editor">{{ ui('应用到草稿') }}</button>
    </template>
  </Modal>
</template>
