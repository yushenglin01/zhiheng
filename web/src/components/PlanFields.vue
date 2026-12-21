<script setup lang="ts">
import { ui } from '../i18n'

import { computed } from 'vue'
import type { Plan, Source } from '../types'
const p = defineProps<{ source: Source }>()
const plan = defineModel<Plan>({ required: true })
const spec = computed(() => p.source.spec)
function resetFilter(e: Event) {
  plan.value.filterBy = (e.target as HTMLSelectElement).value
  plan.value.filterValue = ''
}
</script>
<template>
  <div class="stack tight">
    <div class="spread">
      <h3>{{ ui('分析指标') }}</h3>
      <small>{{ plan.metrics.length }} / 8</small>
    </div>
    <div class="choices">
      <label
        v-for="m in spec.metrics"
        :key="m.key"
        :class="['check', { chosen: plan.metrics.includes(m.key) }]"
        :title="m.note"
      >
        <input
          v-model="plan.metrics"
          type="checkbox"
          :value="m.key"
          :disabled="!plan.metrics.includes(m.key) && plan.metrics.length >= 8"
        />
        <span>
          {{ m.name }}
          <small v-if="m.unit">（{{ m.unit }}）</small>
        </span>
      </label>
    </div>
    <small v-if="plan.metrics.some((k) => !spec.metrics.some((m) => m.key === k))" class="alert bad">
      {{ ui('有指标已失效。请重新选择数据源和指标。') }}
    </small>
  </div>
  <div class="grid three">
    <label>
      {{ ui('分组方式') }}
      <select v-model="plan.group">
        <option value="">{{ ui('整体汇总') }}</option>
        <option value="day">{{ ui('按日') }}</option>
        <option v-for="d in spec.dimensions" :key="d.key" :value="d.key">{{ d.name }}</option>
      </select>
    </label>
    <label>
      {{ ui('筛选维度') }}
      <select :value="plan.filterBy" @change="resetFilter">
        <option value="">{{ ui('不筛选') }}</option>
        <option v-for="d in spec.dimensions" :key="d.key" :value="d.key">{{ d.name }}</option>
      </select>
    </label>
    <label>
      {{ ui('筛选值') }}
      <input
        v-model.trim="plan.filterValue"
        :disabled="!plan.filterBy"
        :required="!!plan.filterBy"
        maxlength="120"
        :placeholder="ui('完全匹配')"
      />
    </label>
  </div>
</template>
<style scoped>
.choices {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}
.choices label {
  padding: 8px 10px;
  background: var(--wash, #f7f8fc);
  border-radius: 8px;
  border: 1px solid transparent;
  overflow-wrap: anywhere;
}
.choices label.chosen {
  color: var(--active);
  border-color: var(--stroke, #c8ccfa);
  background: var(--lavender, #eff0ff);
}
.choices label.chosen small {
  color: inherit;
}
</style>
