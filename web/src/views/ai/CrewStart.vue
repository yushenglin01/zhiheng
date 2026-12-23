<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { Sparkles } from '@lucide/vue'
import Modal from '../../components/Modal.vue'
import LabFields from './LabFields.vue'
import { ui } from '../../i18n'
import { message } from '../../api'
import { key } from '../../ai'
import { teams, type CrewOptions } from '../../boards'

const emit = defineEmits<{ opened: [number]; close: [] }>()
const options = ref<CrewOptions>()
const goal = ref('')
const model = ref(0)
const selected = ref<number[]>([])
const assets = ref<Record<string, string>>({})
const workspace = (kind: string) =>
  options.value?.tools?.find((t) => t.kind === kind && selected.value.includes(t.skillId))?.workspace
watch(selected, () => {
  const next = { ...assets.value }
  // A second tool may need the same project. Drop only the grants that
  // are no longer visible and request consent again on every change.
  if (!workspace('sandbox')) {
    delete next.script
    delete next.packages
    if (!next.upload || !workspace('browser')) delete next.project
  }
  if (!workspace('browser')) {
    delete next.profile
    delete next.upload
    delete next.destination
  }
  assets.value = next
})
const confirmed = ref(false)
const busy = ref(false)
const issue = ref('')
let requestKey = key()
const ready = computed(() => Boolean(confirmed.value && goal.value.trim() && model.value && !busy.value))
watch([goal, model, selected, assets], () => {
  requestKey = key()
  confirmed.value = false
})
async function load() {
  issue.value = ''
  try {
    options.value = await teams.crewOptions()
    model.value = options.value.models?.[0]?.id || 0
  } catch (e) {
    issue.value = message(e)
  }
}
onMounted(load)
async function start() {
  if (!ready.value) return
  busy.value = true
  issue.value = ''
  try {
    const selection = Object.fromEntries(
      Object.entries(assets.value).filter(
        ([key, val]) => val && (key !== 'project' || workspace('sandbox') || assets.value.upload),
      ),
    )
    const b = await teams.formCrew({
      key: requestKey,
      goal: goal.value.trim(),
      modelId: model.value,
      tools: selected.value,
      share: confirmed.value,
      assets: Object.keys(selection).length ? selection : undefined,
    })
    emit('opened', b.id)
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal :title="ui('一句话组队')" @close="!busy && emit('close')">
    <form class="stack" id="crew-launch" @submit.prevent="start">
      <div v-if="issue" role="alert" class="alert bad">
        {{ issue }}
        <button type="button" v-if="!options" @click="load">{{ ui('重试') }}</button>
      </div>
      <p v-if="!options && !issue" role="status">{{ ui('正在读取可用模型与工具…') }}</p>
      <p v-else-if="options && !options.allowed" class="alert">
        {{ ui('当前员工范围不允许创建并运行新团队。') }}
      </p>
      <p v-else-if="options && !options.models?.length" class="alert">
        {{ ui('请先在模型管理启用文本模型。') }}
      </p>
      <template v-else-if="options?.models?.length">
        <label>
          {{ ui('希望团队交付什么？') }}
          <textarea
            v-model="goal"
            autofocus
            rows="4"
            required
            maxlength="800"
            :disabled="busy"
            :placeholder="
              ui('例如，复算合成样本中 48 次成功、2 次失败的通过率，判断是否达到 98% 并提交一份简报。')
            "
          />
        </label>
        <label>
          {{ ui('主管和文本成员使用的模型') }}
          <select v-model="model" :disabled="busy">
            <option v-for="m in options.models" :key="m.id" :value="m.id">{{ m.name }}</option>
          </select>
        </label>
        <fieldset class="stack tight" v-if="options.tools?.length" :disabled="busy">
          <legend>{{ ui('允许主管选用的工具') }}</legend>
          <div class="row wrap">
            <label class="row" v-for="tool in options.tools" :key="tool.skillId">
              <input
                type="checkbox"
                v-model="selected"
                :value="tool.skillId"
                :disabled="
                  options.tools.some(
                    (t) => t.kind === tool.kind && t.skillId !== tool.skillId && selected.includes(t.skillId),
                  )
                "
              />
              {{ tool.name }}
            </label>
          </div>
          <small>{{ ui('不选工具时只进行文字协作。每次工具操作均需另一人核对参数并批准。') }}</small>
          <LabFields
            v-if="workspace('browser') || workspace('sandbox')"
            v-model="assets"
            :browser="workspace('browser')"
            :sandbox="workspace('sandbox')"
            crew
          />
        </fieldset>
        <small>
          {{
            ui(
              '新员工及职责在组织内可见。主管最多派发 {0} 项任务，独立复核员可退回两次。请勿输入机密或个人信息。',
              options.maxActions,
            )
          }}
        </small>
        <label class="row consent">
          <input type="checkbox" v-model="confirmed" :disabled="busy" required />
          {{ ui('同意创建团队及员工，并让所选模型读取目标、岗位信息和执行结果摘要。') }}
        </label>
      </template>
    </form>
    <template #footer>
      <button :disabled="busy" @click="emit('close')">{{ ui('取消') }}</button>
      <button class="primary" form="crew-launch" type="submit" :disabled="!ready">
        <Sparkles />
        {{ busy ? ui('正在组队…') : ui('组队并执行') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
fieldset {
  border: 1px solid var(--line);
  border-radius: 10px;
  padding: 14px;
  min-width: 0;
}
legend {
  padding: 0 4px;
  font-size: 14px;
  font-weight: 600;
}
small,
.consent {
  line-height: 1.65;
}
.consent {
  align-items: flex-start;
}
.consent input {
  margin-top: 4px;
  flex: none;
}
textarea {
  resize: vertical;
}
</style>
