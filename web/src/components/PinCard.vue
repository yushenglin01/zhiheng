<script setup lang="ts">
import { ui } from '../i18n'

import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { api, message } from '../api'
import type { Card, Result } from '../types'
import Modal from './Modal.vue'
const p = defineProps<{ result: Result; active: number }>()
const emit = defineEmits<{ close: [] }>()
const router = useRouter()
const plan = p.result.plan
const metric = p.result.metrics[p.active] || p.result.metrics[0]
const preset = metric.name + (plan.group === 'day' ? '趋势' : plan.group ? '排行' : '汇总')
const title = ref(preset.slice(0, 64)),
  rolling = ref(true),
  layout = ref<Card['layout']>(plan.group ? 'chart' : 'totals')
const days = 1 + Math.round((Date.parse(plan.to) - Date.parse(plan.from)) / 86400000)
const busy = ref(false),
  error = ref(''),
  saved = ref(false)
async function save() {
  if (busy.value || saved.value) return
  busy.value = true
  error.value = ''
  try {
    const metrics =
      layout.value === 'chart' ? [metric.key, ...plan.metrics.filter((v) => v !== metric.key)] : plan.metrics
    await api('/cards', {
      title: title.value,
      layout: layout.value,
      query: { ...plan, metrics },
      version: p.result.version,
      rolling: rolling.value,
    })
    saved.value = true
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal :title="ui('加入我的看板')" @close="!busy && emit('close')">
    <div class="stack" v-if="saved">
      <b>{{ ui('已保存「{0}」', title) }}</b>
      <p>{{ ui('在「我的看板」中打开此卡片时，平台将按照当前数据权限重新查询。') }}</p>
    </div>
    <form v-else id="pin-form" class="stack" @submit.prevent="save">
      <div class="row wrap">
        <b>{{ result.sourceName }}</b>
        <span class="tag">{{ result.scope }}</span>
      </div>
      <label>
        {{ ui('卡片名称') }}
        <input v-model.trim="title" required maxlength="64" autocomplete="off" />
      </label>
      <label>
        {{ ui('展示方式') }}
        <select v-model="layout">
          <option v-if="plan.group" value="chart">
            {{ plan.group === 'day' ? ui('趋势图') : ui('分组排行') }}
          </option>
          <option value="totals">{{ ui('指标汇总') }}</option>
          <option value="table">{{ ui('明细表') }}</option>
        </select>
      </label>
      <label>
        {{ ui('查询日期') }}
        <select v-model="rolling">
          <option :value="true">{{ ui('滚动 {0} 天（截至最新数据日）', days) }}</option>
          <option :value="false">{{ ui('固定 {0} 至 {1}', plan.from, plan.to) }}</option>
        </select>
      </label>
      <div class="alert">
        {{ ui('仅你可见。数据刷新后展示最新结果，指标口径或权限变更后可能需要重新添加。') }}
      </div>
    </form>
    <template #footer>
      <div v-if="error" class="alert bad" role="alert">{{ error }}</div>
      <button :disabled="busy" @click="emit('close')">{{ saved ? ui('留在当前页') : ui('取消') }}</button>
      <button v-if="saved" class="primary" @click="router.push('/cards')">{{ ui('查看看板') }}</button>
      <button v-else class="primary" form="pin-form" :disabled="busy">{{ ui('保存卡片') }}</button>
    </template>
  </Modal>
</template>
