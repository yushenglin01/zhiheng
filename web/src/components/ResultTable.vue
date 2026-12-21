<script setup lang="ts">
import { ui } from '../i18n'

import { ref, computed, watch } from 'vue'
import type { Result, Row } from '../types'
import { fmt } from '../utils'
import { ArrowUpDown, ChevronLeft, ChevronRight } from '@lucide/vue'
const props = withDefaults(
  defineProps<{
    data: Result
    groupName?: string
    pageSize?: number
    colors?: { label: string; color: string }[]
  }>(),
  {
    pageSize: 15,
  },
)
const sort = ref(''),
  dir = ref(-1),
  page = ref(0)
const rows = computed(() => {
  const rows = [...props.data.rows]
  const k = sort.value
  if (k)
    rows.sort(
      (a, b) =>
        dir.value *
        (typeof a[k] === 'number' && typeof b[k] === 'number'
          ? Number(a[k]) - Number(b[k])
          : String(a[k]).localeCompare(String(b[k]), 'zh')),
    )
  return rows.slice(page.value * props.pageSize, (page.value + 1) * props.pageSize)
})
watch(
  () => props.data,
  () => {
    sort.value = ''
    page.value = 0
  },
)
function order(key: string) {
  dir.value = sort.value === key ? dir.value * -1 : -1
  sort.value = key
  page.value = 0
}
const show = (row: Row, k: string) => row[k] ?? '未填写'
</script>
<template>
  <div class="scroll">
    <table>
      <thead>
        <tr>
          <th v-if="data.plan.group">
            <button class="sorter" @click="order(data.plan.group)">
              {{ groupName || (data.plan.group === 'day' ? ui('日期') : ui('分组')) }}
              <ArrowUpDown />
            </button>
          </th>
          <th v-for="m in data.metrics" :key="m.key" class="right">
            <button class="sorter" @click="order(m.key)">
              {{ m.name }}{{ m.unit && m.unit !== '%' ? '（' + m.unit + '）' : '' }}
              <ArrowUpDown />
            </button>
          </th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="(row, i) in rows" :key="i">
          <td v-if="data.plan.group">
            <i
              v-if="colors"
              class="legend-dot"
              :style="{
                background:
                  colors.find((c) => c.label === String(show(row, data.plan.group)))?.color || '#a7aec6',
              }"
              aria-hidden="true"
            ></i>
            <b>{{ show(row, data.plan.group) }}</b>
          </td>
          <td v-for="m in data.metrics" :key="m.key" class="right">{{ fmt(row[m.key], m) }}</td>
        </tr>
      </tbody>
      <tfoot v-if="data.plan.group && rows.length">
        <tr>
          <td>{{ ui('整体') }}</td>
          <td v-for="m in data.metrics" :key="m.key" class="right">{{ fmt(data.total[m.key], m) }}</td>
        </tr>
      </tfoot>
    </table>
  </div>
  <div v-if="!rows.length" class="empty">{{ ui('所选范围内没有数据') }}</div>
  <div v-if="data.rows.length > pageSize" class="spread pager">
    <small>{{ data.limited ? ui('仅显示前 500 组') : ui('共 ') + data.rows.length + ui(' 条') }}</small>
    <div class="row">
      <button class="icon" :aria-label="ui('上一页')" :disabled="!page" @click="page--">
        <ChevronLeft />
      </button>
      {{ page + 1 }} / {{ Math.ceil(data.rows.length / pageSize) }}
      <button
        class="icon"
        :aria-label="ui('下一页')"
        :disabled="(page + 1) * pageSize >= data.rows.length"
        @click="page++"
      >
        <ChevronRight />
      </button>
    </div>
  </div>
</template>
<style scoped>
.legend-dot {
  display: inline-block;
  width: 8px;
  height: 8px;
  border-radius: 50%;
  vertical-align: 1px;
  margin-right: 10px;
}
td b {
  font-weight: 540;
}
td.right {
  font-size: 13.5px;
}
.sorter {
  background: transparent;
  color: inherit;
  border: none;
  padding: 0;
  min-height: 20px;
  font-size: 12px;
}
.sorter svg {
  width: 12px;
  height: 12px;
  opacity: 0.65;
}
.pager {
  padding: 10px 18px;
}
</style>
