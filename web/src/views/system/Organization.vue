<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { Plus, Building2, BriefcaseBusiness, Search, Trash2, PencilLine, CornerDownRight } from '@lucide/vue'
import { useWorkspace } from '../../stores/workspace'
import { departmentTree, system, clone, type Department, type Position } from '../../access'
import { message, success, notifyError, confirmAction } from '../../api'
import Modal from '../../components/Modal.vue'
import Empty from '../../components/Empty.vue'
const ws = useWorkspace(),
  isDept = useRoute().name === 'departments'
const label = computed(() => ui(isDept ? '部门' : '岗位')),
  kind = isDept ? 'departments' : 'positions'
type Item = Department | Position
const can = (suffix: string) => ws.can('system:' + (isDept ? 'department' : 'position') + ':' + suffix)
const busy = ref(true),
  saving = ref(false),
  query = ref(''),
  issue = ref(''),
  error = ref('')
const depts = ref<Department[]>([]),
  posts = ref<Position[]>([]),
  form = ref<Item>()
const tree = computed(() => departmentTree(depts.value))
const items = computed(() => {
  const list: Array<Item & { depth: number }> = isDept
    ? tree.value
    : posts.value.map((v) => ({ ...v, depth: 0 }))
  return list.filter((item) =>
    (item.name + ('key' in item ? item.key : item.code)).toLowerCase().includes(query.value.toLowerCase()),
  )
})
function edit(item?: Item, parentId: number | null = null) {
  issue.value = ''
  if (item) {
    const v = clone(item) as Item & { depth?: number }
    delete v.depth
    form.value = v
    return
  }
  const base = { name: '', active: true, sort: 10, id: 0, revision: 0, count: 0 }
  form.value = isDept ? { ...base, key: '', parentId } : { ...base, code: '' }
}
function child(d: Department) {
  if (!form.value?.id) return false
  let cur: Department | undefined = d
  while (cur) {
    if (cur.id === form.value.id) return true
    const id: number | null = cur.parentId
    cur = depts.value.find((v) => v.id === id)
  }
  return false
}
async function load() {
  busy.value = true
  try {
    if (isDept) depts.value = await system.departments()
    else posts.value = await system.positions()
    error.value = ''
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
async function save() {
  if (!form.value || saving.value) return
  saving.value = true
  try {
    if ('key' in form.value && !form.value.key && !form.value.id) form.value.key = form.value.name
    await system.save(kind, form.value)
    success(label.value + ui('已保存'))
    form.value = undefined
    await load()
  } catch (e) {
    issue.value = message(e)
  } finally {
    saving.value = false
  }
}
async function remove(item: Item) {
  if (
    !(await confirmAction(
      ui('确定删除「') + item.name + ui('」？有关联的') + label.value + ui('会保留。'),
      ui('删除') + label.value,
    ))
  )
    return
  try {
    await system.remove(kind, item)
    success(label.value + ui('已删除'))
    await load()
  } catch (e) {
    notifyError(e)
  }
}
function itemWarning(d: Item) {
  return !!d.id && 'parentId' in d && depts.value.find((x) => x.id === d.id)?.parentId !== d.parentId
}
onMounted(load)
</script>
<template>
  <div class="page sys-page">
    <div class="title-row">
      <div>
        <h1>{{ ui('{0}管理', label) }}</h1>
        <p>
          {{
            isDept
              ? ui('按组织层级分配数据范围。部门改名不会修改已有数据中的匹配值。')
              : ui('维护岗位目录，在用户管理中为成员分配岗位。')
          }}
        </p>
      </div>
      <button v-if="can('create')" class="primary" @click="edit()">
        <Plus />
        {{ ui('新增{0}', label) }}
      </button>
    </div>
    <section class="panel">
      <div class="panel-head">
        <h2>
          {{ label }}{{ isDept ? ui('架构') : ui('列表') }}
          <small>{{ items.length }}</small>
        </h2>
        <label class="input-icon">
          <Search />
          <input
            v-model.trim="query"
            :aria-label="ui('搜索') + label"
            :placeholder="isDept ? ui('部门名称或数据匹配值') : ui('岗位名称或编码')"
          />
        </label>
      </div>
      <Empty
        v-if="busy || error || !items.length"
        :error="error"
        :busy="busy"
        :text="query ? ui('没有匹配项') : ui('尚未添加') + label"
      />
      <div v-else class="scroll">
        <table>
          <thead>
            <tr>
              <th>{{ ui('{0}名称', label) }}</th>
              <th>{{ isDept ? ui('数据匹配值') : ui('岗位编码') }}</th>
              <th>{{ ui('成员数') }}</th>
              <th>{{ ui('排序') }}</th>
              <th>{{ ui('状态') }}</th>
              <th>{{ ui('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in items" :key="item.id">
              <td>
                <div class="row" :style="{ paddingLeft: Math.min(item.depth, 12) * 20 + 'px' }">
                  <CornerDownRight v-if="item.depth" class="muted" />
                  <span class="sys-symbol">
                    <Building2 v-if="isDept" />
                    <BriefcaseBusiness v-else />
                  </span>
                  <b>{{ item.name }}</b>
                </div>
              </td>
              <td>{{ 'key' in item ? item.key : item.code }}</td>
              <td>{{ item.count }}</td>
              <td>{{ item.sort }}</td>
              <td>
                <span class="sys-state" :class="{ off: !item.active }">
                  {{ item.active ? ui('已启用') : ui('已停用') }}
                </span>
              </td>
              <td>
                <div class="actions">
                  <button v-if="can('update')" class="flat" @click="edit(item)">
                    <PencilLine />
                    {{ ui('编辑') }}
                  </button>
                  <button
                    v-if="isDept && ws.admin && item.active && can('create')"
                    class="flat"
                    @click="edit(undefined, item.id)"
                  >
                    <Plus />
                    {{ ui('添加下级') }}
                  </button>
                  <button
                    v-if="can('delete')"
                    class="icon"
                    :disabled="item.count > 0"
                    :aria-label="ui('删除') + label"
                    @click="remove(item)"
                  >
                    <Trash2 />
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
    <Modal v-if="form" :title="(form.id ? ui('编辑') : ui('新增')) + label" @close="form = undefined">
      <form id="org-form" class="stack" @submit.prevent="save">
        <label v-if="'parentId' in form">
          {{ ui('上级部门') }}
          <select v-model="form.parentId" :disabled="!ws.admin">
            <option :value="null">{{ ui('顶级部门') }}</option>
            <option v-for="d in tree" :key="d.id" :value="d.id" :disabled="!d.active || child(d)">
              {{ '— '.repeat(d.depth) + d.name }}
            </option>
          </select>
        </label>
        <label>
          {{ ui('{0}名称', label) }}
          <input v-model.trim="form.name" maxlength="48" required autofocus />
        </label>
        <label v-if="'key' in form">
          {{ ui('数据匹配值') }}
          <input
            v-model.trim="form.key"
            maxlength="48"
            :disabled="!!form.id"
            :placeholder="ui('留空时使用部门名称')"
          />
          <small>{{ ui('需与数据源中的部门值一致。创建后固定。') }}</small>
        </label>
        <label v-else>
          {{ ui('岗位编码') }}
          <input
            v-model.trim="form.code"
            maxlength="48"
            :disabled="!!form.id"
            :placeholder="ui('如，analyst')"
            required
          />
        </label>
        <div class="grid">
          <label>
            {{ ui('排序') }}
            <input v-model.number="form.sort" type="number" min="0" max="9999" required />
          </label>
          <label class="check">
            <input v-model="form.active" type="checkbox" />
            {{ ui('启用{0}', label) }}
          </label>
        </div>
        <p v-if="itemWarning(form)" class="alert">
          {{ ui('调整上级部门会更新部门树授权，关联用户需要重新登录。') }}
        </p>
        <p v-if="issue" class="alert bad" role="alert">{{ issue }}</p>
      </form>
      <template #footer>
        <button @click="form = undefined">{{ ui('取消') }}</button>
        <button form="org-form" class="primary" :disabled="saving">{{ ui('保存{0}', label) }}</button>
      </template>
    </Modal>
  </div>
</template>
