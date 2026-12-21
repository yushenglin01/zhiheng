<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref } from 'vue'
import { api, message } from '../../api'
import type { Profile, Provider, Tuning } from '../../ai'
const form = defineModel<Profile>({ required: true })
const props = defineProps<{ service: Provider; canTest: boolean }>()
const busy = ref(false),
  found = ref<string[]>(),
  issue = ref('')
const other = computed(() =>
  [...new Set([...(props.service.allowedModels || []), form.value.selected])].filter(
    (v) => v && v !== props.service.name,
  ),
)
async function discover() {
  busy.value = true
  issue.value = ''
  try {
    found.value = await api<string[]>('/ai/providers/' + props.service.alias + '/discover', {})
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
function set(k: keyof Tuning, e: Event) {
  const v = (e.target as HTMLInputElement).value
  const next = { ...form.value.tune }
  if (v === '') delete next[k]
  else next[k] = Number(v)
  form.value = { ...form.value, tune: next }
}
</script>
<template>
  <div class="stack tight">
    <div class="row wrap">
      <b>{{ service.protocol }}</b>
      <small>
        {{
          ui(
            '并发 {0} · 上下文 {1} · 单次输出上限 {2}',
            service.concurrency || ui('默认'),
            service.contextLimit || ui('默认'),
            service.outputLimit || ui('默认'),
          )
        }}
      </small>
    </div>
    <small v-if="service.modalities?.length">
      {{ ui('可用附件 · {0}', service.modalities.join(' / ')) }}
    </small>
    <label>
      {{ ui('模型标识') }}
      <select v-model="form.selected">
        <option value="">{{ ui('{0} · 服务默认', service.name) }}</option>
        <option v-for="name in other" :key="name" :value="name">{{ name }}</option>
      </select>
    </label>
    <div v-if="canTest && service.discover" class="row wrap">
      <button type="button" @click="discover" :disabled="busy">{{ ui('发现模型') }}</button>
      <template v-if="found">
        <small v-if="!found.length">{{ ui('目录未返回已获准的模型') }}</small>
        <button
          v-for="id in found"
          type="button"
          :key="id"
          class="flat"
          @click="form.selected = id === service.name ? '' : id"
        >
          {{ id }}
        </button>
      </template>
    </div>
    <span v-if="issue" class="alert bad">{{ issue }}</span>
    <details class="sys-box pad">
      <summary>{{ ui('文本生成参数') }}</summary>
      <div class="grid">
        <label>
          {{ ui('温度') }}
          <input
            type="number"
            min="0"
            :max="['anthropic', 'dashscope'].includes(service.protocol) ? 1 : 2"
            step="0.01"
            :placeholder="ui('服务默认')"
            :value="form.tune.temperature"
            @input="set('temperature', $event)"
          />
        </label>
        <label>
          Top P
          <input
            type="number"
            min="0.01"
            max="1"
            step="0.01"
            :placeholder="ui('服务默认')"
            :value="form.tune.topP"
            @input="set('topP', $event)"
          />
        </label>
        <label>
          {{ ui('最大输出 Token') }}
          <input
            type="number"
            min="16"
            :max="service.outputLimit || 16000"
            :placeholder="String(Math.min(1600, service.outputLimit || 1600))"
            :value="form.tune.maxOutput"
            @input="set('maxOutput', $event)"
          />
        </label>
      </div>
      <small>{{ ui('问数和摘录使用独立的固定参数。主、备服务均需支持所选配置。') }}</small>
    </details>
  </div>
</template>
<style scoped>
summary {
  cursor: pointer;
  margin-bottom: 12px;
}
</style>
