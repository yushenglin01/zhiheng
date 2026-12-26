<script setup lang="ts">
import { ui, uiLabels } from '../i18n'

import { computed, ref, watch } from 'vue'
import { Database, FileSpreadsheet, Upload, ArrowRight, Eye } from '@lucide/vue'
import { useWorkspace } from '../stores/workspace'
import { api, message } from '../api'
import { dayISO, readFile } from '../utils'
import { databaseNames, type DatabaseKind, type Connection, type Preview, type Source } from '../types'
import Modal from './Modal.vue'
import CatalogBrowser from './CatalogBrowser.vue'
const ws = useWorkspace()
const emit = defineEmits<{ close: []; created: [id: number] }>()
const kind = ref<Connection['kind']>('csv'),
  name = ref(''),
  alias = ref(ws.aliases[0]?.key || ''),
  schema = ref('public'),
  table = ref(''),
  fields = ref('')
const csv = ref(''),
  fileName = ref(''),
  busy = ref(false),
  error = ref(''),
  preview = ref<Preview>()
const matches = computed(() => ws.aliases.filter((v) => (v.kind ?? 'postgres') === kind.value))
const database = computed(() => matches.value.find((v) => v.key === alias.value)?.database || '')
watch([kind, alias, schema], () => {
  table.value = ''
  fields.value = ''
})
watch(table, () => {
  fields.value = ''
})
function choose(k: DatabaseKind) {
  kind.value = k
  alias.value = matches.value[0]?.key || ''
  error.value = ''
}
const input = computed<Connection>(() =>
  kind.value !== 'csv'
    ? {
        name: name.value,
        kind: kind.value,
        alias: alias.value,
        schema: kind.value === 'postgres' ? schema.value : database.value,
        table: table.value,
        csv: '',
        fields: fields.value
          .split(/[,，]/)
          .map((v) => v.trim())
          .filter(Boolean),
      }
    : { name: name.value, kind: kind.value, alias: '', schema: '', table: '', csv: csv.value, fields: [] },
)
const types = uiLabels({ date: '日期', number: '数值', text: '文本' })
async function pick(e: Event) {
  const f = (e.target as HTMLInputElement).files?.[0]
  if (!f) return
  fileName.value = ''
  csv.value = ''
  error.value = ''
  busy.value = true
  try {
    csv.value = await readFile(f)
    fileName.value = f.name
    if (!name.value) name.value = f.name.replace(/\.csv$/i, '').slice(0, 60)
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
function sample() {
  name.value = name.value || '区域销售样例'
  const data = ['日期,部门,城市,销售额,订单量']
  for (let i = 30; i >= 1; i--) {
    data.push(
      [dayISO(-i), '华东运营', '杭州', 1600 + ((i * 137) % 2000), 40 + i].join(','),
      [dayISO(-i), '华南运营', '深圳', 2400 + ((i * 227) % 2000), 80 - i].join(','),
    )
  }
  csv.value = data.join('\n')
  fileName.value = '区域销售样例.csv'
  error.value = ''
}
async function submit() {
  if (busy.value) return
  error.value = ''
  busy.value = true
  try {
    if (preview.value) {
      const s = await api<Source>('/sources', input.value)
      emit('created', s.id)
    } else preview.value = await api<Preview>('/sources/preview', input.value)
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal :title="preview ? ui('确认字段与样本') : ui('接入数据源')" wide @close="!busy && emit('close')">
    <form id="new-source" class="stack" @submit.prevent="submit">
      <template v-if="!preview">
        <div class="formats">
          <button
            type="button"
            :disabled="busy"
            :class="['source-type', { secondary: kind === 'csv' }]"
            @click="
              () => {
                kind = 'csv'
                error = ''
              }
            "
          >
            <FileSpreadsheet />
            {{ ui('CSV 文件') }}
          </button>
          <button
            v-for="(label, k) in databaseNames"
            :key="k"
            type="button"
            :disabled="busy"
            :class="['source-type', { secondary: kind === k }]"
            :aria-pressed="kind === k"
            @click="choose(k)"
          >
            <Database />
            {{ label }}
          </button>
        </div>
        <label>
          {{ ui('数据源名称') }}
          <input
            v-model.trim="name"
            required
            maxlength="60"
            :disabled="busy"
            :placeholder="ui('例如，渠道销售明细')"
          />
        </label>
        <template v-if="kind === 'csv'">
          <label class="drop">
            <Upload />
            <b>{{ fileName || ui('选择 CSV 文件') }}</b>
            <small>{{ ui('UTF-8 编码，首行为列名，需包含日期和部门列') }}</small>
            <input
              type="file"
              :aria-label="ui('CSV 文件')"
              accept="text/csv,.csv"
              :disabled="busy"
              @change="pick"
            />
          </label>
          <div v-if="ws.info?.demo" class="row">
            <button type="button" class="link" :disabled="busy" @click="sample">
              {{ ui('使用销售示例数据') }}
            </button>
            <small>{{ ui('60 行 · 两个部门') }}</small>
          </div>
        </template>
        <template v-else>
          <label>
            {{ ui('已登记连接') }}
            <select v-model="alias" required :disabled="busy || !matches.length">
              <option value="">{{ ui('请选择连接') }}</option>
              <option v-for="a in matches" :key="a.key" :value="a.key">{{ a.name }} · {{ a.key }}</option>
            </select>
          </label>
          <div v-if="!matches.length" class="alert">
            {{
              ui(
                '尚未登记可用连接。请返回数据源页面，在「连接管理」中添加 {0} 只读连接。',
                databaseNames[kind],
              )
            }}
          </div>
          <div class="grid">
            <label v-if="kind === 'postgres'">
              Schema
              <input v-model.trim="schema" maxlength="63" required :disabled="busy" />
            </label>
            <label v-else>
              {{ ui('已批准数据库') }}
              <input readonly :value="database" :placeholder="ui('由登记目标确定')" />
            </label>
            <label>
              {{ ui('表或视图') }}
              <input
                v-model.trim="table"
                maxlength="63"
                required
                :placeholder="ui('例如，v_daily_sales')"
                :disabled="busy"
              />
            </label>
          </div>
          <CatalogBrowser
            v-model:table="table"
            v-model:fields="fields"
            :kind="kind"
            :alias="alias"
            :schema="input.schema"
            :disabled="busy"
          />
          <label>
            {{ ui('字段列表（可选）') }}
            <input
              v-model.trim="fields"
              :disabled="busy"
              :placeholder="ui('用逗号分隔，留空读取全部授权列')"
            />
          </label>
        </template>
        <small>
          {{
            ui(
              '单次快照不超过 16 MiB、15 万行、80 列。时间字段建议使用 YYYY-MM-DD，部门名称需与成员设置一致。',
            )
          }}
        </small>
      </template>
      <template v-else>
        <div class="spread wrap">
          <h3 class="break">{{ name }}</h3>
          <span class="tag positive">
            {{ ui('{0} 行 · {1} 列', preview.rows.toLocaleString(), preview.columns.length) }}
          </span>
        </div>
        <div class="scroll">
          <table>
            <thead>
              <tr>
                <th v-for="c in preview.columns" :key="c.key">
                  {{ c.name }}
                  <span class="tag">{{ types[c.type] }}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(row, i) in preview.sample" :key="i">
                <td v-for="(cell, k) in row" :key="k" class="wrap-cell">{{ cell || '—' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="alert">
          {{
            ui(
              '仅展示前 {0} 行。保存后请检查自动识别的指标和权限，发布成功才可供其他成员查询。',
              preview.sample.length,
            )
          }}
          <span v-if="kind !== 'csv'">{{ ui('接入时会再次读取数据库。') }}</span>
        </div>
      </template>
    </form>
    <template #footer>
      <div v-if="error" role="alert" class="alert bad">{{ error }}</div>
      <button :disabled="busy" @click="preview ? ((preview = undefined), (error = '')) : emit('close')">
        {{ preview ? ui('上一步') : ui('取消') }}
      </button>
      <button class="primary" form="new-source" :disabled="busy || (kind === 'csv' ? !csv : !alias)">
        <component :is="preview ? ArrowRight : Eye" />
        {{ busy ? ui('读取中…') : preview ? ui('保存并配置指标') : ui('预览数据') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.drop {
  display: flex;
  position: relative;
  align-items: center;
  flex-direction: column;
  justify-content: center;
  padding: 32px 16px;
  border: 1px dashed var(--stroke, #c7c9f4);
  gap: 8px;
  border-radius: 12px;
  background: var(--faint);
  text-align: center;
  overflow-wrap: anywhere;
  cursor: pointer;
}
.drop:focus-within {
  outline: 2px solid var(--brand);
}
.drop:hover {
  background: var(--lavender, #f3f4ff);
}
.drop input {
  position: absolute;
  inset: 0;
  opacity: 0;
  cursor: pointer;
}
.drop svg.lucide {
  width: 29px;
  height: 29px;
  color: var(--brand);
}
.formats {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 130px), 1fr));
  gap: 8px;
}
.source-type {
  padding: 13px 6px;
}
</style>
