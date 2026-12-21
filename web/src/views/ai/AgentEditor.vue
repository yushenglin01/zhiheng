<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, onMounted, ref } from 'vue'
import { ShieldCheck } from '@lucide/vue'
import { ai, kinds, employee, type Employee, type Options } from '../../ai'
import { useWorkspace } from '../../stores/workspace'
import { message, confirmAction, success } from '../../api'
import Modal from '../../components/Modal.vue'
import Empty from '../../components/Empty.vue'
import StaffBrief from './StaffBrief.vue'
import { draftEmployee } from '../../staffing'
const info = ref('')
function suggest(text: string) {
  if (!opts.value) return
  try {
    const v = draftEmployee(text, opts.value, ws.live)
    form.value = v.draft
    info.value = v.info
    issue.value = ''
  } catch (e) {
    info.value = message(e)
  }
}
const props = defineProps<{ current?: Employee }>()
const emit = defineEmits<{ close: []; saved: [number] }>()
const ws = useWorkspace(),
  form = ref(employee(props.current)),
  opts = ref<Options>(),
  saving = ref(false),
  issue = ref('')
const modes = computed(() => {
  const v = form.value
  return (
    opts.value?.skills.filter((s) => s.id === v.skillId || v.extraSkills.includes(s.id)).map((s) => s.kind) ||
    []
  )
})
const additional = computed(() => opts.value?.skills.filter((s) => s.id !== form.value.skillId) ?? [])
const missing = computed(() =>
  form.value.extraSkills.filter((id) => !additional.value.some((s) => s.id === id)),
)
const available = computed(
  () =>
    opts.value?.models.filter((m) =>
      modes.value.every((kind) =>
        kind === 'tool' ? !m.chat : kind === 'chat' ? m.chat : kind === 'knowledge' ? m.extract : true,
      ),
    ) ?? [],
)
function mode(kind: string) {
  return (kind === 'tool' ? form.value.bindings.tools : form.value.bindings.skills) || 'custom'
}
function inherit() {
  const v = form.value,
    o = opts.value
  if (!o) return
  const b = v.bindings
  const next = o.skills.filter(
    (s) =>
      s.id !== v.skillId &&
      !(
        s.kind === 'knowledge' && (b.knowledge === 'inherit' ? o.defaults.knowledge : b.knowledge) === 'off'
      ) &&
      (mode(s.kind) === 'inherit'
        ? o.defaults.skills.includes(s.id)
        : mode(s.kind) === 'custom' && v.extraSkills.includes(s.id)),
  )
  v.extraSkills = next.map((x) => x.id)
  changeSkill()
  if (b.inheritModel) v.modelId = o.defaults.modelId
}
function toggleModel(id: number) {
  const b = form.value.bindings
  b.models = b.models?.includes(id) ? b.models.filter((x) => x !== id) : [...(b.models || []), id]
}
function removePrimary() {
  const v = form.value
  if (v.bindings.models?.includes(v.modelId)) toggleModel(v.modelId)
}
function addGuide() {
  const b = form.value.bindings
  b.guides ??= []
  b.guides.push({ title: '', body: '' })
}
function changeSkill() {
  const v = form.value
  v.extraSkills = v.extraSkills.filter((id) => id !== v.skillId)
  if (modes.value.includes('tool')) v.requiresReview = true
  if (!modes.value.includes('data')) v.sourceId = null
  if (!modes.value.includes('chat')) {
    v.instruction = ''
    v.bindings.models = undefined
  }
  if (v.bindings.inheritModel && opts.value) v.modelId = opts.value.defaults.modelId
  else if (!available.value.some((m) => m.id === v.modelId)) v.modelId = available.value[0]?.id || 0
}
onMounted(async () => {
  try {
    opts.value = await ai.options()
    if (!props.current) {
      form.value.skillId = opts.value.skills[0]?.id || 0
      changeSkill()
    }
  } catch (e) {
    issue.value = message(e)
  }
})
async function save() {
  if (saving.value) return
  const v = form.value
  if (!v.name || !/^[a-z][a-z0-9_-]{1,47}$/.test(v.code)) {
    issue.value = ui('请填写名称和小写英文开头的 2 至 48 位编码。')
    return
  }
  if (v.active && (missing.value.length || !opts.value?.skills.some((s) => s.id === v.skillId))) {
    issue.value = ui('所选技能已停用，请移除或替换。')
    return
  }
  if (v.active && (!v.skillId || !available.value.some((m) => m.id === v.modelId))) {
    issue.value = ui('请先选择可用的技能和模型。')
    return
  }
  if (
    v.id &&
    !(await confirmAction(ui('变更后，之前的运行内容将不可再读，旧的待审批请求不能执行。'), ui('保存变更')))
  )
    return
  saving.value = true
  try {
    const record = await ai.save('agents', v)
    success(ui('数字员工已保存'))
    emit('saved', record.id)
  } catch (e) {
    issue.value = message(e)
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <Modal :title="form.id ? ui('编辑数字员工') : ui('新增数字员工')" wide @close="emit('close')">
    <Empty v-if="!opts" :busy="!issue" :error="issue" />
    <form v-else id="edit-worker" class="stack" @submit.prevent="save">
      <StaffBrief v-if="!current" :info="info" @draft="suggest" />
      <div class="grid">
        <label>
          {{ ui('员工名称') }}
          <input
            v-model.trim="form.name"
            autofocus
            required
            maxlength="48"
            :placeholder="ui('例如 渠道运营分析师')"
          />
        </label>
        <label>
          {{ ui('员工编码') }}
          <input
            v-model.trim="form.code"
            :disabled="!!form.id"
            required
            maxlength="48"
            :placeholder="ui('例如 channel_analyst')"
          />
        </label>
        <label>
          {{ ui('执行技能') }}
          <select v-model="form.skillId" @change="inherit">
            <option v-for="s in opts.skills" :key="s.id" :value="s.id">
              {{ s.name }} · {{ kinds[s.kind] }}
            </option>
          </select>
        </label>
        <label>
          {{ ui('使用模型') }}
          <select v-model="form.modelId" @change="removePrimary" :disabled="form.bindings.inheritModel">
            <option :value="0" disabled>{{ ui('未配置兼容模型') }}</option>
            <option v-for="m in available" :key="m.id" :value="m.id">{{ m.name }}</option>
          </select>
        </label>
      </div>
      <details class="sys-box pad">
        <summary>{{ ui('组织默认配置与资源范围') }}</summary>
        <div v-if="modes.includes('chat')" class="stack tight policy">
          <b>{{ ui('允许对话切换的模型 · {0} / 6', form.bindings.models?.length || 0) }}</b>
          <div class="row wrap">
            <label
              class="check"
              v-for="m in opts.models.filter((x) => x.chat && x.id !== form.modelId)"
              :key="m.id"
            >
              <input
                type="checkbox"
                :checked="form.bindings.models?.includes(m.id)"
                :disabled="(form.bindings.models?.length || 0) >= 6 && !form.bindings.models?.includes(m.id)"
                @change="toggleModel(m.id)"
              />
              {{ m.name }}
            </label>
          </div>
          <small>{{ ui('仅文本会话可切换。在每次新会话开始时选择，已开始的会话保持原模型。') }}</small>
        </div>
        <div class="stack tight policy">
          <label class="check">
            <input type="checkbox" v-model="form.bindings.inheritModel" @change="inherit" />
            {{ ui('继承组织默认模型') }}
          </label>
          <div class="grid">
            <label>
              {{ ui('普通附加技能') }}
              <select v-model="form.bindings.skills" @change="inherit">
                <option v-if="!form.bindings.skills" :value="undefined">{{ ui('自行指定') }}</option>
                <option value="custom">{{ ui('自行指定') }}</option>
                <option value="inherit">{{ ui('继承组织默认') }}</option>
                <option value="off">{{ ui('禁用') }}</option>
              </select>
            </label>
            <label>
              {{ ui('附加工具') }}
              <select v-model="form.bindings.tools" @change="inherit">
                <option v-if="!form.bindings.tools" :value="undefined">{{ ui('自行指定') }}</option>
                <option value="custom">{{ ui('自行指定') }}</option>
                <option value="inherit">{{ ui('继承组织默认') }}</option>
                <option value="off">{{ ui('禁用全部工具') }}</option>
              </select>
            </label>
            <label>
              {{ ui('知识范围') }}
              <select v-model="form.bindings.knowledge" @change="inherit">
                <option :value="undefined" v-if="!form.bindings.knowledge">{{ ui('所有已授权来源') }}</option>
                <option value="all">{{ ui('所有已授权来源') }}</option>
                <option value="inherit">{{ ui('继承组织默认') }}</option>
                <option value="local">{{ ui('仅平台知识库') }}</option>
                <option value="remote">{{ ui('仅 WeKnora') }}</option>
                <option value="off">{{ ui('禁用知识检索') }}</option>
              </select>
            </label>
          </div>
          <small>{{ ui('主技能由你指定。继承的配置会跟随组织变更，数据范围始终受执行人权限限制。') }}</small>
        </div>
      </details>
      <div class="sys-box pad stack tight">
        <div class="row wrap">
          <b>{{ ui('附加技能') }}</b>
          <small>{{ ui('已选 {0} / 7 · 运行时可切换技能', form.extraSkills.length) }}</small>
        </div>
        <div class="row wrap">
          <label v-for="skill in additional" :key="skill.id" class="check">
            <input
              type="checkbox"
              :value="skill.id"
              v-model="form.extraSkills"
              @change="changeSkill"
              :disabled="
                mode(skill.kind) !== 'custom' ||
                (skill.kind === 'knowledge' &&
                  (form.bindings.knowledge === 'inherit'
                    ? opts.defaults.knowledge
                    : form.bindings.knowledge) === 'off') ||
                (form.extraSkills.length >= 7 && !form.extraSkills.includes(skill.id))
              "
            />
            {{ skill.name }}
          </label>
          <label class="check" v-for="id in missing" :key="id">
            <input v-model="form.extraSkills" type="checkbox" :value="id" @change="changeSkill" />
            {{ ui('已停用 #{0}', id) }}
          </label>
        </div>
      </div>
      <div class="grid">
        <label>
          {{ ui('角色定位') }}
          <input v-model.trim="form.persona" maxlength="120" :placeholder="ui('例如 华东区域经营分析师')" />
        </label>
        <label>
          {{ ui('工作目标') }}
          <input v-model.trim="form.goal" maxlength="240" :placeholder="ui('例如 复核每周渠道花费和转化')" />
        </label>
      </div>
      <div v-if="!available.length" class="alert">
        {{ ui('所选技能缺少兼容的模型。工具需用本地规则，文本对话需用内网模型，不能同时选择这两类技能。') }}
      </div>
      <label v-if="modes.includes('data')">
        {{ ui('限定数据源') }}
        <select v-model="form.sourceId">
          <option :value="null">{{ ui('由用户选择有权访问的数据源') }}</option>
          <option v-for="s in ws.live" :key="s.id" :value="s.id">{{ s.name }}</option>
        </select>
      </label>
      <label v-if="modes.includes('chat')">
        {{ ui('角色指令') }}
        <textarea
          v-model.trim="form.instruction"
          rows="4"
          maxlength="2000"
          :placeholder="ui('只描述角色、工作目标和输出要求，请勿输入密钥。')"
        />
      </label>
      <details v-if="modes.includes('chat') || form.bindings.guides?.length" class="sys-box pad">
        <summary>{{ ui('工作手册 · {0} / 4', form.bindings.guides?.length || 0) }}</summary>
        <div class="stack policy">
          <small>{{ ui('仅用于文本对话。合计 4000 字以内，请勿填写凭证或受限信息。') }}</small>
          <div v-for="(g, i) in form.bindings.guides" :key="i" class="stack tight">
            <label>
              {{ ui('手册标题') }}
              <input v-model.trim="g.title" maxlength="48" required />
            </label>
            <label>
              {{ ui('手册正文') }}
              <textarea v-model.trim="g.body" rows="4" maxlength="4000" required />
            </label>
            <button type="button" @click="form.bindings.guides?.splice(i, 1)">{{ ui('移除此篇') }}</button>
          </div>
          <button v-if="(form.bindings.guides?.length || 0) < 4" type="button" @click="addGuide">
            {{ ui('添加手册') }}
          </button>
        </div>
      </details>
      <label>
        {{ ui('工作说明') }}
        <input v-model.trim="form.note" maxlength="240" :placeholder="ui('负责的业务和使用场景')" />
      </label>
      <label>
        {{ ui('开场白') }}
        <input v-model.trim="form.greeting" maxlength="240" :placeholder="ui('提示用户可以提出的问题')" />
      </label>
      <div class="sys-box pad stack">
        <div class="row wrap">
          <label class="check">
            <input v-model="form.active" type="checkbox" />
            {{ ui('启用数字员工') }}
          </label>
          <label class="check">
            <input v-model="form.requiresReview" :disabled="modes.includes('tool')" type="checkbox" />
            {{ ui('运行前需要审批') }}
          </label>
        </div>
        <small v-if="modes.includes('tool')">
          {{ ui('工具每次调用均须审批。问题将直接发给只读工具，不经大模型。') }}
        </small>
        <small class="row">
          <ShieldCheck />
          {{ ui('数字员工沿用发起人的有效权限。启用审批后，由另一名获授权的用户确认输入。') }}
        </small>
      </div>
      <div v-if="issue" class="alert bad" role="alert">{{ issue }}</div>
    </form>
    <template #footer>
      <button @click="emit('close')">{{ ui('取消') }}</button>
      <button form="edit-worker" :disabled="!opts || saving" class="primary">{{ ui('保存数字员工') }}</button>
    </template>
  </Modal>
</template>
<style scoped>
summary {
  cursor: pointer;
  font-weight: 600;
}
.policy {
  margin-top: 14px;
}
</style>
