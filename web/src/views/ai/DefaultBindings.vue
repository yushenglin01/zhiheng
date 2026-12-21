<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, onMounted } from 'vue'
import { ai, kinds, type Options } from '../../ai'
import { message, success, confirmAction } from '../../api'
import Modal from '../../components/Modal.vue'
const emit = defineEmits<{ close: []; saved: [] }>()
const opts = ref<Options>(),
  issue = ref(''),
  busy = ref(false)
onMounted(async () => {
  try {
    opts.value = await ai.options()
  } catch (e) {
    issue.value = message(e)
  }
})
async function save() {
  if (
    !opts.value ||
    busy.value ||
    !(await confirmAction(
      ui('影响已选择继承的员工，配置有变动的员工需重新发起运行。'),
      ui('更新组织默认配置'),
    ))
  )
    return
  busy.value = true
  try {
    const v = await ai.defaults(opts.value.defaults)
    success(ui('已更新 ') + v.changed + ui(' 名员工的引用'))
    emit('saved')
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal :title="ui('组织默认配置')" @close="emit('close')">
    <div class="stack" v-if="opts">
      <small>{{ ui('仅影响选择继承的员工。工具仍需逐次审批。') }}</small>
      <label>
        {{ ui('默认模型') }}
        <select v-model="opts.defaults.modelId">
          <option v-for="m in opts.models" :value="m.id" :key="m.id">{{ m.name }}</option>
        </select>
      </label>
      <label>
        {{ ui('知识范围') }}
        <select v-model="opts.defaults.knowledge">
          <option value="all">{{ ui('所有已授权来源') }}</option>
          <option value="local">{{ ui('仅平台知识库') }}</option>
          <option value="remote">{{ ui('仅 WeKnora') }}</option>
          <option value="off">{{ ui('禁用知识检索') }}</option>
        </select>
      </label>
      <b>{{ ui('附加技能与工具 · {0} / 7', opts.defaults.skills.length) }}</b>
      <div class="row wrap">
        <label class="check" v-for="s in opts.skills" :key="s.id">
          <input
            type="checkbox"
            v-model="opts.defaults.skills"
            :value="s.id"
            :disabled="opts.defaults.skills.length >= 7 && !opts.defaults.skills.includes(s.id)"
          />
          {{ s.name }} · {{ kinds[s.kind] }}
        </label>
      </div>
    </div>
    <div class="alert bad" v-if="issue" role="alert">{{ issue }}</div>
    <template #footer>
      <button @click="emit('close')">{{ ui('取消') }}</button>
      <button :disabled="!opts || busy" class="primary" @click="save">{{ ui('保存配置') }}</button>
    </template>
  </Modal>
</template>
