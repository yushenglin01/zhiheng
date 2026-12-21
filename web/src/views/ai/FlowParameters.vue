<script setup lang="ts">
import { ui } from '../../i18n'

import type { Parameter } from '../../workflow'
const rows = defineModel<Parameter[] | undefined>()
const slotName = (k: string) => '{{inputs.' + k + '}}'
function add() {
  const old = rows.value || []
  let n = old.length + 1
  while (old.some((x) => x.key === 'param' + n)) n++
  rows.value = [...old, { key: 'param' + n, name: '输入 ' + n, type: 'text', default: '' }]
}
function choices(p: Parameter, e: Event) {
  p.choices = (e.target as HTMLInputElement).value
    .split(/[,，]/)
    .map((s) => s.trim())
    .filter(Boolean)
  if (!p.choices.includes(p.default)) p.default = p.choices[0] || ''
}
function reset(p: Parameter) {
  p.default = p.type === 'bool' ? 'true' : p.type === 'number' ? '0' : ''
  delete p.choices
}
</script>
<template>
  <hr />
  <div class="row wrap">
    <h3 class="grow">{{ ui('运行参数') }}</h3>
    <button @click="add" :disabled="(rows?.length || 0) >= 12">{{ ui('添加参数') }}</button>
  </div>
  <small v-if="rows?.length">{{ ui('手动运行时可更改。定时任务与原有令牌触发使用默认值。') }}</small>
  <div v-for="(p, i) in rows" :key="i" class="sys-box pad stack tight">
    <div class="row wrap">
      <small class="grow">{{ slotName(p.key) }}</small>
      <button class="flat danger-text" @click="rows?.splice(i, 1)">{{ ui('移除参数') }}</button>
    </div>
    <label>
      {{ ui('显示名称') }}
      <input v-model.trim="p.name" maxlength="32" />
    </label>
    <label>
      {{ ui('输入标识') }}
      <input v-model.trim="p.key" maxlength="32" :placeholder="ui('英文小写，如 period')" />
    </label>
    <label>
      {{ ui('输入类型') }}
      <select v-model="p.type" @change="reset(p)">
        <option value="text">{{ ui('文本') }}</option>
        <option value="number">{{ ui('数值') }}</option>
        <option value="bool">{{ ui('布尔值') }}</option>
        <option value="date">{{ ui('日期') }}</option>
        <option value="choice">{{ ui('枚举') }}</option>
      </select>
    </label>
    <label v-if="p.type === 'choice'">
      {{ ui('候选值') }}
      <input :value="p.choices?.join('，')" @change="choices(p, $event)" :placeholder="ui('以逗号分隔')" />
    </label>
    <label>
      {{ ui('默认输入') }}
      <select v-if="p.type === 'choice' || p.type === 'bool'" v-model="p.default">
        <option v-for="v in p.type === 'bool' ? ['true', 'false'] : p.choices" :key="v">{{ v }}</option>
      </select>
      <input
        v-else
        :type="p.type"
        :value="p.default"
        maxlength="100"
        @input="p.default = ($event.target as HTMLInputElement).value"
        step="any"
      />
    </label>
  </div>
</template>
