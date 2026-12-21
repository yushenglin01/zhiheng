<script setup lang="ts">
import { ui, uiLabels } from '../i18n'

import { ref, onMounted, computed } from 'vue'
import {
  Plus,
  Building2,
  ChevronRight,
  ArrowLeft,
  UsersRound,
  Power,
  ArrowRightLeft,
  UserPlus,
  Pencil,
} from '@lucide/vue'
import { api, enterSpace, message, confirmAction, success } from '../api'
import { useWorkspace } from '../stores/workspace'
import Modal from './Modal.vue'
defineEmits<{ close: [] }>()
const seats = uiLabels({
  owner: '所有者',
  admin: '空间管理员',
  member: '成员',
  viewer: '只读成员',
  custom: '自定义角色',
})
type Seat = keyof typeof seats
interface Space {
  id: number
  name: string
  description: string
  ownerId: number
  revision: number
  enabled: boolean
  member: boolean
  seat?: Seat
}
interface Catalog {
  items: Space[]
  canCreate: boolean
  capacity: number
  reserved: number
}
interface Member {
  login: string
  name: string
  userId: number
  department: string
  seat: Seat
  roleIds: number[]
  active: boolean
}
interface Group {
  space: Space
  items: Member[]
  roles: { name: string; id: number }[]
  owner: boolean
}
const ws = useWorkspace()
const root = '/workspaces'
interface Retirement {
  checks: { name: string; count: number; blocking: boolean }[]
  revision: number
  ready: boolean
}
const retired = ref<Space[]>([]),
  check = ref<Retirement>(),
  ack = ref(false),
  typed = ref('')
async function inspectSpace(s: Space) {
  await run(async () => {
    selected.value = s
    check.value = undefined
    ack.value = false
    typed.value = ''
    const report = await api<Retirement>(root + '/' + s.id + '/retirement')
    if (report.revision !== s.revision) throw Error(ui('空间已变更，请重新打开。'))
    check.value = report
    mode.value = 'retire'
  })
}
async function removeSpace() {
  const s = selected.value
  if (!s || !check.value?.ready || !ack.value || typed.value !== s.name) return
  await run(async () => {
    await api(root + '/' + s.id, { name: typed.value, revision: s.revision, confirm: ack.value }, 'DELETE')
    await load()
    success(ui('空间已移至退役记录'))
  })
}
async function restore(s: Space) {
  if (
    !(await confirmAction(
      ui('将「') + s.name + ui('」恢复到已停用列表。复核成员与授权后需另行启用。'),
      ui('恢复空间'),
    ))
  )
    return
  await run(async () => {
    await api(root + '/' + s.id + '/recover', { name: s.name, revision: s.revision, confirm: true })
    await load()
    success(ui('空间已恢复，当前仍为停用状态'))
  })
}
const data = ref<Catalog>(),
  group = ref<Group>(),
  error = ref(''),
  busy = ref(false),
  mode = ref('list'),
  selected = ref<Space>()
const name = ref(''),
  description = ref(''),
  login = ref(''),
  role = ref<Seat>('member'),
  roleIds = ref<number[]>([])
