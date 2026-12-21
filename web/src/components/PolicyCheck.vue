<script setup lang="ts">
import { ui } from '../i18n'

import { ref, watch } from 'vue'
import { BadgeCheck, ShieldAlert } from '@lucide/vue'
import { api, message } from '../api'
import type { SourceOption } from '../access'
import Modal from './Modal.vue'
const props = defineProps<{
  userId: number
  name: string
  action: string
  label: string
  source: SourceOption
}>()
defineEmits<{ close: [] }>()
type Verdict =
  | {
      allowed: true
      all: boolean
      self: boolean
      scope: string
      departments: string[] | null
      version: number
    }
  | { allowed: false; reason: string }
const metrics = ref<string[]>(props.source.metrics.slice(0, 1).map((m) => m.key)),
  group = ref(''),
  busy = ref(false),
  error = ref(''),
  result = ref<Verdict>()
watch([metrics, group], () => {
  result.value = undefined
  error.value = ''
})
async function check() {
  busy.value = true
  result.value = undefined
  error.value = ''
  try {
    result.value = await api<Verdict>('/system/effective/' + props.userId + '/check', {
      sourceId: props.source.id,
      action: props.action,
      metrics: metrics.value,
      group: group.value,
    })
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal :title="ui('试算数据权限')" @close="$emit('close')">
    <div class="stack">
      <div class="row wrap">
        <b>{{ name }}</b>
        <span class="tag">{{ label }}</span>
        <span>{{ source.name }}</span>
      </div>
      <small>{{ ui('只核验权限，不会读取数据。选择需要一起使用的指标和分组维度。') }}</small>
      <fieldset class="stack" :disabled="busy">
        <label>{{ ui('指标 · 已选 {0} / 8', metrics.length) }}</label>
        <div class="choices">
          <label v-for="m in source.metrics" :key="m.key" class="check">
            <input
              type="checkbox"
              :value="m.key"
              v-model="metrics"
              :disabled="metrics.length >= 8 && !metrics.includes(m.key)"
            />
            {{ m.name }}
          </label>
        </div>
        <label>
          {{ ui('分组维度') }}
          <select v-model="group">
            <option value="">{{ ui('不分组') }}</option>
            <option value="day">{{ ui('按天') }}</option>
            <option v-for="d in source.dimensions" :value="d.key" :key="d.key">{{ d.name }}</option>
          </select>
        </label>
      </fieldset>
      <div v-if="error" role="alert" class="alert bad">{{ error }}</div>
      <div v-if="result" role="status" class="verdict" :class="{ negative: !result.allowed }">
        <template v-if="result.allowed">
          <b class="row">
            <BadgeCheck />
            {{ ui('允许{0} · {1}', label, result.scope) }}
          </b>
          <div v-if="!result.all && (result.departments?.length || 0) > 1" class="break">
            {{ result.departments?.join('、') }}
          </div>
          <small>{{ ui('依据当前授权和指标版本 v{0}', result.version) }}</small>
        </template>
        <template v-else>
          <b class="row">
            <ShieldAlert />
            {{ ui('禁止此次操作') }}
          </b>
          <div>{{ result.reason }}</div>
        </template>
      </div>
    </div>
    <template #footer>
      <button @click="$emit('close')">{{ ui('返回') }}</button>
      <button class="primary" :disabled="busy || !metrics.length" @click="check">
        {{ busy ? ui('核验中…') : ui('开始试算') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.verdict {
  display: grid;
  gap: 7px;
  padding: 16px;
  border-radius: 10px;
  line-height: 1.65;
  background: var(--wash, #edf9f3);
  color: var(--green-ink, #166e50);
}
.verdict.negative {
  background: var(--amber-wash, #fff3f0);
  color: var(--red-ink, #a23b32);
}
</style>
