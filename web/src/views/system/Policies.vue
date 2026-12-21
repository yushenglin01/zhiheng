<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { Search, ShieldCheck, Eye, KeyRound, ChevronRight } from '@lucide/vue'
import { system, scopes, type RoleEntry, type Member, type Effective } from '../../access'
import { useWorkspace } from '../../stores/workspace'
import { message } from '../../api'
import { roles } from '../../utils'
import Empty from '../../components/Empty.vue'
import PolicyCheck from '../../components/PolicyCheck.vue'
import type { SourceOption } from '../../access'
const checking = ref<SourceOption>()
const ws = useWorkspace(),
  route = useRoute()
const accounts = ref<Member[]>([]),
  items = ref<RoleEntry[]>([]),
  active = ref(0),
  preview = ref<Effective>(),
  query = ref(''),
  busy = ref(true),
  error = ref(''),
  action = ref('bi:query:execute')
const names: Record<string, string> = uiLabels({
  'bi:query:execute': '查询',
  'bi:query:export': '导出',
  'bi:ask:execute': '智能问数',
  'bi:report:view': '接收报表',
  'bi:report:send': '分发报表',
  'bi:report:run': '手动运行报表',
  'bi:report:create': '新建报表',
  'bi:report:update': '修改计划',
  'bi:card:create': '固定到看板',
  'task:task:create': '发起任务',
})
const users = computed(() =>
  accounts.value.filter(
    (u) =>
      !u.archived &&
      [u.name, u.login, u.department].join(' ').toLowerCase().includes(query.value.toLowerCase()),
  ),
)
const filtered = computed(() => preview.value?.sources.filter((s) => s.action === action.value) ?? [])
const roleName = (code?: string) => items.value.find((r) => r.code === code)?.name ?? code
let version = 0
async function show(id: number) {
  const t = ++version
  busy.value = true
  error.value = ''
  preview.value = undefined
  try {
    const data = await system.effective(id)
    if (t === version) preview.value = data
  } catch (e) {
    if (t === version) error.value = message(e)
  } finally {
    if (t === version) busy.value = false
  }
}
watch(active, (id) => {
  if (id) void show(id)
})
onMounted(async () => {
  try {
    items.value = await system.roles()
    if (!ws.can('system:policy:preview')) {
      busy.value = false
      return
    }
    accounts.value = await system.users()
    active.value = users.value.find((u) => u.id === Number(route.query.user))?.id ?? users.value[0]?.id ?? 0
    if (!active.value) busy.value = false
  } catch (e) {
    error.value = message(e)
    busy.value = false
  }
})
</script>
<template>
  <div class="page sys-page">
    <div class="title-row">
      <div>
        <h1>{{ ui('数据权限') }}</h1>
        <p>{{ ui('按操作核对成员可见的数据源、指标和维度。每次查询按同时满足全部字段的角色计算。') }}</p>
      </div>
      <RouterLink v-if="ws.can('system:role:view')" class="btn" to="/roles">
        <KeyRound />
        {{ ui('配置角色授权') }}
      </RouterLink>
    </div>
    <section v-if="!ws.can('system:policy:preview')" class="panel pad stack">
      <h2>{{ ui('角色授权范围') }}</h2>
      <div v-for="v in items" :key="v.id" class="row spread">
        <b>{{ v.name }}</b>
        <span>{{ scopes[v.grant.scope] }} · {{ roles[v.grant.clearance] }}</span>
      </div>
    </section>
    <div v-else class="sys-layout">
      <section class="panel sys-directory">
        <div class="panel-head">
          <h2>{{ ui('选择用户') }}</h2>
        </div>
        <div class="dir-search">
          <label class="input-icon">
            <Search />
            <input v-model.trim="query" :aria-label="ui('搜索用户')" :placeholder="ui('搜索用户或部门')" />
          </label>
        </div>
        <div class="sys-dir-list">
          <button
            v-for="u in users"
            :key="u.id"
            class="dir-item"
            :aria-pressed="active === u.id"
            @click="active = u.id"
          >
            <span class="sys-symbol">{{ u.name[0] }}</span>
            <span class="grow">
              <b>{{ u.name }}</b>
              <small>{{ u.department }}</small>
            </span>
            <ChevronRight />
          </button>
          <small v-if="!users.length" class="pad">{{ ui('没有匹配的用户。') }}</small>
        </div>
      </section>
      <section class="stack">
        <Empty
          v-if="busy || error || !preview"
          :error="error"
          :busy="busy"
          :text="ui('选择用户查看有效权限')"
        />
        <template v-else>
          <div class="panel pad stack">
            <div class="row spread wrap">
              <div class="row">
                <span class="sys-symbol large"><ShieldCheck /></span>
                <div>
                  <h2>{{ preview.user.name }}</h2>
                  <small>{{ preview.user.login }} · {{ preview.user.department }}</small>
                </div>
              </div>
              <span class="tag">{{ ui('{0} 项操作权限', preview.codes.length) }}</span>
            </div>
            <div v-if="preview.reason" class="alert">{{ preview.reason }}</div>
            <template v-else>
              <div class="sys-box">
                <div v-for="g in preview.grants" :key="g.code" class="sys-list-row">
                  <b>{{ roleName(g.code) }}</b>
                  <span>{{ scopes[g.scope] }} {{ g.departments?.join('、') }}</span>
                  <small>
                    {{
                      ui(
                        '{0}级字段 · {1}',
                        roles[g.clearance],
                        g.selected ? (g.sources?.length ?? 0) + ui(' 个指定数据源') : ui('全部可用数据源'),
                      )
                    }}
                  </small>
                </div>
              </div>
              <small v-if="preview.limits?.selected">
                {{
                  ui(
                    '个人限制生效，仅可访问 {0} 个指定数据源中的授权字段。',
                    preview.limits.sources?.length ?? 0,
                  )
                }}
              </small>
            </template>
          </div>
          <section class="panel">
            <div class="panel-head">
              <h2 class="row">
                <Eye />
                {{ ui('有效数据权限') }}
              </h2>
              <select v-model="action" style="width: auto; max-width: 50%" :aria-label="ui('按操作检查')">
                <option v-for="(n, k) in names" :key="k" :value="k">{{ n }}</option>
              </select>
            </div>
            <Empty v-if="!filtered.length" :text="ui('该操作没有可用的数据源')" />
            <div v-else class="scroll">
              <table>
                <thead>
                  <tr>
                    <th>{{ ui('数据源') }}</th>
                    <th>{{ ui('可用指标') }}</th>
                    <th>{{ ui('可用维度') }}</th>
                    <th>{{ ui('核验') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="s in filtered" :key="s.id">
                    <td>{{ s.name }}</td>
                    <td class="wrap-cell">
                      <div class="row wrap tight">
                        <span v-for="v in s.metrics" :key="v.key" class="tag">{{ v.name }}</span>
                      </div>
                    </td>
                    <td class="wrap-cell">{{ s.dimensions.map((d) => d.name).join('、') || '—' }}</td>
                    <td>
                      <button class="link" @click="checking = s">{{ ui('试算权限') }}</button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </section>
          <PolicyCheck
            v-if="checking"
            :source="checking"
            :user-id="preview.user.id"
            :name="preview.user.name"
            :action="action"
            :label="names[action]"
            @close="checking = undefined"
          />
        </template>
      </section>
    </div>
  </div>
</template>
