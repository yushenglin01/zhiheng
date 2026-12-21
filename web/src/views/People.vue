<script setup lang="ts">
import { ui } from '../i18n'

import { computed, onMounted, ref, watch } from 'vue'
import {
  Search,
  UsersRound,
  UserPlus,
  Building2,
  ChevronLeft,
  ChevronRight,
  PencilLine,
  Archive,
  RotateCcw,
  KeyRound,
  RefreshCw,
  ShieldCheck,
} from '@lucide/vue'
import { useWorkspace } from '../stores/workspace'
import { confirmAction, success, message, notifyError } from '../api'
import {
  clone,
  system,
  emptyLimits,
  departmentTree,
  type Catalog,
  type Department,
  type Position,
  type Member,
  type RoleEntry,
} from '../access'
import Empty from '../components/Empty.vue'
import Modal from '../components/Modal.vue'
import ResourceLimits from '../components/ResourceLimits.vue'
const ws = useWorkspace()
const roles = ref<RoleEntry[]>([]),
  depts = ref<Department[]>([]),
  positions = ref<Position[]>([]),
  catalog = ref<Catalog>(),
  users = ref<Member[]>([])
const busy = ref(true),
  saving = ref(false),
  error = ref(''),
  issue = ref(''),
  query = ref(''),
  dept = ref(''),
  role = ref(0),
  state = ref('current'),
  page = ref(1),
  tab = ref(0)
const grant = computed(() => ws.can('system:user:grant'))
const form = ref<Member & { password: string }>()
const org = computed(() => departmentTree(depts.value))
const count = (key: string) => users.value.filter((u) => !u.archived && (!key || u.department === key)).length
const byKey = (key: string) => depts.value.find((d) => d.key === key)?.name ?? key
const names = (ids: number[], list: RoleEntry[] | Position[]) =>
  list.filter((r) => ids.includes(r.id)).map((r) => r.name)
