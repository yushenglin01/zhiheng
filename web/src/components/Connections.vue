<script setup lang="ts">
import { ui, uiLabels } from '../i18n'

import { computed, onMounted, ref } from 'vue'
import { Plus, KeyRound, ShieldCheck, PlugZap } from '@lucide/vue'
import { api, message, success } from '../api'
import { useWorkspace } from '../stores/workspace'
import { databaseNames, type DatabaseKind } from '../types'
import Modal from './Modal.vue'

type Target = { engine?: DatabaseKind; host: string; port: number; database: string; allowPlaintext: boolean }
type Row = {
  id: number
  alias: string
  name: string
  target: string
  login: string
  revision: number
  active: boolean
  registered: boolean
}
type Action = 'create' | 'rotate' | 'enable' | 'disable'
const titles: Record<Action, string> = uiLabels({
  create: '登记只读连接',
  rotate: '轮换连接密码',
  enable: '重新启用',
  disable: '停用连接',
})
const ws = useWorkspace()
const emit = defineEmits<{ close: [] }>()
const rows = ref<Row[]>([]),
  targets = ref<Record<string, Target>>({}),
  busy = ref(false),
  error = ref('')
const editing = ref<Action>(),
  current = ref<Row>()
const name = ref(''),
  login = ref(''),
  target = ref(''),
  password = ref('')
