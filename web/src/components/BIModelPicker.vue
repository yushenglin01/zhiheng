<script setup lang="ts">
import { ref, computed, onMounted, watch } from 'vue'
import { bi, type BIModel, type Selection } from '../bi'
import { ui } from '../i18n'
import { message } from '../api'
const selection = defineModel<Selection | undefined>({ required: true })
defineProps<{ disabled?: boolean }>()
const choices = ref<BIModel[]>([])
const current = ref<number>()
const consent = ref(false)
const warning = ref('')
const busy = ref(false)
const model = computed(() => choices.value.find((m) => m.id === current.value))
async function load() {
  busy.value = true
  warning.value = ''
  try {
    choices.value = await bi.models()
    current.value = choices.value[0]?.id
    if (!choices.value.length) warning.value = ui('暂无可用模型，请先在模型管理中启用已批准的服务。')
  } catch (e) {
    warning.value = message(e)
  } finally {
    busy.value = false
  }
}
watch(current, () => {
  consent.value = false
})
watch([model, consent], () => {
  selection.value =
    model.value && (!model.value.cloudDemo || consent.value)
      ? { modelId: model.value.id, confirmCloud: consent.value }
      : undefined
})
onMounted(load)
</script>
<template>
  <div class="stack tight">
    <small v-if="busy" role="status">{{ ui('正在读取模型…') }}</small>
    <div v-else-if="warning" class="row wrap alert" role="alert">
      {{ warning }}
      <button type="button" @click="load">{{ ui('重试') }}</button>
    </div>
    <label v-else>
      {{ ui('报表模型') }}
      <select v-model="current" :disabled="disabled">
        <option v-for="m in choices" :key="m.id" :value="m.id">{{ m.name }}</option>
      </select>
    </label>
    <label v-if="model?.cloudDemo" class="check">
      <input v-model="consent" :disabled="disabled" type="checkbox" />
      {{ ui('仅使用合成数据，同意调用云端 GPT 并消耗账号额度') }}
    </label>
  </div>
</template>
