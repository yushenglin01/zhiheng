<script setup lang="ts">
import { ui } from '../../i18n'

import type { ToolParam, ExtensionInfo } from '../../ai'
import { isAction } from '../../toolFields'
import ActionFields from './ActionFields.vue'
defineProps<{ params: Record<string, ToolParam>; extension?: ExtensionInfo }>()
const values = defineModel<Record<string, string>>({ required: true })
function update(k: string, event: Event) {
  values.value = { ...values.value, [k]: (event.target as HTMLInputElement).value }
}
</script>
<template>
  <ActionFields v-if="extension && isAction(extension)" :extension="extension" v-model="values" />
  <div v-else class="tool-fields">
    <label v-for="(p, k) in params" :key="k">
      <span>{{ p.label || k }} {{ p.required ? '*' : '' }}</span>
      <select
        v-if="p.type === 'boolean' || p.enum?.length"
        :value="values[k] || ''"
        @change="update(k, $event)"
      >
        <option value="">{{ ui('请选择') }}</option>
        <template v-if="p.type === 'boolean'">
          <option value="true">{{ ui('是') }}</option>
          <option value="false">{{ ui('否') }}</option>
        </template>
        <option v-for="v in p.enum" :key="v">{{ v }}</option>
      </select>
      <template v-else-if="p.type === 'array' || p.type === 'object'">
        <textarea
          rows="2"
          :value="values[k]"
          @input="update(k, $event)"
          :placeholder="p.type === 'object' ? ui('JSON 对象') : ui('JSON 数组')"
        />
        <details>
          <summary>{{ ui('查看结构') }}</summary>
          <pre>{{ JSON.stringify(p, null, 2) }}</pre>
        </details>
      </template>
      <input
        v-else
        :value="values[k]"
        @input="update(k, $event)"
        :type="p.type === 'string' ? 'text' : 'number'"
        :min="p.minimum"
        :max="p.maximum"
        :step="p.type === 'integer' ? 1 : 'any'"
        :placeholder="
          p.type === 'string'
            ? ui('输入文本')
            : (p.minimum ?? ui('不限')) + ui(' 至 ') + (p.maximum ?? ui('不限'))
        "
      />
    </label>
  </div>
</template>
<style scoped>
.tool-fields {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 150px), 1fr));
  gap: 10px;
  max-height: 25vh;
  overflow: auto;
  padding: 6px 1px;
}
.tool-fields label {
  min-width: 0;
}
.tool-fields pre {
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}
</style>
