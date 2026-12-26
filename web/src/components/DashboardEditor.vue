<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Plus, Trash2 } from '@lucide/vue'
import type { DashboardSource } from '../dashboards'
import { available, common, normalize, range, type DashboardPlan, type LinkField } from '../dashboards'
import { ui } from '../i18n'
import Modal from './Modal.vue'
const props = defineProps<{ plan: DashboardPlan; sources: DashboardSource[]; busy: boolean; error: string }>()
const emit = defineEmits<{ close: []; run: [p: DashboardPlan] }>()
const p = ref(normalize(props.plan))
const window = computed(() => range(props.sources))
const options = computed(() => available(props.sources))
const metrics = computed(() => options.value.filter((o) => p.value.metrics.includes(o.key)))
const commonFields = computed(() =>
  p.value.links.map((l, i) => ({ ...l, key: 'k' + (i + 1) })).filter((l) => common(l, p.value.sources)),
)
const hasLookup = computed(() => p.value.sources.some((s) => s.lookup))
const multi = computed(() => props.sources.length > 1)
const needsMatch = computed(
  () => hasLookup.value || (multi.value && p.value.links.some((l) => l.fields.filter(Boolean).length === 1)),
)
watch(
  needsMatch,
  (strict) => {
    if (strict) p.value.match = 'strict'
  },
  { immediate: true },
)
function remove(i: number) {
  p.value.links.splice(i, 1)
  p.value.filterBy = ''
  p.value.charts = []
}
function add() {
  p.value.links.push({ name: '', fields: props.sources.map(() => ''), labels: [] })
}
function translate(l: LinkField) {
  l.labels ??= []
  l.labels.push({ source: l.fields.findIndex(Boolean) + 1 || 1, from: '', to: '' })
}
function removeFormula(i: number) {
  p.value.formulas.splice(i, 1)
  p.value.charts = []
}
function addFormula() {
  p.value.formulas.push({
    name: '',
    op: 'percent',
    left: metrics.value[0]?.key || '',
    right: metrics.value[1]?.key || '',
  })
}
watch(
  () => p.value.filterBy,
  (v) => {
    if (!v) p.value.filterValue = ''
  },
)
watch(commonFields, (all) => {
  if (all.length) p.value.dayOnly = false
  if (!all.some((l) => l.key === p.value.filterBy)) p.value.filterBy = ''
})
function apply() {
  const plan = normalize(p.value)
  const keys = plan.metrics.concat(plan.formulas.map((_, i) => 'calc' + (i + 1)))
  plan.charts = plan.charts.filter(
    (c) =>
      keys.includes(c.metric) && (c.group === 'day' || !plan.links[Number(c.group.slice(1)) - 1]?.hidden),
  )
  emit('run', plan)
}
</script>
<template>
  <Modal wide :title="ui('看板口径与关联')" @close="!busy && emit('close')">
    <form id="configure-dashboard" class="stack" @submit.prevent="apply">
      <fieldset class="stack" :disabled="busy">
        <label>
          {{ ui('看板名称') }}
          <input v-model.trim="p.title" maxlength="60" required />
        </label>
        <div class="dates">
          <label>
            {{ ui('开始日期') }}
            <input v-model="p.from" type="date" :min="window.from" :max="p.to" required />
          </label>
          <label>
            {{ ui('结束日期') }}
            <input v-model="p.to" type="date" :min="p.from" :max="window.to" required />
          </label>
          <label class="check">
            <input v-model="p.compare" type="checkbox" />
            {{ ui('对比前一等长区间') }}
          </label>
        </div>
        <small>{{ ui('共同日期范围') }} {{ window.from }} — {{ window.to }}</small>
        <div class="spread wrap">
          <h3>{{ multi ? ui('关联与展示字段') : ui('展示维度') }}</h3>
          <button type="button" class="btn-sm" :disabled="p.links.length >= 6" @click="add">
            <Plus />
            {{ ui('添加字段') }}
          </button>
        </div>
        <div v-if="multi" class="alert">
          {{
            ui(
              '业务表按日期和授权部门对齐。公共字段在每张业务表各选一列。要带出单表属性，只选那张表的字段，系统会检查属性是否唯一。',
            )
          }}
        </div>
        <small v-if="hasLookup">
          {{ ui('每张快照维表至少选择一个公共业务键和一个单表属性。两期均按同一快照完整匹配。') }}
        </small>
        <section v-for="(link, index) in p.links" :key="index" class="box stack tight">
          <div class="row wrap">
            <input
              v-model.trim="link.name"
              class="grow name"
              maxlength="40"
              :aria-label="ui('统一字段名 {0}', index + 1)"
              :placeholder="ui('统一字段名')"
              required
            />
            <label v-if="multi" class="check">
              <input v-model="link.hidden" type="checkbox" />
              {{ ui('仅用于关联') }}
            </label>
            <button
              type="button"
              class="icon"
              :aria-label="ui('移除字段 {0}', index + 1)"
              @click="remove(index)"
            >
              <Trash2 />
            </button>
          </div>
          <div class="mapping">
            <label v-for="(src, i) in sources" :key="src.id">
              <span class="ellipsis" :title="src.name">
                {{ i + 1 }} · {{ src.lookup ? ui('维表') + ' · ' : '' }}{{ src.name }}
              </span>
              <select
                v-model="link.fields[i]"
                :aria-label="ui('来源 {0} 的字段 {1}', i + 1, index + 1)"
                :required="!multi"
                @change="link.labels = link.labels?.filter((m) => m.source !== i + 1)"
              >
                <option value="">{{ ui('不提供该属性') }}</option>
                <option v-for="d in src.spec.dimensions" :key="d.key" :value="d.key">{{ d.name }}</option>
              </select>
            </label>
          </div>
          <div v-for="(v, k) in link.labels" :key="k" class="translation">
            <select v-model="v.source" :aria-label="ui('映射来源')">
              <option v-for="(s, i) in sources" :key="s.id" :value="i + 1" :disabled="!link.fields[i]">
                {{ i + 1 }} · {{ s.name }}
              </option>
            </select>
            <input
              v-model.trim="v.from"
              :aria-label="ui('原始编码')"
              :placeholder="ui('原始编码')"
              maxlength="120"
              required
            />
            <input
              v-model.trim="v.to"
              :aria-label="ui('统一值')"
              :placeholder="ui('统一值')"
              maxlength="120"
              required
            />
            <button type="button" @click="link.labels?.splice(k, 1)">{{ ui('移除') }}</button>
          </div>
          <button
            v-if="multi"
            type="button"
            class="link"
            :disabled="!link.fields.some(Boolean) || (link.labels?.length || 0) >= 100"
            @click="translate(link)"
          >
            {{ ui('添加编码翻译') }}
          </button>
        </section>
        <template v-if="multi">
          <label v-if="!commonFields.length && !hasLookup" class="check">
            <input v-model="p.dayOnly" type="checkbox" required />
            {{ ui('确认仅按业务日期和授权部门关联') }}
          </label>
          <label>
            {{ ui('遇到未匹配的分组') }}
            <select v-model="p.match" :disabled="needsMatch">
              <option value="strict">{{ ui('停止计算，先核对来源') }}</option>
              <option value="full">{{ ui('保留全部分组，缺失值和受影响的计算项留空') }}</option>
            </select>
            <small v-if="needsMatch">{{ ui('带出单表属性时，所有业务键都需要匹配。') }}</small>
          </label>
        </template>
        <div v-if="commonFields.length" class="grid">
          <label>
            {{ ui('统一筛选') }}
            <select v-model="p.filterBy">
              <option value="">{{ ui('全部数据') }}</option>
              <option v-for="item in commonFields" :key="item.key" :value="item.key">{{ item.name }}</option>
            </select>
          </label>
          <label v-if="p.filterBy">
            {{ ui('精确匹配值') }}
            <input v-model.trim="p.filterValue" required maxlength="120" />
          </label>
        </div>
        <div class="spread">
          <h3>{{ ui('基础指标') }}</h3>
          <small>{{ ui('合计 {0} / 8 个指标', p.metrics.length + p.formulas.length) }}</small>
        </div>
        <div v-for="(src, i) in sources" :key="src.id" class="stack tight">
          <b>{{ i + 1 }} · {{ src.name }}</b>
          <small v-if="src.lookup">{{ ui('快照维表只提供属性，不参与指标计算。') }}</small>
          <div class="row wrap">
            <label
              v-for="m in options.filter((o) => o.source === i + 1)"
              :key="m.key"
              class="check"
              :title="m.note"
            >
              <input
                v-model="p.metrics"
                type="checkbox"
                :value="m.key"
                :disabled="!p.metrics.includes(m.key) && p.metrics.length + p.formulas.length >= 8"
              />
              {{ m.name }} {{ m.unit }}
            </label>
          </div>
        </div>
        <div class="spread wrap">
          <h3>{{ ui('计算指标') }}</h3>
          <button
            type="button"
            class="btn-sm"
            :disabled="
              metrics.length < 2 || metrics.length + p.formulas.length >= 8 || p.formulas.length >= 4
            "
            @click="addFormula"
          >
            <Plus />
            {{ ui('添加计算') }}
          </button>
        </div>
        <div v-for="(f, i) in p.formulas" :key="i" class="stack tight box">
          <div class="row">
            <input
              v-model.trim="f.name"
              :aria-label="ui('指标名称 {0}', i + 1)"
              maxlength="40"
              required
              :placeholder="ui('指标名称')"
            />
            <button
              type="button"
              class="icon"
              :aria-label="ui('移除计算 {0}', i + 1)"
              @click="removeFormula(i)"
            >
              <Trash2 />
            </button>
          </div>
          <div class="formula">
            <select v-model="f.left" required :aria-label="ui('左侧指标 {0}', i + 1)">
              <option v-for="o in metrics" :key="o.key" :value="o.key">
                {{ o.source }} · {{ o.name }} {{ o.unit }}
              </option>
            </select>
            <select v-model="f.op" :aria-label="ui('计算方式 {0}', i + 1)">
              <option value="difference">{{ ui('− 差额') }}</option>
              <option value="percent">{{ ui('÷ 百分比') }}</option>
              <option value="quotient">{{ ui('÷ 比值') }}</option>
            </select>
            <select v-model="f.right" required :aria-label="ui('右侧指标 {0}', i + 1)">
              <option v-for="o in metrics" :key="o.key" :value="o.key">
                {{ o.source }} · {{ o.name }} {{ o.unit }}
              </option>
            </select>
          </div>
        </div>
        <small>
          {{ ui('比率使用两项合计重新计算。分母为零时留空。请确认各来源的日期口径、单位与币种。') }}
        </small>
      </fieldset>
    </form>
    <template #footer>
      <span v-if="error" class="alert bad" role="alert">{{ error }}</span>
      <button :disabled="busy" @click="emit('close')">{{ ui('取消') }}</button>
      <button class="primary" form="configure-dashboard" :disabled="busy || !p.metrics.length">
        {{ busy ? ui('正在核对…') : ui('应用并计算') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
fieldset {
  min-width: 0;
  border: 0;
  margin: 0;
  padding: 0;
}
.dates,
.mapping,
.translation,
.formula {
  display: grid;
  gap: 10px;
  align-items: end;
  grid-template-columns: repeat(3, minmax(0, 1fr));
}
.mapping {
  grid-template-columns: repeat(auto-fit, minmax(min(174px, 100%), 1fr));
}
.translation {
  grid-template-columns: 1.1fr 1fr 1fr auto;
}
.formula {
  grid-template-columns: minmax(0, 1fr) 125px minmax(0, 1fr);
}
.box {
  padding: 13px;
  border-radius: 10px;
  background: var(--faint);
  border: 1px solid var(--line);
  min-width: 0;
}
.name {
  flex: 1;
  min-width: 110px;
}
.check {
  align-self: center;
  display: flex;
  flex-direction: row;
  align-items: center;
  gap: 6px;
}
label,
select,
input {
  min-width: 0;
}
.box .link {
  align-self: flex-start;
}
@media (max-width: 650px) {
  .formula,
  .dates,
  .translation {
    grid-template-columns: 1fr;
  }
  .mapping {
    grid-template-columns: 1fr 1fr;
  }
}
</style>
