<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref, watch } from 'vue'
import { api, confirmAction, message, success } from '../../api'
import type { Provider, Tariff } from '../../ai'
import Modal from '../../components/Modal.vue'
const props = defineProps<{ providers: Provider[] }>(),
  emit = defineEmits<{ close: []; saved: [] }>()
const providers = computed(() => props.providers.filter((v) => v.chat))
const alias = ref(providers.value[0]?.alias || ''),
  issue = ref(''),
  busy = ref(false),
  edit = ref<Tariff>()
const selected = computed(() => providers.value.find((s) => s.alias === alias.value))
watch(
  selected,
  (v) => {
    if (v)
      edit.value = v.tariff
        ? { ...v.tariff }
        : {
            revision: 0,
            enabled: !!v.price,
            inputRate: v.price?.inputFenPerMillion || 0,
            outputRate: v.price?.outputFenPerMillion || 0,
          }
  },
  { immediate: true },
)
async function save() {
  if (
    !edit.value ||
    busy.value ||
    !(await confirmAction(ui('此服务下所有模型共用单价，新价格仅影响后续请求。'), ui('确认计价')))
  )
    return
  try {
    busy.value = true
    await api('/ai/providers/' + alias.value + '/price', edit.value, 'PUT')
    success(ui('计价已更新'))
    emit('saved')
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal :title="ui('服务计价')" @close="emit('close')">
    <form v-if="edit" id="set-price" @submit.prevent="save" class="stack">
      <label>
        {{ ui('内网服务') }}
        <select v-model="alias">
          <option v-for="s in providers" :key="s.alias" :value="s.alias">{{ s.alias }} · {{ s.name }}</option>
        </select>
      </label>
      <label class="check">
        <input type="checkbox" v-model="edit.enabled" />
        {{ ui('覆盖运维配置的参考单价') }}
      </label>
      <div class="grid">
        <label>
          {{ ui('输入 · 分 / 百万 Token') }}
          <input
            type="number"
            required
            step="1"
            min="0"
            max="100000000"
            v-model.number="edit.inputRate"
            :disabled="!edit.enabled"
          />
        </label>
        <label>
          {{ ui('输出 · 分 / 百万 Token') }}
          <input
            type="number"
            required
            step="1"
            min="0"
            max="100000000"
            v-model.number="edit.outputRate"
            :disabled="!edit.enabled"
          />
        </label>
      </div>
      <small v-if="edit.enabled">
        {{
          ui(
            '每百万 Token 预计输入 ¥{0}，输出 ¥{1}。零元表示明确免费。',
            (edit.inputRate / 100).toFixed(2),
            (edit.outputRate / 100).toFixed(2),
          )
        }}
      </small>
      <small v-else>
        {{ selected?.price ? ui('按运维配置的单价核算。') : ui('该服务未指定单价，报表会显示无法核算。') }}
      </small>
      <div v-if="issue" role="alert" class="alert bad">{{ issue }}</div>
    </form>
    <div class="blank" v-else>{{ ui('请先由运维登记内网模型服务。本地规则不产生模型调用费用。') }}</div>
    <template #footer>
      <button @click="emit('close')">{{ ui('关闭') }}</button>
      <button form="set-price" class="primary" :disabled="!edit || busy">{{ ui('保存计价') }}</button>
    </template>
  </Modal>
</template>
