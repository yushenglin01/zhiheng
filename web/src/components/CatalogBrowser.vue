<script setup lang="ts">
import { computed, ref, watch, nextTick } from 'vue'
import { ListTree } from '@lucide/vue'
import { bi, type CatalogPage } from '../bi'
import type { DatabaseKind } from '../types'
import { message } from '../api'
import { ui, uiLabels } from '../i18n'

const p = defineProps<{ kind: DatabaseKind; alias: string; schema: string; disabled: boolean }>()
const table = defineModel<string>('table', { required: true })
const fields = defineModel<string>('fields', { required: true })
const relations = ref<CatalogPage>()
const columns = ref<CatalogPage>()
const busy = ref(false),
  error = ref('')
const keys: Record<string, string> = uiLabels({ primary: '主键', index: '主索引', sorting: '排序键' })
const selected = computed({
  get: () =>
    fields.value
      .split(/[,，]/)
      .map((f) => f.trim())
      .filter(Boolean),
  set: (v: string[]) => {
    fields.value = v.join(', ')
  },
})
let epoch = 0
watch(
  () => [p.kind, p.alias, p.schema],
  () => {
    ++epoch
    busy.value = false
    error.value = ''
    relations.value = columns.value = undefined
  },
)
watch(
  table,
  () => {
    columns.value = undefined
    error.value = ''
    ++epoch
    busy.value = false
  },
  { flush: 'sync' },
)
async function browse(name = '') {
  if (name && name !== table.value) {
    table.value = name
    fields.value = ''
    // Wait for the parent v-model update before taking the request generation.
    await nextTick()
    if (table.value !== name) return
  }
  const t = ++epoch
  error.value = ''
  busy.value = true
  try {
    const page = await bi.catalog(p.kind, p.alias, p.schema, name)
    if (t !== epoch) return
    if (name) columns.value = page
    else {
      relations.value = page
      columns.value = undefined
    }
  } catch (e) {
    if (t === epoch) error.value = message(e)
  } finally {
    if (t === epoch) busy.value = false
  }
}
</script>
<template>
  <div v-if="alias && schema" class="stack tight catalog">
    <div class="actions">
      <button type="button" class="btn-sm" :disabled="disabled || busy" @click="browse()">
        <ListTree />
        {{ ui('浏览表与视图') }}
      </button>
      <button type="button" v-if="table" class="btn-sm" :disabled="disabled || busy" @click="browse(table)">
        {{ ui('查看字段') }}
      </button>
      <small v-if="busy" role="status">{{ ui('读取中…') }}</small>
    </div>
    <div v-if="error" role="alert" class="alert bad">{{ error }}</div>
    <label v-if="relations?.entries.length">
      {{ ui('可读取的表与视图') }}
      <select
        :disabled="disabled || busy"
        :value="table"
        @change="browse(($event.target as HTMLSelectElement).value)"
      >
        <option disabled value="">{{ ui('选择后查看字段') }}</option>
        <option v-for="r in relations.entries" :key="r.name" :value="r.name">
          {{ r.name }} · {{ r.type }} {{ r.comment }}
        </option>
      </select>
    </label>
    <small v-if="relations?.limited || columns?.limited">
      {{ ui('仅列出前 200 项，也可手动输入名称。') }}
    </small>
    <small v-if="(relations && !relations.entries.length) || (columns && !columns.entries.length)">
      {{ ui('没有可读取的目录项，请检查只读权限。') }}
    </small>
    <template v-if="columns?.entries.length">
      <div class="spread wrap">
        <small>
          {{ selected.length ? ui('已选 {0} 列', selected.length) : ui('未指定字段将读取所有授权列') }}
        </small>
        <button
          v-if="!columns.limited && columns.entries.length <= 80"
          type="button"
          class="link"
          :disabled="disabled"
          @click="selected = columns.entries.map((c) => c.name)"
        >
          {{ ui('全选') }}
        </button>
      </div>
      <div class="scroll catalog-cols">
        <table>
          <tbody>
            <tr v-for="c in columns.entries" :key="c.name">
              <td>
                <label class="check">
                  <input type="checkbox" v-model="selected" :disabled="disabled" :value="c.name" />
                  {{ c.name }}
                </label>
              </td>
              <td>{{ c.type }}</td>
              <td>
                <span v-if="c.keyRole" class="tag">{{ keys[c.keyRole] || c.keyRole }}</span>
                <small v-if="c.reference">→ {{ c.reference }}</small>
              </td>
              <td class="wrap-cell">{{ c.comment }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <small v-if="kind === 'clickhouse'">{{ ui('ClickHouse 的主索引和排序键不保证行唯一。') }}</small>
    </template>
  </div>
</template>
<style scoped>
.catalog {
  padding: 12px 14px;
  background: var(--faint);
  border-radius: 10px;
}
.catalog-cols {
  max-height: 225px;
  background: var(--white);
}
.catalog-cols td {
  padding: 7px 10px;
}
</style>
