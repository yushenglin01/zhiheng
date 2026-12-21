<script setup lang="ts">
import { ui } from '../i18n'

import { ref, onMounted, computed } from 'vue'
import type { Audit } from '../types'
import { type Limits, type Grant, scopes } from '../access'
import { roles, dateTime } from '../utils'
import { api, message } from '../api'
import Modal from './Modal.vue'
import Empty from './Empty.vue'
const props = defineProps<{ event: Audit }>()
defineEmits<{ close: [] }>()
interface State {
  name: string
  active: boolean
  archived?: boolean
  department?: string
  code?: string
  roleIds?: number[]
  positionIds?: number[]
  limits?: Limits
  grant?: Grant
}
interface Change {
  before: State | null
  after: State | null
}
const change = ref<Change>(),
  error = ref('')
onMounted(async () => {
  try {
    change.value = await api<Change>('/system/changes/' + props.event.id)
  } catch (e) {
    error.value = message(e)
  }
})
const panels = computed(() => [
  { title: '变更前', data: change.value?.before },
  { title: '变更后', data: change.value?.after },
])
const ids = (v: (number | string)[] | null | undefined) =>
  v == null ? '随授权' : v.length ? v.join('、') : '无'
function rows(s: State) {
  const list = [
    ['名称', s.name],
    ['状态', s.archived ? '已归档' : s.active ? '启用' : '停用'],
  ]
  if (s.department)
    list.push(['部门', s.department], ['角色编号', ids(s.roleIds)], ['岗位编号', ids(s.positionIds)])
  if (s.grant)
    list.push(
      ['编码', s.code || ''],
      ['范围', scopes[s.grant.scope] + ' ' + (s.grant.departments?.join('、') || '')],
      ['可见级别', roles[s.grant.clearance]],
    )
  const l = s.limits || s.grant
  if (l) {
    list.push(['数据源', l.selected ? ids(l.sources?.map((i) => i.id) ?? []) : '随授权'])
    for (const source of l.sources ?? [])
      list.push(['数据源 #' + source.id, '指标 ' + ids(source.metrics) + ' · 维度 ' + ids(source.dimensions)])
    list.push(['文档编号', ids(l.documents)], ['智能体编号', ids(l.agents)])
  }
  return list
}
const other = (index: number) => panels.value[1 - index]?.data?.grant?.codes ?? []
</script>
<template>
  <Modal :title="ui('授权变更详情')" wide @close="$emit('close')">
    <div class="stack">
      <div class="row wrap">
        <b>{{ event.actorName }}</b>
        <small>{{ dateTime(event.createdAt) }}</small>
        <code>{{ event.requestId }}</code>
      </div>
      <Empty v-if="!change" :busy="!error" :error="error" />
      <div v-else class="diff">
        <section v-for="(p, index) in panels" :key="p.title">
          <h3>{{ p.title }}</h3>
          <template v-if="p.data">
            <dl>
              <template v-for="([title, value], i) in rows(p.data)" :key="i">
                <dt>{{ title }}</dt>
                <dd>{{ value }}</dd>
              </template>
            </dl>
            <div class="row wrap tight" v-if="p.data.grant">
              <code
                v-for="code in p.data.grant.codes"
                :key="code"
                class="tag"
                :class="other(index).includes(code) ? '' : index ? 'positive' : 'negative'"
              >
                {{ other(index).includes(code) ? '' : index ? '+ ' : '− ' }}{{ code }}
              </code>
            </div>
          </template>
          <small v-else>{{ index ? ui('已删除') : ui('尚未创建') }}</small>
        </section>
      </div>
      <small>{{ ui('编号与权限码按操作发生时保存，红色表示移除，绿色表示新增。') }}</small>
    </div>
  </Modal>
</template>
<style scoped>
.diff {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px;
}
section {
  border-radius: 12px;
  border: 1px solid var(--line);
  padding: 16px;
  min-width: 0;
}
dl {
  display: grid;
  grid-template-columns: 86px minmax(0, 1fr);
  gap: 10px;
  margin: 14px 0;
  font-size: 13px;
}
dt {
  color: var(--muted);
}
dd {
  margin: 0;
  overflow-wrap: anywhere;
}
code.tag {
  white-space: normal;
  overflow-wrap: anywhere;
  height: auto;
  line-height: 1.7;
  max-width: 100%;
}
@media (max-width: 680px) {
  .diff {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
