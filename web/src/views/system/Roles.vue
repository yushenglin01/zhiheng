<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, computed, onMounted } from 'vue'
import { onBeforeRouteLeave, useRoute } from 'vue-router'
import {
  Plus,
  Search,
  ShieldCheck,
  Shield,
  Copy,
  LockKeyhole,
  Trash2,
  Save,
  UsersRound,
  Check,
  ChevronRight,
} from '@lucide/vue'
import {
  system,
  draftRole,
  scopes,
  departmentTree,
  clone,
  type Department,
  type RoleEntry,
  type Catalog,
} from '../../access'
import { useWorkspace } from '../../stores/workspace'
import { message, success, confirmAction, notifyError } from '../../api'
import { roles } from '../../utils'
import PermissionTree from '../../components/PermissionTree.vue'
import ResourceLimits from '../../components/ResourceLimits.vue'
import Empty from '../../components/Empty.vue'
const ws = useWorkspace(),
  route = useRoute()
const list = ref<RoleEntry[]>([]),
  depts = ref<Department[]>([]),
  catalog = ref<Catalog>()
const draft = ref(draftRole()),
  saved = ref(''),
  error = ref(''),
  issue = ref(''),
  busy = ref(true),
  submitting = ref(false),
  search = ref('')
const tabs = ['菜单与操作', '数据范围', '基本信息']
const tab = ref(0)
const filtered = computed(() =>
  list.value.filter((r) => (r.name + ' ' + r.code).toLowerCase().includes(search.value.toLowerCase())),
)
const dirty = computed(() => !!saved.value && saved.value !== JSON.stringify(draft.value))
const fixed = computed(
  () => draft.value.builtin || draft.value.delegable === false || !ws.can('system:role:grant'),
)
const basicFixed = computed(
  () =>
    draft.value.builtin ||
    draft.value.delegable === false ||
    !ws.can(draft.value.id ? 'system:role:update' : 'system:role:create'),
)
const tree = computed(() => departmentTree(depts.value.filter((d) => d.active)))
function set(v: RoleEntry) {
  draft.value = clone(v)
  saved.value = JSON.stringify(draft.value)
  issue.value = ''
}
async function leave() {
  return !dirty.value || (await confirmAction(ui('未保存的角色变更会丢失。'), ui('放弃变更')))
}
onBeforeRouteLeave(leave)
async function select(v: RoleEntry) {
  if ((v.id !== draft.value.id || !v.id) && (await leave())) {
    set(v)
    tab.value = v.id ? 0 : 2
  }
}
async function duplicate() {
  const v = draftRole()
  v.grant = clone(draft.value.grant)
  delete v.grant.code
  v.name = draft.value.name + '副本'
  if (v.grant.clearance === 'admin') v.grant.clearance = 'manager'
  await select(v)
}
async function load(id = Number(route.query.id) || 0) {
  busy.value = true
  try {
    const [r, d, c] = await Promise.all([system.roles(), system.departments(), system.catalog()])
    list.value = r
    depts.value = d
    catalog.value = c
    set(r.find((v) => v.id === id) ?? r[0] ?? draftRole())
    error.value = ''
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(() => load())
async function save() {
  if (submitting.value) return
  const v = clone(draft.value)
  if (!v.name || !/^[a-z][a-z0-9_-]{1,47}$/.test(v.code)) {
    tab.value = 2
    issue.value = ui('请填写角色名称和 2 至 48 位小写英文开头的编码。')
    return
  }
  if (v.grant.scope === 'selected' && !v.grant.departments?.length) {
    tab.value = 1
    issue.value = ui('请至少选择一个部门。')
    return
  }
  if (
    v.count &&
    !(await confirmAction(
      ui('授权或状态变更后，关联的 ') + v.count + ui(' 位用户需要重新登录。'),
      ui('保存角色'),
    ))
  )
    return
  submitting.value = true
  issue.value = ''
  try {
    const result = await system.save('roles', v)
    success(ui('角色已保存'))
    await load(result.id)
  } catch (e) {
    issue.value = message(e)
  } finally {
    submitting.value = false
  }
}
async function remove() {
  if (!(await confirmAction(ui('将删除未分配的角色「') + draft.value.name + '」。', ui('删除角色')))) return
  try {
    await system.remove('roles', draft.value)
    success(ui('角色已删除'))
    await load()
  } catch (e) {
    notifyError(e)
  }
}
</script>
<template>
  <div class="page sys-page">
    <div class="title-row">
      <div>
        <h1>{{ ui('角色管理') }}</h1>
        <p>{{ ui('分配页面与操作权限，为每个角色限定数据范围。') }}</p>
      </div>
      <button
        v-if="ws.can('system:role:create')"
        class="primary"
        :disabled="busy || submitting"
        @click="select(draftRole())"
      >
        <Plus />
        {{ ui('新建角色') }}
      </button>
    </div>
    <Empty v-if="busy || error" :error="error" :busy="busy" :text="ui('暂时无法读取角色')" />
    <div v-else-if="catalog" class="sys-layout">
      <section class="panel sys-directory">
        <div class="panel-head">
          <h2>
            {{ ui('角色') }}
            <small>{{ list.length }}</small>
          </h2>
        </div>
        <div class="dir-search">
          <label class="input-icon">
            <Search />
            <input v-model.trim="search" :aria-label="ui('搜索角色')" :placeholder="ui('搜索角色或编码')" />
          </label>
        </div>
        <div class="sys-dir-list">
          <button
            v-for="r in filtered"
            :key="r.id"
            :aria-pressed="r.id === draft.id"
            :disabled="submitting"
            class="dir-item"
            @click="select(r)"
          >
            <span class="sys-symbol">
              <ShieldCheck v-if="r.builtin" />
              <Shield v-else />
            </span>
            <span class="grow">
              <b>{{ r.name }}</b>
              <small>{{ r.active ? r.code : ui('已停用') }}</small>
            </span>
            <small>{{ r.count }}</small>
            <ChevronRight />
          </button>
          <p v-if="!filtered.length" class="muted pad">{{ ui('没有匹配的角色。') }}</p>
        </div>
      </section>
      <section class="panel sys-details">
        <header class="panel-head">
          <div class="row">
            <span class="sys-symbol large"><ShieldCheck /></span>
            <div class="stack tight">
              <div class="row wrap">
                <h2>{{ draft.name || ui('新建角色') }}</h2>
                <span v-if="draft.builtin" class="tag">
                  <LockKeyhole />
                  {{ ui('内置') }}
                </span>
                <span class="sys-state" :class="{ off: !draft.active }">
                  {{ draft.active ? ui('启用') : ui('停用') }}
                </span>
              </div>
              <small class="row wrap">
                <UsersRound />
                {{ ui('{0} 位用户', draft.count) }}
                <i class="sep"></i>
                {{ ui('{0} 项权限', draft.grant.codes.length) }}
                <i class="sep"></i>
                {{ scopes[draft.grant.scope] }}
              </small>
            </div>
          </div>
          <div class="actions">
            <button
              v-if="draft.id && ws.can('system:role:create') && ws.can('system:role:grant')"
              @click="duplicate"
            >
              <Copy />
              {{ ui('复制角色') }}
            </button>
            <button
              v-if="draft.id && !draft.builtin && ws.can('system:role:delete')"
              class="icon danger"
              :aria-label="ui('删除角色')"
              @click="remove"
            >
              <Trash2 />
            </button>
          </div>
        </header>
        <div class="sys-tabs">
          <button v-for="(t, i) in tabs" :key="t" :aria-pressed="tab === i" @click="tab = i">
            {{ ui(t) }}
          </button>
        </div>
        <div class="pad stack">
          <PermissionTree v-if="tab === 0" v-model="draft.grant.codes" :catalog="catalog" :readonly="fixed" />
          <template v-else-if="tab === 1">
            <div class="grid">
              <label>
                {{ ui('行级数据范围') }}
                <select
                  v-model="draft.grant.scope"
                  :disabled="fixed"
                  @change="draft.grant.departments = draft.grant.scope === 'selected' ? [] : null"
                >
                  <option v-for="(v, k) in scopes" :key="k" :value="k">{{ v }}</option>
                </select>
              </label>
              <label>
                {{ ui('字段可见级别') }}
                <select v-model="draft.grant.clearance" :disabled="fixed">
                  <option v-for="(v, k) in roles" :key="k" :value="k">{{ v }}</option>
                </select>
              </label>
            </div>
            <p v-if="draft.grant.scope === 'self'" class="alert">
              {{ ui('按登录账号匹配数据行。未设置本人账号列的数据源将拒绝访问。') }}
            </p>
            <p v-if="draft.grant.clearance === 'admin'" class="alert">
              {{ ui('允许访问管理员级别的字段和文档。系统管理功能须单独授权。') }}
            </p>
            <div
              v-if="draft.grant.scope === 'selected' && draft.grant.departments"
              class="sys-options sys-box pad"
            >
              <label v-for="d in tree" :key="d.id" class="check">
                <input v-model="draft.grant.departments" type="checkbox" :value="d.key" :disabled="fixed" />
                {{ d.name }}
              </label>
            </div>
            <hr />
            <ResourceLimits :model-value="draft.grant" :catalog="catalog" :readonly="fixed" />
          </template>
          <template v-else>
            <div class="grid">
              <label>
                {{ ui('角色名称') }}
                <input
                  v-model.trim="draft.name"
                  maxlength="48"
                  :disabled="basicFixed"
                  :placeholder="ui('如，渠道分析师')"
                />
              </label>
              <label>
                {{ ui('角色编码') }}
                <input
                  v-model.trim="draft.code"
                  maxlength="48"
                  :disabled="basicFixed || !!draft.id"
                  placeholder="channel_analyst"
                />
              </label>
            </div>
            <label>
              {{ ui('角色说明') }}
              <textarea
                v-model.trim="draft.note"
                maxlength="200"
                rows="3"
                :disabled="basicFixed"
                :placeholder="ui('描述这个角色适用的岗位及业务范围')"
              />
            </label>
            <label class="check">
              <input v-model="draft.active" type="checkbox" :disabled="basicFixed" />
              {{ ui('启用角色') }}
            </label>
          </template>
          <p v-if="issue" class="alert bad" role="alert">{{ issue }}</p>
        </div>
        <footer class="sys-savebar">
          <small v-if="draft.builtin" class="row">
            <LockKeyhole />
            {{ ui('内置角色受保护，可复制后调整授权') }}
          </small>
          <template v-else>
            <span class="row">
              <Check v-if="!dirty" />
              {{ dirty ? ui('有未保存的变更') : ui('暂无变更') }}
            </span>
            <div class="actions">
              <button :disabled="submitting || !dirty" @click="set(JSON.parse(saved))">
                {{ ui('重置') }}
              </button>
              <button
                v-if="!fixed || !basicFixed"
                class="primary"
                :disabled="submitting || !dirty"
                @click="save"
              >
                <Save />
                {{ submitting ? ui('正在保存') : ui('保存角色') }}
              </button>
            </div>
          </template>
        </footer>
      </section>
    </div>
  </div>
</template>
