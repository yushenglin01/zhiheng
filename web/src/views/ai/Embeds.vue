<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, onMounted, ref } from 'vue'
import { PanelsRightBottom, Copy, RefreshCw, ShieldCheck, Unplug } from '@lucide/vue'
import { api, confirmAction, message, success } from '../../api'
import { endpoint, snippet, type Registry, type Grant } from '../../embedded'
import { dateTime } from '../../utils'
import { useWorkspace } from '../../stores/workspace'
import type { EmployeeView } from '../../ai'
const ws = useWorkspace(),
  registry = ref<Registry>({ sites: [], grants: [] }),
  staff = ref<EmployeeView[]>([]),
  busy = ref(false),
  issue = ref(''),
  alias = ref('')
const site = computed(() => registry.value.sites.find((p) => p.alias === alias.value))
const tag = computed(() => (site.value ? snippet(location.origin, site.value.alias) : ''))
function agent(g: Grant) {
  return staff.value.find((v) => v.id === g.agentId)
}
async function load() {
  busy.value = true
  issue.value = ''
  try {
    registry.value = await api<Registry>(endpoint)
    if (!site.value) alias.value = registry.value.sites[0]?.alias || ''
    if (ws.can('ai:embed:connect'))
      staff.value = (await api<{ items: EmployeeView[] }>(endpoint + '/options')).items
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
async function revoke(g: Grant) {
  if (!(await confirmAction(ui('该窗口将无法继续提问或读取答案，尚未完成的任务会被取消。'), ui('结束授权'))))
    return
  busy.value = true
  try {
    await api(endpoint + '/' + g.id, {}, 'DELETE')
    await load()
    success(ui('已结束授权'))
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
async function copy() {
  try {
    await navigator.clipboard.writeText(tag.value)
    success(ui('已复制嵌入代码'))
  } catch {
    issue.value = ui('无法访问剪贴板，请手动复制。')
  }
}
onMounted(load)
</script>
<template>
  <div class="page sys-page">
    <div class="title-row">
      <div>
        <h1>{{ ui('嵌入授权') }}</h1>
        <p>{{ ui('在已登记的内网门户使用知衡。每次授权只开放一个员工和一项技能。') }}</p>
      </div>
      <button :disabled="busy" @click="load">
        <RefreshCw />
        {{ ui('刷新') }}
      </button>
    </div>
    <div role="alert" v-if="issue" class="alert bad">{{ issue }}</div>
    <section class="panel pad stack">
      <div class="spread wrap">
        <div class="row">
          <PanelsRightBottom />
          <h2>{{ ui('内网门户') }}</h2>
        </div>
        <select :aria-label="ui('门户')" v-model="alias" v-if="site">
          <option v-for="s in registry.sites" :key="s.alias" :value="s.alias">{{ s.name }}</option>
        </select>
      </div>
      <template v-if="site">
        <div class="row wrap">
          <span class="tag positive">{{ ui('已登记') }}</span>
          <strong>{{ site.origin }}</strong>
          <small>{{ ui('工作空间 {0}', site.spaceId) }}</small>
        </div>
        <p>{{ ui('将下面的代码加入对应门户页面。用户点击「咨询知衡」后，在知衡窗口登录并单独授权。') }}</p>
        <div class="spread wrap snippet">
          <code>{{ tag }}</code>
          <button @click="copy">
            <Copy />
            {{ ui('复制代码') }}
          </button>
        </div>
      </template>
      <p class="empty" v-else-if="!busy">
        {{ ui('没有可用门户。请联系管理员登记内网来源并授予嵌入对话权限。') }}
      </p>
      <small class="row">
        <ShieldCheck />
        {{ ui('授权有效期最长 15 分钟，退出原登录会话后失效。门户页面不会接收令牌或对话正文。') }}
      </small>
    </section>
    <section class="panel pad stack">
      <div class="spread wrap">
        <h2>{{ ui('我的授权记录') }}</h2>
        <small>{{ ui('最近 60 条') }}</small>
      </div>
      <div v-for="g in registry.grants" :key="g.id" class="spread wrap grant">
        <div class="stack tight">
          <b>
            {{ registry.sites.find((s) => s.alias === g.alias)?.name || g.alias }} ·
            {{ agent(g)?.name || ui('员工 #') + g.agentId }}
          </b>
          <small>
            {{ agent(g)?.skills.find((s) => s.skillId === g.skillId)?.skill || ui('技能 #') + g.skillId }}
            <template v-if="g.sourceId">
              · {{ ws.live.find((s) => s.id === g.sourceId)?.name || ui('数据源 #') + g.sourceId }}
            </template>
          </small>
        </div>
        <div>
          <p>{{ dateTime(g.createdAt) }}</p>
          <small>
            {{
              g.revokedAt ? ui('结束于 ') + dateTime(g.revokedAt) : ui('有效期至 ') + dateTime(g.expiresAt)
            }}
          </small>
        </div>
        <div class="row">
          <span class="tag" :class="{ positive: g.active }">
            {{ g.active ? ui('使用中') : g.revokedAt ? ui('已结束') : ui('已失效') }}
          </span>
          <button v-if="g.active" @click="revoke(g)" :disabled="busy">
            <Unplug />
            {{ ui('结束授权') }}
          </button>
        </div>
      </div>
      <p v-if="!busy && !registry.grants.length" class="empty">{{ ui('尚未授权对话') }}</p>
    </section>
  </div>
</template>
<style scoped>
.snippet {
  background: var(--wash, #f5f7fc);
  border-radius: 10px;
  padding: 14px 16px;
}
.snippet code,
strong {
  overflow-wrap: anywhere;
}
.snippet code {
  color: var(--violet-ink, #464a97);
  user-select: all;
}
.grant {
  padding-top: 16px;
  border-top: 1px solid var(--line);
}
.panel svg {
  color: var(--brand);
  flex: none;
}
.panel select {
  max-width: 100%;
  width: auto;
}
p {
  line-height: 1.7;
  color: var(--muted);
}
</style>