const filtered = computed(() =>
  users.value.filter(
    (u) =>
      (state.value === 'archived'
        ? u.archived
        : !u.archived && (state.value === 'current' || (state.value === 'active' ? u.active : !u.active))) &&
      (!dept.value || u.department === dept.value) &&
      (!role.value || u.roleIds.includes(role.value)) &&
      [u.name, u.login, u.department, byKey(u.department), ...names(u.positionIds, positions.value)]
        .join(' ')
        .toLowerCase()
        .includes(query.value.toLowerCase()),
  ),
)
const pages = computed(() => Math.max(1, Math.ceil(filtered.value.length / 12)))
watch([dept, query, role, state], () => (page.value = 1))
const tabs = ['账号资料', '角色与岗位', '个人限制']
function protectedUser(u: Member) {
  return (
    (!!u.id &&
      !ws.admin &&
      (u.sso ||
        u.department !== ws.user?.department ||
        roles.value.some((role) => u.roleIds.includes(role.id) && !role.delegable))) ||
    u.id === ws.user?.id ||
    (!!ws.info?.demo && ['admin', 'lin', 'chen', 'zhou'].includes(u.login))
  )
}
function edit(u?: Member, t = 0) {
  tab.value = t
  issue.value = ''
  form.value = u
    ? { ...clone(u), password: '' }
    : {
        id: 0,
        login: '',
        name: '',
        role: 'member',
        active: true,
        mustChange: true,
        sso: false,
        provider: ws.info?.providers?.[0]?.code,
        revision: 0,
        department: dept.value || ws.user?.department || '',
        password: '',
        roleIds: roles.value.filter((v) => v.code === 'member' && v.delegable).map((v) => v.id),
        positionIds: [],
        archived: false,
        limits: emptyLimits(),
      }
}
async function load() {
  busy.value = true
  error.value = ''
  try {
    const [u, r, d, p, c] = await Promise.all([
      system.users(),
      system.roles(),
      system.departments(),
      system.positions(),
      system.catalog(),
    ])
    users.value = u
    ws.members = u
    roles.value = r
    depts.value = d
    positions.value = p
    catalog.value = c
    page.value = Math.min(page.value, pages.value)
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(load)
async function save() {
  const u = form.value
  if (!u || saving.value) return
  issue.value = ''
  if (!u.login || !u.name || !u.department || (!u.id && (u.sso ? !u.subject : !u.password))) {
    tab.value = 0
    issue.value = ui('请完整填写姓名、登录账号、部门和登录凭据。')
    return
  }
  if (!u.roleIds.length) {
    issue.value = ui('请至少勾选一个角色。')
    tab.value = 1
    return
  }
  saving.value = true
  try {
    await system.save('users', {
      id: u.id,
      login: u.login,
      name: u.name,
      department: u.department,
      active: u.active,
      revision: u.revision,
      roleIds: u.roleIds,
      positionIds: u.positionIds,
      limits: u.limits,
      password: u.sso ? '' : u.password,
      subject: u.sso ? u.subject : '',
      provider: u.sso ? u.provider : undefined,
    })
    success(u.id ? ui('已保存用户，原会话已失效') : ui('已创建用户'))
    form.value = undefined
    await load()
  } catch (e) {
    issue.value = message(e)
  } finally {
    saving.value = false
  }
}
async function archive(u: Member) {
  const label = u.archived ? '恢复用户' : '归档用户'
  if (
    !(await confirmAction(
      u.archived
        ? ui('恢复「') + u.name + ui('」后仍为停用状态，请核对权限后单独启用。')
        : ui('归档「') + u.name + ui('」后将立即停用账号，保留业务记录和历史审计。'),
      label,
    ))
  )
    return
  try {
    await system.archive(u)
    success(label + ui('成功'))
    await load()
  } catch (e) {
    notifyError(e)
  }
}
function chooseRole(r: RoleEntry) {
  const f = form.value
  if (!f) return
  const admin = roles.value.find((item) => item.code === 'admin')?.id
  if (f.roleIds.includes(r.id)) {
    f.roleIds = f.roleIds.filter((id) => id !== r.id)
    return
  }
  if (r.code === 'admin') {
    f.roleIds = [r.id]
    f.limits = emptyLimits()
  } else f.roleIds = [...f.roleIds.filter((id) => id !== admin), r.id]
}
const root = computed(() => roles.value.some((r) => r.code === 'admin' && form.value?.roleIds.includes(r.id)))
</script>
<template>
  <div class="page sys-page">
    <div class="title-row">
      <div>
        <h1>{{ ui('用户管理') }}</h1>
        <p>{{ ui('按部门查看成员，管理账号、角色和岗位。') }}</p>
      </div>
      <div class="actions">
        <button class="icon" :aria-label="ui('刷新用户')" :disabled="busy" @click="load">
          <RefreshCw :class="{ spin: busy }" />
        </button>
        <button v-if="ws.can('system:user:create')" class="primary" :disabled="busy" @click="edit()">
          <UserPlus />
          {{ ui('新增用户') }}
        </button>
      </div>
    </div>
    <Empty v-if="error" :error="error" :text="ui('加载失败')" />
    <div v-else class="sys-layout users-layout">
      <section class="panel sys-directory">
        <div class="panel-head">
          <h2>{{ ui('组织架构') }}</h2>
          <RouterLink v-if="ws.can('system:department:view')" to="/departments">{{ ui('管理') }}</RouterLink>
        </div>
        <div class="sys-dir-list">
          <button class="dir-item" :aria-pressed="!dept" @click="dept = ''">
            <UsersRound />
            <b class="grow">{{ ui('全部成员') }}</b>
            <small>{{ count('') }}</small>
          </button>
          <button
            v-for="d in org"
            :key="d.id"
            :style="{ paddingLeft: 14 + Math.min(d.depth, 6) * 15 + 'px' }"
            class="dir-item"
            :aria-pressed="dept === d.key"
            @click="dept = d.key"
          >
            <Building2 />
            <span class="grow">{{ d.name }}</span>
            <small>{{ count(d.key) }}</small>
          </button>
        </div>
      </section>
      <section class="panel sys-details">
        <div class="panel-head">
          <h2>
            {{ dept ? byKey(dept) : ui('用户列表') }}
            <small>{{ ui('{0} 人', filtered.length) }}</small>
          </h2>
          <div class="filters">
            <label class="input-icon">
              <Search />
              <input
                v-model.trim="query"
                :aria-label="ui('搜索成员')"
                :placeholder="ui('姓名、账号或岗位')"
              />
            </label>
            <select v-model="role" :aria-label="ui('角色筛选')">
              <option :value="0">{{ ui('全部角色') }}</option>
              <option v-for="v in roles" :key="v.id" :value="v.id">{{ v.name }}</option>
            </select>
            <select v-model="state" :aria-label="ui('状态筛选')">
              <option value="current">{{ ui('全部状态') }}</option>
              <option value="active">{{ ui('已启用') }}</option>
              <option value="inactive">{{ ui('已停用') }}</option>
              <option value="archived">{{ ui('已归档') }}</option>
            </select>
          </div>
        </div>
        <Empty v-if="busy || !filtered.length" :text="ui('没有符合条件的用户')" :busy="busy" />
        <div v-else class="scroll">
          <table>
            <thead>
              <tr>
                <th>{{ ui('用户 / 登录账号') }}</th>
                <th>{{ ui('部门 / 岗位') }}</th>
                <th>{{ ui('角色') }}</th>
                <th>{{ ui('状态') }}</th>
                <th>{{ ui('操作') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="u in filtered.slice((page - 1) * 12, page * 12)" :key="u.id">
                <td>
                  <div class="row">
                    <span class="sys-symbol" :class="'tone-' + (u.id % 4)">{{ u.name[0] }}</span>
                    <div class="stack tight">
                      <b>{{ u.name }}</b>
                      <small>{{ u.login }}{{ u.sso ? ' · SSO' : '' }}</small>
                    </div>
                  </div>
                </td>
                <td>
                  {{ byKey(u.department) }}
                  <small class="sys-code">{{ names(u.positionIds, positions).join('、') || '—' }}</small>
                </td>
                <td class="wrap-cell">
                  <div class="row wrap tight">
                    <span v-for="n in names(u.roleIds, roles)" :key="n" class="tag">{{ n }}</span>
                  </div>
                </td>
                <td>
                  <span class="sys-state" :class="{ off: !u.active, waiting: u.active && u.mustChange }">
                    {{
                      u.archived
                        ? ui('已归档')
                        : !u.active
                          ? ui('已停用')
                          : u.mustChange
                            ? ui('待改密')
                            : ui('已启用')
                    }}
                  </span>
                </td>
                <td>
                  <div class="row tight">
                    <button class="flat" @click="edit(u)">
                      <PencilLine v-if="!protectedUser(u) && !u.archived" />
                      {{ protectedUser(u) || u.archived ? ui('查看') : ui('编辑') }}
                    </button>
                    <RouterLink
                      v-if="ws.can('system:policy:preview') && !u.archived"
                      class="icon"
                      :to="'/policies?user=' + u.id"
                      :title="ui('查看有效权限')"
                      :aria-label="ui('查看有效权限')"
                    >
                      <ShieldCheck />
                    </RouterLink>
                    <button
                      v-if="ws.can('system:user:delete') && !protectedUser(u) && u.role !== 'admin'"
                      class="icon"
                      :aria-label="u.archived ? ui('恢复用户') : ui('归档用户')"
                      :title="u.archived ? ui('恢复用户') : ui('归档用户')"
                      @click="archive(u)"
                    >
                      <RotateCcw v-if="u.archived" />
                      <Archive v-else />
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="panel-head">
          <small>{{ ui('共 {0} 人', filtered.length) }}</small>
          <div class="row">
            <button class="icon" :disabled="page === 1" :aria-label="ui('上一页')" @click="page--">
              <ChevronLeft />
            </button>
            {{ page }} / {{ pages }}
            <button class="icon" :disabled="page >= pages" :aria-label="ui('下一页')" @click="page++">
              <ChevronRight />
            </button>
          </div>
        </div>
      </section>
    </div>
    <Modal
      v-if="form"
      :title="
        !form.id ? ui('新增用户') : protectedUser(form) || form.archived ? ui('用户详情') : ui('编辑用户')
      "
      wide
      @close="form = undefined"
    >
      <div class="stack">
        <div class="sys-tabs">
          <button v-for="(name, i) in tabs" :key="name" :aria-pressed="tab === i" @click="tab = i">
            {{ ui(name) }}
          </button>
        </div>
        <fieldset class="sys-form" :disabled="protectedUser(form) || form.archived || saving">
          <div v-if="tab === 0" class="stack">
            <div class="grid">
              <label>
                {{ ui('姓名') }}
                <input
                  v-model.trim="form.name"
                  maxlength="48"
                  :placeholder="ui('请输入姓名')"
                  :disabled="!!form.id && !ws.can('system:user:update')"
                />
              </label>
              <label>
                {{ ui('登录账号') }}
                <input
                  v-model.trim="form.login"
                  autocomplete="off"
                  maxlength="48"
                  :placeholder="ui('小写英文、数字及 ._-')"
                  :disabled="!!form.id"
                />
              </label>
              <label>
                {{ ui('所属部门') }}
                <select v-model="form.department" :disabled="!grant">
                  <option disabled value="">{{ ui('请选择') }}</option>
                  <option
                    v-for="d in org"
                    :key="d.id"
                    :value="d.key"
                    :disabled="!d.active || (!ws.admin && d.key !== ws.user?.department)"
                  >
                    {{ '— '.repeat(d.depth) + d.name }}
                  </option>
                </select>
              </label>
              <label>
                {{ ui('登录方式') }}
                <select v-model="form.sso" :disabled="!!form.id || !ws.info?.oidc || !ws.admin">
                  <option :value="false">{{ ui('本地账号') }}</option>
                  <option :value="true">{{ ui('企业单点登录') }}</option>
                </select>
              </label>
            </div>
            <label v-if="form.sso && ws.admin">
              {{ ui('身份源') }}
              <select v-model="form.provider" :disabled="!!form.id">
                <option v-for="p in ws.info?.providers" :key="p.code" :value="p.code">{{ p.name }}</option>
                <option v-if="form.id && !form.provider" value="">{{ ui('已停用的身份源') }}</option>
              </select>
            </label>
            <label v-if="form.sso && ws.admin">
              {{ ui('企业身份标识') }}
              <input v-model.trim="form.subject" :disabled="!!form.id" maxlength="255" />
            </label>
            <label v-else-if="!form.sso && (!form.id || ws.can('system:user:reset'))">
              <span class="row">
                <KeyRound />
                {{ form.id ? ui('重置密码') : ui('初始密码') }}
              </span>
              <input
                v-model="form.password"
                type="password"
                autocomplete="new-password"
                :placeholder="form.id ? ui('留空则保持原密码') : ui('首次登录需修改密码，12 至 72 字节')"
              />
            </label>
            <label class="check">
              <input
                v-model="form.active"
                type="checkbox"
                :disabled="!!form.id && !ws.can('system:user:status')"
              />
              {{ ui('启用账号') }}
            </label>
          </div>
          <div v-else-if="tab === 1" class="stack">
            <h3>
              {{ ui('角色') }}
              <small>{{ ui('可分配多个角色') }}</small>
            </h3>
            <div class="sys-options">
              <label v-for="r in roles" :key="r.id" class="check sys-choice" :title="r.note">
                <input
                  type="checkbox"
                  :checked="form.roleIds.includes(r.id)"
                  :disabled="!grant || !r.delegable || (!r.active && !form.roleIds.includes(r.id))"
                  @change="chooseRole(r)"
                />
                {{ r.name }}
                <small v-if="!r.active">{{ ui('已停用') }}</small>
              </label>
            </div>
            <div v-if="root" class="alert bad">{{ ui('平台管理员拥有所有业务数据与系统管理权限。') }}</div>
            <hr />
            <h3>
              {{ ui('岗位') }}
              <small>{{ ui('岗位用于组织归属，不额外授予操作权限') }}</small>
            </h3>
            <div class="sys-options">
              <label v-for="v in positions" :key="v.id" class="check">
                <input
                  v-model="form.positionIds"
                  :value="v.id"
                  type="checkbox"
                  :disabled="!v.active || (!!form.id && !ws.can('system:user:update'))"
                />
                {{ v.name }}
              </label>
            </div>
            <small v-if="!positions.length">{{ ui('还没有岗位，可在岗位管理中创建。') }}</small>
          </div>
          <p v-else-if="root" class="alert">
            {{ ui('平台管理员拥有全局权限。如需限定范围，请选择其他角色。') }}
          </p>
          <ResourceLimits
            v-else-if="catalog"
            :model-value="form.limits"
            :catalog="catalog"
            personal
            :readonly="!grant"
          />
        </fieldset>
      </div>
      <template #footer>
        <div v-if="issue" class="alert bad" role="alert">{{ issue }}</div>
        <small class="grow">
          {{
            protectedUser(form)
              ? ui('受保护账号，仅可查看')
              : form.id
                ? ui('保存后该用户需要重新登录')
                : ui('首次登录前请确认角色和可见数据')
          }}
        </small>
        <button @click="form = undefined">{{ ui('关闭') }}</button>
        <button
          v-if="
            !protectedUser(form) &&
            !form.archived &&
            ws.can(
              'system:user:create',
              'system:user:update',
              'system:user:grant',
              'system:user:status',
              'system:user:reset',
            )
          "
          class="primary"
          :disabled="saving"
          @click="save"
        >
          {{ saving ? ui('正在保存') : ui('保存用户') }}
        </button>
      </template>
    </Modal>
  </div>
</template>