const editing = ref(false)
const current = computed(() => ws.user?.spaceId ?? 0)
const roles = computed(() =>
  Object.entries(seats).filter(
    ([k]) => k !== 'owner' && (group.value?.owner || !['admin', 'custom'].includes(k)),
  ),
)
function path() {
  return root + '/' + group.value?.space.id
}
async function run(fn: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await fn()
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
async function load() {
  const [active, removed] = await Promise.all([api<Catalog>(root), api<Catalog>(root + '?retired=1')])
  data.value = active
  retired.value = removed.items
  mode.value = 'list'
  group.value = undefined
}
onMounted(() => run(load))
async function choose(id: number) {
  if (id === current.value) return
  await run(async () => {
    if (id && !data.value?.items.some((s) => s.id === id && s.member && s.enabled))
      throw Error(ui('工作空间不可用'))
    enterSpace(id)
  })
}
function edit(s?: Space) {
  name.value = s?.name || ''
  description.value = s?.description || ''
  selected.value = s
  mode.value = 'edit'
  error.value = ''
}
async function save() {
  await run(async () => {
    const s = selected.value
    const v = await api<Space>(
      root + (s ? '/' + s.id : ''),
      { name: name.value.trim(), description: description.value.trim(), revision: s?.revision || 0 },
      s ? 'PUT' : 'POST',
    )
    await load()
    success(s ? ui('已更新工作空间') : ui('已创建工作空间'))
    if (s?.id === current.value && ws.user) ws.user.spaceName = v.name
  })
}
async function show(id: number) {
  group.value = await api<Group>(root + '/' + id)
  mode.value = 'members'
  login.value = ''
  role.value = 'member'
  roleIds.value = []
  editing.value = false
}
async function status(v: Space) {
  if (
    !(await confirmAction(
      v.enabled
        ? ui('停用会阻止成员访问并使此前授权版本失效。保留数据，恢复后可重新进入。')
        : ui('恢复成员访问与后台处理。'),
      v.enabled ? ui('停用空间') : ui('启用空间'),
    ))
  )
    return
  await run(async () => {
    await api(root + '/' + v.id + '/status', { revision: v.revision, enabled: !v.enabled })
    if (v.id === current.value) enterSpace(0)
    else await load()
  })
}
function editMember(m?: Member) {
  editing.value = !!m
  login.value = m?.login || ''
  role.value = m?.seat || 'member'
  roleIds.value = m?.roleIds.slice() || []
  error.value = ''
  mode.value = 'assign'
}
async function update(m?: Member) {
  if (m && !(await confirmAction(ui('将收回该成员在本空间的访问权限。'), ui('移除成员')))) return
  if (
    !m &&
    ['custom', 'admin'].includes(role.value) &&
    !(await confirmAction(ui('请确认该成员应获得所选角色的数据和管理权限。'), ui('确认授权')))
  )
    return
  await run(async () => {
    const s = group.value!.space
    await api(path() + '/seat', {
      revision: s.revision,
      login: m?.login || login.value.trim(),
      seat: m ? 'remove' : role.value,
      roleIds: !m && role.value === 'custom' ? roleIds.value : [],
    })
    await show(s.id)
    success(m ? ui('已移除成员') : ui('已更新成员权限'))
  })
}
async function transfer(m: Member) {
  if (
    !(await confirmAction(
      ui('将「') +
        group.value?.space.name +
        ui('」转交给 ') +
        m.name +
        ui('。原所有者将保留空间管理员权限。'),
      ui('转移所有权'),
    ))
  )
    return
  await run(async () => {
    await api(path() + '/transfer', { revision: group.value!.space.revision, userId: m.userId })
    await load()
  })
}
function back() {
  error.value = ''
  if (mode.value === 'assign') mode.value = 'members'
  else void run(load)
}
</script>
<template>
  <Modal :title="ui('工作空间')" wide @close="$emit('close')">
    <div class="stack">
      <div v-if="error" class="alert bad" role="alert">{{ error }}</div>
      <template v-if="mode === 'list'">
        <div class="spread wrap">
          <small>{{ ui('切换空间会重新打开工作台，未保存的编辑将丢失。') }}</small>
          <button
            v-if="data?.canCreate"
            class="primary"
            :disabled="busy || data.items.length + data.reserved >= data.capacity"
            @click="edit()"
          >
            <Plus />
            {{ ui('新建空间') }}
          </button>
        </div>
        <div class="space" :class="{ selected: !current }">
          <span class="sys-symbol"><Building2 /></span>
          <div class="desc">
            <b>{{ ui('默认空间') }}</b>
            <small>{{ ui('原有业务数据与全局账号管理') }}</small>
          </div>
          <span v-if="!current" class="tag positive">{{ ui('当前空间') }}</span>
          <button v-else class="flat" @click="choose(0)">
            {{ ui('进入默认空间') }}
            <ChevronRight />
          </button>
        </div>
        <article class="space" :class="{ selected: current === s.id }" v-for="s in data?.items" :key="s.id">
          <span class="sys-symbol"><Building2 /></span>
          <div class="desc">
            <div class="row wrap">
              <b>{{ s.name }}</b>
              <span class="tag" v-if="s.seat">{{ seats[s.seat] }}</span>
              <span v-if="!s.enabled" class="tag warn">{{ ui('已停用') }}</span>
            </div>
            <small>#{{ s.id }} {{ s.description }}</small>
          </div>
          <div class="row wrap">
            <template v-if="data?.canCreate || s.seat === 'admin' || s.seat === 'owner'">
              <button
                class="icon"
                v-if="s.enabled"
                :aria-label="ui('编辑空间')"
                :title="ui('编辑空间')"
                @click="edit(s)"
              >
                <Pencil />
              </button>
              <button
                class="icon"
                v-if="s.enabled"
                :aria-label="ui('管理成员')"
                :title="ui('管理成员')"
                @click="run(() => show(s.id))"
              >
                <UsersRound />
              </button>
              <button v-if="s.seat === 'owner'" :disabled="busy" class="flat" @click="inspectSpace(s)">
                {{ s.enabled ? ui('检查依赖') : ui('删除空间') }}
              </button>
              <button
                v-if="data?.canCreate || s.seat === 'owner'"
                class="icon"
                :aria-label="s.enabled ? ui('停用') : ui('启用')"
                :title="s.enabled ? ui('停用') : ui('启用')"
                @click="status(s)"
              >
                <Power />
              </button>
            </template>
            <span v-if="current === s.id" class="tag positive">{{ ui('当前空间') }}</span>
            <button v-else-if="s.enabled && s.member" class="flat" :disabled="busy" @click="choose(s.id)">
              {{ ui('进入空间') }}
              <ChevronRight />
            </button>
          </div>
        </article>
        <small v-if="data?.canCreate">
          {{
            ui(
              '独立空间 {0} / {1} · 退役保留 {2} 个编号。',
              data.items.length + data.reserved,
              data.capacity,
              data.reserved,
            )
          }}
        </small>
        <details v-if="retired.length">
          <summary>{{ ui('我的退役记录 · {0}', retired.length) }}</summary>
          <div class="space" v-for="s in retired" :key="s.id">
            <Building2 />
            <strong>{{ s.name }}</strong>
            <button :disabled="busy" @click="restore(s)">{{ ui('恢复空间') }}</button>
          </div>
        </details>
      </template>
      <template v-else-if="mode === 'retire' && selected && check">
        <div class="row wrap">
          <button :aria-label="ui('返回')" class="icon" @click="back" :disabled="busy"><ArrowLeft /></button>
          <h3>{{ ui('{0} · 退役检查', selected.name) }}</h3>
        </div>
        <div class="alert" v-if="!check.ready">
          {{ ui('请先在启用状态下迁移知识库或处理其他依赖，再停用空间并重新检查。') }}
        </div>
        <div class="spread" v-for="row in check.checks" :key="row.name">
          <span>{{ row.name }} · {{ row.count }}</span>
          <span class="tag" :class="{ warn: row.blocking }">
            {{ row.blocking ? ui('需处理') : ui('保留') }}
          </span>
        </div>
        <template v-if="check.ready">
          <p>
            {{
              ui('删除后从工作空间列表移除，成员无法访问。仅所有者可从退役记录恢复。数据、名称和编号保留。')
            }}
          </p>
          <label>
            {{ ui('输入完整空间名称') }}
            <input v-model="typed" autocomplete="off" :placeholder="selected.name" />
          </label>
          <label class="tick">
            <input type="checkbox" v-model="ack" />
            {{ ui('确认将此空间移出列表，保留所有业务数据') }}
          </label>
          <button class="danger" @click="removeSpace" :disabled="busy || typed !== selected.name || !ack">
            {{ ui('确认删除空间') }}
          </button>
        </template>
        <button v-else :disabled="busy" @click="inspectSpace(selected)">{{ ui('重新检查') }}</button>
      </template>
      <template v-else>
        <div class="spread wrap">
          <div class="row">
            <button class="icon" :aria-label="ui('返回')" :disabled="busy" @click="back">
              <ArrowLeft />
            </button>
            <h3>{{ mode === 'edit' ? (selected ? ui('编辑空间') : ui('新建空间')) : group?.space.name }}</h3>
          </div>
          <button class="primary" v-if="mode === 'members'" @click="editMember()">
            <UserPlus />
            {{ ui('添加成员') }}
          </button>
        </div>
        <form class="stack" v-if="mode === 'edit'" @submit.prevent="save">
          <label>
            {{ ui('空间名称') }}
            <input v-model.trim="name" maxlength="48" required :placeholder="ui('例如，零售运营')" />
          </label>
          <label>
            {{ ui('用途说明') }}
            <textarea v-model.trim="description" maxlength="200" rows="3" :placeholder="ui('可选')" />
          </label>
          <p v-if="!selected" class="muted">
            {{ ui('新空间保留内置员工和技能。数据源、知识、会话与项目需在空间内单独建立。') }}
          </p>
          <div class="actions">
            <button type="submit" class="primary" :disabled="busy || !name">
              {{ selected ? ui('保存修改') : ui('创建空间') }}
            </button>
          </div>
        </form>
        <template v-else-if="mode === 'members' && group">
          <article class="space" v-for="m in group.items" :key="m.userId">
            <div class="desc">
              <b>{{ m.name }} · {{ m.login }}</b>
              <small>{{ m.department }} {{ m.active ? '' : ui(' · 账号停用') }}</small>
            </div>
            <span class="tag">{{ seats[m.seat] }}</span>
            <div
              class="row wrap"
              v-if="
                m.userId !== ws.user?.id &&
                m.seat !== 'owner' &&
                (group.owner || !['admin', 'custom'].includes(m.seat))
              "
            >
              <button v-if="m.active" class="flat" @click="editMember(m)">{{ ui('调整身份') }}</button>
              <button
                v-if="group.owner && m.active"
                class="icon"
                :title="ui('转移所有权')"
                :aria-label="ui('转移所有权')"
                @click="transfer(m)"
              >
                <ArrowRightLeft />
              </button>
              <button class="flat" @click="update(m)">{{ ui('移除') }}</button>
            </div>
          </article>
        </template>
        <form v-else-if="group" class="stack" @submit.prevent="update()">
          <label>
            {{ ui('平台登录名') }}
            <input
              v-model.trim="login"
              required
              maxlength="48"
              :placeholder="ui('填写已有账号的登录名')"
              :disabled="editing"
            />
          </label>
          <label>
            {{ ui('空间身份') }}
            <select v-model="role">
              <option v-for="[k, v] in roles" :key="k" :value="k">{{ v }}</option>
            </select>
          </label>
          <div v-if="role === 'custom'" class="row wrap">
            <label class="check" v-for="v in group.roles" :key="v.id">
              <input type="checkbox" v-model="roleIds" :value="v.id" />
              {{ v.name }}
            </label>
            <small v-if="!group.roles.length">{{ ui('请先在本空间的角色管理中新建角色。') }}</small>
          </div>
          <small>
            {{
              role === 'viewer'
                ? ui('可看本部门数据、问数、检索知识和个人对话。')
                : role === 'member'
                  ? ui('包含本部门日常协作、知识维护和个人规划。')
                  : role === 'admin'
                    ? ui('可管理本空间的所有业务资源，不能更改全局账号。')
                    : ui('按所选角色的页面、操作及数据范围授权。')
            }}
          </small>
          <div class="actions">
            <button class="primary" :disabled="busy || !login || (role === 'custom' && !roleIds.length)">
              {{ ui('保存成员') }}
            </button>
          </div>
        </form>
      </template>
    </div>
  </Modal>
</template>
<style scoped>
.space {
  display: flex;
  align-items: center;
  gap: 15px;
  padding: 16px;
  border-radius: 12px;
  border: 1px solid var(--line);
}
.space.selected {
  background: var(--lavender, #f6f7ff);
  border-color: var(--stroke, #dce1ff);
}
.desc {
  min-width: 0;
  flex: 1;
  display: grid;
  gap: 5px;
  overflow-wrap: anywhere;
}
.space .icon {
  padding: 4px;
}
.space .row {
  gap: 5px;
}
@media (max-width: 650px) {
  .space {
    flex-wrap: wrap;
    gap: 10px;
  }
  .space .desc {
    min-width: 60%;
  }
  .space > .row {
    width: 100%;
    justify-content: flex-end;
  }
}
</style>
