<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { ref, computed, onMounted } from 'vue'
import {
  FolderClosed,
  PanelLeft,
  Plus,
  PencilLine,
  Trash2,
  ChevronDown,
  ChevronRight,
  GripVertical,
} from '@lucide/vue'
import { system, clone, type MenuEntry, type PageDef } from '../../access'
import { confirmAction, message, success, notifyError } from '../../api'
import { useWorkspace } from '../../stores/workspace'
import Modal from '../../components/Modal.vue'
import Empty from '../../components/Empty.vue'
const ws = useWorkspace()
const entries = ref<MenuEntry[]>([]),
  pages = ref<PageDef[]>([]),
  closed = ref<number[]>([]),
  form = ref<MenuEntry>()
const busy = ref(true),
  error = ref(''),
  issue = ref(''),
  saving = ref(false)
const icons: Record<string, string> = uiLabels({
  '': '默认图标',
  home: '首页',
  chart: '图表',
  folder: '目录',
  settings: '设置',
  star: '星标',
  book: '知识',
  database: '数据库',
  shield: '安全',
  users: '成员',
  grid: '网格',
  bot: '助手',
  tools: '工具',
})
const groups = computed(() => entries.value.filter((v) => !v.page))
const rows = computed(() =>
  groups.value.flatMap((g) => [
    g,
    ...(closed.value.includes(g.id) ? [] : entries.value.filter((m) => m.parentId === g.id)),
  ]),
)
function page(item: MenuEntry) {
  return pages.value.find((p) => p.key === item.page)
}
function edit(m?: MenuEntry) {
  issue.value = ''
  form.value = m
    ? clone(m)
    : { id: 0, revision: 0, page: null, parentId: null, name: '', icon: '', visible: true, sort: 40 }
}
async function load() {
  busy.value = true
  error.value = ''
  try {
    const [all, catalog] = await Promise.all([system.menus(), system.catalog()])
    entries.value = all
    pages.value = catalog.pages
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
function fold(id: number) {
  closed.value = closed.value.includes(id) ? closed.value.filter((v) => v !== id) : [...closed.value, id]
}
async function save() {
  if (!form.value || saving.value) return
  saving.value = true
  try {
    await system.save('menus', form.value)
    form.value = undefined
    success(ui('导航已更新'))
    await Promise.all([load(), ws.loadAccess()])
  } catch (e) {
    issue.value = message(e)
  } finally {
    saving.value = false
  }
}
async function remove(m: MenuEntry) {
  if (!(await confirmAction(ui('确认删除空目录「') + m.name + '」？', ui('删除目录')))) return
  try {
    await system.remove('menus', m)
    await Promise.all([load(), ws.loadAccess()])
    success(ui('目录已删除'))
  } catch (e) {
    notifyError(e)
  }
}
onMounted(load)
</script>
<template>
  <div class="page sys-page">
    <div class="title-row">
      <div>
        <h1>{{ ui('菜单管理') }}</h1>
        <p>{{ ui('调整导航的分组、名称和顺序。隐藏菜单只影响导航，撤销访问请修改角色权限。') }}</p>
      </div>
      <button v-if="ws.can('system:menu:update')" class="primary" @click="edit()">
        <Plus />
        {{ ui('新增目录') }}
      </button>
    </div>
    <section class="panel">
      <div class="panel-head">
        <h2>
          {{ ui('导航结构') }}
          <small>{{ ui('{0} 个目录 · {1} 个页面', groups.length, pages.length) }}</small>
        </h2>
        <button class="flat" @click="closed = closed.length ? [] : groups.map((g) => g.id)">
          {{ closed.length ? ui('展开全部') : ui('收起全部') }}
        </button>
      </div>
      <Empty v-if="busy || error" :busy="busy" :error="error" :text="ui('暂时无法加载菜单')" />
      <div v-else class="scroll">
        <table>
          <thead>
            <tr>
              <th>{{ ui('目录 / 页面') }}</th>
              <th>{{ ui('路由') }}</th>
              <th>{{ ui('权限码') }}</th>
              <th>{{ ui('操作数') }}</th>
              <th>{{ ui('排序') }}</th>
              <th>{{ ui('导航') }}</th>
              <th>{{ ui('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="m in rows" :key="m.id" :class="{ 'group-row': !m.page }">
              <td>
                <button
                  v-if="!m.page"
                  class="flat"
                  :aria-expanded="!closed.includes(m.id)"
                  @click="fold(m.id)"
                >
                  <ChevronRight v-if="closed.includes(m.id)" />
                  <ChevronDown v-else />
                  <FolderClosed />
                  {{ m.name }}
                </button>
                <div v-else class="row sys-indent">
                  <PanelLeft class="muted" />
                  {{ m.name }}
                </div>
              </td>
              <td>{{ page(m)?.path || '—' }}</td>
              <td>
                <code>{{ page(m)?.permission || '—' }}</code>
              </td>
              <td>{{ page(m)?.actions?.length ?? '—' }}</td>
              <td>
                <span class="row muted">
                  <GripVertical />
                  {{ m.sort }}
                </span>
              </td>
              <td>
                <span class="sys-state" :class="{ off: !m.visible }">
                  {{ m.visible ? ui('显示') : ui('隐藏') }}
                </span>
              </td>
              <td>
                <div v-if="ws.can('system:menu:update')" class="actions">
                  <button class="flat" @click="edit(m)">
                    <PencilLine />
                    {{ ui('编辑') }}
                  </button>
                  <button v-if="!m.page" class="icon" :aria-label="ui('删除目录')" @click="remove(m)">
                    <Trash2 />
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
    <Modal v-if="form" :title="form.id ? ui('编辑菜单') : ui('新增目录')" @close="form = undefined">
      <form id="menu-form" class="stack" @submit.prevent="save">
        <label v-if="form.page">
          {{ ui('所属目录') }}
          <select v-model="form.parentId">
            <option v-for="g in groups" :key="g.id" :value="g.id">{{ g.name }}</option>
          </select>
        </label>
        <label>
          {{ ui('显示名称') }}
          <input v-model.trim="form.name" maxlength="24" required />
        </label>
        <label v-if="form.page">
          {{ ui('图标') }}
          <select v-model="form.icon">
            <option v-for="(name, key) in icons" :key="key" :value="key">{{ name }}</option>
          </select>
        </label>
        <div class="grid">
          <label>
            {{ ui('排序') }}
            <input v-model.number="form.sort" type="number" required min="0" max="9999" />
          </label>
          <label class="check">
            <input v-model="form.visible" type="checkbox" />
            {{ ui('在导航中显示') }}
          </label>
        </div>
        <p v-if="issue" class="alert bad" role="alert">{{ issue }}</p>
      </form>
      <template #footer>
        <button @click="form = undefined">{{ ui('取消') }}</button>
        <button class="primary" form="menu-form" :disabled="saving">{{ ui('保存菜单') }}</button>
      </template>
    </Modal>
  </div>
</template>
