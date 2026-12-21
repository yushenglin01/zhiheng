<script setup lang="ts">
import { ui } from '../i18n'

import { computed, ref } from 'vue'
import { Database, BookOpen, Bot, ChevronDown, ChevronRight } from '@lucide/vue'
import type { Catalog, Limits, SourceRule } from '../access'
import { roles } from '../utils'
const props = defineProps<{ catalog: Catalog; readonly?: boolean; personal?: boolean }>()
const limits = defineModel<Limits>({ required: true })
const expanded = ref<number[]>([])
const sourceIds = computed(() => new Set(limits.value.sources?.map((s) => s.id) ?? []))
function rule(id: number) {
  return limits.value.sources?.find((s) => s.id === id)
}
function toggle(id: number) {
  if (props.readonly) return
  if (sourceIds.value.has(id)) limits.value.sources = limits.value.sources?.filter((s) => s.id !== id) ?? []
  else {
    limits.value.sources = [...(limits.value.sources ?? []), { id, metrics: null, dimensions: null }]
    expanded.value.push(id)
  }
}
function visibility(id: number) {
  expanded.value = expanded.value.includes(id)
    ? expanded.value.filter((k) => k !== id)
    : [...expanded.value, id]
}
function selectSourceMode(event: Event) {
  limits.value.selected = (event.target as HTMLSelectElement).value === 'selected'
  limits.value.sources = limits.value.selected ? [] : null
}
function change(id: number, field: 'metrics' | 'dimensions', value: string[] | null) {
  const v = rule(id)
  if (v) v[field] = value
}
function check(id: number, field: 'metrics' | 'dimensions', key: string, options: string[]) {
  const selected = rule(id)?.[field] ?? options
  change(id, field, selected.includes(key) ? selected.filter((x) => x !== key) : [...selected, key])
}
const fields: { key: keyof Omit<SourceRule, 'id'>; label: string }[] = [
  { key: 'metrics', label: '指标' },
  { key: 'dimensions', label: '维度' },
]
</script>
<template>
  <div class="stack">
    <div class="row spread wrap">
      <h3 class="row">
        <Database />
        {{ ui('数据源与字段') }}
      </h3>
      <select
        :aria-label="ui('数据源授权')"
        :disabled="readonly"
        :value="limits.selected ? 'selected' : 'all'"
        @change="selectSourceMode"
      >
        <option value="all">{{ personal ? ui('沿用角色授权') : ui('全部可用数据源') }}</option>
        <option value="selected">{{ ui('指定数据源') }}</option>
      </select>
    </div>
    <p class="muted sys-hint">
      {{
        ui(
          '{0}未选择任何指定数据源时无法取数。',
          personal
            ? ui('个人限制与角色授权取交集，不能扩大角色权限。')
            : ui('同时受数据源的发布范围和字段可见级别约束。'),
        )
      }}
    </p>
    <div v-if="limits.selected" class="sys-box">
      <div v-for="source in catalog.sources" :key="source.id" class="field-policy">
        <div class="row spread">
          <label class="check">
            <input
              type="checkbox"
              :checked="sourceIds.has(source.id)"
              :disabled="readonly"
              @change="toggle(source.id)"
            />
            {{ source.name }}
          </label>
          <button v-if="rule(source.id)" class="flat" @click="visibility(source.id)">
            {{ ui('字段设置') }}
            <ChevronDown v-if="expanded.includes(source.id)" />
            <ChevronRight v-else />
          </button>
        </div>
        <div v-if="rule(source.id) && expanded.includes(source.id)" class="stack sys-indent">
          <div v-for="f in fields" :key="f.key" class="stack tight">
            <div class="row wrap">
              <b>{{ f.label }}</b>
              <label class="check">
                <input
                  type="checkbox"
                  :disabled="readonly"
                  :checked="rule(source.id)?.[f.key] === null"
                  @change="change(source.id, f.key, rule(source.id)?.[f.key] === null ? [] : null)"
                />
                {{ ui('全部可见{0}（含新增）', f.label) }}
              </label>
            </div>
            <div class="sys-options">
              <label v-for="opt in source[f.key]" :key="opt.key" class="check">
                <input
                  type="checkbox"
                  :disabled="readonly"
                  :checked="rule(source.id)?.[f.key]?.includes(opt.key) ?? true"
                  @change="
                    check(
                      source.id,
                      f.key,
                      opt.key,
                      source[f.key].map((s) => s.key),
                    )
                  "
                />
                {{ opt.name }}
                <small>{{ roles[opt.level] }}</small>
              </label>
            </div>
            <small v-if="!source[f.key].length">{{ ui('暂无已发布{0}', f.label) }}</small>
          </div>
        </div>
      </div>
      <p v-if="!catalog.sources.length" class="pad muted">{{ ui('尚无数据源。') }}</p>
    </div>
    <hr />
    <div class="row spread wrap">
      <h3 class="row">
        <BookOpen />
        {{ ui('知识文档') }}
      </h3>
      <select
        :aria-label="ui('文档授权')"
        :disabled="readonly"
        :value="limits.documents === null ? 'all' : 'selected'"
        @change="limits.documents = ($event.target as HTMLSelectElement).value === 'selected' ? [] : null"
      >
        <option value="all">{{ personal ? ui('沿用角色授权') : ui('全部可用文档') }}</option>
        <option value="selected">{{ ui('指定本地文档') }}</option>
      </select>
    </div>
    <div v-if="limits.documents !== null" class="sys-options sys-box pad">
      <label v-for="item in catalog.documents" :key="item.id" class="check">
        <input v-model="limits.documents" type="checkbox" :value="item.id" :disabled="readonly" />
        {{ item.name }}
      </label>
      <small>{{ ui('仅允许所选本地文档，不调用外部知识库。') }}</small>
    </div>
    <hr />
    <div class="row spread wrap">
      <h3 class="row">
        <Bot />
        {{ ui('数字员工') }}
      </h3>
      <select
        :aria-label="ui('数字员工授权')"
        :disabled="readonly"
        :value="limits.agents === null ? 'all' : 'selected'"
        @change="limits.agents = ($event.target as HTMLSelectElement).value === 'selected' ? [] : null"
      >
        <option value="all">{{ personal ? ui('沿用角色授权') : ui('全部可用员工') }}</option>
        <option value="selected">{{ ui('指定数字员工') }}</option>
      </select>
    </div>
    <div v-if="limits.agents !== null" class="sys-options sys-box pad">
      <label v-for="item in catalog.agents" :key="item.id" class="check">
        <input v-model="limits.agents" type="checkbox" :value="item.id" :disabled="readonly" />
        {{ item.name }}
      </label>
    </div>
    <small>{{ ui('同一个角色须同时具备运行数字员工和相应的问数、知识检索或工具权限。') }}</small>
  </div>
</template>