const dest = computed(() => targets.value[target.value])
const configured = computed(() => ws.aliases.filter((x) => !x.key.startsWith('@')))
async function load() {
  const res = await api<{ items: Row[]; targets: Record<string, Target> | null }>('/connections')
  rows.value = res.items
  targets.value = res.targets ?? {}
}
onMounted(async () => {
  busy.value = true
  try {
    await load()
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
})
function open(action?: Action, item?: Row) {
  if (busy.value) return
  editing.value = action
  current.value = item
  error.value = ''
  name.value = item?.name || ''
  target.value = item?.target || Object.keys(targets.value)[0] || ''
  login.value = item?.login || ''
  password.value = ''
}
function close() {
  if (busy.value) return
  password.value = ''
  emit('close')
}
async function save() {
  const mode = editing.value
  if (!mode || busy.value) return
  error.value = ''
  busy.value = true
  try {
    const item = current.value
    if (item)
      await api(
        '/connections/' + item.id,
        { revision: item.revision, active: mode !== 'disable', password: password.value },
        'PUT',
      )
    else
      await api('/connections', {
        name: name.value,
        login: login.value,
        target: target.value,
        password: password.value,
      })
    success(mode === 'disable' ? ui('已停用，已发布的快照仍可查询') : ui('只读连接已校验并保存'))
    editing.value = undefined
    await Promise.all([load(), ws.loadSources()])
  } catch (e) {
    error.value = message(e)
  } finally {
    password.value = ''
    busy.value = false
  }
}
</script>
<template>
  <Modal :title="editing ? titles[editing] : ui('内网数据库连接管理')" :wide="!editing" @close="close">
    <div class="stack" v-if="!editing">
      <div class="spread wrap">
        <p class="text-muted">{{ ui('仅支持运维已批准的内网数据库，使用专用只读账号。') }}</p>
        <button
          class="primary"
          :disabled="busy || !Object.keys(targets).length"
          v-if="ws.can('data:connection:create')"
          @click="open('create')"
        >
          <Plus />
          {{ ui('登记连接') }}
        </button>
      </div>
      <div v-if="!busy && !Object.keys(targets).length" class="alert">
        {{
          ui(
            '尚未批准目标。请由运维在 secrets/services.json 配置 databaseTargets，原有 postgresTargets 可继续使用。',
          )
        }}
      </div>
      <div v-if="rows.length || configured.length" class="scroll">
        <table>
          <thead>
            <tr>
              <th>{{ ui('连接名称') }}</th>
              <th>{{ ui('数据库目标') }}</th>
              <th>{{ ui('状态') }}</th>
              <th>{{ ui('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in rows" :key="row.alias">
              <td>
                {{ row.name }}
                <br />
                <small>{{ row.login }}</small>
              </td>
              <td>
                {{ row.target }}
                <small v-if="targets[row.target]">
                  · {{ databaseNames[targets[row.target].engine || 'postgres'] }}
                </small>
              </td>
              <td>
                <span :class="['tag', row.registered && row.active ? 'positive' : 'warn']">
                  {{ !row.registered ? ui('目标变更') : row.active ? ui('可用') : ui('已停用') }}
                </span>
              </td>
              <td>
                <div class="actions">
                  <button
                    v-if="ws.can('data:connection:update') && row.active && row.registered"
                    class="link"
                    :disabled="busy"
                    @click="open('rotate', row)"
                  >
                    <KeyRound />
                    {{ ui('换密') }}
                  </button>
                  <button
                    v-if="ws.can('data:connection:update') && (row.active || row.registered)"
                    class="link"
                    :disabled="busy"
                    @click="open(row.active ? 'disable' : 'enable', row)"
                  >
                    {{ row.active ? ui('停用') : ui('启用') }}
                  </button>
                </div>
              </td>
            </tr>
            <tr v-for="item in configured" :key="item.key">
              <td>{{ item.name }}</td>
              <td>{{ item.key }}</td>
              <td>
                <span class="tag">{{ ui('配置文件') }}</span>
              </td>
              <td>
                <small>{{ ui('运维管理') }}</small>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-else-if="!busy" class="alert">{{ ui('登记后，可在接入数据源时选择此连接。') }}</div>
      <small v-else>{{ ui('正在读取连接…') }}</small>
    </div>
    <form v-else id="connection-form" class="stack" @submit.prevent="save">
      <template v-if="editing === 'create'">
        <label>
          {{ ui('连接名称') }}
          <input
            required
            v-model.trim="name"
            maxlength="60"
            :placeholder="ui('例如，订单仓库只读')"
            autocomplete="off"
          />
        </label>
        <label>
          {{ ui('已批准目标') }}
          <select v-model="target" required>
            <option v-for="(item, key) in targets" :value="key" :key="key">
              {{ key }} · {{ databaseNames[item.engine || 'postgres'] }} · {{ item.database }}
            </option>
          </select>
        </label>
        <label>
          {{ ui('只读账号') }}
          <input required v-model.trim="login" maxlength="63" autocomplete="off" />
        </label>
      </template>
      <div v-else class="row">
        <PlugZap />
        <b>{{ current?.name }}</b>
        <small>{{ current?.login }}</small>
      </div>
      <div v-if="dest && editing !== 'disable'" :class="['alert', dest.allowPlaintext ? 'bad' : '']">
        <b>
          {{ databaseNames[dest.engine || 'postgres'] }} · {{ dest.host }}:{{ dest.port }} /
          {{ dest.database }}
        </b>
        <br />
        {{
          dest.allowPlaintext
            ? ui('此目标未启用 TLS，请仅用于受控的隔离测试库。')
            : ui('使用 TLS 并验证服务器证书和主机名。')
        }}
      </div>
      <label v-if="editing === 'create' || editing === 'rotate'">
        {{ editing === 'rotate' ? ui('数据库新密码') : ui('数据库密码') }}
        <input v-model="password" required type="password" maxlength="1024" autocomplete="new-password" />
        <small>{{ ui('请先在数据库端设置密码。平台只更新连接凭据，不修改数据库账号。') }}</small>
      </label>
      <div v-if="editing === 'disable'" class="alert bad">
        {{ ui('该连接将无法继续取数。已发布快照和历史报表仍受原有权限保护，并可继续访问。') }}
      </div>
      <div class="row" v-else>
        <ShieldCheck />
        <small>{{ ui('保存前会验证账号和只读事务。请仅授予必要业务视图的查询权限。') }}</small>
      </div>
    </form>
    <template #footer>
      <div v-if="error" class="alert bad" role="alert">{{ error }}</div>
      <button v-if="editing" :disabled="busy" @click="open()">{{ ui('返回') }}</button>
      <button v-else :disabled="busy" @click="close">{{ ui('完成') }}</button>
      <button v-if="editing" form="connection-form" :disabled="busy" class="primary">
        {{ busy ? ui('处理中…') : editing === 'disable' ? ui('确认停用') : ui('验证并保存') }}
      </button>
    </template>
  </Modal>
</template>
