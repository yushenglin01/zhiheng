<script setup lang="ts">
import { ui } from '../../i18n'

import { checks, type Check } from '../../goals'
const value = defineModel<Check>({ required: true })
function reset() {
  value.value = { kind: value.value.kind }
}
function update(e: Event) {
  value.value.fields = (e.target as HTMLInputElement).value.split(/[,，]/).map((v) => v.trim())
}
</script>
<template>
  <div class="grid">
    <label>
      {{ ui('验收方式') }}
      <select v-model="value.kind" @change="reset">
        <option v-for="(x, k) in checks" :key="k" :value="k">{{ x }}</option>
      </select>
    </label>
    <label v-if="value.kind === 'contains'">
      {{ ui('必需文本') }}
      <input v-model.trim="value.contains" maxlength="120" />
    </label>
    <template v-if="value.kind === 'json'">
      <label>
        {{ ui('产物槽位') }}
        <input v-model.trim="value.slot" placeholder="report" maxlength="64" />
      </label>
      <label class="full">
        {{ ui('必需的顶层字段') }}
        <input :value="value.fields?.join(',')" @input="update" placeholder="summary,items" />
      </label>
      <small class="full">
        {{
          ui(
            '逗号分隔，最多 16 个。问数检查汇总指标键，文本检查输出的 JSON 对象。通过只证明字段存在且值不是 null。',
          )
        }}
      </small>
    </template>
  </div>
</template>
