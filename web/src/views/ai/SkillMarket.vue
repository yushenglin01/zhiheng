<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, computed, onMounted } from 'vue'
import { BookOpen, PackageCheck, Search } from '@lucide/vue'
import Modal from '../../components/Modal.vue'
import PublicMarket from './PublicMarket.vue'
const props = defineProps<{ publicEnabled?: boolean; openPublic?: boolean }>()
const publicTab = ref(props.publicEnabled && props.openPublic)
import Empty from '../../components/Empty.vue'
import { kinds, definition, type Kind, type Skill } from '../../ai'
import { api, confirmAction, success, message } from '../../api'
import { useWorkspace } from '../../stores/workspace'
type Offer = { id: number; digest: string; sourceRevision: number; installs: number }
type Listing = {
  offer: Offer
  name: string
  code: string
  kind: Kind
  note: string
  files: number
  extension: boolean
}
type Preview = { skill: Skill; offer: Offer; issue: string }
const emit = defineEmits<{ close: []; saved: []; draft: [Skill] }>()
const ws = useWorkspace(),
  rows = ref<Listing[]>([]),
  selected = ref<Preview>(),
  query = ref(''),
  code = ref(''),
  name = ref(''),
  busy = ref(false),
  issue = ref('')
const filtered = computed(() =>
  rows.value.filter((x) => (x.name + x.note + x.code).toLowerCase().includes(query.value.toLowerCase())),
)
const starters: [string, Kind, string][] = [
  ['经营复盘', 'data', '昨天{{question}}'],
  ['渠道表现', 'data', '近7天按渠道{{question}}'],
  ['资料查证', 'knowledge', '{{question}}'],
  ['研究提纲', 'chat', '将材料分类，逐条给出可靠来源和待查证问题。'],
  ['产品需求', 'chat', '按场景、约束、验收条件输出，不补造用户信息。'],
  ['写作润色', 'chat', '保留关键事实，压缩重复内容，标记歧义。'],
  ['客户回复', 'chat', '先复述问题，再给出可操作步骤和需要升级的事项。'],
  ['代码复核', 'chat', '阅读提交片段，列出缺陷、位置、修复建议和回归测试。'],
]
function draft([title, kind, body]: [string, Kind, string]) {
  emit('draft', {
    ...definition(),
    name: title,
    active: false,
    kind,
    template: kind === 'chat' ? '{{question}}' : body,
    prompt: kind === 'chat' ? body : '',
  })
}
async function load() {
  busy.value = true
  issue.value = ''
  try {
    rows.value = await api<Listing[]>('/ai/market')
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(load)
async function inspect(v: Listing) {
  issue.value = ''
  busy.value = true
  try {
    selected.value = await api<Preview>('/ai/market/' + v.offer.id)
    name.value = v.name.slice(0, 40) + ' · 副本'
    code.value = v.code.slice(0, 40) + '_copy'
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
async function withdraw() {
  if (
    !selected.value ||
    !(await confirmAction(ui('市场中将无法继续安装这个版本。已安装的副本保持不变。'), ui('下架版本')))
  )
    return
  try {
    await api('/ai/market/' + selected.value.offer.id, {}, 'DELETE')
    selected.value = undefined
    await load()
  } catch (e) {
    issue.value = message(e)
  }
}
async function install() {
  const v = selected.value
  if (!v || busy.value) return
  issue.value = ''
  busy.value = true
  try {
    await api('/ai/market/' + v.offer.id + '/install', {
      digest: v.offer.digest,
      code: code.value,
      name: name.value,
    })
    success(ui('副本已安装，在技能列表复核后启用'))
    emit('saved')
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal wide :title="ui('技能市场')" @close="emit('close')">
    <div class="row wrap market-tabs" v-if="publicEnabled">
      <button :aria-pressed="!publicTab" :class="{ primary: !publicTab }" @click="publicTab = false">
        {{ ui('组织市场') }}
      </button>
      <button :aria-pressed="!!publicTab" :class="{ primary: publicTab }" @click="publicTab = true">
        {{ ui('公共技能市场') }} · ClawHub
      </button>
    </div>
    <PublicMarket v-if="publicTab" @saved="emit('saved')" />
    <div v-else-if="selected" class="stack">
      <div class="row wrap">
        <button @click="selected = undefined">{{ ui('返回市场') }}</button>
        <b>{{ selected.skill.name }} · v{{ selected.offer.sourceRevision }}</b>
        <span class="tag">{{ kinds[selected.skill.kind] }}</span>
      </div>
      <p>{{ selected.skill.note }}</p>
      <div class="sys-box pad stack tight">
        <code class="break">{{ selected.skill.template }}</code>
        <p class="break">{{ selected.skill.prompt }}</p>
        <small v-for="(v, k) in selected.skill.bundle?.assets" :key="k">
          {{ k }} · {{ Math.ceil(v.size / 1024) }} KiB
        </small>
        <details v-for="(body, file) in selected.skill.bundle?.files" :key="file">
          <summary>{{ file }}</summary>
          <pre>{{ body }}</pre>
        </details>
        <small v-if="selected.skill.bundle?.module">{{ ui('含运维审核的 WebAssembly 转换模块') }}</small>
        <small class="break">SHA-256 · {{ selected.offer.digest }}</small>
      </div>
      <div v-if="selected.issue" class="alert bad">{{ selected.issue }}</div>
      <div class="grid" v-if="ws.can('ai:skill:create')">
        <label>
          {{ ui('安装名称') }}
          <input v-model.trim="name" maxlength="48" />
        </label>
        <label>
          {{ ui('新技能编码') }}
          <input v-model.trim="code" maxlength="48" />
        </label>
      </div>
      <small>{{ ui('副本默认停用。仅复制这一版的技能与包内文件，不复制运行记录或组织审核的经验。') }}</small>
    </div>
    <div v-else class="stack">
      <div v-if="ws.can('ai:skill:create')" class="stack tight">
        <b class="row">
          <BookOpen />
          {{ ui('从范例起步') }}
        </b>
        <div class="row wrap">
          <button v-for="s in starters" :key="s[0]" @click="draft(s)">{{ s[0] }}</button>
        </div>
      </div>
      <div class="row wrap">
        <b class="grow">{{ ui('组织发布 · {0}', filtered.length) }}</b>
        <label class="input-icon">
          <Search />
          <input v-model.trim="query" :placeholder="ui('搜索技能')" :aria-label="ui('搜索市场技能')" />
        </label>
      </div>
      <Empty
        v-if="!filtered.length"
        :busy="busy"
        :text="ui('暂无匹配的技能。在技能列表选择已启用的技能发布。')"
      />
      <div class="grid">
        <button
          v-for="item in filtered"
          :key="item.offer.id"
          class="listing stack"
          :disabled="busy"
          @click="inspect(item)"
        >
          <span class="row">
            <PackageCheck />
            <b>{{ item.name }}</b>
          </span>
          <span class="break">{{ item.note || item.code }}</span>
          <small>
            {{
              ui(
                '{0} · v{1} · {2} 份资料 · 安装 {3} 次',
                kinds[item.kind],
                item.offer.sourceRevision,
                item.files,
                item.offer.installs,
              )
            }}
          </small>
        </button>
      </div>
    </div>
    <div class="alert bad" v-if="!publicTab && issue" role="alert">{{ issue }}</div>
    <template #footer>
      <button v-if="!publicTab && selected && ws.can('ai:skill:publish')" @click="withdraw">
        {{ ui('下架版本') }}
      </button>
      <button @click="emit('close')">{{ ui('关闭') }}</button>
      <button
        class="primary"
        v-if="!publicTab && selected && ws.can('ai:skill:create')"
        :disabled="!!selected.issue || busy || !name || !code"
        @click="install"
      >
        {{ ui('安装为停用副本') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.market-tabs {
  margin-bottom: 16px;
}
.listing {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  text-align: left;
  white-space: normal;
  min-width: 0;
  height: auto;
  padding: 16px;
  border-radius: 12px;
}
.listing b {
  font-size: 15px;
}
summary {
  cursor: pointer;
}
pre {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
</style>
